package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// emitAllC writes standalone C11 headers, C++17 shims, runtime, and CMake build
// file for the selected KIO modules into outDir (zero dependency on Qute/qt6c).
func (g *Gen) emitAllC(outDir string, mods []*Module) error {
	incDir := filepath.Join(outDir, "include", "kioc")
	srcDir := filepath.Join(outDir, "src")
	genDir := filepath.Join(srcDir, "gen")
	if err := os.MkdirAll(incDir, 0o755); err != nil {
		return err
	}
	if err := os.MkdirAll(genDir, 0o755); err != nil {
		return err
	}
	if err := writeFile(filepath.Join(incDir, "kioc_common.h"), []byte(kiocCommonHeader)); err != nil {
		return err
	}
	if err := writeFile(filepath.Join(incDir, "kioc_rt.h"), []byte(kiocRtHeader)); err != nil {
		return err
	}
	if err := writeFile(filepath.Join(srcDir, "kioc_rt.cpp"), []byte(kiocRtCpp)); err != nil {
		return err
	}
	for _, m := range mods {
		if err := g.emitModuleC(m, incDir, genDir); err != nil {
			return err
		}
	}
	if err := writeFile(filepath.Join(outDir, "CMakeLists.txt"), []byte(kiocCMake(mods))); err != nil {
		return err
	}
	return nil
}

func (g *Gen) emitModuleC(m *Module, incDir, genDir string) error {
	var h, cpp buf
	g.emitCHeader(m, &h)
	if err := writeFile(filepath.Join(incDir, m.Pkg+".h"), h.Bytes()); err != nil {
		return err
	}
	g.emitCCpp(m, &cpp)
	if err := writeFile(filepath.Join(genDir, m.Pkg+"_gen.cpp"), cpp.Bytes()); err != nil {
		return err
	}
	return nil
}

// kiocName converts gokio's internal C symbol name (gokio_*) to kioc_*.
func kiocName(s string) string {
	if strings.HasPrefix(s, "gokio_") {
		return "kioc_" + strings.TrimPrefix(s, "gokio_")
	}
	if strings.HasPrefix(s, "kioc_") {
		return s
	}
	return "kioc_" + s
}

// kiocPrim maps a qute primitive C spelling to a fixed-width C11 type so C and
// Lumen ABI layouts match identically.
func kiocPrim(c string) string {
	switch c {
	case "bool":
		return "bool"
	case "int":
		return "int32_t"
	case "unsigned int":
		return "uint32_t"
	case "short":
		return "int16_t"
	case "unsigned short":
		return "uint16_t"
	case "long", "long long":
		return "int64_t"
	case "unsigned long", "unsigned long long":
		return "uint64_t"
	case "signed char":
		return "int8_t"
	case "unsigned char", "char":
		return "uint8_t"
	case "float":
		return "float"
	case "double":
		return "double"
	}
	return c
}

func kiocStructType(name string) string {
	return strings.Replace(name, "gokio_", "kioc_", 1)
}

func kiocCType(c *conv) string {
	switch c.k {
	case kPrim:
		return kiocPrim(c.prim.c)
	case kEnum, kFlags, kExtEnum, kExtFlags:
		return "int64_t"
	case kString, kBytes, kPath, kUrl:
		return "kioc_str"
	case kStrList, kUrlList, kList:
		return "kioc_list"
	case kChar:
		return "uint32_t"
	case kStruct:
		return kiocStructType(c.st.cType)
	case kValue, kObj, kRaw, kOpt:
		return "void *"
	case kCStr:
		return "const char *"
	case kVoid, kSelf:
		return "void"
	case kDur, kTime, kDateTime:
		return "int64_t"
	case kMap:
		return "kioc_map"
	case kStrArray:
		return "const void *"
	}
	panic(fmt.Sprintf("kiocCType: unhandled kind %d (%s)", c.k, c.cpp))
}

func kiocOutCType(c *conv) string {
	if c.k == kValue {
		return "void *"
	}
	return kiocCType(c)
}

func kiocRetCType(mm *Method) string {
	if mm.Ret == nil || mm.Ret.k == kVoid || mm.Ret.k == kSelf {
		return "void"
	}
	return kiocCType(mm.Ret)
}

func kiocElemCType(c *conv) string {
	switch c.k {
	case kString, kBytes, kPath, kUrl:
		return "kioc_str"
	case kValue, kObj, kRaw, kOpt:
		return "void *"
	}
	return kiocCType(c)
}

func kiocCbParamType(c *conv) string {
	if c.k == kValue || c.k == kObj || c.k == kRaw || c.k == kOpt {
		return "void *"
	}
	return kiocCType(c)
}

func kiocFuncCbTypedefName(funcName, paramName string) string {
	return funcName + "_" + paramName + "_cb"
}

func kiocParams(funcName string, c *conv, n string) []string {
	switch c.k {
	case kString, kBytes, kPath, kUrl:
		return []string{"const char *" + n, "ptrdiff_t " + n + "_len"}
	case kStrList, kUrlList:
		return []string{"const char *" + n, "const ptrdiff_t *" + n + "_lens", "ptrdiff_t " + n + "_n"}
	case kList:
		return []string{"const void *" + n, "ptrdiff_t " + n + "_n"}
	case kMap:
		return []string{"const void *" + n, "const void *" + n + "_v", "ptrdiff_t " + n + "_n"}
	case kFunc:
		cbT := kiocFuncCbTypedefName(funcName, n)
		return []string{cbT + " " + n, "void *" + n + "_ud", "kioc_destroy_fn " + n + "_destroy"}
	}
	return []string{kiocCType(c) + " " + n}
}

func kiocMethodCParams(funcName string, mm *Method, self bool) []string {
	var ps []string
	if self {
		ps = append(ps, "void *self")
	}
	for _, p := range mm.Params {
		switch {
		case p.Out:
			ps = append(ps, kiocOutCType(p.T)+" *"+p.CName+"_out")
		case p.InOut:
			ps = append(ps, kiocParams(funcName, p.T, p.CName)...)
			ps = append(ps, kiocOutCType(p.T)+" *"+p.CName+"_out")
		default:
			ps = append(ps, kiocParams(funcName, p.T, p.CName)...)
		}
	}
	for i, t := range mm.PairRet {
		ps = append(ps, fmt.Sprintf("%s *r%d_out", kiocOutCType(t), i))
	}
	return ps
}

func kiocFuncTypedefsForMethod(funcName string, mm *Method) []string {
	var out []string
	for _, p := range mm.Params {
		if p.T.k != kFunc {
			continue
		}
		cbT := kiocFuncCbTypedefName(funcName, p.CName)
		var args []string
		for i, fp := range p.T.fparams {
			args = append(args, fmt.Sprintf("%s p%d", kiocCbParamType(fp), i))
		}
		args = append(args, "void *userdata")
		retT := "void"
		if p.T.elem != nil && p.T.elem.k != kVoid {
			retT = kiocCType(p.T.elem)
		}
		out = append(out, fmt.Sprintf("typedef %s (*%s)(%s);", retT, cbT, strings.Join(args, ", ")))
	}
	return out
}

// virtSlotNames returns a unique readable stem per virtual method on c.
func virtSlotNames(c *Class) []string {
	used := map[string]int{}
	out := make([]string, len(c.Virtuals))
	for i, v := range c.Virtuals {
		name := v.GoName
		if name == "" {
			name = exportName(v.IR.Name)
		}
		used[name]++
		if used[name] > 1 {
			name = fmt.Sprintf("%s_%d", name, v.VIndex)
		}
		out[i] = name
	}
	return out
}

func kiocVirtCbDecl(cls, stem string, v *Method) string {
	cbT := fmt.Sprintf("kioc_%s_%s_cb", cls, stem)
	args := []string{"void *self"}
	for _, p := range v.Params {
		if p.Out || p.InOut {
			args = append(args, kiocOutCType(p.T)+" *"+p.CName)
		} else {
			args = append(args, kiocCbParamType(p.T)+" "+p.CName)
		}
	}
	args = append(args, "void *userdata")
	retT := "void"
	if v.Ret != nil && v.Ret.k != kVoid {
		retT = kiocCType(v.Ret)
	}
	return fmt.Sprintf("typedef %s (*%s)(%s);", retT, cbT, strings.Join(args, ", "))
}

type kiocCFunc struct {
	typedefs  []string
	decl      string
	body      string
	anyThread bool
}

