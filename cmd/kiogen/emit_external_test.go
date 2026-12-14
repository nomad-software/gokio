package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestKiocNameAndPrimParity(t *testing.T) {
	if got := kiocName("gokio_StatJob_statResult"); got != "kioc_StatJob_statResult" {
		t.Errorf("kiocName = %q, want kioc_StatJob_statResult", got)
	}
	if got := kiocName("KJob_start"); got != "kioc_KJob_start" {
		t.Errorf("kiocName = %q, want kioc_KJob_start", got)
	}
	if got := kiocRewriteOverlay("gokio_helper(gokio_foo($self))"); got != "kioc_helper(kioc_foo($self))" {
		t.Errorf("kiocRewriteOverlay = %q", got)
	}
	cases := []struct{ raw, wantC, wantLm string }{
		{"bool", "bool", "bool"},
		{"int", "int32_t", "i32"},
		{"unsigned int", "uint32_t", "u32"},
		{"short", "int16_t", "i16"},
		{"unsigned short", "uint16_t", "u16"},
		{"long long", "int64_t", "i64"},
		{"unsigned long long", "uint64_t", "u64"},
		{"float", "float", "f32"},
		{"double", "double", "f64"},
	}
	for _, tc := range cases {
		if got := kiocPrim(tc.raw); got != tc.wantC {
			t.Errorf("kiocPrim(%q) = %q, want %q", tc.raw, got, tc.wantC)
		}
		if got := lmPrimType(tc.raw); got != tc.wantLm {
			t.Errorf("lmPrimType(%q) = %q, want %q", tc.raw, got, tc.wantLm)
		}
	}
}

