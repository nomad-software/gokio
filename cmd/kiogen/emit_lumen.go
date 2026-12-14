package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode"
)

// emitAllLumen writes the standalone importable Lumen kio library modules into
// outDir (zero dependency on qt6/Qute).
func (g *Gen) emitAllLumen(outDir string, mods []*Module) error {
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return err
	}
	if err := writeFile(filepath.Join(outDir, "rt.lm"), []byte(lumenRtSource)); err != nil {
		return err
	}
	if err := writeFile(filepath.Join(outDir, "mod.lm"), []byte(lumenRootMod(mods))); err != nil {
		return err
	}
	for _, m := range mods {
		if err := g.emitModuleLumen(m, outDir); err != nil {
			return err
		}
	}
	return nil
}

func (g *Gen) emitModuleLumen(m *Module, outDir string) error {
	// 1. Emit <pkg>_types.lm (structs, drop, upcasts, enum constants).
	var tb buf
	g.emitLumenTypes(m, &tb)
	if err := writeFile(filepath.Join(outDir, m.Pkg+"_types.lm"), tb.Bytes()); err != nil {
		return err
	}

	// 2. Emit <pkg>/ directory with mod.lm, optional funcs.lm, and one .lm file per class.
	modDir := filepath.Join(outDir, m.Pkg)
	if err := os.MkdirAll(modDir, 0o755); err != nil {
		return err
	}
	var mb buf
	mb.p("// Generated KDE KIO %s module for Lumen.", m.Name)
	mb.p("// Import types/enums from `kio.%s_types`, free functions from `kio.%s.funcs`, and classes from `kio.%s.<class_lower>`.", m.Pkg, m.Pkg, m.Pkg)
	mb.p("import kio.%s_types;", m.Pkg)
	mb.p("")
	mb.p("pub func moduleName() -> str {")
	mb.p("    return %q;", m.Name)
	mb.p("}")
	if err := writeFile(filepath.Join(modDir, "mod.lm"), mb.Bytes()); err != nil {
		return err
	}

	if len(m.Funcs) > 0 {
		var fb buf
		g.emitLumenFuncs(m, &fb)
		if err := writeFile(filepath.Join(modDir, "funcs.lm"), fb.Bytes()); err != nil {
			return err
		}
	}

	for _, c := range m.Classes {
		if c.Opts.EnumsOnly {
			continue
		}
		var cb buf
		g.emitLumenClass(m, c, &cb)
		fname := strings.ToLower(c.Name) + ".lm"
		if err := writeFile(filepath.Join(modDir, fname), cb.Bytes()); err != nil {
			return err
		}
	}
	return nil
}

var lumenKeywords = map[string]bool{
	"import": true, "pub": true, "func": true, "struct": true, "enum": true,
	"interface": true, "impl": true, "type": true, "const": true, "extern": true,
	"export": true, "let": true, "var": true, "in": true, "inout": true,
	"own": true, "self": true, "Self": true, "return": true, "break": true,
	"continue": true, "if": true, "else": true, "match": true, "while": true,
	"for": true, "scope": true, "spawn": true, "unsafe": true, "true": true,
	"false": true, "as": true, "cast": true, "panic": true, "dispose": true,
	"drop": true, "void": true, "bool": true, "char": true, "str": true,
	"cstr": true, "i8": true, "i16": true, "i32": true, "i64": true,
	"isize": true, "u8": true, "u16": true, "u32": true, "u64": true,
	"usize": true, "f32": true, "f64": true, "null": true, "nil": true,
	"Option": true, "Result": true, "Some": true, "None": true, "Ok": true, "Err": true,
	"List": true, "String": true,
}

var lumenReservedLocals = map[string]bool{
	"rt": true, "ptr": true, "ffi": true, "raw": true, "res": true, "self_raw": true,
	"out": true, "buf": true, "lens": true, "arr": true, "keys": true, "vals": true,
	"kcoreaddons_types": true, "kiocore_types": true, "kiogui_types": true,
	"kiowidgets_types": true, "kiofilewidgets_types": true,
}

func lmLowerCamel(s string) string {
	if s == "" {
		return s
	}
	r := []rune(s)
	// Keep leading acronym lowercased cleanly: QWidget -> qWidget, GLVersion -> glVersion, SetText -> setText
	i := 0
	for i < len(r) && unicode.IsUpper(r[i]) {
		if i > 0 && i+1 < len(r) && unicode.IsLower(r[i+1]) {
			break
		}
		r[i] = unicode.ToLower(r[i])
		i++
	}
	return string(r)
}

func lmFnIdent(s string) string {
	s = lmLowerCamel(s)
	if s == "" || lumenKeywords[s] {
		return s + "_"
	}
	return s
}

func lmParamIdent(s string, idx int) string {
	if s == "" {
		return fmt.Sprintf("a%d", idx)
	}
	if lumenKeywords[s] || lumenReservedLocals[s] {
		return s + "_"
	}
	return s
}

func lmPrimType(c string) string {
	switch c {
	case "bool":
		return "bool"
	case "int":
		return "i32"
	case "unsigned int":
		return "u32"
	case "short":
		return "i16"
	case "unsigned short":
		return "u16"
	case "long", "long long":
		return "i64"
	case "unsigned long", "unsigned long long":
		return "u64"
	case "signed char":
		return "i8"
	case "unsigned char", "char":
		return "u8"
	case "float":
		return "f32"
	case "double":
		return "f64"
	}
	return "i32"
}

func lmZeroExpr(lmT string) string {
	switch lmT {
	case "bool":
		return "false"
	case "i8":
		return "0i8"
	case "u8":
		return "0u8"
	case "i16":
		return "0i16"
	case "u16":
		return "0u16"
	case "i32":
		return "0i32"
	case "u32":
		return "0u32"
	case "i64":
		return "0i64"
	case "u64":
		return "0u64"
	case "isize":
		return "0isize"
	case "usize":
		return "0usize"
	case "f32":
		return "0.0f32"
	case "f64":
		return "0.0"
	case "*inout void":
		return "rt.nullVoid()"
	case "*const u8":
		return "rt.nullConstU8()"
	case "rt.KiocStr":
		return "rt.KiocStr { data: unsafe(cast!(*inout u8)(0usize)), len: 0isize }"
	case "rt.KiocList":
		return "rt.KiocList { data: rt.nullVoid(), len: 0isize }"
	case "rt.KiocMap":
		return "rt.KiocMap { keys: rt.KiocList { data: rt.nullVoid(), len: 0isize }, values: rt.KiocList { data: rt.nullVoid(), len: 0isize } }"
	}
	return "0i32"
}

func lmValueHasDtor(c *Class) bool {
	return c.Kind == KindValue && c.HasDtor && (c.IR.Dtor == nil || c.IR.Dtor.Access == "public")
}

func lmPlainHasDtor(c *Class) bool {
	return c.Kind == KindPlain && c.HasDtor && (c.IR.Dtor == nil || c.IR.Dtor.Access == "public")
}

func lmTypeMod(m *Module) string {
	return m.Pkg + "_types"
}

// ---- <pkg>_types.lm --------------------------------------------------------

