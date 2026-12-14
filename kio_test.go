package gokio_test

import (
	"bytes"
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

func TestMain(m *testing.M) { gokiotest.TestMain(m) }

func fileURL(p string) string { return "file://" + p }

func TestStatJobAndKFileItem(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "hello.txt")
	want := []byte("hello from gokio")
	if err := os.WriteFile(path, want, 0o644); err != nil {
		t.Fatal(err)
	}

	gokiotest.Run(t, func() {
		job := kiocore.StatFull(fileURL(path), kiocore.HideProgressInfo)
		if job.Ownership() != kcoreaddons.Parented {
			t.Errorf("StatJob ownership = %v, want Parented", job.Ownership())
		}

		done := false
		var jobErr int
		var errStr string
		var entry *kiocore.UDSEntry
		job.OnResult(func(j *kcoreaddons.KJob) {
			done = true
			jobErr = j.Error()
			errStr = j.ErrorString()
			entry = job.StatResult()
		})

		if !gokiotest.WaitFor(func() bool { return done }, 5*time.Second) {
			t.Error("StatJob timed out")
			return
		}
		if jobErr != 0 {
			t.Errorf("StatJob error %d: %s", jobErr, errStr)
			return
		}
		if entry == nil {
			t.Error("StatResult returned nil")
			return
		}
		if got := entry.StringValue(uint(kiocore.UDSEntryUDS_NAME)); got != "hello.txt" {
			t.Errorf("UDS_NAME = %q, want hello.txt", got)
		}
		if got := entry.NumberValue(uint(kiocore.UDSEntryUDS_SIZE)); got != int64(len(want)) {
			t.Errorf("UDS_SIZE = %d, want %d", got, len(want))
		}

		item := kiocore.NewKFileItemWithUDSEntry(entry, fileURL(path))
		if !item.IsFile() {
			t.Error("KFileItem.IsFile() = false, want true")
		}
		if item.Size() != uint64(len(want)) {
			t.Errorf("KFileItem.Size() = %d, want %d", item.Size(), len(want))
		}
		if item.Name() != "hello.txt" {
			t.Errorf("KFileItem.Name() = %q, want hello.txt", item.Name())
		}
		localURL, isLocal := item.MostLocalUrlFull()
		if !isLocal || !strings.HasSuffix(localURL, "/hello.txt") {
			t.Errorf("MostLocalUrlFull() = (%q, %v), want local hello.txt", localURL, isLocal)
		}
		item.Delete()
		entry.Delete()

		// Auto-delete KIO job becomes Dead once event loop drains deleteLater.
		if !gokiotest.WaitFor(func() bool { return !job.Alive() }, 2*time.Second) {
			t.Error("auto-delete StatJob still alive after finishing")
		}
		if job.Ownership() != kcoreaddons.Dead {
			t.Errorf("finished StatJob ownership = %v, want Dead", job.Ownership())
		}
	})
}

func TestListDirJob(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"alpha.txt", "beta.txt", "gamma.txt"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(name), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	gokiotest.Run(t, func() {
		job := kiocore.ListDirFull(fileURL(dir), kiocore.HideProgressInfo, 0)
		found := map[string]bool{}
		done := false
		var jobErr int

		job.OnEntries(func(_ *kiocore.Job, list []*kiocore.UDSEntry) {
			for _, e := range list {
				found[e.StringValue(uint(kiocore.UDSEntryUDS_NAME))] = true
			}
		})
		job.OnResult(func(j *kcoreaddons.KJob) {
			jobErr = j.Error()
			done = true
		})

		if !gokiotest.WaitFor(func() bool { return done }, 5*time.Second) {
			t.Error("ListDir job timed out")
			return
		}
		if jobErr != 0 {
			t.Errorf("ListDir error = %d", jobErr)
			return
		}
		for _, want := range []string{"alpha.txt", "beta.txt", "gamma.txt"} {
			if !found[want] {
				t.Errorf("ListDir missing %q (got %v)", want, found)
			}
		}
	})
}