// kiocCbArgPrep builds statements converting a C++ callback argument (named expr)
// into a C local named varName, plus any cleanup statements to run after the C
// callback returns. Strings, bytes, and value classes are passed as zero-copy
// borrowed views valid for the duration of the callback.
func (g *Gen) kiocCbArgPrep(c *conv, expr, varName string) (prep []string, cleanup []string) {
	switch c.k {
	case kString:
		tmp := varName + "_utf8"
		if c.bytes {
			prep = append(prep, fmt.Sprintf("QByteArray %s = (%s).toString().toUtf8();", tmp, expr))
		} else {
			prep = append(prep, fmt.Sprintf("QByteArray %s = (%s).toUtf8();", tmp, expr))
		}
		prep = append(prep, fmt.Sprintf("kioc_str %s = { const_cast<char *>(%s.constData()), %s.size() };", varName, tmp, tmp))
	case kUrl:
		tmp := varName + "_utf8"
		prep = append(prep, fmt.Sprintf("QByteArray %s = (%s).toString().toUtf8();", tmp, expr))
		prep = append(prep, fmt.Sprintf("kioc_str %s = { const_cast<char *>(%s.constData()), %s.size() };", varName, tmp, tmp))
	case kBytes:
		tmp := varName + "_ba"
		if c.span {
			prep = append(prep, fmt.Sprintf("kioc_str %s = { const_cast<char *>(reinterpret_cast<const char *>((%s).data())), static_cast<ptrdiff_t>((%s).size()) };", varName, expr, expr))
		} else if c.bytes {
			prep = append(prep, fmt.Sprintf("QByteArray %s = (%s).toByteArray();", tmp, expr))
			prep = append(prep, fmt.Sprintf("kioc_str %s = { const_cast<char *>(%s.constData()), %s.size() };", varName, tmp, tmp))
		} else {
			prep = append(prep, fmt.Sprintf("const QByteArray &%s = %s;", tmp, expr))
			prep = append(prep, fmt.Sprintf("kioc_str %s = { const_cast<char *>(%s.constData()), %s.size() };", varName, tmp, tmp))
		}
	case kValue:
		if c.ptr {
			prep = append(prep, fmt.Sprintf("void *%s = const_cast<void *>(static_cast<const void *>(%s));", varName, expr))
		} else {
			prep = append(prep, fmt.Sprintf("void *%s = const_cast<void *>(static_cast<const void *>(&(%s)));", varName, expr))
		}
	case kStrList, kUrlList:
		prep = append(prep, fmt.Sprintf("kioc_list %s = %s;", varName, g.kiocCppRet(c, expr)))
		cleanup = append(cleanup, fmt.Sprintf("kioc_strlist_free(%s);", varName))
	case kList:
		prep = append(prep, fmt.Sprintf("kioc_list %s = %s;", varName, g.kiocCppRet(c, expr)))
		cleanup = append(cleanup, kiocFreeListExpr(c.elem, varName))
	case kMap:
		prep = append(prep, fmt.Sprintf("kioc_map %s = %s;", varName, g.kiocCppRet(c, expr)))
		cleanup = append(cleanup, kiocFreeListExpr(c.key, varName+".keys"), kiocFreeListExpr(c.elem, varName+".values"))
	case kPath:
		tmp := varName + "_ps"
		prep = append(prep, fmt.Sprintf("std::string %s = (%s).string();", tmp, expr))
		prep = append(prep, fmt.Sprintf("kioc_str %s = { const_cast<char *>(%s.data()), static_cast<ptrdiff_t>(%s.size()) };", varName, tmp, tmp))
	case kOpt:
		prep = append(prep, fmt.Sprintf("void *%s = %s;", varName, g.kiocCppRet(c, expr)))
		cleanup = append(cleanup, fmt.Sprintf("delete static_cast<%s *>(%s);", c.elem.cls.Cpp, varName))
	default:
		prep = append(prep, fmt.Sprintf("%s %s = %s;", kiocCbParamType(c), varName, g.kiocCppRet(c, expr)))
	}
	return
}

func kiocFreeListExpr(elem *conv, varName string) string {
	switch elem.k {
	case kString, kBytes, kPath, kUrl:
		return fmt.Sprintf("kioc_strlist_free(%s);", varName)
	case kValue:
		return fmt.Sprintf("{ auto _d = static_cast<void **>(%s.data); for (ptrdiff_t _i = 0; _i < %s.len; _i++) delete static_cast<%s *>(_d[_i]); std::free(_d); }", varName, varName, elem.cls.Cpp)
	default:
		return fmt.Sprintf("std::free(%s.data);", varName)
	}
}

func (g *Gen) kiocCppArg(c *conv, n string) string {
	switch c.k {
	case kPrim:
		return fmt.Sprintf("static_cast<%s>(%s)", c.prim.cast, n)
	case kEnum:
		return fmt.Sprintf("static_cast<%s>(%s)", c.enum.cpp, n)
	case kExtEnum:
		return fmt.Sprintf("static_cast<%s>(%s)", c.base, n)
	case kFlags:
		if c.twoFlags {
			return fmt.Sprintf("%s(QFlag(int(%s)))", c.base, n)
		}
		return fmt.Sprintf("QFlags<%s>::fromInt(static_cast<QFlags<%s>::Int>(%s))", c.enum.cpp, c.enum.cpp, n)
	case kExtFlags:
		return fmt.Sprintf("QFlags<%s>::fromInt(static_cast<QFlags<%s>::Int>(%s))", c.wrap, c.wrap, n)
	case kString:
		return fmt.Sprintf("QString::fromUtf8(%s, %s_len)", n, n)
	case kUrl:
		return fmt.Sprintf("QUrl(QString::fromUtf8(%s, %s_len))", n, n)
	case kBytes:
		if c.span {
			e := c.elem.base
			return fmt.Sprintf("QSpan<%s>(reinterpret_cast<%s *>(const_cast<char *>(%s)), %s_len)", e, e, n, n)
		}
		if c.bytes {
			return fmt.Sprintf("QByteArrayView(%s, %s_len)", n, n)
		}
		return fmt.Sprintf("QByteArray(%s, %s_len)", n, n)
	case kStrList:
		return fmt.Sprintf("kioc_qstrlist(%s, %s_lens, %s_n)", n, n, n)
	case kUrlList:
		return fmt.Sprintf("kioc_qurllist(%s, %s_lens, %s_n)", n, n, n)
	case kChar:
		if c.wrap != "" {
			return fmt.Sprintf("static_cast<%s>(%s)", c.wrap, n)
		}
		return fmt.Sprintf("QChar(static_cast<char32_t>(%s))", n)
	case kStruct:
		return fmt.Sprintf("kioc_to_%s(%s)", c.st.name, n)
	case kValue:
		if c.ptr && c.cnst {
			return fmt.Sprintf("static_cast<const %s *>(%s)", c.cls.Cpp, n)
		}
		if c.ptr {
			return fmt.Sprintf("static_cast<%s *>(%s)", c.cls.Cpp, n)
		}
		if !c.cls.DefCtor || c.inplace {
			return fmt.Sprintf("*static_cast<%s *>(%s)", c.cls.Cpp, n)
		}
		return fmt.Sprintf("(%s ? *static_cast<%s *>(%s) : %s())", n, c.cls.Cpp, n, c.cls.Cpp)
	case kObj:
		if c.ref {
			return fmt.Sprintf("*static_cast<%s *>(%s)", c.cls.Cpp, n)
		}
		return fmt.Sprintf("static_cast<%s *>(%s)", c.cls.Cpp, n)
	case kCStr:
		return n
	case kRaw:
		if c.ref {
			return fmt.Sprintf("(%s ? *static_cast<const %s *>(%s) : %s())", n, c.base, n, c.base)
		}
		return fmt.Sprintf("(%s)(%s)", c.cpp, n)
	case kDur:
		return fmt.Sprintf("std::chrono::duration_cast<%s>(std::chrono::nanoseconds(%s))", c.base, n)
	case kTime:
		return fmt.Sprintf("%s(std::chrono::duration_cast<%s::duration>(std::chrono::milliseconds(%s)))", c.base, c.base, n)
	case kDateTime:
		return fmt.Sprintf("kioc_to_qdatetime(%s)", n)
	case kPath:
		return fmt.Sprintf("std::filesystem::path(std::string(%s, %s_len))", n, n)
	case kStrArray:
		return fmt.Sprintf("static_cast<const char *const *>(%s)", n)
	case kMap:
		kd, vd := g.kiocMapElemCpp(c.key, "kd[i]"), g.kiocMapElemCpp(c.elem, "vd[i]")
		op := "m.insert(%s, %s)"
		if c.pairs {
			op = "m.append({%s, %s})"
		}
		return fmt.Sprintf("[&] { %s m; auto kd = static_cast<%s const *>(%s); auto vd = static_cast<%s const *>(%s_v); for (ptrdiff_t i = 0; i < %s_n; i++) "+op+"; return m; }()",
			c.base, kiocElemCType(c.key), n, kiocElemCType(c.elem), n, n, kd, vd)
	case kFunc:
		var decl, prep, cleanup, callArgs []string
		for i, fp := range c.fparams {
			pn := fmt.Sprintf("p%d", i)
			cn := fmt.Sprintf("c%d", i)
			decl = append(decl, fmt.Sprintf("%s %s", fp.cpp, pn))
			pr, cl := g.kiocCbArgPrep(fp, pn, cn)
			prep = append(prep, pr...)
			cleanup = append(cleanup, cl...)
			callArgs = append(callArgs, cn)
		}
		callArgs = append(callArgs, "_g->userdata")
		var bodyParts []string
		bodyParts = append(bodyParts, prep...)
		if c.elem == nil || c.elem.k == kVoid {
			bodyParts = append(bodyParts, fmt.Sprintf("_cb(%s);", strings.Join(callArgs, ", ")))
			bodyParts = append(bodyParts, cleanup...)
		} else {
			bodyParts = append(bodyParts, fmt.Sprintf("auto _r = _cb(%s);", strings.Join(callArgs, ", ")))
			bodyParts = append(bodyParts, cleanup...)
			bodyParts = append(bodyParts, fmt.Sprintf("return %s;", g.kiocCppVirtRet(c.elem, "_r")))
		}
		retCpp := "void"
		if c.elem != nil && c.elem.k != kVoid {
			retCpp = c.elem.cpp
		}
		return fmt.Sprintf("(%s ? %s([_cb = %s, _g = std::make_shared<kioc_cb_guard>(%s_ud, %s_destroy)](%s) -> %s { %s }) : ([&] { if (%s_destroy) %s_destroy(%s_ud); return %s(); }()))",
			n, c.base, n, n, n, strings.Join(decl, ", "), retCpp, strings.Join(bodyParts, " "), n, n, n, c.base)
	case kList:
		var dt, el string
		switch {
		case c.elem.k == kObj || c.elem.k == kValue:
			dt, el = "void *", g.kiocCppArg(c.elem, "d[i]")
		case c.elem.k == kString:
			dt, el = "kioc_str", "QString::fromUtf8(d[i].data, d[i].len)"
		case c.elem.k == kUrl:
			dt, el = "kioc_str", "QUrl(QString::fromUtf8(d[i].data, d[i].len))"
		case c.elem.k == kBytes:
			dt, el = "kioc_str", "QByteArray(d[i].data, d[i].len)"
		default:
			dt, el = kiocCType(c.elem), g.kiocCppArg(c.elem, "d[i]")
		}
		ex := fmt.Sprintf("[&] { QList<%s> l; auto d = static_cast<%s const *>(%s); l.reserve(%s_n); for (ptrdiff_t i = 0; i < %s_n; i++) l.append(%s); return l; }()",
			c.elem.cppBase(), dt, n, n, n, el)
		if c.wrap != "" {
			ex = c.wrap + "(" + ex + ")"
		}
		if c.span {
			ex = fmt.Sprintf("QSpan<const %s>(%s)", c.elem.base, ex)
		}
		return ex
	}
	panic(fmt.Sprintf("kiocCppArg: unhandled kind %d", c.k))
}