func TestRunExternalAllModules(t *testing.T) {
	root := filepath.Join("..", "..")
	cDir := t.TempDir()
	lmDir := t.TempDir()

	if err := runExternal(root, cDir, lmDir, ""); err != nil {
		t.Fatalf("runExternal failed: %v", err)
	}

	// Standalone C11/C++17 layout
	for _, want := range []string{
		filepath.Join(cDir, "CMakeLists.txt"),
		filepath.Join(cDir, "include", "kioc", "kioc_common.h"),
		filepath.Join(cDir, "include", "kioc", "kioc_rt.h"),
		filepath.Join(cDir, "src", "kioc_rt.cpp"),
		filepath.Join(cDir, "include", "kioc", "kcoreaddons.h"),
		filepath.Join(cDir, "src", "gen", "kcoreaddons_gen.cpp"),
		filepath.Join(cDir, "include", "kioc", "kiocore.h"),
		filepath.Join(cDir, "src", "gen", "kiocore_gen.cpp"),
		filepath.Join(cDir, "include", "kioc", "kiogui.h"),
		filepath.Join(cDir, "src", "gen", "kiogui_gen.cpp"),
		filepath.Join(cDir, "include", "kioc", "kiowidgets.h"),
		filepath.Join(cDir, "src", "gen", "kiowidgets_gen.cpp"),
		filepath.Join(cDir, "include", "kioc", "kiofilewidgets.h"),
		filepath.Join(cDir, "src", "gen", "kiofilewidgets_gen.cpp"),
	} {
		if _, err := os.Stat(want); err != nil {
			t.Errorf("missing C output %s: %v", want, err)
		}
	}

	// Verify C headers declare KIO free functions and contain zero qt6c/qute references.
	kcH, err := os.ReadFile(filepath.Join(cDir, "include", "kioc", "kiocore.h"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(kcH), "kioc_kiocore_stat(") {
		t.Errorf("kiocore.h missing kioc_kiocore_stat declaration")
	}
	if strings.Contains(strings.ToLower(string(kcH)), "qt6c") {
		t.Errorf("kiocore.h must not reference qt6c")
	}

	// Standalone Lumen layout
	for _, want := range []string{
		filepath.Join(lmDir, "rt.lm"),
		filepath.Join(lmDir, "mod.lm"),
		filepath.Join(lmDir, "kcoreaddons_types.lm"),
		filepath.Join(lmDir, "kcoreaddons", "mod.lm"),
		filepath.Join(lmDir, "kcoreaddons", "kjob.lm"),
		filepath.Join(lmDir, "kiocore_types.lm"),
		filepath.Join(lmDir, "kiocore", "mod.lm"),
		filepath.Join(lmDir, "kiocore", "funcs.lm"),
		filepath.Join(lmDir, "kiocore", "statjob.lm"),
		filepath.Join(lmDir, "kiocore", "kfileitem.lm"),
		filepath.Join(lmDir, "kiogui_types.lm"),
		filepath.Join(lmDir, "kiogui", "openurljob.lm"),
		filepath.Join(lmDir, "kiowidgets_types.lm"),
		filepath.Join(lmDir, "kiowidgets", "kurlrequester.lm"),
		filepath.Join(lmDir, "kiofilewidgets_types.lm"),
		filepath.Join(lmDir, "kiofilewidgets", "kfilewidget.lm"),
	} {
		if _, err := os.Stat(want); err != nil {
			t.Errorf("missing Lumen output %s: %v", want, err)
		}
	}

	// Verify Lumen funcs.lm exports stat and has zero qt6 references.
	lmFuncs, err := os.ReadFile(filepath.Join(lmDir, "kiocore", "funcs.lm"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(lmFuncs), "pub func stat(") {
		t.Errorf("kiocore/funcs.lm missing pub func stat(")
	}
	if strings.Contains(string(lmFuncs), "qt6.") {
		t.Errorf("kiocore/funcs.lm must not import qt6.*")
	}

	// Verify type-qualified static constructors/methods on class aliases & structs.
	lmItem, err := os.ReadFile(filepath.Join(lmDir, "kiocore", "kfileitem.lm"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"pub func KFileItem.new(", "pub func KFileItem.withUrl("} {
		if !strings.Contains(string(lmItem), want) {
			t.Errorf("kiocore/kfileitem.lm missing %q", want)
		}
	}
	lmFilter, err := os.ReadFile(filepath.Join(lmDir, "kiocore", "kfilefilter.lm"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(lmFilter), "pub func KFileFilter.fromMimeType(") {
		t.Errorf("kiocore/kfilefilter.lm missing KFileFilter.fromMimeType")
	}
	lmJobTypes, err := os.ReadFile(filepath.Join(lmDir, "kcoreaddons_types.lm"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(lmJobTypes), "pub func KJob.null(") {
		t.Errorf("kcoreaddons_types.lm missing KJob.null")
	}
	lmJob, err := os.ReadFile(filepath.Join(lmDir, "kcoreaddons", "kjob.lm"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(lmJob), "pub func KJob.castFromPtr(") {
		t.Errorf("kcoreaddons/kjob.lm missing KJob.castFromPtr")
	}

	// Verify emitted C11 headers parse cleanly under strict C11 (-std=c11 -Wall -Wextra -Werror).
	if cc, err := exec.LookPath("cc"); err == nil {
		probe := filepath.Join(cDir, "c11_probe.c")
		src := `#include "kioc/kioc_rt.h"
#include "kioc/kcoreaddons.h"
#include "kioc/kiocore.h"
#include "kioc/kiogui.h"
#include "kioc/kiowidgets.h"
#include "kioc/kiofilewidgets.h"
int kioc_probe(void) { return 0; }
`
		if err := os.WriteFile(probe, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(cc, "-std=c11", "-Wall", "-Wextra", "-Werror", "-fsyntax-only",
			"-I", filepath.Join(cDir, "include"), probe)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("C11 header syntax check failed: %v\n%s", err, out)
		}
	}
}

func TestRunExternalModuleFilter(t *testing.T) {
	root := filepath.Join("..", "..")
	cDir := t.TempDir()
	lmDir := t.TempDir()

	if err := runExternal(root, cDir, lmDir, " kcoreaddons , KIOCore "); err != nil {
		t.Fatalf("runExternal failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(cDir, "include", "kioc", "kiocore.h")); err != nil {
		t.Errorf("expected kiocore.h: %v", err)
	}
	if _, err := os.Stat(filepath.Join(cDir, "include", "kioc", "kiowidgets.h")); !os.IsNotExist(err) {
		t.Errorf("did not expect kiowidgets.h when filtered")
	}
}
