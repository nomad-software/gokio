//go:build irgen

package main

/*
#cgo LDFLAGS: -lclang
#include <clang-c/Index.h>
#include <stdlib.h>

extern enum CXChildVisitResult gokio_irgen_visit(CXCursor cursor, CXCursor parent, CXClientData client_data);

static inline unsigned gokio_visit_children(CXCursor c, void *data) {
    return clang_visitChildren(c, gokio_irgen_visit, data);
}
*/
import "C"

import (
	"encoding/json"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime/cgo"
	"sort"
	"strings"
	"unsafe"
)

type irType struct {
	Spelling  string `json:"spelling"`
	Canonical string `json:"canonical"`
}

type irParam struct {
	Name    string `json:"name"`
	Type    irType `json:"type"`
	Default bool   `json:"default"`
}

type irMethod struct {
	Name       string    `json:"name"`
	Kind       string    `json:"kind"`
	Access     string    `json:"access"`
	Params     []irParam `json:"params"`
	Return     *irType   `json:"return,omitempty"`
	Static     bool      `json:"static,omitempty"`
	Const      bool      `json:"const,omitempty"`
	Virtual    bool      `json:"virtual,omitempty"`
	Pure       bool      `json:"pure,omitempty"`
	Final      bool      `json:"final,omitempty"`
	Deprecated bool      `json:"deprecated,omitempty"`
	Variadic   bool      `json:"variadic"`
	Copy       bool      `json:"copy,omitempty"`
	Move       bool      `json:"move,omitempty"`
	DefaultCtr bool      `json:"default_ctor,omitempty"`
	Invokable  bool      `json:"invokable,omitempty"`
}

type irEnumValue struct {
	Name  string `json:"name"`
	Value int64  `json:"value"`
}

type irEnum struct {
	Name       string        `json:"name"`
	Scope      string        `json:"scope"`
	Scoped     bool          `json:"scoped"`
	Underlying string        `json:"underlying"`
	Values     []irEnumValue `json:"values"`
	Protected  bool          `json:"protected,omitempty"`
}

type irFlags struct {
	Name  string `json:"name"`
	Enum  string `json:"enum"`
	Scope string `json:"scope,omitempty"`
}

type irDtor struct {
	Access  string `json:"access"`
	Virtual bool   `json:"virtual"`
}

type irDropped struct {
	Kind string `json:"kind"`
	Name string `json:"name"`
}

type irField struct {
	Name string `json:"name"`
	Type irType `json:"type"`
}

type irClass struct {
	Name     string      `json:"name"`
	Fields   []irField   `json:"fields"`
	Module   string      `json:"module"`
	Header   string      `json:"header"`
	Kind     string      `json:"kind"`
	Bases    []string    `json:"bases"`
	Abstract bool        `json:"abstract"`
	QObject  bool        `json:"qobject"`
	Gadget   bool        `json:"gadget"`
	Dtor     *irDtor     `json:"dtor"`
	Enums    []irEnum    `json:"enums"`
	Flags    []irFlags   `json:"flags"`
	Methods  []irMethod  `json:"methods"`
	Dropped  []irDropped `json:"dropped"`
}

type irFunction struct {
	Name       string    `json:"name"`
	Scope      string    `json:"scope"`
	Header     string    `json:"header"`
	Params     []irParam `json:"params"`
	Return     irType    `json:"return"`
	Variadic   bool      `json:"variadic"`
	Deprecated bool      `json:"deprecated,omitempty"`
}

type irModule struct {
	Module     string       `json:"module"`
	KioVersion string       `json:"kio_version"`
	QtVersion  string       `json:"qt_version"`
	Classes    []irClass    `json:"classes"`
	Enums      []irEnum     `json:"enums"`
	Flags      []irFlags    `json:"flags"`
	Functions  []irFunction `json:"functions"`
}

var modules = []string{"KCoreAddons", "KIOCore", "KIOGui", "KIOWidgets", "KIOFileWidgets"}

var kcoreAddonsHeaders = map[string]bool{
	"kjob.h":                 true,
	"kcompositejob.h":        true,
	"kjobuidelegate.h":       true,
	"kjobtrackerinterface.h": true,
}