func (g *Gen) kiocMapElemCpp(c *conv, e string) string {
	switch c.k {
	case kString:
		return fmt.Sprintf("QString::fromUtf8(%s.data, %s.len)", e, e)
	case kUrl:
		return fmt.Sprintf("QUrl(QString::fromUtf8(%s.data, %s.len))", e, e)
	case kBytes:
		return fmt.Sprintf("QByteArray(%s.data, %s.len)", e, e)
	}
	return g.kiocCppArg(c, e)
}

func (g *Gen) kiocCppRet(c *conv, e string) string {
	switch c.k {
	case kPrim:
		return fmt.Sprintf("static_cast<%s>(%s)", kiocPrim(c.prim.c), e)
	case kEnum, kExtEnum:
		return fmt.Sprintf("static_cast<int64_t>(%s)", e)
	case kFlags, kExtFlags:
		if c.twoFlags {
			return fmt.Sprintf("static_cast<int64_t>(int(%s))", e)
		}
		return fmt.Sprintf("static_cast<int64_t>((%s).toInt())", e)
	case kString:
		if c.bytes {
			return fmt.Sprintf("kioc_ret_str((%s).toString())", e)
		}
		return fmt.Sprintf("kioc_ret_str(%s)", e)
	case kUrl:
		return fmt.Sprintf("kioc_ret_url(%s)", e)
	case kBytes:
		if c.bytes {
			return fmt.Sprintf("kioc_ret_bytes((%s).toByteArray())", e)
		}
		return fmt.Sprintf("kioc_ret_bytes(%s)", e)
	case kStrList:
		return fmt.Sprintf("kioc_ret_strlist(%s)", e)
	case kUrlList:
		return fmt.Sprintf("kioc_ret_urllist(%s)", e)
	case kChar:
		if c.wrap != "" {
			return fmt.Sprintf("static_cast<uint32_t>(%s)", e)
		}
		return fmt.Sprintf("static_cast<uint32_t>((%s).unicode())", e)
	case kStruct:
		return fmt.Sprintf("kioc_from_%s(%s)", c.st.name, e)
	case kValue:
		if c.ptr {
			return fmt.Sprintf("[&]() -> void * { auto p = %s; return p ? static_cast<void *>(new %s(*p)) : nullptr; }()", e, c.cls.Cpp)
		}
		return fmt.Sprintf("static_cast<void *>(new %s(%s))", c.cls.Cpp, e)
	case kObj:
		if c.qptr {
			return fmt.Sprintf("(void *)((%s).data())", e)
		}
		if c.ref {
			return fmt.Sprintf("(void *)(&(%s))", e)
		}
		return fmt.Sprintf("(void *)(%s)", e)
	case kCStr:
		return e
	case kRaw:
		return fmt.Sprintf("(void *)(%s)", e)
	case kDur:
		return fmt.Sprintf("static_cast<int64_t>(std::chrono::duration_cast<std::chrono::nanoseconds>(%s).count())", e)
	case kTime:
		return fmt.Sprintf("static_cast<int64_t>(std::chrono::duration_cast<std::chrono::milliseconds>((%s).time_since_epoch()).count())", e)
	case kDateTime:
		return fmt.Sprintf("kioc_from_qdatetime(%s)", e)
	case kPath:
		return fmt.Sprintf("kioc_ret_bytes(QByteArray::fromStdString((%s).string()))", e)
	case kOpt:
		return fmt.Sprintf("[&]() -> void * { auto o = %s; return o ? static_cast<void *>(new %s(*o)) : nullptr; }()", e, c.elem.cls.Cpp)
	case kMap:
		if c.pairs {
			return fmt.Sprintf("kioc_ret_pairs<%s, %s>(%s, [](const auto &v) { return %s; }, [](const auto &v) { return %s; })",
				kiocElemCType(c.key), kiocElemCType(c.elem), e, g.kiocCppRet(c.key, "v"), g.kiocCppRet(c.elem, "v"))
		}
		return fmt.Sprintf("kioc_ret_map<%s, %s>(%s, [](const auto &v) { return %s; }, [](const auto &v) { return %s; })",
			kiocElemCType(c.key), kiocElemCType(c.elem), e, g.kiocCppRet(c.key, "v"), g.kiocCppRet(c.elem, "v"))
	case kList:
		ec := kiocElemCType(c.elem)
		return fmt.Sprintf("kioc_ret_list<%s>(%s, [](const auto &v) { return %s; })", ec, e, g.kiocCppRet(c.elem, "v"))
	}
	panic(fmt.Sprintf("kiocCppRet: unhandled kind %d", c.k))
}

func (g *Gen) kiocCppVirtRet(c *conv, n string) string {
	switch c.k {
	case kString:
		return fmt.Sprintf("kioc_take_qstr(%s)", n)
	case kUrl:
		return fmt.Sprintf("kioc_take_qurl(%s)", n)
	case kBytes:
		return fmt.Sprintf("kioc_take_qbytes(%s)", n)
	case kStrList:
		return fmt.Sprintf("kioc_take_qstrlist(%s)", n)
	case kUrlList:
		return fmt.Sprintf("kioc_take_qurllist(%s)", n)
	case kObj:
		if c.ref {
			return fmt.Sprintf("*static_cast<%s *>(%s)", c.cls.Cpp, n)
		}
		return fmt.Sprintf("static_cast<%s *>(%s)", c.cls.Cpp, n)
	case kValue:
		if c.ptr || c.ref {
			return g.kiocCppArg(c, n)
		}
		// Callback transfers ownership of a freshly heap-allocated value (or null -> default).
		if c.cls.DefCtor {
			return fmt.Sprintf("[&]() -> %s { if (!%s) return %s(); std::unique_ptr<%s> _u(static_cast<%s *>(%s)); return std::move(*_u); }()",
				c.cls.Cpp, n, c.cls.Cpp, c.cls.Cpp, c.cls.Cpp, n)
		}
		return fmt.Sprintf("[&]() -> %s { std::unique_ptr<%s> _u(static_cast<%s *>(%s)); return std::move(*_u); }()",
			c.cls.Cpp, c.cls.Cpp, c.cls.Cpp, n)
	case kList:
		ex := fmt.Sprintf("kioc_take_list<%s, %s>(%s, [](%s e) { return %s; })",
			c.elem.cppBase(), kiocElemCType(c.elem), n, kiocElemCType(c.elem), g.kiocTakeElem(c.elem, "e"))
		if c.wrap != "" {
			ex = c.wrap + "(" + ex + ")"
		}
		return ex
	case kMap:
		return fmt.Sprintf("kioc_take_map<%s, %s, %s>(%s, [](%s k) { return %s; }, [](%s e) { return %s; })",
			c.base, kiocElemCType(c.key), kiocElemCType(c.elem), n, kiocElemCType(c.key), g.kiocTakeElem(c.key, "k"), kiocElemCType(c.elem), g.kiocTakeElem(c.elem, "e"))
	}
	return g.kiocCppArg(c, n)
}