func TestStoredPutAndGet(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "payload.bin")
	payload := []byte("gokio stored put/get roundtrip \x00\x01\x02\xff")

	gokiotest.Run(t, func() {
		putJob := kiocore.StoredPutFull(payload, fileURL(target), -1, kiocore.HideProgressInfo|kiocore.Overwrite)
		putDone := false
		var putErr int
		putJob.OnResult(func(j *kcoreaddons.KJob) {
			putErr = j.Error()
			putDone = true
		})
		if !gokiotest.WaitFor(func() bool { return putDone }, 5*time.Second) {
			t.Error("StoredPut timed out")
			return
		}
		if putErr != 0 {
			t.Errorf("StoredPut failed with error %d", putErr)
			return
		}

		getJob := kiocore.StoredGetFull(fileURL(target), kiocore.Reload, kiocore.HideProgressInfo)
		getDone := false
		var getErr int
		var got []byte
		getJob.OnResult(func(j *kcoreaddons.KJob) {
			getErr = j.Error()
			got = getJob.Data()
			getDone = true
		})
		if !gokiotest.WaitFor(func() bool { return getDone }, 5*time.Second) {
			t.Error("StoredGet timed out")
			return
		}
		if getErr != 0 {
			t.Errorf("StoredGet failed with error %d", getErr)
			return
		}
		if !bytes.Equal(got, payload) {
			t.Errorf("StoredGet data = %q, want %q", got, payload)
		}
	})
}

func TestMkdirCopyMoveDelete(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, "sub")
	src := filepath.Join(dir, "src.txt")
	copied := filepath.Join(sub, "copied.txt")
	moved := filepath.Join(sub, "moved.txt")
	if err := os.WriteFile(src, []byte("data"), 0o644); err != nil {
		t.Fatal(err)
	}

	gokiotest.Run(t, func() {
		runJob := func(name string, j kcoreaddons.KJobLike) bool {
			done := false
			var code int
			j.AsKJob().OnResult(func(k *kcoreaddons.KJob) {
				code = k.Error()
				done = true
			})
			if !gokiotest.WaitFor(func() bool { return done }, 5*time.Second) {
				t.Errorf("%s timed out", name)
				return false
			}
			if code != 0 {
				t.Errorf("%s failed with error %d", name, code)
				return false
			}
			return true
		}

		if !runJob("Mkdir", kiocore.Mkdir(fileURL(sub))) {
			return
		}
		if !runJob("CopyAs", kiocore.CopyAsFull(fileURL(src), fileURL(copied), kiocore.HideProgressInfo)) {
			return
		}
		if _, err := os.Stat(copied); err != nil {
			t.Errorf("copied file missing: %v", err)
			return
		}
		if !runJob("MoveAs", kiocore.MoveAsFull(fileURL(copied), fileURL(moved), kiocore.HideProgressInfo)) {
			return
		}
		if _, err := os.Stat(moved); err != nil {
			t.Errorf("moved file missing: %v", err)
			return
		}
		if !runJob("Del", kiocore.DelSrcFull(fileURL(moved), kiocore.HideProgressInfo)) {
			return
		}
		if _, err := os.Stat(moved); !os.IsNotExist(err) {
			t.Errorf("deleted file still exists")
		}
	})
}

func TestUtilityFunctionsAndProtocols(t *testing.T) {
	gokiotest.Run(t, func() {
		if got := kiocore.ConvertSize(1024); got == "" {
			t.Error("ConvertSize(1024) returned empty string")
		}
		enc := kiocore.EncodeFileName("foo/bar")
		if enc != "foo\u2044bar" {
			t.Errorf("EncodeFileName(foo/bar) = %q, want foo\\u2044bar", enc)
		}
		if dec := kiocore.DecodeFileName("hello"); dec != "hello" {
			t.Errorf("DecodeFileName(hello) = %q, want hello", dec)
		}
		if up := kiocore.UpUrl("file:///a/b/c"); up != "file:///a/b/" {
			t.Errorf("UpUrl = %q, want file:///a/b/", up)
		}
		protos := kiocore.KProtocolInfoProtocols()
		if len(protos) == 0 {
			t.Error("KProtocolInfoProtocols() returned empty list")
		}
		if !kiocore.KProtocolInfoIsKnownProtocolProtocol("file") {
			t.Error("KProtocolInfoIsKnownProtocolProtocol(file) = false")
		}

		// Value classes & out-parameters
		acl := kiocore.NewKACL()
		_, exists := acl.MaskPermissions()
		if exists {
			t.Error("empty KACL MaskPermissions exists = true, want false")
		}
		acl.Delete()

		ff := kiocore.NewKFileFilter()
		if !ff.IsEmpty() {
			t.Error("default KFileFilter should be empty")
		}
		ff.Delete()

		// KIOGui KUriFilter
		uf := kiogui.KUriFilterSelf()
		if uf == nil {
			t.Error("KUriFilterSelf() returned nil")
		}
	})
}

