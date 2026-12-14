package gokio_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nomad-software/gokio/gokiotest"
	"github.com/nomad-software/gokio/kcoreaddons"
	"github.com/nomad-software/gokio/kiocore"
	"github.com/nomad-software/gokio/kiofilewidgets"
	"github.com/nomad-software/gokio/kiogui"
	"github.com/nomad-software/gokio/kiowidgets"
)

func runKJob(t *testing.T, name string, j kcoreaddons.KJobLike) bool {
	t.Helper()
	done := false
	var code int
	var errText string
	j.AsKJob().OnResult(func(k *kcoreaddons.KJob) {
		code = k.Error()
		errText = k.ErrorString()
		done = true
	})
	if !gokiotest.WaitFor(func() bool { return done }, 5*time.Second) {
		t.Errorf("%s timed out", name)
		return false
	}
	if code != 0 {
		t.Errorf("%s failed (err=%d): %s", name, code, errText)
		return false
	}
	return true
}

func TestFileOperationsAndDateTimeRoundtrip(t *testing.T) {
	dir := t.TempDir()
	nested := filepath.Join(dir, "a", "b", "c")
	src := filepath.Join(dir, "source.txt")
	copied := filepath.Join(nested, "copied.txt")
	moved := filepath.Join(nested, "moved.txt")
	renamed := filepath.Join(nested, "renamed.txt")
	link := filepath.Join(nested, "link.txt")
	if err := os.WriteFile(src, []byte("file-ops-payload"), 0o644); err != nil {
		t.Fatal(err)
	}

	gokiotest.Run(t, func() {
		// Mkpath creates nested directories.
		if !runKJob(t, "Mkpath", kiocore.MkpathFull(fileURL(nested), fileURL(dir), kiocore.HideProgressInfo)) {
			return
		}
		if fi, err := os.Stat(nested); err != nil || !fi.IsDir() {
			t.Errorf("Mkpath did not create %s", nested)
			return
		}

		// FileCopy + FileMove + Rename + Symlink.
		if !runKJob(t, "FileCopy", kiocore.FileCopyFull(fileURL(src), fileURL(copied), -1, kiocore.HideProgressInfo|kiocore.Overwrite)) {
			return
		}
		if !runKJob(t, "FileMove", kiocore.FileMoveFull(fileURL(copied), fileURL(moved), -1, kiocore.HideProgressInfo|kiocore.Overwrite)) {
			return
		}
		if !runKJob(t, "Rename", kiocore.RenameFull(fileURL(moved), fileURL(renamed), kiocore.HideProgressInfo|kiocore.Overwrite)) {
			return
		}
		if !runKJob(t, "Symlink", kiocore.SymlinkFull(renamed, fileURL(link), kiocore.HideProgressInfo|kiocore.Overwrite)) {
			return
		}
		if target, err := os.Readlink(link); err != nil || target != renamed {
			t.Errorf("Symlink target = %q (err=%v), want %q", target, err, renamed)
		}

		// SetModificationTime tests time.Time <-> QDateTime roundtrip.
		wantTime := time.Date(2024, 5, 17, 12, 34, 56, 0, time.UTC)
		if !runKJob(t, "SetModificationTime", kiocore.SetModificationTime(fileURL(renamed), wantTime)) {
			return
		}
		fi, err := os.Stat(renamed)
		if err != nil {
			t.Errorf("stat renamed: %v", err)
			return
		}
		if diff := fi.ModTime().UTC().Sub(wantTime); diff < -time.Second || diff > time.Second {
			t.Errorf("ModTime = %v, want %v", fi.ModTime().UTC(), wantTime)
		}

		// KFileItem.Time() reads QDateTime back as time.Time.
		item := kiocore.NewKFileItemWithUrl(fileURL(renamed))
		gotTime := item.Time(kiocore.KFileItemModificationTime)
		if diff := gotTime.UTC().Sub(wantTime); diff < -time.Second || diff > time.Second {
			t.Errorf("KFileItem.Time = %v, want %v", gotTime.UTC(), wantTime)
		}
		item.Delete()

		// FileDelete removes the file.
		if !runKJob(t, "FileDelete", kiocore.FileDeleteFull(fileURL(link), kiocore.HideProgressInfo)) {
			return
		}
		if _, err := os.Lstat(link); !os.IsNotExist(err) {
			t.Errorf("FileDelete did not remove %s", link)
		}
	})
}