func (g *Gen) kiocTakeElem(c *conv, e string) string {
	switch c.k {
	case kString:
		return fmt.Sprintf("kioc_take_qstr(%s)", e)
	case kUrl:
		return fmt.Sprintf("kioc_take_qurl(%s)", e)
	case kBytes:
		return fmt.Sprintf("kioc_take_qbytes(%s)", e)
	case kValue:
		if !c.ptr && !c.ref {
			return g.kiocCppVirtRet(c, e)
		}
	}
	return g.kiocCppArg(c, e)
}

func (g *Gen) kiocCppCall(params []*Param) (pre, args, post []string) {
	for i, p := range params {
		t := fmt.Sprintf("t%d", i)
		switch {
		case p.Out || p.InOut:
			if p.InOut {
				pre = append(pre, fmt.Sprintf("%s %s = %s;", p.CppT, t, g.kiocCppArg(p.T, p.CName)))
			} else {
				pre = append(pre, fmt.Sprintf("%s %s{};", p.CppT, t))
			}
			if p.ByPtr {
				args = append(args, "&"+t)
			} else {
				args = append(args, t)
			}
			post = append(post, fmt.Sprintf("if (%s_out) *%s_out = %s;", p.CName, p.CName, g.kiocCppRet(p.T, t)))
		case p.Pair == "array":
			pre = append(pre, fmt.Sprintf("auto %s = %s;", t, g.kiocCppArg(p.T, p.CName)))
			args = append(args, fmt.Sprintf("%s.constData()", t), fmt.Sprintf("%s.size()", t))
		case p.Pair == "bytes":
			args = append(args, fmt.Sprintf("reinterpret_cast<const %s *>(%s)", p.T.base, p.CName), p.CName+"_len")
		case p.Pair == "buffer":
			args = append(args, fmt.Sprintf("const_cast<char *>(%s)", p.CName), p.CName+"_len")
		default:
			args = append(args, g.kiocCppArg(p.T, p.CName))
		}
	}
	return
}

func (g *Gen) kiocCppBody(ret *conv, call string, pre, post []string) string {
	var b []string
	b = append(b, pre...)
	if ret == nil || ret.k == kVoid || ret.k == kSelf {
		b = append(b, call+";")
		b = append(b, post...)
		return strings.Join(b, "\n\t")
	}
	if len(post) == 0 {
		b = append(b, "return "+g.kiocCppRet(ret, call)+";")
		return strings.Join(b, "\n\t")
	}
	b = append(b, "auto &&r = "+call+";")
	b = append(b, post...)
	b = append(b, "return "+g.kiocCppRet(ret, "r")+";")
	return strings.Join(b, "\n\t")
}

// kiocRewriteOverlay adapts overlay C++ snippets that mention gokio_* helpers or shims.
func kiocRewriteOverlay(expr string) string {
	return strings.ReplaceAll(expr, "gokio_", "kioc_")
}

func (g *Gen) kiocClassCFuncs(c *Class) []kiocCFunc {
	var out []kiocCFunc
	if c.Opts.EnumsOnly {
		return nil
	}
	add := func(typedefs []string, decl, body string, anyThr bool) {
		out = append(out, kiocCFunc{typedefs: typedefs, decl: decl, body: body, anyThread: anyThr})
	}
	cls, cpp := c.Name, c.Cpp
	self := fmt.Sprintf("static_cast<%s *>(self)", cpp)
	ctorClass := cpp
	if c.Shim && (c.Kind != KindObject || c.Opts.Subclass) {
		ctorClass = "kioc_" + cls
	}
	for _, mm := range c.Ctors {
		fn := kiocName(mm.CName)
		pre, args, _ := g.kiocCppCall(mm.Params)
		build := fmt.Sprintf("new %s(%s)", ctorClass, strings.Join(args, ", "))
		if mm.Overlay != nil && mm.Overlay.Cpp != "" {
			build = expandCpp(strings.ReplaceAll(kiocRewriteOverlay(mm.Overlay.Cpp), "$class", ctorClass), self, args)
		}
		add(kiocFuncTypedefsForMethod(fn, mm),
			cDecl("void *", fn, kiocMethodCParams(fn, mm, false)),
			strings.Join(append(pre, fmt.Sprintf("return static_cast<%s *>(%s);", cpp, build)), "\n\t"),
			anyThread(c, mm))
	}
	if c.Opts.Subclass && c.Shim {
		var hidden []string
		for _, e := range protectedEnums(c) {
			hidden = append(hidden, regexp.QuoteMeta(e))
		}
		var prot *regexp.Regexp
		if len(hidden) > 0 {
			prot = regexp.MustCompile(`\b(?:` + strings.Join(hidden, "|") + `)\b`)
		}
		addProt := func(typedefs []string, decl, body string) {
			if prot != nil {
				body = prot.ReplaceAllStringFunc(body, func(e string) string { return "kioc_" + cls + "::" + lastName(e) })
			}
			add(typedefs, decl, body, false)
		}
		// Constructors for abstract / protected-ctor subclasses
		for _, sc := range c.SubCtors {
			fn := kiocName(sc.CName)
			pre, args, _ := g.kiocCppCall(sc.M.Params)
			addProt(kiocFuncTypedefsForMethod(fn, sc.M),
				cDecl("void *", fn, kiocMethodCParams(fn, sc.M, false)),
				strings.Join(append(pre, fmt.Sprintf("return static_cast<%s *>(new kioc_%s(%s));", cpp, cls, strings.Join(args, ", "))), "\n\t"))
		}
		// Per-virtual override installers + super callers
		stems := virtSlotNames(c)
		for i, v := range c.Virtuals {
			stem := stems[i]
			cbT := fmt.Sprintf("kioc_%s_%s_cb", cls, stem)
			ovName := fmt.Sprintf("kioc_%s_override_%s", cls, stem)
			ovDecl := cDecl("void", ovName, []string{"void *self", cbT + " cb", "void *userdata", "kioc_destroy_fn destroy"})
			ovBody := fmt.Sprintf("static_cast<kioc_%s *>(static_cast<%s *>(self))->kioc_set_override(%d, reinterpret_cast<void *>(cb), userdata, destroy);",
				cls, cpp, v.VIndex)
			addProt([]string{kiocVirtCbDecl(cls, stem, v)}, ovDecl, ovBody)
			if !v.IR.Pure {
				supName := fmt.Sprintf("kioc_%s_super_%s", cls, stem)
				pre, args, post := g.kiocCppCall(v.Params)
				call := fmt.Sprintf("static_cast<kioc_%s *>(static_cast<%s *>(self))->kioc_super_%d(%s)", cls, cpp, v.VIndex, strings.Join(args, ", "))
				addProt(kiocFuncTypedefsForMethod(supName, v),
					cDecl(kiocRetCType(v), supName, kiocMethodCParams(supName, v, true)),
					g.kiocCppBody(v.Ret, call, pre, post))
			}
		}
		// Protected non-virtuals
		for _, v := range c.Protected {
			fn := kiocName(v.CName)
			var args []string
			for _, p := range v.Params {
				args = append(args, g.kiocCppArg(p.T, p.CName))
			}
			call := fmt.Sprintf("static_cast<kioc_%s *>(static_cast<%s *>(self))->%s(%s)", cls, cpp, v.IR.Name, strings.Join(args, ", "))
			body := call + ";"
			if v.Ret.k != kVoid {
				body = "return " + g.kiocCppRet(v.Ret, call) + ";"
			}
			addProt(kiocFuncTypedefsForMethod(fn, v),
				cDecl(kiocRetCType(v), fn, kiocMethodCParams(fn, v, true)),
				body)
		}
	}
	if c.Kind != KindObject && c.HasDtor && (c.IR.Dtor == nil || c.IR.Dtor.Access == "public") {
		add(nil, cDecl("void", "kioc_"+cls+"_delete", []string{"void *self"}), fmt.Sprintf("delete %s;", self), c.Opts.Reentrant)
	}
	if c.Kind == KindValue && !c.Sliced {
		add(nil, cDecl("void *", "kioc_"+cls+"_clone", []string{"const void *self"}),
			fmt.Sprintf("return kioc_clone_val<%s>(self);", cpp),
			c.Opts.Reentrant)
	}
	if c.QBase {
		add(nil, cDecl("void *", "kioc_"+cls+"_qobject", []string{"void *self"}),
			fmt.Sprintf("return static_cast<void *>(dynamic_cast<QObject *>(%s));", self), false)
	}
	if c.QObject {
		add(nil, cDecl("void *", "kioc_"+cls+"_cast", []string{"void *obj"}),
			fmt.Sprintf("return static_cast<void *>(kioc_qobject_cast<%s>(static_cast<QObject *>(obj)));", cpp), false)
	}
	if valueCast(c) {
		add(nil, cDecl("void *", "kioc_"+cls+"_cast", []string{"void *obj"}),
			fmt.Sprintf("return static_cast<void *>(%s<%s *>(static_cast<%s *>(obj)));", c.Root.Opts.Cast, cpp, c.Root.Cpp), c.Opts.Reentrant)
	}
	if c.Event && c.Base != nil {
		add(nil, cDecl("void *", "kioc_"+cls+"_cast", []string{"void *obj"}),
			fmt.Sprintf("return static_cast<void *>(dynamic_cast<%s *>(static_cast<QEvent *>(obj)));", cpp), false)
	}
	for _, mm := range append(append([]*Method{}, c.Methods...), c.Statics...) {
		fn := kiocName(mm.CName)
		pre, args, post := g.kiocCppCall(mm.Params)
		if mm.Field == "get" {
			add(nil, cDecl(kiocRetCType(mm), fn, kiocMethodCParams(fn, mm, true)), "return "+g.kiocCppRet(mm.Ret, self+"->"+mm.IR.Name)+";", anyThread(c, mm))
			continue
		}
		if mm.Field == "set" {
			add(nil, cDecl("void", fn, kiocMethodCParams(fn, mm, true)), fmt.Sprintf("%s->%s = %s;", self, mm.IR.Name, args[0]), anyThread(c, mm))
			continue
		}
		var call string
		if mm.Overlay != nil && mm.Overlay.Cpp != "" {
			call = expandCpp(kiocRewriteOverlay(mm.Overlay.Cpp), self, args)
		} else if mm.IR.Static {
			call = fmt.Sprintf("%s::%s(%s)", cpp, mm.IR.Name, strings.Join(args, ", "))
		} else {
			call = fmt.Sprintf("%s->%s(%s)", self, mm.IR.Name, strings.Join(args, ", "))
		}
		if len(mm.PairRet) == 2 {
			body := strings.Join(append(pre, "auto &&r = "+call+";",
				"if (r0_out) *r0_out = "+g.kiocCppRet(mm.PairRet[0], "r.first")+";",
				"if (r1_out) *r1_out = "+g.kiocCppRet(mm.PairRet[1], "r.second")+";"), "\n\t")
			add(kiocFuncTypedefsForMethod(fn, mm), cDecl("void", fn, kiocMethodCParams(fn, mm, !mm.IR.Static)), body, anyThread(c, mm))
			continue
		}
		add(kiocFuncTypedefsForMethod(fn, mm),
			cDecl(kiocRetCType(mm), fn, kiocMethodCParams(fn, mm, !mm.IR.Static)),
			g.kiocCppBody(mm.Ret, call, pre, post),
			anyThread(c, mm))
	}
	for _, sg := range c.Signals {
		out = append(out, g.kiocSignalCFunc(c, sg))
	}
	return out
}