var extraKF6Includes = []string{
	"KIO", "KCoreAddons", "KIOCore", "KIOGui", "KIOWidgets", "KIOFileWidgets",
	"KConfig", "KConfigCore", "KConfigGui", "KService", "KJobWidgets",
	"KCompletion", "KWidgetsAddons", "KBookmarks", "KBookmarksWidgets",
	"KItemViews", "Solid", "KWindowSystem", "KI18n", "KIconThemes",
	"KIconWidgets", "KXmlGui", "KConfigWidgets", "KGuiAddons",
}

var extraQtIncludes = []string{"QtCore", "QtGui", "QtWidgets", "QtNetwork", "QtDBus", "QtXml"}

//export gokio_irgen_visit
func gokio_irgen_visit(cursor, parent C.CXCursor, data C.CXClientData) C.enum_CXChildVisitResult {
	h := cgo.Handle(uintptr(data))
	fn := h.Value().(func(C.CXCursor) C.enum_CXChildVisitResult)
	return fn(cursor)
}

func visitChildren(c C.CXCursor, fn func(C.CXCursor) C.enum_CXChildVisitResult) {
	h := cgo.NewHandle(fn)
	defer h.Delete()
	C.gokio_visit_children(c, unsafe.Pointer(uintptr(h)))
}

func cxStr(s C.CXString) string {
	defer C.clang_disposeString(s)
	p := C.clang_getCString(s)
	if p == nil {
		return ""
	}
	return C.GoString(p)
}

func spelling(c C.CXCursor) string    { return cxStr(C.clang_getCursorSpelling(c)) }
func displayName(c C.CXCursor) string { return cxStr(C.clang_getCursorDisplayName(c)) }

func typeInfo(t C.CXType) irType {
	return irType{
		Spelling:  cxStr(C.clang_getTypeSpelling(t)),
		Canonical: cxStr(C.clang_getTypeSpelling(C.clang_getCanonicalType(t))),
	}
}

func isDeprecated(c C.CXCursor) bool {
	av := C.clang_getCursorAvailability(c)
	return av == C.CXAvailability_Deprecated || av == C.CXAvailability_NotAvailable
}

func hasDefault(tu C.CXTranslationUnit, param C.CXCursor) bool {
	ext := C.clang_getCursorExtent(param)
	var toks *C.CXToken
	var n C.uint
	C.clang_tokenize(tu, ext, &toks, &n)
	if toks == nil || n == 0 {
		return false
	}
	defer C.clang_disposeTokens(tu, toks, n)
	slice := unsafe.Slice(toks, int(n))
	depth := 0
	for _, tok := range slice {
		sp := cxStr(C.clang_getTokenSpelling(tu, tok))
		switch sp {
		case "(", "[", "<":
			depth++
		case ")", "]", ">":
			depth--
		case ">>":
			depth -= 2
		case "=":
			if depth == 0 {
				return true
			}
		}
	}
	return false
}

var qflagsRe = regexp.MustCompile(`^QFlags<(.+)>$`)

func flagsTypedef(c C.CXCursor, scope string) *irFlags {
	canon := cxStr(C.clang_getTypeSpelling(C.clang_getCanonicalType(C.clang_getTypedefDeclUnderlyingType(c))))
	m := qflagsRe.FindStringSubmatch(canon)
	if m == nil {
		return nil
	}
	return &irFlags{Name: spelling(c), Enum: m[1], Scope: scope}
}

func enumInfo(c C.CXCursor, scope string) irEnum {
	var vals []irEnumValue
	visitChildren(c, func(ch C.CXCursor) C.enum_CXChildVisitResult {
		if ch.kind == C.CXCursor_EnumConstantDecl && !isDeprecated(ch) {
			vals = append(vals, irEnumValue{
				Name:  spelling(ch),
				Value: int64(C.clang_getEnumConstantDeclValue(ch)),
			})
		}
		return C.CXChildVisit_Continue
	})
	return irEnum{
		Name:       spelling(c),
		Scope:      scope,
		Scoped:     C.clang_EnumDecl_isScoped(c) != 0,
		Underlying: cxStr(C.clang_getTypeSpelling(C.clang_getCanonicalType(C.clang_getEnumDeclIntegerType(c)))),
		Values:     vals,
	}
}