func TestWidgetsAndFileWidgets(t *testing.T) {
	gokiotest.Run(t, func() {
		req := kiowidgets.NewKUrlRequester(nil)
		if req.Ownership() != kcoreaddons.Owned {
			t.Errorf("KUrlRequester ownership = %v, want Owned", req.Ownership())
		}
		var changed string
		req.OnTextChanged(func(s string) { changed = s })
		req.SetUrl("file:///tmp")
		if got := req.Url(); got != "file:///tmp" {
			t.Errorf("KUrlRequester.Url() = %q, want file:///tmp", got)
		}
		if changed == "" {
			t.Error("KUrlRequester OnTextChanged did not fire")
		}
		// KUrlRequesterCast from raw unsafe.Pointer (e.g. from external Qt binding)
		casted := kiowidgets.KUrlRequesterCast(req.Ptr())
		if casted != req {
			t.Error("KUrlRequesterCast did not return same wrapper")
		}
		req.Delete()
		if req.Alive() {
			t.Error("KUrlRequester alive after Delete")
		}

		// KFilePlacesModel + KUrlNavigator (kept-reference rule)
		places := kiofilewidgets.NewKFilePlacesModel(nil)
		nav := kiofilewidgets.NewKUrlNavigatorWithKFilePlacesModel(places, "file:///tmp", nil)
		if got := nav.LocationUrl(); got != "file:///tmp" {
			t.Errorf("KUrlNavigator.LocationUrl() = %q, want file:///tmp", got)
		}
		nav.Delete()
		places.Delete()
	})
}

func TestDeadHandleAndGC(t *testing.T) {
	var deadItem *kiocore.KFileItem
	gokiotest.Run(t, func() {
		deadItem = kiocore.NewKFileItem()
		deadItem.Delete()
		if deadItem.Alive() {
			t.Error("KFileItem alive after Delete")
		}
		defer func() {
			r := recover()
			if r == nil {
				t.Error("expected panic on dead handle call")
			}
		}()
		_ = deadItem.Url()
	})

	// Verify GC frees unreachable Owned objects on the GUI thread.
	before := gokiotest.Freed()
	gokiotest.Run(t, func() {
		for i := 0; i < 20; i++ {
			_ = kiocore.NewUDSEntry()
			_ = kiocore.NewKCoreDirLister(nil)
		}
	})
	gokiotest.CollectGarbage()
	if gokiotest.Freed() <= before {
		t.Errorf("GC did not free unreachable objects (before=%d, after=%d)", before, gokiotest.Freed())
	}
}

type customDirLister struct {
	kiocore.KCoreDirListerBase
	started int
}

func (c *customDirLister) JobStarted(job *kiocore.ListJob) {
	c.started++
	c.Super().JobStarted(job)
}

func TestSubclassAndOverride(t *testing.T) {
	dir1 := t.TempDir()
	dir2 := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir1, "one.txt"), []byte("1"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir2, "two.txt"), []byte("2"), 0o644); err != nil {
		t.Fatal(err)
	}

	gokiotest.Run(t, func() {
		sub := &customDirLister{}
		lister := kiocore.NewKCoreDirListerWith(sub, nil)
		if lister.GoValue() != sub {
			t.Error("GoValue() did not return customDirLister")
		}
		done := false
		lister.OnCompleted(func() { done = true })
		lister.OpenUrl(fileURL(dir1))
		if !gokiotest.WaitFor(func() bool { return done }, 5*time.Second) {
			t.Error("KCoreDirLister subclass OpenUrl timed out")
		}
		if sub.started == 0 {
			t.Error("subclass JobStarted virtual override was not dispatched")
		}
		lister.Delete()

		// Per-object override on a plain gokio constructor
		plain := kiocore.NewKCoreDirLister(nil)
		called := false
		plain.OverrideJobStarted(func(super func(*kiocore.ListJob), j *kiocore.ListJob) {
			called = true
			super(j)
		})
		done2 := false
		plain.OnCompleted(func() { done2 = true })
		plain.OpenUrl(fileURL(dir2))
		if !gokiotest.WaitFor(func() bool { return done2 }, 5*time.Second) {
			t.Error("plain KCoreDirLister OpenUrl timed out")
		}
		if !called {
			t.Error("per-object OverrideJobStarted did not run")
		}
		plain.Delete()
	})
}