func kiocSignalName(sg *Method) string {
	return kiocName(sg.CName)
}

func (g *Gen) kiocSignalCFunc(c *Class, sg *Method) kiocCFunc {
	cls := c.Cpp
	fn := kiocSignalName(sg)
	cbT := fn + "_cb"
	overloaded := 0
	for i := range c.IR.Methods {
		if c.IR.Methods[i].Name == sg.IR.Name {
			overloaded++
		}
	}
	ptr := fmt.Sprintf("&%s::%s", cls, sg.IR.Name)
	if overloaded > 1 {
		var ts []string
		for _, p := range sg.IR.Params {
			ts = append(ts, p.Type.Canonical)
		}
		ptr = fmt.Sprintf("static_cast<void (%s::*)(%s)>(%s)", cls, strings.Join(ts, ", "), ptr)
	}
	var cbArgs, lparams, prep, cleanup, callArgs []string
	for i, p := range sg.Params {
		cbArgs = append(cbArgs, fmt.Sprintf("%s %s", kiocCbParamType(p.T), p.CName))
		lparams = append(lparams, fmt.Sprintf("%s %s", p.T.cpp, p.CName))
		cn := fmt.Sprintf("c%d", i)
		pr, cl := g.kiocCbArgPrep(p.T, p.CName, cn)
		prep = append(prep, pr...)
		cleanup = append(cleanup, cl...)
		callArgs = append(callArgs, cn)
	}
	cbArgs = append(cbArgs, "void *userdata")
	callArgs = append(callArgs, "_g->userdata")
	td := fmt.Sprintf("typedef void (*%s)(%s);", cbT, strings.Join(cbArgs, ", "))
	var lbody []string
	lbody = append(lbody, prep...)
	lbody = append(lbody, fmt.Sprintf("_cb(%s);", strings.Join(callArgs, ", ")))
	lbody = append(lbody, cleanup...)
	body := fmt.Sprintf("if (!cb) { if (destroy) destroy(userdata); return nullptr; }\n"+
		"\tauto _g = std::make_shared<kioc_cb_guard>(userdata, destroy);\n"+
		"\tauto obj = static_cast<%s *>(self);\n"+
		"\treturn new QMetaObject::Connection(QObject::connect(obj, %s, obj, [_cb = cb, _g](%s) { %s }));",
		cls, ptr, strings.Join(lparams, ", "), strings.Join(lbody, " "))
	decl := cDecl("void *", fn, []string{"void *self", cbT + " cb", "void *userdata", "kioc_destroy_fn destroy"})
	return kiocCFunc{typedefs: []string{td}, decl: decl, body: body}
}

func (g *Gen) kiocModuleFuncCFuncs(m *Module) []kiocCFunc {
	var out []kiocCFunc
	for _, mm := range m.Funcs {
		fn := kiocName(mm.CName)
		pre, args, post := g.kiocCppCall(mm.Params)
		call := fmt.Sprintf("%s::%s(%s)", mm.FuncScope, mm.IR.Name, strings.Join(args, ", "))
		if mm.Overlay != nil && mm.Overlay.Cpp != "" {
			call = expandCpp(kiocRewriteOverlay(mm.Overlay.Cpp), "", args)
		}
		out = append(out, kiocCFunc{
			typedefs: kiocFuncTypedefsForMethod(fn, mm),
			decl:     cDecl(kiocRetCType(mm), fn, kiocMethodCParams(fn, mm, false)),
			body:     g.kiocCppBody(mm.Ret, call, pre, post),
		})
	}
	return out
}

func (g *Gen) emitCHeader(m *Module, b *buf) {
	guard := "KIOC_" + strings.ToUpper(m.Pkg) + "_H"
	b.p("// Code generated by kiogen -c-out from spec/ and spec/ir/. DO NOT EDIT.")
	b.p("#ifndef %s\n#define %s\n", guard, guard)
	b.p("#include \"kioc_common.h\"\n")
	b.p("#ifdef __cplusplus\nextern \"C\" {\n#endif\n")

	// Enums as C11 int64_t constants
	claimed := map[string]bool{}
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
			if claimed[n] {
				n = valPrefix + e.ir.Name + v.Name
				if claimed[n] {
					continue
				}
			}
			claimed[n] = true
			if v.Value == -9223372036854775808 {
				b.p("#define KIOC_%s INT64_MIN", n)
			} else {
				b.p("#define KIOC_%s INT64_C(%d)", n, v.Value)
			}
		}
	}

	b.p("\nconst char *kioc_%s_check_layout(void);", m.Pkg)
	for _, c := range m.Classes {
		for _, s := range c.Secondary {
			b.p("ptrdiff_t kioc_%s_offset_%s(void);", c.Name, s.Name)
		}
	}
	for _, c := range m.Classes {
		if c.Opts.EnumsOnly {
			continue
		}
		b.p("\n// %s", c.Name)
		for _, f := range g.kiocClassCFuncs(c) {
			for _, td := range f.typedefs {
				b.p("%s", td)
			}
			b.p("%s;", f.decl)
		}
	}
	if len(m.Funcs) > 0 {
		b.p("\n// Namespace functions")
		for _, f := range g.kiocModuleFuncCFuncs(m) {
			for _, td := range f.typedefs {
				b.p("%s", td)
			}
			b.p("%s;", f.decl)
		}
	}
	b.p("\n#ifdef __cplusplus\n}\n#endif\n\n#endif")
}

func (g *Gen) emitCCpp(m *Module, b *buf) {
	var body buf
	g.emitCCppBody(m, &body)
	b.p("// Code generated by kiogen -c-out from spec/ and spec/ir/. DO NOT EDIT.")
	b.p("#include \"kioc/%s.h\"", m.Pkg)
	b.p("#include \"kioc/kioc_rt.h\"\n")
	for _, inc := range g.includes(m, body.String()) {
		b.p("#include <%s>", inc)
	}
	if m.ShimManual {
		b.p("\n#include \"%s_shim_manual.h\"", m.Pkg)
	}
	b.Write(body.Bytes())
}