func inheritsQObject(c C.CXCursor) bool {
	if spelling(c) == "QObject" {
		return true
	}
	found := false
	visitChildren(c, func(ch C.CXCursor) C.enum_CXChildVisitResult {
		if ch.kind == C.CXCursor_CXXMethod && spelling(ch) == "metaObject" && C.clang_CXXMethod_isVirtual(ch) != 0 {
			found = true
			return C.CXChildVisit_Break
		}
		if ch.kind == C.CXCursor_CXXBaseSpecifier && C.clang_getCXXAccessSpecifier(ch) == C.CX_CXXPublic {
			decl := C.clang_getTypeDeclaration(C.clang_getCanonicalType(C.clang_getCursorType(ch)))
			if decl.kind == C.CXCursor_ClassDecl || decl.kind == C.CXCursor_StructDecl {
				if inheritsQObject(decl) {
					found = true
					return C.CXChildVisit_Break
				}
			}
		}
		return C.CXChildVisit_Continue
	})
	return found
}

func methodInfo(tu C.CXTranslationUnit, c C.CXCursor, access, section string) irMethod {
	kind := "method"
	switch {
	case c.kind == C.CXCursor_Constructor:
		kind = "ctor"
	case section == "qt_signal":
		kind = "signal"
	case section == "qt_slot":
		kind = "slot"
	}
	nArgs := int(C.clang_Cursor_getNumArguments(c))
	params := make([]irParam, 0, nArgs)
	for i := 0; i < nArgs; i++ {
		a := C.clang_Cursor_getArgument(c, C.uint(i))
		params = append(params, irParam{
			Name:    spelling(a),
			Type:    typeInfo(C.clang_getCursorType(a)),
			Default: hasDefault(tu, a),
		})
	}
	ct := C.clang_getCursorType(c)
	variadic := ct.kind == C.CXType_FunctionProto && C.clang_isFunctionTypeVariadic(ct) != 0
	m := irMethod{
		Name:       spelling(c),
		Kind:       kind,
		Access:     access,
		Params:     params,
		Variadic:   variadic,
		Deprecated: isDeprecated(c),
	}
	if c.kind != C.CXCursor_Constructor {
		rt := typeInfo(C.clang_getCursorResultType(c))
		m.Return = &rt
		m.Static = C.clang_CXXMethod_isStatic(c) != 0
		m.Const = C.clang_CXXMethod_isConst(c) != 0
		m.Virtual = C.clang_CXXMethod_isVirtual(c) != 0
		m.Pure = C.clang_CXXMethod_isPureVirtual(c) != 0
	} else {
		m.Copy = C.clang_CXXConstructor_isCopyConstructor(c) != 0
		m.Move = C.clang_CXXConstructor_isMoveConstructor(c) != 0
	}
	visitChildren(c, func(ch C.CXCursor) C.enum_CXChildVisitResult {
		if ch.kind == C.CXCursor_CXXFinalAttr {
			m.Final = true
		}
		if ch.kind == C.CXCursor_AnnotateAttr {
			switch spelling(ch) {
			case "qt_invokable":
				m.Invokable = true
			case "qt_signal":
				m.Kind = "signal"
			case "qt_slot":
				m.Kind = "slot"
			}
		}
		return C.CXChildVisit_Continue
	})
	return m
}