func TestBatchRenameWithGoCallback(t *testing.T) {
	dir := t.TempDir()
	f1 := filepath.Join(dir, "one.txt")
	f2 := filepath.Join(dir, "two.txt")
	for _, p := range []string{f1, f2} {
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	gokiotest.Run(t, func() {
		calls := 0
		job := kiocore.BatchRenameWithFunctionUrlsFull(
			[]string{fileURL(f1), fileURL(f2)},
			func(oldName string) string {
				calls++
				return "renamed_" + oldName
			},
			kiocore.HideProgressInfo,
		)
		if !runKJob(t, "BatchRenameWithFunction", job) {
			return
		}
		if calls < 2 {
			t.Errorf("rename callback called %d times, want >= 2", calls)
		}
		for _, want := range []string{filepath.Join(dir, "renamed_one.txt"), filepath.Join(dir, "renamed_two.txt")} {
			if _, err := os.Stat(want); err != nil {
				t.Errorf("expected renamed file %s: %v", want, err)
			}
		}
	})
}

func TestDirectorySizeFreeSpaceAndMimeJobs(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "sample.txt")
	if err := os.WriteFile(p, []byte("plain text content for mime detection\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	gokiotest.Run(t, func() {
		// DirectorySizeJob
		ds := kiocore.DirectorySize(fileURL(dir))
		var totalSize, totalFiles uint64
		dsDone := false
		ds.OnResult(func(j *kcoreaddons.KJob) {
			if j.Error() == 0 {
				totalSize = ds.TotalSize()
				totalFiles = ds.TotalFiles()
			}
			dsDone = true
		})
		if !gokiotest.WaitFor(func() bool { return dsDone }, 5*time.Second) {
			t.Error("DirectorySize timed out")
			return
		}
		if totalFiles < 1 || totalSize == 0 {
			t.Errorf("DirectorySize got files=%d size=%d, want >=1 and >0", totalFiles, totalSize)
		}

		// FileSystemFreeSpaceJob
		fs := kiocore.FileSystemFreeSpace(fileURL(dir))
		var avail uint64
		fsDone := false
		fs.OnResult(func(j *kcoreaddons.KJob) {
			if j.Error() == 0 {
				avail = fs.AvailableSize()
			}
			fsDone = true
		})
		if !gokiotest.WaitFor(func() bool { return fsDone }, 5*time.Second) {
			t.Error("FileSystemFreeSpace timed out")
			return
		}
		if avail == 0 {
			t.Errorf("FileSystemFreeSpace AvailableSize = 0")
		}

		// MimeTypeFinderJob
		mt := kiocore.NewMimeTypeFinderJobWithUrl(fileURL(p), nil)
		var mime string
		mtDone := false
		mt.OnResult(func(j *kcoreaddons.KJob) {
			if j.Error() == 0 {
				mime = mt.MimeType()
			}
			mtDone = true
		})
		mt.Start()
		if !gokiotest.WaitFor(func() bool { return mtDone }, 5*time.Second) {
			t.Error("MimeTypeFinderJob timed out")
			return
		}
		if !strings.HasPrefix(mime, "text/") {
			t.Errorf("MimeTypeFinderJob = %q, want text/*", mime)
		}

		// NameFinderJob (unique name suggestion)
		nf := kiocore.NewNameFinderJobWithBaseUrl(fileURL(dir), "sample.txt", nil)
		var finalName string
		nfDone := false
		nf.OnResult(func(j *kcoreaddons.KJob) {
			if j.Error() == 0 {
				finalName = nf.FinalName()
			}
			nfDone = true
		})
		nf.Start()
		if !gokiotest.WaitFor(func() bool { return nfDone }, 5*time.Second) {
			t.Error("NameFinderJob timed out")
			return
		}
		if finalName == "" || finalName == "sample.txt" {
			t.Errorf("NameFinderJob FinalName = %q, want a new non-colliding name", finalName)
		}
	})
}