func (g *Gen) emitCCppBody(m *Module, b *buf) {
	b.p("\n#include <QtCore/QCoreApplication>\n#include <QtCore/QThread>\n#include <cstring>\n#include <memory>\n#include <type_traits>\n#include <utility>\n")
	b.p("static inline void kioc_gui_only() { kioc_rt_check_gui_thread(); }\n")
	b.p("template <class B, class D, class = void> struct kioc_fixed_base : std::false_type {};")
	b.p("template <class B, class D> struct kioc_fixed_base<B, D, std::void_t<decltype(static_cast<D *>(std::declval<B *>()))>> : std::true_type {};\n")
	for _, c := range m.Classes {
		if c.Shim {
			g.emitCShimClass(c, b)
		}
	}
	b.p("extern \"C\" {\n")
	b.p("const char *kioc_%s_check_layout(void) {", m.Pkg)
	for _, c := range m.Classes {
		if c.Base == nil || c.Opts.EnumsOnly {
			continue
		}
		b.p("\t{ %s *d = reinterpret_cast<%s *>(uintptr_t(0x10000)); %s *bp = d; if (reinterpret_cast<uintptr_t>(bp) != 0x10000) return %q; }", c.Cpp, c.Cpp, c.Base.Cpp, c.Name)
	}
	b.p("\treturn nullptr;\n}\n")
	for _, c := range m.Classes {
		for _, s := range c.Secondary {
			b.p("static_assert(kioc_fixed_base<%s, %s>::value, \"%s: %s is a virtual or ambiguous base\");", s.Cpp, c.Cpp, c.Name, s.Name)
			b.p("ptrdiff_t kioc_%s_offset_%s(void) {", c.Name, s.Name)
			b.p("\t%s *d = reinterpret_cast<%s *>(uintptr_t(0x10000));\n\t%s *bp = d;", c.Cpp, c.Cpp, s.Cpp)
			b.p("\treturn ptrdiff_t(reinterpret_cast<uintptr_t>(bp)) - 0x10000;\n}")
		}
	}
	b.p("")
	for _, c := range m.Classes {
		if c.Opts.EnumsOnly {
			continue
		}
		b.p("// ---- %s", c.Name)
		for _, f := range g.kiocClassCFuncs(c) {
			if f.anyThread {
				b.p("%s {\n\t%s\n}", f.decl, f.body)
			} else {
				b.p("%s {\n\tkioc_gui_only();\n\t%s\n}", f.decl, f.body)
			}
		}
		b.p("")
	}
	if len(m.Funcs) > 0 {
		b.p("// ---- Namespace functions")
		for _, f := range g.kiocModuleFuncCFuncs(m) {
			b.p("%s {\n\tkioc_gui_only();\n\t%s\n}", f.decl, f.body)
		}
		b.p("")
	}
	b.p("} // extern \"C\"")
}

func (g *Gen) emitCShimClass(c *Class, b *buf) {
	cls := c.Name
	nv := len(c.Virtuals)
	b.p("class kioc_%s : public %s {\npublic:", cls, c.Cpp)
	b.p("\ttemplate <class... A> explicit kioc_%s(A &&...a) : %s(std::forward<A>(a)...) {}", cls, c.Cpp)
	if c.Opts.Subclass && nv > 0 {
		b.p("\tstruct vt_t { void *fn[%d] = {}; void *ud[%d] = {}; kioc_destroy_fn dtor[%d] = {}; };", nv, nv, nv)
		b.p("\tvt_t *kioc_vt = nullptr;")
		b.p("\tvoid kioc_set_override(int i, void *fn, void *ud, kioc_destroy_fn dtor) {")
		b.p("\t\tif (!kioc_vt) kioc_vt = new vt_t();")
		b.p("\t\tif (kioc_vt->dtor[i]) kioc_vt->dtor[i](kioc_vt->ud[i]);")
		b.p("\t\tkioc_vt->fn[i] = fn; kioc_vt->ud[i] = ud; kioc_vt->dtor[i] = dtor;")
		b.p("\t}")
	}
	if c.Kind != KindObject || (c.Opts.Subclass && nv > 0) {
		b.p("\t~kioc_%s() override {", cls)
		if c.Opts.Subclass && nv > 0 {
			b.p("\t\tif (kioc_vt) {")
			b.p("\t\t\tfor (int i = 0; i < %d; i++) { if (kioc_vt->dtor[i]) kioc_vt->dtor[i](kioc_vt->ud[i]); }", nv)
			b.p("\t\t\tdelete kioc_vt;")
			b.p("\t\t\tkioc_vt = nullptr;")
			b.p("\t\t}")
		}
		if c.Kind != KindObject {
			b.p("\t\tkioc_rt_notify_dead(static_cast<void *>(static_cast<%s *>(this)));", c.Cpp)
		}
		b.p("\t}")
	}
	for _, e := range protectedEnums(c) {
		b.p("\tusing %s;", e)
	}
	protNames := map[string]bool{}
	for _, v := range c.Protected {
		if !protNames[v.IR.Name] {
			protNames[v.IR.Name] = true
			b.p("\tusing %s::%s;", v.Owner.Cpp, v.IR.Name)
		}
	}
	stems := virtSlotNames(c)
	for vi, v := range c.Virtuals {
		stem := stems[vi]
		cbT := fmt.Sprintf("kioc_%s_%s_cb", cls, stem)
		var decl, names []string
		for _, p := range v.Params {
			decl = append(decl, fmt.Sprintf("%s %s", v.IR.Params[indexOf(v, p)].Type.Canonical, p.CName))
			names = append(names, p.CName)
		}
		cst := ""
		if v.IR.Const {
			cst = " const"
		}
		rt := v.IR.Return.Canonical
		b.p("\t%s %s(%s)%s override {", rt, v.IR.Name, strings.Join(decl, ", "), cst)
		b.p("\t\tif (kioc_vt && kioc_vt->fn[%d]) {", v.VIndex)
		b.p("\t\t\tauto _cb = reinterpret_cast<%s>(kioc_vt->fn[%d]);", cbT, v.VIndex)
		callArgs := []string{fmt.Sprintf("const_cast<void *>(static_cast<const void *>(static_cast<const %s *>(this)))", c.Cpp)}
		var back, cleanup []string
		for i, p := range v.Params {
			cn := fmt.Sprintf("c%d", i)
			switch {
			case p.Out || p.InOut:
				ct := kiocOutCType(p.T)
				switch {
				case p.InOut && p.ByPtr:
					b.p("\t\t\t%s %s{};\n\t\t\tif (%s) { %s = %s; }", ct, cn, p.CName, cn, g.kiocCppRet(p.T, "*"+p.CName))
				case p.InOut:
					b.p("\t\t\t%s %s = %s;", ct, cn, g.kiocCppRet(p.T, p.CName))
				default:
					b.p("\t\t\t%s %s{};", ct, cn)
				}
				if p.ByPtr {
					callArgs = append(callArgs, fmt.Sprintf("%s ? &%s : nullptr", p.CName, cn))
					back = append(back, fmt.Sprintf("if (%s) { *%s = %s; }", p.CName, p.CName, g.kiocCppVirtRet(p.T, cn)))
				} else {
					callArgs = append(callArgs, "&"+cn)
					back = append(back, fmt.Sprintf("%s = %s;", p.CName, g.kiocCppVirtRet(p.T, cn)))
				}
			default:
				pr, cl := g.kiocCbArgPrep(p.T, p.CName, cn)
				for _, line := range pr {
					b.p("\t\t\t%s", line)
				}
				cleanup = append(cleanup, cl...)
				callArgs = append(callArgs, cn)
			}
		}
		callArgs = append(callArgs, fmt.Sprintf("kioc_vt->ud[%d]", v.VIndex))
		if v.Ret.k == kVoid {
			b.p("\t\t\t_cb(%s);", strings.Join(callArgs, ", "))
			for _, line := range cleanup {
				b.p("\t\t\t%s", line)
			}
			for _, line := range back {
				b.p("\t\t\t%s", line)
			}
			b.p("\t\t\treturn;")
		} else {
			b.p("\t\t\tauto _r = _cb(%s);", strings.Join(callArgs, ", "))
			for _, line := range cleanup {
				b.p("\t\t\t%s", line)
			}
			for _, line := range back {
				b.p("\t\t\t%s", line)
			}
			b.p("\t\t\treturn %s;", g.kiocCppVirtRet(v.Ret, "_r"))
		}
		b.p("\t\t}")
		if v.IR.Pure {
			if v.Ret.k == kVoid {
				b.p("\t\treturn;")
			} else if strings.HasSuffix(v.IR.Return.Canonical, "&") {
				b.p("\t\tstatic std::remove_cv_t<std::remove_reference_t<%s>> kioc_zero{};\n\t\treturn kioc_zero;", v.IR.Return.Canonical)
			} else {
				b.p("\t\treturn {};")
			}
		} else {
			call := fmt.Sprintf("%s::%s(%s)", v.Owner.Cpp, v.IR.Name, strings.Join(names, ", "))
			if v.Ret.k == kVoid {
				b.p("\t\t%s;", call)
			} else {
				b.p("\t\treturn %s;", call)
			}
		}
		b.p("\t}")
		if !v.IR.Pure {
			b.p("\t%s kioc_super_%d(%s)%s { return %s::%s(%s); }", rt, v.VIndex, strings.Join(decl, ", "), cst, v.Owner.Cpp, v.IR.Name, strings.Join(names, ", "))
		}
	}
	b.p("};\n")
}