func classInfo(tu C.CXTranslationUnit, c C.CXCursor, module, header, name string, nestedOut *[]irClass) irClass {
	if name == "" {
		name = spelling(c)
	}
	access := "private"
	if c.kind == C.CXCursor_StructDecl {
		access = "public"
	}
	section := ""
	ci := irClass{
		Name:     name,
		Module:   module,
		Header:   header,
		Kind:     "class",
		Bases:    []string{},
		Fields:   []irField{},
		Enums:    []irEnum{},
		Flags:    []irFlags{},
		Methods:  []irMethod{},
		Dropped:  []irDropped{},
		Abstract: C.clang_CXXRecord_isAbstract(c) != 0,
		QObject:  inheritsQObject(c),
	}
	if c.kind == C.CXCursor_StructDecl {
		ci.Kind = "struct"
	}
	visitChildren(c, func(ch C.CXCursor) C.enum_CXChildVisitResult {
		switch ch.kind {
		case C.CXCursor_CXXBaseSpecifier:
			if C.clang_getCXXAccessSpecifier(ch) == C.CX_CXXPublic {
				ci.Bases = append(ci.Bases, cxStr(C.clang_getTypeSpelling(C.clang_getCanonicalType(C.clang_getCursorType(ch)))))
			}
			return C.CXChildVisit_Continue
		case C.CXCursor_CXXAccessSpecifier:
			switch C.clang_getCXXAccessSpecifier(ch) {
			case C.CX_CXXPublic:
				access = "public"
			case C.CX_CXXProtected:
				access = "protected"
			default:
				access = "private"
			}
			section = ""
			visitChildren(ch, func(a C.CXCursor) C.enum_CXChildVisitResult {
				if a.kind == C.CXCursor_AnnotateAttr {
					section = spelling(a)
				}
				return C.CXChildVisit_Continue
			})
			return C.CXChildVisit_Continue
		}
		sp := spelling(ch)
		if ch.kind == C.CXCursor_VarDecl && sp == "staticMetaObject" {
			return C.CXChildVisit_Continue
		}
		if ch.kind == C.CXCursor_CXXMethod && sp == "qt_check_for_QGADGET_macro" {
			ci.Gadget = true
		}
		if access != "public" && access != "protected" {
			if ch.kind == C.CXCursor_CXXMethod && C.clang_CXXMethod_isVirtual(ch) != 0 {
				nArgs := int(C.clang_Cursor_getNumArguments(ch))
				ps := make([]irParam, 0, nArgs)
				for i := 0; i < nArgs; i++ {
					a := C.clang_Cursor_getArgument(ch, C.uint(i))
					ps = append(ps, irParam{Name: spelling(a), Type: typeInfo(C.clang_getCursorType(a))})
				}
				rt := typeInfo(C.clang_getCursorResultType(ch))
				ci.Methods = append(ci.Methods, irMethod{
					Name: sp, Kind: "method", Access: access, Virtual: true,
					Const: C.clang_CXXMethod_isConst(ch) != 0, Pure: C.clang_CXXMethod_isPureVirtual(ch) != 0,
					Params: ps, Return: &rt,
				})
			}
			if ch.kind == C.CXCursor_Destructor {
				ci.Dtor = &irDtor{Access: access, Virtual: C.clang_CXXMethod_isVirtual(ch) != 0}
			}
			if ch.kind == C.CXCursor_Constructor {
				if C.clang_CXXConstructor_isCopyConstructor(ch) != 0 {
					ci.Methods = append(ci.Methods, irMethod{Name: spelling(c), Kind: "ctor", Access: access, Copy: true, Params: []irParam{}})
				} else if C.clang_CXXConstructor_isDefaultConstructor(ch) != 0 {
					ci.Methods = append(ci.Methods, irMethod{Name: spelling(c), Kind: "ctor", Access: access, DefaultCtr: true, Params: []irParam{}})
				}
			}
			return C.CXChildVisit_Continue
		}
		switch ch.kind {
		case C.CXCursor_Destructor:
			ci.Dtor = &irDtor{Access: access, Virtual: C.clang_CXXMethod_isVirtual(ch) != 0}
		case C.CXCursor_CXXMethod, C.CXCursor_Constructor:
			if strings.HasPrefix(sp, "qt_") || sp == "d_func" {
				return C.CXChildVisit_Continue
			}
			if strings.HasPrefix(sp, "operator") {
				if access == "public" && !isDeprecated(ch) {
					ci.Dropped = append(ci.Dropped, irDropped{Kind: "operator", Name: displayName(ch)})
				}
				return C.CXChildVisit_Continue
			}
			ci.Methods = append(ci.Methods, methodInfo(tu, ch, access, section))
		case C.CXCursor_ConversionFunction:
			if access == "public" && !isDeprecated(ch) {
				ci.Dropped = append(ci.Dropped, irDropped{Kind: "conversion", Name: displayName(ch)})
			}
		case C.CXCursor_FunctionTemplate:
			if access == "public" && !isDeprecated(ch) && !strings.HasPrefix(sp, "qt_") {
				ci.Dropped = append(ci.Dropped, irDropped{Kind: "template", Name: displayName(ch)})
			}
		case C.CXCursor_EnumDecl:
			if sp != "" {
				e := enumInfo(ch, name)
				if access == "protected" {
					e.Protected = true
				}
				ci.Enums = append(ci.Enums, e)
			}
		case C.CXCursor_FieldDecl:
			if access == "public" && !isDeprecated(ch) {
				ci.Fields = append(ci.Fields, irField{Name: sp, Type: typeInfo(C.clang_getCursorType(ch))})
			}
		case C.CXCursor_ClassDecl, C.CXCursor_StructDecl:
			if access == "public" && C.clang_isCursorDefinition(ch) != 0 && sp != "" && nestedOut != nil {
				*nestedOut = append(*nestedOut, classInfo(tu, ch, module, header, name+"::"+sp, nestedOut))
			}
		case C.CXCursor_TypedefDecl:
			if f := flagsTypedef(ch, ""); f != nil {
				ci.Flags = append(ci.Flags, *f)
			}
		}
		return C.CXChildVisit_Continue
	})
	return ci
}