func (g *Gen) emitLumenTypes(m *Module, b *buf) {
	b.p("// Code generated by kiogen -lumen-out from spec/ and spec/ir/. DO NOT EDIT.")
	b.p("// Handle structs, owned value types (+ drop), primary-base upcasts, and enums for %s.\n", m.Name)

	// Collect all transitive dep modules referenced by primary ancestors.
	depSet := map[string]bool{}
	for _, c := range m.Classes {
		if c.Opts.EnumsOnly {
			continue
		}
		for a := c.Base; a != nil; a = a.Base {
			if a.Module != m {
				depSet[a.Module.Pkg] = true
			}
		}
	}
	var deps []string
	for p := range depSet {
		deps = append(deps, p)
	}
	sort.Strings(deps)

	b.p("import kio.rt;")
	for _, d := range deps {
		b.p("import kio.%s_types;", d)
	}
	b.p("")

	// Re-export POD structs owned by this module (QtCore / QtGui).
	for _, s := range g.structList() {
		if s.module == m {
			b.p("pub type %s = rt.%s;", s.name, s.name)
		}
	}
	b.p("")

	// Extern C delete/clone declarations for KindValue classes in this module.
	var extLines []string
	for _, c := range m.Classes {
		if c.Opts.EnumsOnly || c.Kind != KindValue {
			continue
		}
		if lmValueHasDtor(c) {
			extLines = append(extLines, fmt.Sprintf("    func kioc_%s_delete(self: *inout void);", c.Name))
		}
		if !c.Sliced {
			extLines = append(extLines, fmt.Sprintf("    func kioc_%s_clone(self: *const void) -> *inout void;", c.Name))
		}
	}
	if len(extLines) > 0 {
		b.p("extern \"C\" {")
		for _, l := range extLines {
			b.p("%s", l)
		}
		b.p("}\n")
	}

	claimed := map[string]bool{}
	for _, s := range g.structList() {
		if s.module == m {
			claimed[s.name] = true
		}
	}

	for _, c := range m.Classes {
		if c.Opts.EnumsOnly {
			continue
		}
		claimed[c.Name] = true
		if c.Kind == KindValue {
			b.p("pub struct %s {", c.Name)
			b.p("    pub raw: *inout void,")
			b.p("}")
			if lmValueHasDtor(c) {
				b.p("func drop(self: inout %s) {", c.Name)
				b.p("    if unsafe(cast!(usize)(self.raw) != 0usize) {")
				b.p("        unsafe(kioc_%s_delete(self.raw));", c.Name)
				b.p("        self.raw = rt.nullVoid();")
				b.p("    }")
				b.p("}")
			}
			b.p("pub func isNull(self: in %s) -> bool {", c.Name)
			b.p("    return unsafe(cast!(usize)(self.raw) == 0usize);")
			b.p("}")
			if !c.Sliced {
				b.p("pub func clone(self: in %s) -> %s {", c.Name, c.Name)
				b.p("    return %s { raw: unsafe(kioc_%s_clone(unsafe(cast!(*const void)(self.raw)))) };", c.Name, c.Name)
				b.p("}")
			}
			b.p("")
		} else {
			b.p("pub struct %s {", c.Name)
			b.p("    pub h: rt.Handle,")
			b.p("}")
			b.p("pub func %s.null() -> %s {", c.Name, c.Name)
			b.p("    return %s { h: rt.nullHandle() };", c.Name)
			b.p("}")
			b.p("pub func isNull(self: %s) -> bool {", c.Name)
			b.p("    return rt.isNull(self.h);")
			b.p("}")
			b.p("pub func isAlive(self: %s) -> bool {", c.Name)
			b.p("    return rt.isAlive(self.h);")
			b.p("}")
			for a := c.Base; a != nil; a = a.Base {
				targetT := a.Name
				if a.Module != m {
					targetT = lmTypeMod(a.Module) + "." + a.Name
				}
				b.p("pub func as%s(self: %s) -> %s {", a.Name, c.Name, targetT)
				b.p("    return %s { h: self.h };", targetT)
				b.p("}")
			}
			b.p("")
		}
	}

	// Enum constants
	for _, e := range m.Enums {
		valPrefix := ""
		if i := strings.LastIndex(e.cpp, "::"); i >= 0 {
			scope := e.cpp[:i]
			if scope != "Qt" && scope != "KIO" {
				valPrefix = strings.ReplaceAll(strings.TrimPrefix(scope, "KIO::"), "::", "")
			}
		}
		if e.ir.Scoped {
			valPrefix += e.ir.Name
		}
		for _, v := range e.ir.Values {
			n := valPrefix + v.Name
			if claimed[n] || lumenKeywords[n] {
				n = valPrefix + e.ir.Name + v.Name
				if claimed[n] || lumenKeywords[n] {
					n = "E_" + n
					if claimed[n] {
						continue
					}
				}
			}
			claimed[n] = true
			if v.Value == -9223372036854775808 {
				b.p("pub const %s: i64 = -9223372036854775807i64 - 1i64;", n)
			} else {
				b.p("pub const %s: i64 = %di64;", n, v.Value)
			}
		}
	}
	if len(m.IR.GLConstants) > 0 {
		keys := make([]string, 0, len(m.IR.GLConstants))
		for k := range m.IR.GLConstants {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			if claimed[k] {
				continue
			}
			claimed[k] = true
			b.p("pub const %s: u64 = %du64;", k, m.IR.GLConstants[k])
		}
	}
}

// ---- <pkg>/<class_lower>.lm ------------------------------------------------

type lmClassCtx struct {
	g             *Gen
	m             *Module
	c             *Class
	isClass       bool
	typeDeps      map[string]bool
	needPtr       bool
	needFfi       bool
	externs       []string
	extSeen       map[string]bool
	usedFns       map[string]bool
	usedStaticFns map[string]bool
	body          buf
}

func (lc *lmClassCtx) refClass(cls *Class) string {
	lc.typeDeps[cls.Module.Pkg] = true
	return lmTypeMod(cls.Module) + "." + cls.Name
}

func (lc *lmClassCtx) addExtern(sig string, name string) {
	if lc.extSeen[name] {
		return
	}
	lc.extSeen[name] = true
	lc.externs = append(lc.externs, "    "+sig)
}

func (lc *lmClassCtx) claimFn(base string) string {
	name := lmFnIdent(base)
	if !lc.usedFns[name] {
		lc.usedFns[name] = true
		return name
	}
	for i := 2; ; i++ {
		cand := fmt.Sprintf("%s%d", name, i)
		if !lc.usedFns[cand] {
			lc.usedFns[cand] = true
			return cand
		}
	}
}

func (lc *lmClassCtx) claimStaticFn(base string) string {
	name := lmFnIdent(base)
	if !lc.usedStaticFns[name] {
		lc.usedStaticFns[name] = true
		return name
	}
	for i := 2; ; i++ {
		cand := fmt.Sprintf("%s%d", name, i)
		if !lc.usedStaticFns[cand] {
			lc.usedStaticFns[cand] = true
			return cand
		}
	}
}

// lmStaticFnName derives the short type-qualified name for a constructor,
// subclass constructor, or static method on class c (e.g. NewKFileItem -> new,
// NewKFileItemWithUrl -> withUrl, KFileFilterFromMimeType -> fromMimeType).
func lmStaticFnName(c *Class, goName string, isCtor, isSubCtor bool) string {
	if isCtor {
		suf := strings.TrimPrefix(goName, "New"+c.Name)
		if suf == "" {
			return "new"
		}
		if strings.HasPrefix(suf, "With") {
			return suf
		}
		return "New" + suf
	}
	if isSubCtor {
		suf := strings.TrimPrefix(goName, "New"+c.Name)
		suf = strings.TrimSuffix(suf, "With")
		if suf == "" {
			return "newSubclass"
		}
		if strings.HasPrefix(suf, "With") {
			return suf + "Subclass"
		}
		return "New" + suf + "Subclass"
	}
	if suf := strings.TrimPrefix(goName, c.Name); suf != "" && suf != goName {
		return suf
	}
	return goName
}

