package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadSpecClean(t *testing.T) {
	root := filepath.Join("..", "..")
	g, err := load(root)
	if err != nil {
		t.Fatalf("load(%q) failed: %v", root, err)
	}
	if len(g.modules) != 5 {
		t.Fatalf("got %d modules, want 5", len(g.modules))
	}
	if len(g.report.warnings) > 0 {
		t.Errorf("unexpected generator warnings:\n%s", strings.Join(g.report.warnings, "\n"))
	}
	// Verify key KIO classes and free functions are bound.
	for _, wantClass := range []string{
		"KJob", "KCompositeJob", "KIO::Job", "KIO::StatJob", "KIO::ListJob",
		"KIO::StoredTransferJob", "KIO::CopyJob", "KIO::DeleteJob", "KFileItem",
		"KIO::UDSEntry", "KCoreDirLister", "KIO::OpenUrlJob", "KUrlRequester",
		"KDirModel", "KFileWidget", "KFilePlacesModel", "KUrlNavigator",
	} {
		if g.classes[wantClass] == nil {
			t.Errorf("expected bound class %q not found", wantClass)
		}
	}
	// Verify key KIO namespace free functions are bound.
	core := g.byName["KIOCore"]
	fnNames := map[string]bool{}
	for _, fn := range core.Funcs {
		fnNames[fn.GoName] = true
	}
	for _, wantFn := range []string{
		"Stat", "ListDir", "StoredGet", "StoredPut", "Copy", "Move", "Del",
		"Trash", "Mkdir", "Mkpath", "FileCopy", "DirectorySize", "ConvertSize",
	} {
		if !fnNames[wantFn] {
			t.Errorf("expected kiocore free function %q not found", wantFn)
		}
	}
}

func TestNoQtTypesDefined(t *testing.T) {
	root := filepath.Join("..", "..")
	g, err := load(root)
	if err != nil {
		t.Fatalf("load failed: %v", err)
	}
	if len(g.structList()) != 0 {
		t.Errorf("gokio must not define Qt geometry/color structs; found %d", len(g.structList()))
	}
	for cpp := range g.classes {
		if strings.HasPrefix(cpp, "Q") {
			t.Errorf("gokio must not bind Qt class %q", cpp)
		}
	}
}

func TestCoverageReportZeroOpen(t *testing.T) {
	root := filepath.Join("..", "..")
	g, err := load(root)
	if err != nil {
		t.Fatalf("load failed: %v", err)
	}
	tmp := filepath.Join(t.TempDir(), "COVERAGE.md")
	if err := g.writeReport(tmp); err != nil {
		t.Fatalf("writeReport failed: %v", err)
	}
	b, err := os.ReadFile(tmp)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "Nothing is open.") {
		t.Errorf("COVERAGE.md has open items; expected 'Nothing is open.'")
	}
}