const kiocCommonHeader = `// Code generated by kiogen -c-out. DO NOT EDIT.
// Shared C11 ABI types for kioc (standalone, zero dependency on qt6c/Qute).
#ifndef KIOC_COMMON_H
#define KIOC_COMMON_H

#include <limits.h>
#include <stdbool.h>
#include <stddef.h>
#include <stdint.h>
#include <stdlib.h>

typedef void (*kioc_destroy_fn)(void *userdata);

// Owned or borrowed UTF-8 / byte slice.
typedef struct { char *data; ptrdiff_t len; } kioc_str;
// Owned or borrowed contiguous array of C elements.
typedef struct { void *data; ptrdiff_t len; } kioc_list;
// Parallel key/value arrays for QMap / QHash / QList<std::pair>.
typedef struct { kioc_list keys; kioc_list values; } kioc_map;

// Generational handle for liveness-checked QObject / non-value references.
typedef struct { uint32_t slot; uint32_t gen; } kioc_handle;

static inline void kioc_str_free(kioc_str s) { free(s.data); }
static inline void kioc_list_free(kioc_list l) { free(l.data); }
static inline void kioc_strlist_free(kioc_list l) {
    kioc_str *d = (kioc_str *)l.data;
    if (d) {
        for (ptrdiff_t i = 0; i < l.len; i++) {
            free(d[i].data);
        }
        free(d);
    }
}
static inline void kioc_map_free(kioc_map m) {
    free(m.keys.data);
    free(m.values.data);
}

#ifdef __cplusplus
#include <QtCore/QByteArray>
#include <QtCore/QDateTime>
#include <QtCore/QList>
#include <QtCore/QObject>
#include <QtCore/QPointer>
#include <QtCore/QString>
#include <QtCore/QTimeZone>
#include <QtCore/QUrl>
#include <chrono>
#include <cstring>
#include <filesystem>
#include <functional>
#include <memory>
#include <optional>
#include <type_traits>

template <class T> inline T *kioc_qobject_cast(QObject *o) {
    if constexpr (QtPrivate::HasQ_OBJECT_Macro<T>::Value) {
        return qobject_cast<T *>(o);
    } else {
        return dynamic_cast<T *>(o);
    }
}

template <class T> inline void *kioc_clone_val(const void *self) {
    if (!self) return nullptr;
    if constexpr (std::is_copy_constructible_v<T>) {
        return static_cast<void *>(new T(*static_cast<const T *>(self)));
    } else {
        return nullptr;
    }
}

struct kioc_cb_guard {
    void *userdata;
    kioc_destroy_fn destroy;
    kioc_cb_guard(void *u, kioc_destroy_fn d) : userdata(u), destroy(d) {}
    ~kioc_cb_guard() {
        if (destroy) destroy(userdata);
    }
    kioc_cb_guard(const kioc_cb_guard &) = delete;
    kioc_cb_guard &operator=(const kioc_cb_guard &) = delete;
};

inline kioc_str kioc_ret_bytes(const QByteArray &b) {
    kioc_str s;
    s.len = b.size();
    s.data = static_cast<char *>(std::malloc(s.len ? size_t(s.len) : 1));
    if (s.len) std::memcpy(s.data, b.constData(), size_t(s.len));
    return s;
}
inline kioc_str kioc_ret_str(const QString &q) { return kioc_ret_bytes(q.toUtf8()); }
inline kioc_str kioc_ret_url(const QUrl &u) { return kioc_ret_str(u.toString()); }
inline kioc_list kioc_ret_strlist(const QList<QString> &l) {
    kioc_list r;
    r.len = l.size();
    auto d = static_cast<kioc_str *>(std::malloc(sizeof(kioc_str) * (r.len ? size_t(r.len) : 1)));
    for (ptrdiff_t i = 0; i < r.len; i++) d[i] = kioc_ret_str(l[i]);
    r.data = d;
    return r;
}
inline kioc_list kioc_ret_urllist(const QList<QUrl> &l) {
    kioc_list r;
    r.len = l.size();
    auto d = static_cast<kioc_str *>(std::malloc(sizeof(kioc_str) * (r.len ? size_t(r.len) : 1)));
    for (ptrdiff_t i = 0; i < r.len; i++) d[i] = kioc_ret_url(l[i]);
    r.data = d;
    return r;
}
template <class C, class L, class F> inline kioc_list kioc_ret_list(const L &l, F f) {
    kioc_list r;
    r.len = l.size();
    C *d = static_cast<C *>(std::malloc(sizeof(C) * (r.len ? size_t(r.len) : 1)));
    ptrdiff_t i = 0;
    for (const auto &v : l) d[i++] = f(v);
    r.data = d;
    return r;
}
template <class KC, class VC, class M, class KF, class VF> inline kioc_map kioc_ret_map(const M &m, KF kf, VF vf) {
    kioc_map r;
    ptrdiff_t n = m.size();
    KC *k = static_cast<KC *>(std::malloc(sizeof(KC) * (n ? size_t(n) : 1)));
    VC *v = static_cast<VC *>(std::malloc(sizeof(VC) * (n ? size_t(n) : 1)));
    ptrdiff_t i = 0;
    for (auto it = m.cbegin(); it != m.cend(); ++it, ++i) {
        k[i] = kf(it.key());
        v[i] = vf(it.value());
    }
    r.keys = kioc_list{k, n};
    r.values = kioc_list{v, n};
    return r;
}
template <class KC, class VC, class L, class KF, class VF> inline kioc_map kioc_ret_pairs(const L &l, KF kf, VF vf) {
    kioc_map r;
    ptrdiff_t n = l.size();
    KC *k = static_cast<KC *>(std::malloc(sizeof(KC) * (n ? size_t(n) : 1)));
    VC *v = static_cast<VC *>(std::malloc(sizeof(VC) * (n ? size_t(n) : 1)));
    ptrdiff_t i = 0;
    for (const auto &p : l) {
        k[i] = kf(p.first);
        v[i] = vf(p.second);
        i++;
    }
    r.keys = kioc_list{k, n};
    r.values = kioc_list{v, n};
    return r;
}
inline QList<QString> kioc_qstrlist(const char *d, const ptrdiff_t *lens, ptrdiff_t n) {
    QList<QString> l;
    l.reserve(n);
    for (ptrdiff_t i = 0; i < n; i++) {
        l.append(QString::fromUtf8(d, lens[i]));
        d += lens[i];
    }
    return l;
}
inline QList<QUrl> kioc_qurllist(const char *d, const ptrdiff_t *lens, ptrdiff_t n) {
    QList<QUrl> l;
    l.reserve(n);
    for (ptrdiff_t i = 0; i < n; i++) {
        l.append(QUrl(QString::fromUtf8(d, lens[i])));
        d += lens[i];
    }
    return l;
}
inline QString kioc_take_qstr(kioc_str s) {
    QString q = QString::fromUtf8(s.data, s.len);
    std::free(s.data);
    return q;
}
inline QUrl kioc_take_qurl(kioc_str s) {
    QUrl u(QString::fromUtf8(s.data, s.len));
    std::free(s.data);
    return u;
}
inline QByteArray kioc_take_qbytes(kioc_str s) {
    QByteArray q(s.data, s.len);
    std::free(s.data);
    return q;
}
inline QList<QString> kioc_take_qstrlist(kioc_list l) {
    QList<QString> out;
    auto d = static_cast<kioc_str *>(l.data);
    for (ptrdiff_t i = 0; i < l.len; i++) out.append(kioc_take_qstr(d[i]));
    std::free(l.data);
    return out;
}
inline QList<QUrl> kioc_take_qurllist(kioc_list l) {
    QList<QUrl> out;
    auto d = static_cast<kioc_str *>(l.data);
    for (ptrdiff_t i = 0; i < l.len; i++) out.append(kioc_take_qurl(d[i]));
    std::free(l.data);
    return out;
}
inline QDateTime kioc_to_qdatetime(int64_t ms) {
    if (ms == INT64_MIN) return QDateTime();
    return QDateTime::fromMSecsSinceEpoch(ms, QTimeZone::UTC);
}
inline int64_t kioc_from_qdatetime(const QDateTime &dt) {
    if (!dt.isValid()) return INT64_MIN;
    return dt.toMSecsSinceEpoch();
}
template <class Q, class C, class F> inline QList<Q> kioc_take_list(kioc_list l, F f) {
    QList<Q> out;
    out.reserve(l.len);
    auto d = static_cast<C *>(l.data);
    for (ptrdiff_t i = 0; i < l.len; i++) out.append(f(d[i]));
    std::free(l.data);
    return out;
}
template <class M, class KC, class VC, class KF, class VF> inline M kioc_take_map(kioc_map m, KF kf, VF vf) {
    M out;
    auto k = static_cast<KC *>(m.keys.data);
    auto v = static_cast<VC *>(m.values.data);
    for (ptrdiff_t i = 0; i < m.keys.len; i++) out.insert(kf(k[i]), vf(v[i]));
    std::free(m.keys.data);
    std::free(m.values.data);
    return out;
}
#endif

#endif
`