// lmExtType returns the Lumen type used in extern "C" declarations for a single C value.
func (lc *lmClassCtx) lmExtType(c *conv) string {
	switch c.k {
	case kPrim:
		return lmPrimType(c.prim.c)
	case kEnum, kFlags, kExtEnum, kExtFlags, kDur, kTime, kDateTime:
		return "i64"
	case kChar:
		return "u32"
	case kString, kBytes, kPath, kUrl:
		return "rt.KiocStr"
	case kStrList, kUrlList, kList:
		return "rt.KiocList"
	case kMap:
		return "rt.KiocMap"
	case kStruct:
		return "rt." + c.st.name
	case kValue, kObj, kRaw, kOpt:
		return "*inout void"
	case kCStr:
		return "*const u8"
	case kStrArray:
		return "*const void"
	case kVoid, kSelf:
		return "void"
	}
	return "*inout void"
}

func (lc *lmClassCtx) lmCbExtFnType(params []*conv, ret *conv, withSelf bool, outMask []bool) string {
	var ps []string
	if withSelf {
		ps = append(ps, "*inout void")
	}
	for i, p := range params {
		if i < len(outMask) && outMask[i] {
			ps = append(ps, "*inout "+lc.lmExtType(p))
		} else {
			ps = append(ps, lc.lmExtType(p))
		}
	}
	ps = append(ps, "*inout void")
	r := ""
	if ret != nil && ret.k != kVoid {
		r = " -> " + lc.lmExtType(ret)
	}
	return fmt.Sprintf("func(%s)%s", strings.Join(ps, ", "), r)
}

func (lc *lmClassCtx) lmExtParamsForMethod(mm *Method, self bool) []string {
	var ps []string
	if self {
		ps = append(ps, "self: *inout void")
	}
	for _, p := range mm.Params {
		switch {
		case p.Out:
			ps = append(ps, fmt.Sprintf("%s_out: *inout %s", p.CName, lc.lmExtType(p.T)))
		case p.InOut:
			ps = append(ps, lc.lmExtParamForConv(p.T, p.CName)...)
			ps = append(ps, fmt.Sprintf("%s_out: *inout %s", p.CName, lc.lmExtType(p.T)))
		default:
			ps = append(ps, lc.lmExtParamForConv(p.T, p.CName)...)
		}
	}
	for i, t := range mm.PairRet {
		ps = append(ps, fmt.Sprintf("r%d_out: *inout %s", i, lc.lmExtType(t)))
	}
	return ps
}

func (lc *lmClassCtx) lmExtParamForConv(c *conv, n string) []string {
	switch c.k {
	case kString, kBytes, kPath, kUrl:
		return []string{n + ": *const u8", n + "_len: isize"}
	case kStrList, kUrlList:
		return []string{n + ": *const u8", n + "_lens: *const isize", n + "_n: isize"}
	case kList:
		return []string{n + ": *const void", n + "_n: isize"}
	case kMap:
		return []string{n + ": *const void", n + "_v: *const void", n + "_n: isize"}
	case kFunc:
		fnT := lc.lmCbExtFnType(c.fparams, c.elem, false, nil)
		return []string{n + ": " + fnT, n + "_ud: *inout void", n + "_destroy: func(*inout void)"}
	}
	return []string{n + ": " + lc.lmExtType(c)}
}

func (lc *lmClassCtx) lmExtRet(mm *Method) string {
	if mm.Ret == nil || mm.Ret.k == kVoid || mm.Ret.k == kSelf {
		return ""
	}
	return " -> " + lc.lmExtType(mm.Ret)
}

// lmPubType returns the public Lumen type for a value/return type.
func (lc *lmClassCtx) lmPubType(c *conv) string {
	switch c.k {
	case kPrim:
		return lmPrimType(c.prim.c)
	case kEnum, kFlags, kExtEnum, kExtFlags, kDur, kTime, kDateTime:
		return "i64"
	case kChar:
		return "u32"
	case kString, kPath, kUrl:
		return "String"
	case kBytes:
		return "List!(u8)"
	case kStrList, kUrlList, kStrArray:
		return "List!(String)"
	case kStruct:
		return "rt." + c.st.name
	case kValue:
		return lc.refClass(c.cls)
	case kObj:
		return lc.refClass(c.cls)
	case kOpt:
		return lc.refClass(c.elem.cls)
	case kCStr:
		return "String"
	case kRaw:
		return "*inout void"
	case kList:
		return "List!(" + lc.lmPubType(c.elem) + ")"
	case kMap:
		return fmt.Sprintf("(List!(%s), List!(%s))", lc.lmPubType(c.key), lc.lmPubType(c.elem))
	}
	return "*inout void"
}

// lmPubParamDecls returns the Lumen parameter declaration(s) for a method parameter.
func (lc *lmClassCtx) lmPubParamDecls(p *Param, pname string) []string {
	if p.Out {
		return []string{fmt.Sprintf("%s: inout %s", pname, lc.lmPubType(p.T))}
	}
	if p.InOut {
		return []string{fmt.Sprintf("%s: inout %s", pname, lc.lmPubType(p.T))}
	}
	switch p.T.k {
	case kString, kPath, kUrl:
		return []string{pname + ": in str"}
	case kBytes:
		return []string{pname + ": in [u8]"}
	case kStrList, kUrlList, kStrArray:
		return []string{pname + ": in [String]"}
	case kCStr:
		return []string{pname + ": cstr"}
	case kValue:
		return []string{pname + ": in " + lc.refClass(p.T.cls)}
	case kObj:
		return []string{pname + ": " + lc.refClass(p.T.cls)}
	case kList:
		return []string{pname + ": in [" + lc.lmPubType(p.T.elem) + "]"}
	case kMap:
		return []string{
			pname + "_keys: in [" + lc.lmPubType(p.T.key) + "]",
			pname + "_vals: in [" + lc.lmPubType(p.T.elem) + "]",
		}
	case kFunc:
		fnT := lc.lmCbExtFnType(p.T.fparams, p.T.elem, false, nil)
		return []string{
			pname + ": " + fnT,
			pname + "_ud: *inout void",
			pname + "_destroy: func(*inout void)",
		}
	default:
		return []string{pname + ": " + lc.lmPubType(p.T)}
	}
}

func (lc *lmClassCtx) emitArgPrep(p *Param, pname, ctx string) (pre []string, cArgs []string, post []string) {
	c := p.T
	if p.Out {
		et := lc.lmExtType(c)
		ov := "_o_" + pname
		pre = append(pre, fmt.Sprintf("var %s: %s = %s;", ov, et, lmZeroExpr(et)))
		cArgs = append(cArgs, fmt.Sprintf("unsafe(__addrOfMut!(%s)(%s))", et, ov))
		post = append(post, fmt.Sprintf("%s = %s;", pname, lc.lmFromCExpr(c, ov, p.Rule, "")))
		return
	}
	if p.InOut {
		// Pass input value + out pointer, then write back.
		inPre, inArgs, _ := lc.emitConvInArg(c, pname, ctx, true)
		pre = append(pre, inPre...)
		cArgs = append(cArgs, inArgs...)
		et := lc.lmExtType(c)
		ov := "_o_" + pname
		pre = append(pre, fmt.Sprintf("var %s: %s = %s;", ov, et, lmZeroExpr(et)))
		cArgs = append(cArgs, fmt.Sprintf("unsafe(__addrOfMut!(%s)(%s))", et, ov))
		post = append(post, fmt.Sprintf("%s = %s;", pname, lc.lmFromCExpr(c, ov, p.Rule, "")))
		return
	}
	inPre, inArgs, inPost := lc.emitConvInArg(c, pname, ctx, false)
	pre = append(pre, inPre...)
	cArgs = append(cArgs, inArgs...)
	post = append(post, inPost...)
	if c.k == kObj {
		if p.Rule == "transfer-to-cpp" {
			post = append(post, fmt.Sprintf("rt.markParented(%s.h);", pname))
		} else if p.Rule == "transfer-to-go" {
			post = append(post, fmt.Sprintf("rt.markOwned(%s.h);", pname))
		}
	}
	return
}