func cursorFile(c C.CXCursor) string {
	loc := C.clang_getCursorLocation(c)
	var file C.CXFile
	C.clang_getSpellingLocation(loc, &file, nil, nil, nil)
	if file == nil {
		return ""
	}
	p := cxStr(C.clang_getFileName(file))
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return p
}

func main() {
	kf6Inc := flag.String("kf6-include", "/usr/include/KF6", "KF6 include root")
	qtInc := flag.String("qt-include", "/usr/include/qt6", "Qt 6 include root")
	outDir := flag.String("out", "spec/ir", "output directory for JSON IR files")
	flag.Parse()

	args := []string{"-x", "c++", "-std=c++17", "-fPIC", "-I" + *qtInc, "-I" + *kf6Inc}
	if out, err := exec.Command("pkg-config", "--cflags-only-I", "Qt6Core").Output(); err == nil {
		for _, f := range strings.Fields(string(out)) {
			args = append(args, f)
		}
	}
	for _, m := range extraQtIncludes {
		p := filepath.Join(*qtInc, m)
		if info, err := os.Stat(p); err == nil && info.IsDir() {
			args = append(args, "-I"+p)
		}
	}
	for _, m := range extraKF6Includes {
		p := filepath.Join(*kf6Inc, m)
		if info, err := os.Stat(p); err == nil && info.IsDir() {
			args = append(args, "-I"+p)
		}
	}
	if rd, err := exec.Command("clang", "-print-resource-dir").Output(); err == nil {
		args = append(args, "-isystem", filepath.Join(strings.TrimSpace(string(rd)), "include"))
	}
	args = append(args,
		"-DQT_ANNOTATE_ACCESS_SPECIFIER(x)=__attribute__((annotate(#x)))",
		"-DQT_ANNOTATE_FUNCTION(x)=__attribute__((annotate(#x)))",
		"-DQT_NO_KEYWORDS",
		"-DQT_CORE_LIB", "-DQT_GUI_LIB", "-DQT_WIDGETS_LIB", "-DQT_NETWORK_LIB", "-DQT_DBUS_LIB",
	)

	var src strings.Builder
	var kcHeaders []string
	for h := range kcoreAddonsHeaders {
		kcHeaders = append(kcHeaders, h)
	}
	sort.Strings(kcHeaders)
	for _, h := range kcHeaders {
		fmt.Fprintf(&src, "#include %q\n", h)
	}
	for _, m := range modules[1:] {
		mdir := filepath.Join(*kf6Inc, m)
		_ = filepath.WalkDir(mdir, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(p, ".h") {
				return nil
			}
			bn := filepath.Base(p)
			if strings.HasSuffix(bn, "_p.h") || strings.HasSuffix(bn, "_export.h") || strings.HasSuffix(bn, "_version.h") {
				return nil
			}
			rel, _ := filepath.Rel(mdir, p)
			fmt.Fprintf(&src, "#include %q\n", rel)
			return nil
		})
	}

	cArgs := make([]*C.char, len(args))
	for i, a := range args {
		cArgs[i] = C.CString(a)
		defer C.free(unsafe.Pointer(cArgs[i]))
	}
	cName := C.CString("gokio_ir.cpp")
	defer C.free(unsafe.Pointer(cName))
	cSrc := C.CString(src.String())
	defer C.free(unsafe.Pointer(cSrc))
	unsaved := C.struct_CXUnsavedFile{
		Filename: cName,
		Contents: cSrc,
		Length:   C.ulong(len(src.String())),
	}

	idx := C.clang_createIndex(0, 0)
	defer C.clang_disposeIndex(idx)
	tu := C.clang_parseTranslationUnit(idx, cName, &cArgs[0], C.int(len(cArgs)), &unsaved, 1, C.CXTranslationUnit_SkipFunctionBodies)
	if tu == nil {
		fmt.Fprintln(os.Stderr, "irgen: libclang failed to parse translation unit")
		os.Exit(1)
	}
	defer C.clang_disposeTranslationUnit(tu)

	errCount := 0
	for i := C.uint(0); i < C.clang_getNumDiagnostics(tu); i++ {
		d := C.clang_getDiagnostic(tu, i)
		if C.clang_getDiagnosticSeverity(d) >= C.CXDiagnostic_Error {
			if errCount < 20 {
				fmt.Fprintln(os.Stderr, cxStr(C.clang_formatDiagnostic(d, C.clang_defaultDiagnosticDisplayOptions())))
			}
			errCount++
		}
		C.clang_disposeDiagnostic(d)
	}
	if errCount > 0 {
		fmt.Fprintf(os.Stderr, "irgen: %d libclang error(s)\n", errCount)
		os.Exit(1)
	}

	readVer := func(path, re string) string {
		b, err := os.ReadFile(path)
		if err != nil {
			return ""
		}
		if m := regexp.MustCompile(re).FindSubmatch(b); len(m) == 2 {
			return string(m[1])
		}
		return ""
	}
	kioVer := readVer(filepath.Join(*kf6Inc, "KIO", "kio_version.h"), `KIO_VERSION_STRING "([^"]+)"`)
	qtVer := readVer(filepath.Join(*qtInc, "QtCore", "qtcoreversion.h"), `QTCORE_VERSION_STR "([^"]+)"`)

	modDirs := map[string]string{}
	mods := map[string]*irModule{}
	for _, m := range modules {
		p := filepath.Join(*kf6Inc, m)
		if r, err := filepath.EvalSymlinks(p); err == nil {
			p = r
		}
		modDirs[m] = p
		mods[m] = &irModule{
			Module:     m,
			KioVersion: kioVer,
			QtVersion:  qtVer,
			Classes:    []irClass{},
			Enums:      []irEnum{},
			Flags:      []irFlags{},
			Functions:  []irFunction{},
		}
	}

	modFor := func(path string) (string, string) {
		for _, m := range modules {
			dir := modDirs[m]
			if strings.HasPrefix(path, dir+string(os.PathSeparator)) {
				rel, _ := filepath.Rel(dir, path)
				if m == "KCoreAddons" && !kcoreAddonsHeaders[rel] {
					return "", ""
				}
				return m, rel
			}
		}
		return "", ""
	}

	seenCls := map[string]bool{}
	seenEnum := map[string]bool{}
	seenFlag := map[string]bool{}
	seenFn := map[string]bool{}

	var walk func(parent C.CXCursor, scope string)
	walk = func(parent C.CXCursor, scope string) {
		visitChildren(parent, func(c C.CXCursor) C.enum_CXChildVisitResult {
			path := cursorFile(c)
			mod, rel := modFor(path)
			if mod == "" || strings.HasSuffix(rel, "_p.h") || strings.HasSuffix(rel, "_export.h") || strings.Contains(path, "/private/") {
				return C.CXChildVisit_Continue
			}
			sp := spelling(c)
			switch c.kind {
			case C.CXCursor_Namespace:
				if sp != "" {
					next := sp
					if scope != "" {
						next = scope + "::" + sp
					}
					walk(c, next)
				}
			case C.CXCursor_ClassDecl, C.CXCursor_StructDecl:
				if C.clang_isCursorDefinition(c) == 0 || sp == "" {
					return C.CXChildVisit_Continue
				}
				qname := sp
				if scope != "" {
					qname = scope + "::" + sp
				}
				if strings.HasSuffix(qname, "Private") || strings.HasPrefix(qname, "_") || sp == "QMetaTypeId" || sp == "QTypeInfo" {
					return C.CXChildVisit_Continue
				}
				key := mod + "|" + qname
				if seenCls[key] {
					return C.CXChildVisit_Continue
				}
				seenCls[key] = true
				var nested []irClass
				ci := classInfo(tu, c, mod, rel, qname, &nested)
				mods[mod].Classes = append(mods[mod].Classes, ci)
				for _, n := range nested {
					nk := mod + "|" + n.Name
					if !seenCls[nk] {
						seenCls[nk] = true
						mods[mod].Classes = append(mods[mod].Classes, n)
					}
				}
			case C.CXCursor_EnumDecl:
				if C.clang_isCursorDefinition(c) == 0 || sp == "" {
					return C.CXChildVisit_Continue
				}
				ei := enumInfo(c, scope)
				if len(ei.Values) == 0 {
					return C.CXChildVisit_Continue
				}
				key := mod + "|" + scope + "|" + sp
				if !seenEnum[key] {
					seenEnum[key] = true
					mods[mod].Enums = append(mods[mod].Enums, ei)
				}
			case C.CXCursor_TypedefDecl:
				if f := flagsTypedef(c, scope); f != nil {
					key := mod + "|" + scope + "|" + f.Name
					if !seenFlag[key] {
						seenFlag[key] = true
						mods[mod].Flags = append(mods[mod].Flags, *f)
					}
				}
			case C.CXCursor_FunctionDecl:
				if scope == "" || sp == "" || isDeprecated(c) ||
					strings.HasPrefix(sp, "operator") || strings.HasPrefix(sp, "qt_") ||
					strings.HasPrefix(sp, "qHash") || strings.HasPrefix(sp, "qSwap") ||
					C.clang_Cursor_getStorageClass(c) == C.CX_SC_Static {
					return C.CXChildVisit_Continue
				}
				nArgs := int(C.clang_Cursor_getNumArguments(c))
				ps := make([]irParam, 0, nArgs)
				var sigParts []string
				for i := 0; i < nArgs; i++ {
					a := C.clang_Cursor_getArgument(c, C.uint(i))
					ti := typeInfo(C.clang_getCursorType(a))
					ps = append(ps, irParam{Name: spelling(a), Type: ti, Default: hasDefault(tu, a)})
					sigParts = append(sigParts, ti.Canonical)
				}
				key := mod + "|" + scope + "|" + sp + "|" + strings.Join(sigParts, ",")
				if seenFn[key] {
					return C.CXChildVisit_Continue
				}
				seenFn[key] = true
				ct := C.clang_getCursorType(c)
				mods[mod].Functions = append(mods[mod].Functions, irFunction{
					Name:     sp,
					Scope:    scope,
					Header:   rel,
					Params:   ps,
					Return:   typeInfo(C.clang_getCursorResultType(c)),
					Variadic: ct.kind == C.CXType_FunctionProto && C.clang_isFunctionTypeVariadic(ct) != 0,
				})
			}
			return C.CXChildVisit_Continue
		})
	}

	walk(C.clang_getTranslationUnitCursor(tu), "")

	if err := os.MkdirAll(*outDir, 0o755); err != nil {
		fmt.Fprintln(os.Stderr, "irgen:", err)
		os.Exit(1)
	}
	for _, m := range modules {
		d := mods[m]
		sort.Slice(d.Classes, func(i, j int) bool { return d.Classes[i].Name < d.Classes[j].Name })
		sort.Slice(d.Enums, func(i, j int) bool {
			if d.Enums[i].Scope != d.Enums[j].Scope {
				return d.Enums[i].Scope < d.Enums[j].Scope
			}
			return d.Enums[i].Name < d.Enums[j].Name
		})
		sort.Slice(d.Flags, func(i, j int) bool {
			if d.Flags[i].Scope != d.Flags[j].Scope {
				return d.Flags[i].Scope < d.Flags[j].Scope
			}
			return d.Flags[i].Name < d.Flags[j].Name
		})
		sort.Slice(d.Functions, func(i, j int) bool {
			if d.Functions[i].Scope != d.Functions[j].Scope {
				return d.Functions[i].Scope < d.Functions[j].Scope
			}
			if d.Functions[i].Name != d.Functions[j].Name {
				return d.Functions[i].Name < d.Functions[j].Name
			}
			return len(d.Functions[i].Params) < len(d.Functions[j].Params)
		})
		b, err := json.MarshalIndent(d, "", "  ")
		if err != nil {
			fmt.Fprintln(os.Stderr, "irgen:", err)
			os.Exit(1)
		}
		b = append(b, '\n')
		p := filepath.Join(*outDir, strings.ToLower(m)+".json")
		if err := os.WriteFile(p, b, 0o644); err != nil {
			fmt.Fprintln(os.Stderr, "irgen:", err)
			os.Exit(1)
		}
		fmt.Printf("%s: %d classes, %d enums, %d flags, %d functions\n",
			p, len(d.Classes), len(d.Enums), len(d.Flags), len(d.Functions))
	}
}
