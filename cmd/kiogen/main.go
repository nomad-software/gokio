// Command kiogen generates the KDE Frameworks 6 KIO Go binding packages
// (kcoreaddons, kiocore, kiogui, kiowidgets, kiofilewidgets), their ownership
// tests, COVERAGE.md, and optional standalone C11/C++ shims (-c-out) and Lumen
// bindings (-lumen-out) from the checked-in IR (spec/ir) and class/overlay
// specs (spec/classes, spec/overlays). It needs neither KDE/Qt headers nor
// libclang.
//
//	go run ./cmd/kiogen -root .
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func main() {
	root := flag.String("root", ".", "repository root")
	cOut := flag.String("c-out", "", "if set, emit standalone C11/C++ shims into this directory")
	lumenOut := flag.String("lumen-out", "", "if set, emit standalone Lumen bindings into this directory")
	onlyMods := flag.String("modules", "", "optional comma-separated module filter for -c-out/-lumen-out")
	flag.Parse()
	if *cOut != "" || *lumenOut != "" {
		if err := runExternal(*root, *cOut, *lumenOut, *onlyMods); err != nil {
			fmt.Fprintln(os.Stderr, "kiogen:", err)
			os.Exit(1)
		}
		return
	}
	if err := run(*root); err != nil {
		fmt.Fprintln(os.Stderr, "kiogen:", err)
		os.Exit(1)
	}
}

func runExternal(root, cOut, lumenOut, onlyMods string) error {
	g, err := load(root)
	if err != nil {
		return err
	}
	mods := g.modules
	if onlyMods != "" {
		want := map[string]bool{}
		for _, p := range strings.Split(onlyMods, ",") {
			p = strings.TrimSpace(p)
			if p != "" {
				want[p] = true
			}
		}
		var filtered []*Module
		for _, m := range g.modules {
			if want[m.Pkg] || want[m.Name] {
				filtered = append(filtered, m)
			}
		}
		if len(filtered) == 0 {
			return fmt.Errorf("no modules matched %q", onlyMods)
		}
		mods = filtered
	}
	if cOut != "" {
		if err := g.emitAllC(cOut, mods); err != nil {
			return err
		}
		fmt.Printf("kiogen: emitted C shims for %d module(s) to %s\n", len(mods), cOut)
	}
	if lumenOut != "" {
		if err := g.emitAllLumen(lumenOut, mods); err != nil {
			return err
		}
		fmt.Printf("kiogen: emitted Lumen bindings for %d module(s) to %s\n", len(mods), lumenOut)
	}
	return nil
}

func run(root string) error {
	g, err := load(root)
	if err != nil {
		return err
	}
	for _, m := range g.modules {
		if err := g.emitModule(m); err != nil {
			return err
		}
	}
	if err := g.writeReport(filepath.Join(root, "COVERAGE.md")); err != nil {
		return err
	}
	for _, w := range g.report.warnings {
		fmt.Fprintln(os.Stderr, "warning:", w)
	}
	n, nf := 0, 0
	for _, m := range g.modules {
		n += len(m.Classes)
		nf += len(m.Funcs)
	}
	fmt.Printf("kiogen: %d classes and %d free functions in %d packages\n", n, nf, len(g.modules))
	return nil
}