func (lc *lmClassCtx) emitConvInArg(c *conv, pname, ctx string, isInOut bool) (pre []string, cArgs []string, post []string) {
	switch c.k {
	case kPrim, kEnum, kFlags, kExtEnum, kExtFlags, kChar, kDur, kTime, kDateTime, kStruct, kRaw:
		cArgs = append(cArgs, pname)
	case kCStr:
		if isInOut {
			cArgs = append(cArgs, fmt.Sprintf("rt.strPtr(%s)", pname))
		} else {
			cArgs = append(cArgs, pname+".ptr()")
		}
	case kString, kPath, kUrl:
		cArgs = append(cArgs, fmt.Sprintf("rt.strPtr(%s)", pname), fmt.Sprintf("rt.strLen(%s)", pname))
	case kBytes:
		if isInOut {
			cArgs = append(cArgs, fmt.Sprintf("rt.bytesPtr(%s[0usize..%s.len()])", pname, pname), fmt.Sprintf("cast!(isize)(%s.len())", pname))
		} else {
			cArgs = append(cArgs, fmt.Sprintf("rt.bytesPtr(%s)", pname), fmt.Sprintf("rt.bytesLen(%s)", pname))
		}
	case kValue:
		cArgs = append(cArgs, pname+".raw")
	case kObj:
		cArgs = append(cArgs, fmt.Sprintf("rt.usePtrOrNull(%s.h, c%q)", pname, ctx))
	case kStrList, kUrlList:
		bVar, lVar := "_sb_"+pname, "_sl_"+pname
		bpVar, lpVar := "_sbp_"+pname, "_slp_"+pname
		pre = append(pre,
			fmt.Sprintf("var %s = List.new!(u8)();", bVar),
			fmt.Sprintf("var %s = List.new!(isize)();", lVar),
		)
		if isInOut {
			pre = append(pre, fmt.Sprintf("rt.packStrList(%s[0usize..%s.len()], %s, %s);", pname, pname, bVar, lVar))
		} else {
			pre = append(pre, fmt.Sprintf("rt.packStrList(%s, %s, %s);", pname, bVar, lVar))
		}
		pre = append(pre,
			fmt.Sprintf("var %s = rt.nullConstU8();", bpVar),
			fmt.Sprintf("if %s.len() > 0usize { %s = unsafe(__slicePtr!(u8)(%s)); }", bVar, bpVar, bVar),
			fmt.Sprintf("var %s = unsafe(cast!(*const isize)(0usize));", lpVar),
			fmt.Sprintf("if %s.len() > 0usize { %s = unsafe(__slicePtr!(isize)(%s)); }", lVar, lpVar, lVar),
		)
		cArgs = append(cArgs, bpVar, lpVar, fmt.Sprintf("cast!(isize)(%s.len())", lVar))
	case kStrArray:
		lc.needFfi = true
		cVar, pVar := "_sa_"+pname, "_sap_"+pname
		pre = append(pre,
			fmt.Sprintf("var %s = List.new!(ffi.CString)();", cVar),
			fmt.Sprintf("var %s = List.new!(*const u8)();", pVar),
			fmt.Sprintf("for _i in 0usize..%s.len() {", pname),
			fmt.Sprintf("    let _cs = ffi.CString.new(%s[_i]).orPanic(\"interior NUL in string array\");", pname),
			fmt.Sprintf("    %s.push(_cs.asPtr());", pVar),
			fmt.Sprintf("    %s.push(_cs);", cVar),
			"}",
			fmt.Sprintf("%s.push(rt.nullConstU8());", pVar),
		)
		cArgs = append(cArgs, fmt.Sprintf("unsafe(cast!(*const void)(__slicePtr!(*const u8)(%s)))", pVar))
	case kList:
		sliceExpr := pname
		if isInOut {
			sliceExpr = fmt.Sprintf("%s[0usize..%s.len()]", pname, pname)
		}
		lPre, ptrExpr, lenExpr := lc.emitPackSlice(c.elem, sliceExpr, "_l_"+pname, ctx)
		pre = append(pre, lPre...)
		cArgs = append(cArgs, ptrExpr, lenExpr)
	case kMap:
		kPre, kPtr, kLen := lc.emitPackSlice(c.key, pname+"_keys", "_mk_"+pname, ctx)
		vPre, vPtr, _ := lc.emitPackSlice(c.elem, pname+"_vals", "_mv_"+pname, ctx)
		pre = append(pre, kPre...)
		pre = append(pre, vPre...)
		cArgs = append(cArgs, kPtr, vPtr, kLen)
	case kFunc:
		cArgs = append(cArgs, pname, pname+"_ud", pname+"_destroy")
	}
	return
}

func (lc *lmClassCtx) emitPackSlice(elem *conv, sliceExpr, prefix, ctx string) (pre []string, ptrExpr, lenExpr string) {
	pVar := prefix + "_p"
	lenExpr = fmt.Sprintf("cast!(isize)(%s.len())", sliceExpr)
	switch elem.k {
	case kPrim, kEnum, kFlags, kExtEnum, kExtFlags, kChar, kDur, kTime, kDateTime, kStruct, kRaw:
		et := lc.lmExtType(elem)
		pre = append(pre,
			fmt.Sprintf("var %s = rt.nullConstVoid();", pVar),
			fmt.Sprintf("if %s.len() > 0usize { %s = unsafe(cast!(*const void)(__slicePtr!(%s)(%s))); }", sliceExpr, pVar, et, sliceExpr),
		)
		ptrExpr = pVar
	case kObj:
		arr := prefix + "_a"
		pre = append(pre,
			fmt.Sprintf("var %s = List.withCap!(*inout void)(%s.len());", arr, sliceExpr),
			fmt.Sprintf("for _i in 0usize..%s.len() { %s.push(rt.usePtrOrNull(%s[_i].h, c%q)); }", sliceExpr, arr, sliceExpr, ctx),
			fmt.Sprintf("var %s = rt.nullConstVoid();", pVar),
			fmt.Sprintf("if %s.len() > 0usize { %s = unsafe(cast!(*const void)(__slicePtr!(*inout void)(%s))); }", arr, pVar, arr),
		)
		ptrExpr = pVar
	case kValue:
		arr := prefix + "_a"
		pre = append(pre,
			fmt.Sprintf("var %s = List.withCap!(*inout void)(%s.len());", arr, sliceExpr),
			fmt.Sprintf("for _i in 0usize..%s.len() { %s.push(%s[_i].raw); }", sliceExpr, arr, sliceExpr),
			fmt.Sprintf("var %s = rt.nullConstVoid();", pVar),
			fmt.Sprintf("if %s.len() > 0usize { %s = unsafe(cast!(*const void)(__slicePtr!(*inout void)(%s))); }", arr, pVar, arr),
		)
		ptrExpr = pVar
	case kString, kPath, kUrl:
		arr := prefix + "_a"
		pre = append(pre,
			fmt.Sprintf("var %s = List.withCap!(rt.KiocStr)(%s.len());", arr, sliceExpr),
			fmt.Sprintf("for _i in 0usize..%s.len() { %s.push(rt.KiocStr { data: unsafe(cast!(*inout u8)(rt.strPtr(%s[_i]))), len: rt.strLen(%s[_i]) }); }", sliceExpr, arr, sliceExpr, sliceExpr),
			fmt.Sprintf("var %s = rt.nullConstVoid();", pVar),
			fmt.Sprintf("if %s.len() > 0usize { %s = unsafe(cast!(*const void)(__slicePtr!(rt.KiocStr)(%s))); }", arr, pVar, arr),
		)
		ptrExpr = pVar
	case kBytes:
		arr := prefix + "_a"
		pre = append(pre,
			fmt.Sprintf("var %s = List.withCap!(rt.KiocStr)(%s.len());", arr, sliceExpr),
			fmt.Sprintf("for _i in 0usize..%s.len() { let _len = %s[_i].len(); %s.push(rt.KiocStr { data: unsafe(cast!(*inout u8)(rt.bytesPtr(%s[_i][0usize.._len]))), len: cast!(isize)(_len) }); }", sliceExpr, sliceExpr, arr, sliceExpr),
			fmt.Sprintf("var %s = rt.nullConstVoid();", pVar),
			fmt.Sprintf("if %s.len() > 0usize { %s = unsafe(cast!(*const void)(__slicePtr!(rt.KiocStr)(%s))); }", arr, pVar, arr),
		)
		ptrExpr = pVar
	default:
		pre = append(pre, fmt.Sprintf("var %s = rt.nullConstVoid();", pVar))
		ptrExpr = pVar
	}
	return
}