const kiocRtHeader = `// Code generated by kiogen -c-out. DO NOT EDIT.
// Standalone C11 runtime interface for kioc (zero dependency on qt6c/Qute).
#ifndef KIOC_RT_H
#define KIOC_RT_H

#include "kioc_common.h"

#ifdef __cplusplus
extern "C" {
#endif

// Thread guard called by generated shims (aborts on wrong thread).
void kioc_rt_check_gui_thread(void);
bool kioc_rt_is_gui_thread(void);

// Generational handle table for QObject / notifying-shim lifetime tracking.
kioc_handle kioc_rt_wrap_qobject(void *ptr, bool owned, bool parented);
kioc_handle kioc_rt_wrap_plain(void *ptr, bool owned);
void *kioc_rt_use(kioc_handle h, const char *ctx);
void *kioc_rt_use_or_null(kioc_handle h, const char *ctx);
bool kioc_rt_is_alive(kioc_handle h);
void kioc_rt_mark_parented(kioc_handle h);
void kioc_rt_mark_owned(kioc_handle h);
void kioc_rt_delete_qobject(kioc_handle h);
void kioc_rt_notify_dead(void *ptr);

// Signal connection cleanup.
void kioc_rt_disconnect(void *conn);
void kioc_rt_free_connection(void *conn);

// Free helpers for C/Lumen callers.
void kioc_rt_free_str(kioc_str s);
void kioc_rt_free_list(kioc_list l);
void kioc_rt_free_strlist(kioc_list l);
void kioc_rt_free_map(kioc_map m);

#ifdef __cplusplus
}
#endif

#endif
`

const kiocRtCpp = `// Code generated by kiogen -c-out. DO NOT EDIT.
// Standalone runtime implementation for kioc.
#include "kioc/kioc_rt.h"

#include <QtCore/QCoreApplication>
#include <QtCore/QMetaObject>
#include <QtCore/QObject>
#include <QtCore/QThread>

#include <cstdio>
#include <cstdlib>
#include <unordered_map>
#include <vector>

namespace {
struct Entry {
    void *ptr = nullptr;
    uint32_t gen = 1;
    bool alive = false;
    bool qobject = false;
    bool owned = false;
    bool parented = false;
};

std::vector<Entry> g_slots;
std::vector<uint32_t> g_free;
std::unordered_map<void *, uint32_t> g_by_ptr;

uint32_t alloc_slot() {
    if (!g_free.empty()) {
        uint32_t s = g_free.back();
        g_free.pop_back();
        return s;
    }
    g_slots.push_back(Entry{});
    return uint32_t(g_slots.size()); // 1-based; 0 is null handle
}

Entry *lookup_entry(kioc_handle h) {
    if (h.slot == 0 || h.slot > g_slots.size()) return nullptr;
    Entry &e = g_slots[h.slot - 1];
    if (!e.alive || e.gen != h.gen) return nullptr;
    return &e;
}
} // namespace

extern "C" bool kioc_rt_is_gui_thread(void) {
    QCoreApplication *app = QCoreApplication::instance();
    if (!app) return true;
    return QThread::currentThread() == app->thread();
}

extern "C" void kioc_rt_check_gui_thread(void) {
    if (!kioc_rt_is_gui_thread()) {
        std::fprintf(stderr, "kioc: KIO method called off the Qt GUI thread\n");
        std::abort();
    }
}

extern "C" void kioc_rt_notify_dead(void *ptr) {
    auto it = g_by_ptr.find(ptr);
    if (it == g_by_ptr.end()) return;
    uint32_t slot = it->second;
    g_by_ptr.erase(it);
    Entry &e = g_slots[slot - 1];
    e.alive = false;
    e.ptr = nullptr;
    e.gen++;
    if (e.gen == 0) e.gen = 1;
    g_free.push_back(slot);
}

extern "C" kioc_handle kioc_rt_wrap_qobject(void *ptr, bool owned, bool parented) {
    if (!ptr) return kioc_handle{0, 0};
    auto it = g_by_ptr.find(ptr);
    if (it != g_by_ptr.end()) {
        Entry &e = g_slots[it->second - 1];
        if (owned) { e.owned = true; e.parented = false; }
        else if (parented) { e.parented = true; e.owned = false; }
        return kioc_handle{it->second, e.gen};
    }
    uint32_t slot = alloc_slot();
    Entry &e = g_slots[slot - 1];
    e.ptr = ptr;
    e.alive = true;
    e.qobject = true;
    e.owned = owned;
    e.parented = parented;
    g_by_ptr[ptr] = slot;

    static QObject *ctx = new QObject;
    QObject *o = static_cast<QObject *>(ptr);
    QObject::connect(o, &QObject::destroyed, ctx, [ptr] {
        kioc_rt_notify_dead(ptr);
    });
    return kioc_handle{slot, e.gen};
}

extern "C" kioc_handle kioc_rt_wrap_plain(void *ptr, bool owned) {
    if (!ptr) return kioc_handle{0, 0};
    auto it = g_by_ptr.find(ptr);
    if (it != g_by_ptr.end()) {
        Entry &e = g_slots[it->second - 1];
        return kioc_handle{it->second, e.gen};
    }
    uint32_t slot = alloc_slot();
    Entry &e = g_slots[slot - 1];
    e.ptr = ptr;
    e.alive = true;
    e.qobject = false;
    e.owned = owned;
    e.parented = false;
    g_by_ptr[ptr] = slot;
    return kioc_handle{slot, e.gen};
}

extern "C" void *kioc_rt_use(kioc_handle h, const char *ctx) {
    Entry *e = lookup_entry(h);
    if (!e) {
        std::fprintf(stderr, "kioc: use of dead or null handle in %s\n", ctx ? ctx : "?");
        std::abort();
    }
    return e->ptr;
}

extern "C" void *kioc_rt_use_or_null(kioc_handle h, const char *ctx) {
    if (h.slot == 0) return nullptr;
    return kioc_rt_use(h, ctx);
}

extern "C" bool kioc_rt_is_alive(kioc_handle h) {
    return lookup_entry(h) != nullptr;
}

extern "C" void kioc_rt_mark_parented(kioc_handle h) {
    if (Entry *e = lookup_entry(h)) {
        e->parented = true;
        e->owned = false;
    }
}

extern "C" void kioc_rt_mark_owned(kioc_handle h) {
    if (Entry *e = lookup_entry(h)) {
        e->owned = true;
        e->parented = false;
    }
}

extern "C" void kioc_rt_delete_qobject(kioc_handle h) {
    Entry *e = lookup_entry(h);
    if (!e) return;
    void *p = e->ptr;
    delete static_cast<QObject *>(p);
}

extern "C" void kioc_rt_disconnect(void *conn) {
    if (!conn) return;
    QObject::disconnect(*static_cast<QMetaObject::Connection *>(conn));
}

extern "C" void kioc_rt_free_connection(void *conn) {
    delete static_cast<QMetaObject::Connection *>(conn);
}

extern "C" void kioc_rt_free_str(kioc_str s) { kioc_str_free(s); }
extern "C" void kioc_rt_free_list(kioc_list l) { kioc_list_free(l); }
extern "C" void kioc_rt_free_strlist(kioc_list l) { kioc_strlist_free(l); }
extern "C" void kioc_rt_free_map(kioc_map m) { kioc_map_free(m); }
`

func kiocCMake(mods []*Module) string {
	var b strings.Builder
	b.WriteString("# Code generated by kiogen -c-out. DO NOT EDIT.\n")
	b.WriteString("cmake_minimum_required(VERSION 3.16)\n")
	b.WriteString("project(kioc LANGUAGES C CXX)\n")
	b.WriteString("set(CMAKE_CXX_STANDARD 17)\n")
	b.WriteString("set(CMAKE_CXX_STANDARD_REQUIRED ON)\n\n")
	b.WriteString("find_package(Qt6 REQUIRED COMPONENTS Core Gui Widgets Xml Network DBus)\n")
	b.WriteString("find_package(KF6CoreAddons REQUIRED)\n")
	b.WriteString("find_package(KF6KIO REQUIRED)\n\n")
	b.WriteString("add_library(kioc SHARED\n")
	b.WriteString("    src/kioc_rt.cpp\n")
	for _, m := range mods {
		fmt.Fprintf(&b, "    src/gen/%s_gen.cpp\n", m.Pkg)
	}
	b.WriteString(")\n")
	b.WriteString("target_include_directories(kioc PUBLIC ${CMAKE_CURRENT_SOURCE_DIR}/include)\n")
	b.WriteString("target_link_libraries(kioc PUBLIC\n")
	b.WriteString("    Qt6::Core Qt6::Gui Qt6::Widgets Qt6::Xml Qt6::Network Qt6::DBus\n")
	b.WriteString("    KF6::CoreAddons KF6::KIOCore KF6::KIOGui KF6::KIOWidgets KF6::KIOFileWidgets\n")
	b.WriteString(")\n")
	return b.String()
}