func TestMetaDataMapAndFileItemListProperties(t *testing.T) {
	dir := t.TempDir()
	f1 := filepath.Join(dir, "a.txt")
	f2 := filepath.Join(dir, "b.txt")
	for _, p := range []string{f1, f2} {
		if err := os.WriteFile(p, []byte("hello"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	gokiotest.Run(t, func() {
		// Job MetaData map[string]string roundtrip.
		job := kiocore.StatFull(fileURL(f1), kiocore.HideProgressInfo)
		job.AddMetaData(map[string]string{
			"gokio_key_1": "val_1",
			"gokio_key_2": "val_2",
		})
		job.AddMetaDataKey("gokio_key_3", "val_3")
		gotMeta := job.OutgoingMetaData()
		if gotMeta["gokio_key_1"] != "val_1" || gotMeta["gokio_key_2"] != "val_2" || gotMeta["gokio_key_3"] != "val_3" {
			t.Errorf("Job.OutgoingMetaData() = %v, missing expected keys", gotMeta)
		}
		_ = runKJob(t, "StatMeta", job)

		// KFileItemListProperties (marshals []*KFileItem -> KFileItemList).
		it1 := kiocore.NewKFileItemWithUrl(fileURL(f1))
		it2 := kiocore.NewKFileItemWithUrl(fileURL(f2))
		props := kiocore.NewKFileItemListPropertiesWithKFileItems([]*kiocore.KFileItem{it1, it2})
		if !props.IsLocal() {
			t.Error("KFileItemListProperties.IsLocal() = false, want true")
		}
		if !props.SupportsReading() {
			t.Error("KFileItemListProperties.SupportsReading() = false, want true")
		}
		if urls := props.UrlList(); len(urls) != 2 {
			t.Errorf("KFileItemListProperties.UrlList() len = %d, want 2", len(urls))
		}
		props.Delete()
		it1.Delete()
		it2.Delete()

		// KFileFilter string list roundtrip.
		ff := kiocore.NewKFileFilterWithLabel("Go Sources", []string{"*.go", "*.mod"}, nil)
		if ff.Label() != "Go Sources" {
			t.Errorf("KFileFilter.Label() = %q", ff.Label())
		}
		if pats := ff.FilePatterns(); len(pats) != 2 || pats[0] != "*.go" || pats[1] != "*.mod" {
			t.Errorf("KFileFilter.FilePatterns() = %v", pats)
		}
		ff.Delete()

		// KACL from ACL string.
		acl := kiocore.NewKACLWithAclString("user::rw-\ngroup::r--\nother::r--\n")
		if !acl.IsValid() {
			t.Error("KACL.IsValid() = false")
		}
		if !strings.Contains(acl.AsString(), "user::rw-") {
			t.Errorf("KACL.AsString() = %q", acl.AsString())
		}
		acl.Delete()
	})
}

func TestKIOGuiFeatures(t *testing.T) {
	dir := t.TempDir()

	gokiotest.Run(t, func() {
		// KCoreUrlNavigator navigation & signal.
		nav := kiogui.NewKCoreUrlNavigatorWithUrl(fileURL(dir), nil)
		var changes []string
		nav.OnCurrentLocationUrlChanged(func() {
			changes = append(changes, nav.CurrentLocationUrl())
		})
		nav.SetCurrentLocationUrl("file:///tmp")
		if nav.CurrentLocationUrl() != "file:///tmp" {
			t.Errorf("KCoreUrlNavigator.CurrentLocationUrl() = %q, want file:///tmp", nav.CurrentLocationUrl())
		}
		if !nav.GoBack() {
			t.Error("KCoreUrlNavigator.GoBack() = false")
		}
		if nav.CurrentLocationUrl() != fileURL(dir) {
			t.Errorf("after GoBack = %q, want %q", nav.CurrentLocationUrl(), fileURL(dir))
		}
		if !nav.GoForward() {
			t.Error("KCoreUrlNavigator.GoForward() = false")
		}
		if len(changes) < 3 {
			t.Errorf("expected >= 3 navigation signals, got %d", len(changes))
		}
		nav.Delete()

		// KUriFilter in-out value and string parameters.
		uf := kiogui.KUriFilterSelf()
		data := kiogui.NewKUriFilterDataWithUrl(dir)
		ok, outData := uf.FilterUri(data)
		if outData == nil {
			t.Error("FilterUri returned nil KUriFilterData")
		} else {
			if ok && !strings.HasPrefix(outData.Uri(), "file://") {
				t.Errorf("FilterUri URI = %q, want file://*", outData.Uri())
			}
			outData.Delete()
		}
		data.Delete()

		_, filtered := uf.FilterUriUri(dir)
		if filtered == "" {
			t.Error("FilterUriUri returned empty string")
		}

		// CommandLauncherJob (KJob subclass without Q_OBJECT macro — exercises gokio_qobject_cast).
		cmd := kiogui.NewCommandLauncherJobWithExecutable("true", nil, nil)
		if strings.TrimSpace(cmd.Command()) != "true" {
			t.Errorf("CommandLauncherJob.Command() = %q, want true", cmd.Command())
		}
		casted := kiogui.CommandLauncherJobCast(cmd.Ptr())
		if casted != cmd {
			t.Error("CommandLauncherJobCast did not return same wrapper")
		}
		cmd.Delete()
	})
}

func TestKIOWidgetsAndFileWidgetsFeatures(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "item.txt"), []byte("hi"), 0o644); err != nil {
		t.Fatal(err)
	}

	gokiotest.Run(t, func() {
		// KDirModel + KDirLister ownership transfer & identity.
		model := kiowidgets.NewKDirModel(nil)
		lister := kiowidgets.NewKDirLister(nil)
		model.SetDirLister(lister)
		if got := model.DirLister(); got != lister {
			t.Errorf("KDirModel.DirLister() = %p, want %p", got, lister)
		}
		model.Delete()

		// KUrlComboBox URL list roundtrip.
		combo := kiowidgets.NewKUrlComboBoxWithMode(kiowidgets.KUrlComboBoxBoth, nil)
		combo.SetUrls([]string{"file:///tmp", fileURL(dir)})
		if urls := combo.Urls(); len(urls) < 2 {
			t.Errorf("KUrlComboBox.Urls() = %v, want >= 2 entries", urls)
		}
		combo.Delete()

		// KUrlCompletion.
		comp := kiowidgets.NewKUrlCompletion()
		comp.SetDir(fileURL(dir))
		if comp.Dir() != fileURL(dir) {
			t.Errorf("KUrlCompletion.Dir() = %q, want %q", comp.Dir(), fileURL(dir))
		}
		comp.Delete()

		// FileUndoManager singleton.
		undo := kiowidgets.FileUndoManagerSelf()
		if undo == nil {
			t.Error("FileUndoManagerSelf() returned nil")
		} else if undo.Ownership() != kcoreaddons.Borrowed {
			t.Errorf("FileUndoManagerSelf ownership = %v, want Borrowed", undo.Ownership())
		}

		// KDirSortFilterProxyModel.
		proxy := kiofilewidgets.NewKDirSortFilterProxyModel(nil)
		proxy.SetSortFoldersFirst(false)
		if proxy.SortFoldersFirst() {
			t.Error("SortFoldersFirst() = true after setting false")
		}
		proxy.SetSortFoldersFirst(true)
		if !proxy.SortFoldersFirst() {
			t.Error("SortFoldersFirst() = false after setting true")
		}
		proxy.Delete()

		// KFileFilterCombo ([]*KFileFilter in and out).
		ffc := kiofilewidgets.NewKFileFilterCombo(nil)
		f1 := kiocore.NewKFileFilterWithLabel("Text", []string{"*.txt"}, nil)
		f2 := kiocore.NewKFileFilterWithLabel("Go", []string{"*.go"}, nil)
		ffc.SetFilters([]*kiocore.KFileFilter{f1, f2})
		gotFilters := ffc.Filters()
		if len(gotFilters) != 2 {
			t.Errorf("KFileFilterCombo.Filters() len = %d, want 2", len(gotFilters))
		}
		for _, f := range gotFilters {
			f.Delete()
		}
		f1.Delete()
		f2.Delete()
		ffc.Delete()

		// KDirOperator.
		op := kiofilewidgets.NewKDirOperatorWithUrlName(fileURL(dir), nil)
		if op.Url() != fileURL(dir) && op.Url() != fileURL(dir)+"/" {
			t.Errorf("KDirOperator.Url() = %q, want %q", op.Url(), fileURL(dir))
		}
		op.Delete()

		// KFileWidget + KFileWidgetGetStartUrl (out-parameter).
		startUrl, recentClass := kiofilewidgets.KFileWidgetGetStartUrl(fileURL(dir))
		_ = recentClass
		if !strings.HasPrefix(startUrl, "file://") {
			t.Errorf("KFileWidgetGetStartUrl = %q, want file://*", startUrl)
		}
		fw := kiofilewidgets.NewKFileWidgetWithStartDir(fileURL(dir), nil)
		if fw.DirOperator() == nil {
			t.Error("KFileWidget.DirOperator() = nil")
		}
		if fw.LocationEdit() == nil {
			t.Error("KFileWidget.LocationEdit() = nil")
		}
		fw.Delete()
	})
}