func (lc *lmClassCtx) lmFromCExpr(c *conv, expr, rule, selfExpr string) string {
	switch c.k {
	case kPrim, kEnum, kFlags, kExtEnum, kExtFlags, kChar, kDur, kTime, kDateTime, kStruct, kRaw:
		return expr
	case kCStr:
		return fmt.Sprintf("rt.cstrToString(%s)", expr)
	case kString, kPath, kUrl:
		return fmt.Sprintf("rt.takeStr(%s)", expr)
	case kBytes:
		return fmt.Sprintf("rt.takeBytes(%s)", expr)
	case kStrList, kUrlList:
		return fmt.Sprintf("rt.takeStrList(%s)", expr)
	case kValue:
		return fmt.Sprintf("%s { raw: %s }", lc.refClass(c.cls), expr)
	case kOpt:
		return fmt.Sprintf("%s { raw: %s }", lc.refClass(c.elem.cls), expr)
	case kObj:
		wrapFn := "rt.wrapBorrowed"
		if rule == "transfer-to-go" {
			wrapFn = "rt.wrapOwned"
		} else if rule == "parented" {
			wrapFn = "rt.wrapParented"
		}
		isQ := "false"
		if c.cls.QObject {
			isQ = "true"
		}
		return fmt.Sprintf("%s { h: %s(%s, %s) }", lc.refClass(c.cls), wrapFn, expr, isQ)
	case kSelf:
		return selfExpr
	}
	return expr
}

func (lc *lmClassCtx) emitUnpackListStmts(elem *conv, listExpr, outVar, rule string, depth int) []string {
	et := lc.lmExtType(elem)
	pt := lc.lmPubType(elem)
	arrV := fmt.Sprintf("_arr%d", depth)
	nV := fmt.Sprintf("_n%d", depth)
	iV := fmt.Sprintf("_i%d", depth)
	eV := fmt.Sprintf("_e%d", depth)
	var stmts []string
	stmts = append(stmts,
		fmt.Sprintf("var %s = List.new!(%s)();", outVar, pt),
		fmt.Sprintf("if %s.len > 0isize && unsafe(cast!(usize)(%s.data) != 0usize) {", listExpr, listExpr),
		fmt.Sprintf("    let %s = unsafe(cast!(*const %s)(%s.data));", arrV, et, listExpr),
		fmt.Sprintf("    let %s = cast!(usize)(%s.len);", nV, listExpr),
		fmt.Sprintf("    for %s in 0usize..%s {", iV, nV),
		fmt.Sprintf("        let %s = unsafe(*(%s.offset(cast!(isize)(%s))));", eV, arrV, iV),
	)
	if elem.k == kList {
		subV := fmt.Sprintf("_sub%d", depth+1)
		for _, sub := range lc.emitUnpackListStmts(elem.elem, eV, subV, rule, depth+1) {
			stmts = append(stmts, "        "+sub)
		}
		stmts = append(stmts, fmt.Sprintf("        %s.push(%s);", outVar, subV))
	} else {
		stmts = append(stmts, fmt.Sprintf("        %s.push(%s);", outVar, lc.lmFromCExpr(elem, eV, rule, "")))
	}
	stmts = append(stmts,
		"    }",
		"}",
		fmt.Sprintf("rt.freeList(%s);", listExpr),
	)
	return stmts
}