// load reads the IR and specs and resolves every class and free function,
// without writing anything.
func load(root string) (*Gen, error) {
	g := &Gen{
		root:    root,
		byName:  map[string]*Module{},
		classes: map[string]*Class{},
		enums:   map[string]*Enum{},
		structs: map[string]*structDef{},
		report:  &Report{},
	}
	mods := []struct {
		name, pkg, pc, cxx, ld string
		deps                   []string
	}{
		{
			name: "KCoreAddons",
			pkg:  "kcoreaddons",
			pc:   "Qt6Core KF6CoreAddons",
			cxx:  "-std=c++17 -fPIC -O1 -g0 -Wno-deprecated-declarations",
			ld:   "",
			deps: nil,
		},
		{
			name: "KIOCore",
			pkg:  "kiocore",
			pc:   "Qt6Core Qt6Network Qt6DBus KF6CoreAddons",
			cxx:  "-std=c++17 -fPIC -O1 -g0 -Wno-deprecated-declarations -I/usr/include/KF6/KIOCore -I/usr/include/KF6/KIO",
			ld:   "-lKF6KIOCore",
			deps: []string{"KCoreAddons"},
		},
		{
			name: "KIOGui",
			pkg:  "kiogui",
			pc:   "Qt6Core Qt6Gui Qt6Network Qt6DBus KF6CoreAddons",
			cxx:  "-std=c++17 -fPIC -O1 -g0 -Wno-deprecated-declarations -I/usr/include/KF6/KIOGui -I/usr/include/KF6/KIOCore -I/usr/include/KF6/KIO -I/usr/include/KF6/KConfig -I/usr/include/KF6/KConfigCore -I/usr/include/KF6/KService",
			ld:   "-lKF6KIOGui -lKF6KIOCore",
			deps: []string{"KCoreAddons", "KIOCore"},
		},
		{
			name: "KIOWidgets",
			pkg:  "kiowidgets",
			pc:   "Qt6Core Qt6Gui Qt6Widgets Qt6Network Qt6DBus KF6CoreAddons",
			cxx:  "-std=c++17 -fPIC -O1 -g0 -Wno-deprecated-declarations -I/usr/include/KF6/KIOWidgets -I/usr/include/KF6/KIOGui -I/usr/include/KF6/KIOCore -I/usr/include/KF6/KIO -I/usr/include/KF6/KJobWidgets -I/usr/include/KF6/KService -I/usr/include/KF6/KCompletion -I/usr/include/KF6/KWidgetsAddons -I/usr/include/KF6/KConfig -I/usr/include/KF6/KConfigCore",
			ld:   "-lKF6KIOWidgets -lKF6KIOGui -lKF6KIOCore -lKF6JobWidgets -lKF6Completion -lKF6WidgetsAddons",
			deps: []string{"KCoreAddons", "KIOCore", "KIOGui"},
		},
		{
			name: "KIOFileWidgets",
			pkg:  "kiofilewidgets",
			pc:   "Qt6Core Qt6Gui Qt6Widgets Qt6Xml Qt6Network Qt6DBus KF6CoreAddons",
			cxx:  "-std=c++17 -fPIC -O1 -g0 -Wno-deprecated-declarations -I/usr/include/KF6/KIOFileWidgets -I/usr/include/KF6/KIOWidgets -I/usr/include/KF6/KIOGui -I/usr/include/KF6/KIOCore -I/usr/include/KF6/KIO -I/usr/include/KF6/KBookmarks -I/usr/include/KF6/KItemViews -I/usr/include/KF6/Solid -I/usr/include/KF6/KJobWidgets -I/usr/include/KF6/KService -I/usr/include/KF6/KCompletion -I/usr/include/KF6/KWidgetsAddons -I/usr/include/KF6/KConfig -I/usr/include/KF6/KConfigCore -I/usr/include/KF6/KConfigGui -I/usr/include/KF6/KXmlGui",
			ld:   "-lKF6KIOFileWidgets -lKF6KIOWidgets -lKF6KIOGui -lKF6KIOCore -lKF6Bookmarks -lKF6ItemViews -lKF6Solid -lKF6Completion -lKF6WidgetsAddons",
			deps: []string{"KCoreAddons", "KIOCore", "KIOGui", "KIOWidgets"},
		},
	}
	for _, md := range mods {
		ir, err := loadIR(filepath.Join(root, "spec", "ir", md.pkg+".json"))
		if err != nil {
			return nil, err
		}
		spec := &classSpec{}
		if err := loadYAML(filepath.Join(root, "spec", "classes", md.pkg+".yaml"), spec); err != nil {
			return nil, err
		}
		if spec.Module != md.name || spec.Package != md.pkg {
			return nil, fmt.Errorf("spec/classes/%s.yaml: module %q, package %q; want %q, %q",
				md.pkg, spec.Module, spec.Package, md.name, md.pkg)
		}
		ov := overlayFile{}
		if err := loadYAML(filepath.Join(root, "spec", "overlays", md.pkg+".yaml"), &ov); err != nil {
			return nil, err
		}
		m := &Module{
			Name:       md.name,
			Pkg:        md.pkg,
			ImportPath: modulePath + "/" + md.pkg,
			PkgConfig:  md.pc,
			CXXFlags:   md.cxx,
			LDFlags:    md.ld,
			IR:         ir,
			Spec:       spec,
			Overlays:   ov,
			Deps:       depsOf(g, md.deps),
			imports:    map[string]bool{},
			pkgNames:   map[string]string{},
			usedOver:   map[string]bool{},
		}
		if _, err := os.Stat(filepath.Join(root, md.pkg, "shim_manual.h")); err == nil {
			m.ShimManual = true
		}
		g.modules = append(g.modules, m)
		g.byName[md.name] = m
	}
	g.initStructs()
	if err := g.build(); err != nil {
		return nil, err
	}
	return g, nil
}

func depsOf(g *Gen, names []string) []*Module {
	var out []*Module
	for _, n := range names {
		out = append(out, g.byName[n])
	}
	return out
}