func (lc *lmClassCtx) emitLumenMethod(mm *Method, isCtor, isStatic, isSubCtor bool, cFuncName, customFnName string) {
	c := lc.c
	selfT := lc.refClass(c)
	isVal := c.Kind == KindValue

	// Extern declaration
	extParams := lc.lmExtParamsForMethod(mm, !isCtor && !isStatic && !isSubCtor)
	extRet := lc.lmExtRet(mm)
	if isCtor || isSubCtor {
		extRet = " -> *inout void"
	}
	lc.addExtern(fmt.Sprintf("func %s(%s)%s;", cFuncName, strings.Join(extParams, ", "), extRet), cFuncName)

	// Public function signature
	var fnName, fnDeclName string
	if lc.isClass && (isCtor || isStatic || isSubCtor) {
		fnName = lc.claimStaticFn(lmStaticFnName(c, customFnName, isCtor, isSubCtor))
		fnDeclName = c.Name + "." + fnName
	} else {
		fnName = lc.claimFn(customFnName)
		fnDeclName = fnName
	}
	var pubParams []string
	if !isCtor && !isStatic && !isSubCtor {
		if isVal {
			if mm.IR.Const {
				pubParams = append(pubParams, "self: in "+selfT)
			} else {
				pubParams = append(pubParams, "self: inout "+selfT)
			}
		} else {
			pubParams = append(pubParams, "self: "+selfT)
		}
	}

	pNames := make([]string, len(mm.Params))
	usedP := map[string]bool{"self": true}
	for i, p := range mm.Params {
		pn := lmParamIdent(p.GoName, i)
		if usedP[pn] {
			pn = fmt.Sprintf("%s_%d", pn, i)
		}
		usedP[pn] = true
		pNames[i] = pn
		pubParams = append(pubParams, lc.lmPubParamDecls(p, pn)...)
	}

	pubRet := ""
	switch {
	case isCtor || isSubCtor:
		pubRet = " -> " + selfT
	case len(mm.PairRet) == 2:
		pubRet = fmt.Sprintf(" -> (%s, %s)", lc.lmPubType(mm.PairRet[0]), lc.lmPubType(mm.PairRet[1]))
	case mm.Ret == nil || mm.Ret.k == kVoid:
		pubRet = ""
	case mm.Ret.k == kSelf:
		if !isVal {
			pubRet = " -> " + selfT
		}
	default:
		pubRet = " -> " + lc.lmPubType(mm.Ret)
	}

	ctxName := c.Name + "." + fnName
	var pre, cArgs, post []string
	if !isCtor && !isStatic && !isSubCtor {
		if isVal {
			cArgs = append(cArgs, "self.raw")
		} else {
			pre = append(pre, fmt.Sprintf("let self_raw = rt.usePtr(self.h, c%q);", ctxName))
			cArgs = append(cArgs, "self_raw")
		}
	}
	parentParam := ""
	parentIsRaw := false
	for i, p := range mm.Params {
		pPre, pArgs, pPost := lc.emitArgPrep(p, pNames[i], ctxName)
		pre = append(pre, pPre...)
		cArgs = append(cArgs, pArgs...)
		post = append(post, pPost...)
		if (isCtor || isSubCtor) && p.Rule == "transfer-this" && (p.T.k == kObj || p.T.k == kRaw) {
			parentParam = pNames[i]
			parentIsRaw = p.T.k == kRaw
		}
	}
	if len(mm.PairRet) == 2 {
		for i, t := range mm.PairRet {
			et := lc.lmExtType(t)
			pre = append(pre, fmt.Sprintf("var _pr%d: %s = %s;", i, et, lmZeroExpr(et)))
			cArgs = append(cArgs, fmt.Sprintf("unsafe(__addrOfMut!(%s)(_pr%d))", et, i))
		}
	}

	lc.body.p("pub func %s(%s)%s {", fnDeclName, strings.Join(pubParams, ", "), pubRet)
	for _, s := range pre {
		lc.body.p("    %s", s)
	}
	callExpr := fmt.Sprintf("unsafe(%s(%s))", cFuncName, strings.Join(cArgs, ", "))

	switch {
	case isCtor || isSubCtor:
		lc.body.p("    let raw = %s;", callExpr)
		for _, s := range post {
			lc.body.p("    %s", s)
		}
		if isVal {
			lc.body.p("    return %s { raw: raw };", selfT)
		} else {
			isQ := "false"
			if c.QObject {
				isQ = "true"
			}
			if parentParam != "" {
				if parentIsRaw {
					lc.body.p("    if unsafe(cast!(usize)(%s) != 0usize) {", parentParam)
				} else {
					lc.body.p("    if !rt.isNull(%s.h) {", parentParam)
				}
				lc.body.p("        return %s { h: rt.wrapParented(raw, %s) };", selfT, isQ)
				lc.body.p("    }")
			}
			lc.body.p("    return %s { h: rt.wrapOwned(raw, %s) };", selfT, isQ)
		}
	case len(mm.PairRet) == 2:
		lc.body.p("    %s;", callExpr)
		for _, s := range post {
			lc.body.p("    %s", s)
		}
		lc.body.p("    return (%s, %s);",
			lc.lmFromCExpr(mm.PairRet[0], "_pr0", mm.RetRule, ""),
			lc.lmFromCExpr(mm.PairRet[1], "_pr1", mm.RetRule, ""))
	case mm.Ret == nil || mm.Ret.k == kVoid:
		lc.body.p("    %s;", callExpr)
		for _, s := range post {
			lc.body.p("    %s", s)
		}
	case mm.Ret.k == kSelf:
		lc.body.p("    %s;", callExpr)
		for _, s := range post {
			lc.body.p("    %s", s)
		}
		if !isVal {
			lc.body.p("    return self;")
		}
	case mm.Ret.k == kList:
		lc.body.p("    let res = %s;", callExpr)
		for _, s := range post {
			lc.body.p("    %s", s)
		}
		for _, s := range lc.emitUnpackListStmts(mm.Ret.elem, "res", "_out_list", mm.RetRule, 0) {
			lc.body.p("    %s", s)
		}
		lc.body.p("    return _out_list;")
	case mm.Ret.k == kMap:
		lc.body.p("    let res = %s;", callExpr)
		for _, s := range post {
			lc.body.p("    %s", s)
		}
		for _, s := range lc.emitUnpackListStmts(mm.Ret.key, "res.keys", "_out_k", mm.RetRule, 0) {
			lc.body.p("    %s", s)
		}
		for _, s := range lc.emitUnpackListStmts(mm.Ret.elem, "res.values", "_out_v", "transfer-to-go", 1) {
			lc.body.p("    %s", s)
		}
		lc.body.p("    return (_out_k, _out_v);")
	default:
		lc.body.p("    let res = %s;", callExpr)
		for _, s := range post {
			lc.body.p("    %s", s)
		}
		lc.body.p("    return %s;", lc.lmFromCExpr(mm.Ret, "res", mm.RetRule, "self"))
	}
	lc.body.p("}\n")
}

func (g *Gen) emitLumenClass(m *Module, c *Class, b *buf) {
	usedStatic := map[string]bool{}
	if c.Kind != KindValue {
		usedStatic["null"] = true
	}
	lc := &lmClassCtx{
		g:             g,
		m:             m,
		c:             c,
		isClass:       true,
		typeDeps:      map[string]bool{m.Pkg: true},
		extSeen:       map[string]bool{},
		usedFns:       map[string]bool{},
		usedStaticFns: usedStatic,
	}
	selfT := lc.refClass(c)

	// Re-export the class struct type; type-qualified static constructors and
	// static methods live directly on this alias (`ClassName.new`, etc.), and
	// `ClassName.null()` resolves through the alias to `<pkg>_types`.
	lc.body.p("pub type %s = %s;\n", c.Name, selfT)

	// Delete helper for QObject / KindPlain
	if c.QObject {
		fn := lc.claimFn("delete")
		lc.body.p("pub func %s(self: %s) -> bool {", fn, selfT)
		lc.body.p("    return rt.deleteQObject(self.h);")
		lc.body.p("}\n")
	} else if lmPlainHasDtor(c) {
		delC := "kioc_" + c.Name + "_delete"
		lc.addExtern(fmt.Sprintf("func %s(self: *inout void);", delC), delC)
		fn := lc.claimFn("delete")
		lc.body.p("func _deleteThunk(p: *inout void) {")
		lc.body.p("    unsafe(%s(p));", delC)
		lc.body.p("}")
		lc.body.p("pub func %s(self: %s) -> bool {", fn, selfT)
		lc.body.p("    return rt.deletePlain(self.h, _deleteThunk);")
		lc.body.p("}\n")
	}

	// Cast / downcast helpers (type-qualified static methods)
	if c.QObject {
		castC := "kioc_" + c.Name + "_cast"
		lc.addExtern(fmt.Sprintf("func %s(obj: *inout void) -> *inout void;", castC), castC)
		fn := lc.claimStaticFn("castFromPtr")
		lc.body.p("pub func %s.%s(obj: *inout void) -> %s {", c.Name, fn, selfT)
		lc.body.p("    if unsafe(cast!(usize)(obj) == 0usize) { return %s.null(); }", selfT)
		lc.body.p("    let raw = unsafe(%s(obj));", castC)
		lc.body.p("    return %s { h: rt.wrapBorrowed(raw, true) };", selfT)
		lc.body.p("}\n")
	} else if valueCast(c) {
		castC := "kioc_" + c.Name + "_cast"
		lc.addExtern(fmt.Sprintf("func %s(obj: *inout void) -> *inout void;", castC), castC)
		rootT := lc.refClass(c.Root)
		fn := lc.claimStaticFn("castFrom" + c.Root.Name)
		lc.body.p("pub func %s.%s(obj: in %s) -> %s {", c.Name, fn, rootT, selfT)
		lc.body.p("    let raw = unsafe(%s(obj.raw));", castC)
		lc.body.p("    return %s { raw: raw };", selfT)
		lc.body.p("}\n")
	}

	// Secondary base upcasts
	for _, s := range c.Secondary {
		offC := fmt.Sprintf("kioc_%s_offset_%s", c.Name, s.Name)
		lc.addExtern(fmt.Sprintf("func %s() -> isize;", offC), offC)
		secT := lc.refClass(s)
		fn := lc.claimFn("as" + s.Name)
		lc.body.p("pub func %s(self: %s) -> %s {", fn, selfT, secT)
		lc.body.p("    let p = rt.usePtr(self.h, c%q);", c.Name+".as"+s.Name)
		lc.body.p("    let sp = rt.offsetPtr(p, unsafe(%s()));", offC)
		lc.body.p("    return %s { h: rt.wrapBorrowed(sp, false) };", secT)
		lc.body.p("}\n")
	}

	// Constructors
	for _, mm := range c.Ctors {
		lc.emitLumenMethod(mm, true, false, false, kiocName(mm.CName), mm.GoName)
	}
	// Subclass constructors (for abstract / protected-ctor classes)
	if c.Opts.Subclass && c.Shim {
		for _, sc := range c.SubCtors {
			lc.emitLumenMethod(sc.M, false, false, true, kiocName(sc.CName), sc.GoName)
		}
	}
	// Methods & statics
	for _, mm := range c.Methods {
		lc.emitLumenMethod(mm, false, false, false, kiocName(mm.CName), mm.GoName)
	}
	for _, mm := range c.Statics {
		lc.emitLumenMethod(mm, false, true, false, kiocName(mm.CName), mm.GoName)
	}

	// Signals
	for _, sg := range c.Signals {
		cFn := kiocSignalName(sg)
		var fparams []*conv
		for _, p := range sg.Params {
			fparams = append(fparams, p.T)
		}
		cbT := lc.lmCbExtFnType(fparams, nil, false, nil)
		lc.addExtern(fmt.Sprintf("func %s(self: *inout void, cb: %s, ud: *inout void, destroy: func(*inout void)) -> *inout void;", cFn, cbT), cFn)
		sigStem := sg.GoName
		if !strings.HasPrefix(sigStem, "On") {
			sigStem = "On" + sigStem
		}
		fnName := lc.claimFn(sigStem)
		lc.body.p("pub func %s(self: %s, cb: %s, ud: *inout void, destroy: func(*inout void)) -> rt.Connection {", fnName, selfT, cbT)
		lc.body.p("    let self_raw = rt.usePtr(self.h, c%q);", c.Name+"."+fnName)
		lc.body.p("    let conn = unsafe(%s(self_raw, cb, ud, destroy));", cFn)
		lc.body.p("    return rt.Connection { raw: conn };")
		lc.body.p("}\n")
	}

	// Virtual overrides + super callers
	if c.Opts.Subclass && c.Shim {
		stems := virtSlotNames(c)
		for i, v := range c.Virtuals {
			stem := stems[i]
			ovC := fmt.Sprintf("kioc_%s_override_%s", c.Name, stem)
			var fparams []*conv
			var outMask []bool
			for _, p := range v.Params {
				fparams = append(fparams, p.T)
				outMask = append(outMask, p.Out || p.InOut)
			}
			cbT := lc.lmCbExtFnType(fparams, v.Ret, true, outMask)
			lc.addExtern(fmt.Sprintf("func %s(self: *inout void, cb: %s, ud: *inout void, destroy: func(*inout void));", ovC, cbT), ovC)
			ovFn := lc.claimFn("override" + stem)
			lc.body.p("pub func %s(self: %s, cb: %s, ud: *inout void, destroy: func(*inout void)) {", ovFn, selfT, cbT)
			lc.body.p("    let self_raw = rt.usePtr(self.h, c%q);", c.Name+"."+ovFn)
			lc.body.p("    unsafe(%s(self_raw, cb, ud, destroy));", ovC)
			lc.body.p("}\n")
			if !v.IR.Pure {
				supC := fmt.Sprintf("kioc_%s_super_%s", c.Name, stem)
				lc.emitLumenMethod(v, false, false, false, supC, "super"+stem)
			}
		}
	}

	// Assemble final file header + imports + externs + body.
	b.p("// Code generated by kiogen -lumen-out from spec/ and spec/ir/. DO NOT EDIT.")
	b.p("// Lumen bindings for %s (%s).\n", c.Name, m.Name)

	if lc.needFfi {
		b.p("import std.ffi;")
	}
	if lc.needPtr {
		b.p("import std.ptr;")
	}
	if lc.needFfi || lc.needPtr {
		b.p("")
	}
	var deps []string
	for p := range lc.typeDeps {
		deps = append(deps, p)
	}
	sort.Strings(deps)
	for _, d := range deps {
		b.p("import kio.%s_types;", d)
	}
	b.p("import kio.rt;\n")

	if len(lc.externs) > 0 {
		b.p("extern \"C\" {")
		for _, e := range lc.externs {
			b.p("%s", e)
		}
		b.p("}\n")
	}
	b.Write(lc.body.Bytes())
}

// ---- <pkg>/funcs.lm --------------------------------------------------------

func (g *Gen) emitLumenFuncs(m *Module, b *buf) {
	holder := &Class{Name: m.Name, Cpp: "KIO", Module: m, Opts: &classOpts{}}
	lc := &lmClassCtx{
		g:        g,
		m:        m,
		c:        holder,
		typeDeps: map[string]bool{},
		extSeen:  map[string]bool{},
		usedFns:  map[string]bool{},
	}
	for _, mm := range m.Funcs {
		lc.emitLumenMethod(mm, false, true, false, kiocName(mm.CName), mm.GoName)
	}
	b.p("// Code generated by kiogen -lumen-out from spec/ and spec/ir/. DO NOT EDIT.")
	b.p("// Lumen namespace free functions for %s.\n", m.Name)
	if lc.needFfi {
		b.p("import std.ffi;")
	}
	if lc.needPtr {
		b.p("import std.ptr;")
	}
	if lc.needFfi || lc.needPtr {
		b.p("")
	}
	var deps []string
	for p := range lc.typeDeps {
		deps = append(deps, p)
	}
	sort.Strings(deps)
	for _, d := range deps {
		b.p("import kio.%s_types;", d)
	}
	b.p("import kio.rt;\n")
	if len(lc.externs) > 0 {
		b.p("extern \"C\" {")
		for _, e := range lc.externs {
			b.p("%s", e)
		}
		b.p("}\n")
	}
	b.Write(lc.body.Bytes())
}

func lumenRootMod(mods []*Module) string {
	var b strings.Builder
	b.WriteString("// Code generated by kiogen -lumen-out. DO NOT EDIT.\n")
	b.WriteString("// Root module for standalone KDE Frameworks 6 KIO Lumen bindings.\n")
	b.WriteString("import kio.rt;\n\n")
	b.WriteString("pub func libraryName() -> str {\n")
	b.WriteString("    return \"kio\";\n")
	b.WriteString("}\n")
	return b.String()
}

const lumenRtSource = `// Code generated by kiogen -lumen-out. DO NOT EDIT.
// Standalone Lumen runtime for kioc (zero dependency on qt6/Qute).
import std.ffi;

@layout(C)
pub struct Handle {
    pub slot: u32,
    pub gen: u32,
}

@layout(C)
pub struct KiocStr {
    pub data: *inout u8,
    pub len: isize,
}

@layout(C)
pub struct KiocList {
    pub data: *inout void,
    pub len: isize,
}

@layout(C)
pub struct KiocMap {
    pub keys: KiocList,
    pub values: KiocList,
}

pub struct Connection {
    pub raw: *inout void,
}

extern "C" {
    func kioc_rt_wrap_qobject(ptr: *inout void, owned: bool, parented: bool) -> Handle;
    func kioc_rt_wrap_plain(ptr: *inout void, owned: bool) -> Handle;
    func kioc_rt_use(h: Handle, ctx: *const u8) -> *inout void;
    func kioc_rt_use_or_null(h: Handle, ctx: *const u8) -> *inout void;
    func kioc_rt_is_alive(h: Handle) -> bool;
    func kioc_rt_mark_parented(h: Handle);
    func kioc_rt_mark_owned(h: Handle);
    func kioc_rt_delete_qobject(h: Handle);
    func kioc_rt_notify_dead(ptr: *inout void);
    func kioc_rt_disconnect(conn: *inout void);
    func kioc_rt_free_connection(conn: *inout void);
    func kioc_rt_free_str(s: KiocStr);
    func kioc_rt_free_list(l: KiocList);
    func kioc_rt_free_strlist(l: KiocList);
    func kioc_rt_free_map(m: KiocMap);
}

func drop(self: inout Connection) {
    if unsafe(cast!(usize)(self.raw) != 0usize) {
        unsafe(kioc_rt_free_connection(self.raw));
        self.raw = nullVoid();
    }
}

pub func disconnect(self: inout Connection) {
    if unsafe(cast!(usize)(self.raw) != 0usize) {
        unsafe(kioc_rt_disconnect(self.raw));
    }
}

pub func nullVoid() -> *inout void {
    return unsafe(cast!(*inout void)(0usize));
}

pub func nullConstVoid() -> *const void {
    return unsafe(cast!(*const void)(0usize));
}

pub func nullConstU8() -> *const u8 {
    return unsafe(cast!(*const u8)(0usize));
}

pub func nullHandle() -> Handle {
    return Handle { slot: 0u32, gen: 0u32 };
}

pub func isNull(h: Handle) -> bool {
    return h.slot == 0u32;
}

pub func isAlive(h: Handle) -> bool {
    if h.slot == 0u32 {
        return false;
    }
    return unsafe(kioc_rt_is_alive(h));
}

pub func wrapOwned(ptr: *inout void, isQObject: bool) -> Handle {
    if unsafe(cast!(usize)(ptr) == 0usize) {
        return nullHandle();
    }
    if isQObject {
        return unsafe(kioc_rt_wrap_qobject(ptr, true, false));
    }
    return unsafe(kioc_rt_wrap_plain(ptr, true));
}

pub func wrapParented(ptr: *inout void, isQObject: bool) -> Handle {
    if unsafe(cast!(usize)(ptr) == 0usize) {
        return nullHandle();
    }
    if isQObject {
        return unsafe(kioc_rt_wrap_qobject(ptr, false, true));
    }
    return unsafe(kioc_rt_wrap_plain(ptr, false));
}

pub func wrapBorrowed(ptr: *inout void, isQObject: bool) -> Handle {
    if unsafe(cast!(usize)(ptr) == 0usize) {
        return nullHandle();
    }
    if isQObject {
        return unsafe(kioc_rt_wrap_qobject(ptr, false, false));
    }
    return unsafe(kioc_rt_wrap_plain(ptr, false));
}

pub func usePtr(h: Handle, ctx: cstr) -> *inout void {
    return unsafe(kioc_rt_use(h, ctx.ptr()));
}

pub func usePtrOrNull(h: Handle, ctx: cstr) -> *inout void {
    if h.slot == 0u32 {
        return nullVoid();
    }
    return unsafe(kioc_rt_use_or_null(h, ctx.ptr()));
}

pub func markParented(h: Handle) {
    unsafe(kioc_rt_mark_parented(h));
}

pub func markOwned(h: Handle) {
    unsafe(kioc_rt_mark_owned(h));
}

pub func deleteQObject(h: Handle) -> bool {
    if !isAlive(h) {
        return false;
    }
    unsafe(kioc_rt_delete_qobject(h));
    return true;
}

pub func deletePlain(h: Handle, deleter: func(*inout void)) -> bool {
    if !isAlive(h) {
        return false;
    }
    let p = unsafe(kioc_rt_use(h, nullConstU8()));
    deleter(p);
    unsafe(kioc_rt_notify_dead(p));
    return true;
}

pub func offsetPtr(p: *inout void, off: isize) -> *inout void {
    let addr = unsafe(cast!(isize)(cast!(usize)(p))) + off;
    return unsafe(cast!(*inout void)(cast!(usize)(addr)));
}

pub func strPtr(s: in str) -> *const u8 {
    if s.len() == 0usize {
        return nullConstU8();
    }
    return unsafe(__slicePtr!(u8)(s.bytes()));
}

pub func strLen(s: in str) -> isize {
    return cast!(isize)(s.len());
}

pub func bytesPtr(b: in [u8]) -> *const u8 {
    if b.len() == 0usize {
        return nullConstU8();
    }
    return unsafe(__slicePtr!(u8)(b));
}

pub func bytesLen(b: in [u8]) -> isize {
    return cast!(isize)(b.len());
}

func appendBytes(bs: in [u8], outBytes: inout List!(u8)) -> isize {
    let n = bs.len();
    for j in 0usize..n {
        outBytes.push(bs[j]);
    }
    return cast!(isize)(n);
}

func appendStrBytes(s: in str, outBytes: inout List!(u8)) -> isize {
    return appendBytes(s.bytes(), outBytes);
}

pub func packStrList(items: in [String], outBytes: inout List!(u8), outLens: inout List!(isize)) {
    for i in 0usize..items.len() {
        outLens.push(appendStrBytes(items[i], outBytes));
    }
}

pub func takeStr(s: KiocStr) -> String {
    var buf = List.new!(u8)();
    if s.len > 0isize && unsafe(cast!(usize)(s.data) != 0usize) {
        let n = cast!(usize)(s.len);
        for i in 0usize..n {
            let b = unsafe(*(s.data.offset(cast!(isize)(i))));
            buf.push(b);
        }
    }
    unsafe(kioc_rt_free_str(s));
    let n = buf.len();
    match String.fromUtf8(buf[0usize..n]) {
        Ok(v) => { return v; }
        Err(_) => { return String.new(); }
    }
}

pub func takeBytes(s: KiocStr) -> List!(u8) {
    var out = List.new!(u8)();
    if s.len > 0isize && unsafe(cast!(usize)(s.data) != 0usize) {
        let n = cast!(usize)(s.len);
        for i in 0usize..n {
            let b = unsafe(*(s.data.offset(cast!(isize)(i))));
            out.push(b);
        }
    }
    unsafe(kioc_rt_free_str(s));
    return out;
}

pub func takeStrList(l: KiocList) -> List!(String) {
    var out = List.new!(String)();
    if l.len > 0isize && unsafe(cast!(usize)(l.data) != 0usize) {
        let arr = unsafe(cast!(*const KiocStr)(l.data));
        let n = cast!(usize)(l.len);
        for i in 0usize..n {
            let item = unsafe(*(arr.offset(cast!(isize)(i))));
            out.push(takeStr(item));
        }
    }
    unsafe(kioc_rt_free_list(l));
    return out;
}

pub func cstrToString(p: *const u8) -> String {
    match ffi.toString(ffi.CStr.fromPtr(p)) {
        Ok(v) => { return v; }
        Err(_) => { return String.new(); }
    }
}

pub func freeList(l: KiocList) {
    unsafe(kioc_rt_free_list(l));
}
`
