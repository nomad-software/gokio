package gokio_test

import (
	"strings"
	"testing"
	"time"

	"github.com/nomad-software/gokio"
	"github.com/nomad-software/gokio/gokiotest"
	"github.com/nomad-software/gokio/kcoreaddons"
	"github.com/nomad-software/gokio/kiocore"
	"github.com/nomad-software/gokio/kiofilewidgets"
	"github.com/nomad-software/gokio/kiogui"
	"github.com/nomad-software/gokio/kiowidgets"
)

func expectPanic(t *testing.T, label, substr string, fn func()) {
	t.Helper()
	var got any
	func() {
		defer func() { got = recover() }()
		fn()
	}()
	if got == nil {
		t.Errorf("%s: expected panic, got none", label)
		return
	}
	if substr != "" {
		msg := ""
		switch v := got.(type) {
		case string:
			msg = v
		case error:
			msg = v.Error()
		}
		if !strings.Contains(strings.ToLower(msg), strings.ToLower(substr)) {
			t.Errorf("%s: panic %q does not contain %q", label, msg, substr)
		}
	}
}

func TestThreadGuardAndDispatch(t *testing.T) {
	if gokio.IsGUIThread() {
		t.Error("test goroutine should not be the GUI thread")
	}

	// Calling a KIO constructor off the GUI thread must panic cleanly.
	expectPanic(t, "off-thread NewKCoreDirLister", "thread", func() {
		_ = kiocore.NewKCoreDirLister(nil)
	})

	// PostSync executes on the GUI thread.
	onGUI := false
	gokio.PostSync(func() {
		onGUI = gokio.IsGUIThread()
	})
	if !onGUI {
		t.Error("PostSync callback did not run on GUI thread")
	}

	// PostSync catches panics on the GUI thread and re-raises PostSyncPanic
	// on the caller goroutine without crashing Qt.
	var caught any
	func() {
		defer func() { caught = recover() }()
		gokio.PostSync(func() {
			panic("boom from PostSync")
		})
	}()
	psp, ok := caught.(*gokio.PostSyncPanic)
	if !ok {
		t.Fatalf("expected *PostSyncPanic, got %T (%v)", caught, caught)
	}
	if psp.Value != "boom from PostSync" {
		t.Errorf("PostSyncPanic.Value = %v, want boom from PostSync", psp.Value)
	}

	// Post executes asynchronously on the GUI thread.
	ch := make(chan bool, 1)
	gokio.Post(func() {
		ch <- gokio.IsGUIThread()
	})
	select {
	case ok := <-ch:
		if !ok {
			t.Error("Post callback did not run on GUI thread")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Post callback timed out")
	}
}

func TestOwnershipInvariantsAndSafetyRules(t *testing.T) {
	gokiotest.Run(t, func() {
		// 1. Delete on a Borrowed singleton must panic.
		uf := kiogui.KUriFilterSelf()
		if uf.Ownership() != kcoreaddons.Borrowed {
			t.Errorf("KUriFilterSelf ownership = %v, want Borrowed", uf.Ownership())
		}
		expectPanic(t, "Delete Borrowed KUriFilter", "borrowed", func() {
			uf.Delete()
		})

		undo := kiowidgets.FileUndoManagerSelf()
		expectPanic(t, "Delete Borrowed FileUndoManager", "borrowed", func() {
			undo.Delete()
		})

		// 2. Delete is idempotent on Owned objects.
		item := kiocore.NewKFileItem()
		item.Delete()
		item.Delete()
		if item.Alive() || item.Ownership() != kcoreaddons.Dead {
			t.Errorf("after double Delete: alive=%v own=%v", item.Alive(), item.Ownership())
		}

		// 3. Parenting via raw unsafe.Pointer marks child Parented, and deleting
		// parent destroys child and marks its wrapper Dead.
		parent := kiowidgets.NewKUrlRequester(nil)
		child := kiowidgets.NewKUrlRequester(parent.Ptr())
		if child.Ownership() != kcoreaddons.Parented {
			t.Errorf("child ownership = %v, want Parented", child.Ownership())
		}
		parent.Delete()
		if child.Alive() {
			t.Error("child still Alive after parent.Delete()")
		}
		if child.Ownership() != kcoreaddons.Dead {
			t.Errorf("child ownership after parent.Delete() = %v, want Dead", child.Ownership())
		}
		expectPanic(t, "use child after parent.Delete()", "destroyed", func() {
			_ = child.Url()
		})

		// 4. Rule 5: Deleting a QObject inside its own signal handler must panic.
		req := kiowidgets.NewKUrlRequester(nil)
		panickedInSlot := false
		req.OnTextChanged(func(_ string) {
			defer func() {
				if r := recover(); r != nil {
					panickedInSlot = true
				}
			}()
			req.Delete()
		})
		req.SetUrl("file:///tmp")
		if !panickedInSlot {
			t.Error("expected panic when calling req.Delete() inside req's own signal handler")
		}
		if !req.Alive() {
			t.Error("req should still be alive after rejected self-delete inside handler")
		}
		req.Delete()

		// 5. Signal Disconnect stops further invocations.
		req2 := kiowidgets.NewKUrlRequester(nil)
		hits := 0
		conn := req2.OnTextChanged(func(_ string) { hits++ })
		req2.SetUrl("file:///tmp/a")
		if hits == 0 {
			t.Error("signal did not fire before Disconnect")
		}
		before := hits
		conn.Disconnect()
		req2.SetUrl("file:///tmp/b")
		if hits != before {
			t.Errorf("signal fired after Disconnect (before=%d, after=%d)", before, hits)
		}
		req2.Delete()
	})
}

func TestKeptReferenceAcrossGC(t *testing.T) {
	// KUrlNavigator takes KFilePlacesModel* as a non-owning kept reference.
	// Dropping Go's direct reference to places and running GC must NOT free places
	// while nav is still alive.
	var nav *kiofilewidgets.KUrlNavigator
	var placesPtr uintptr
	gokiotest.Run(t, func() {
		places := kiofilewidgets.NewKFilePlacesModel(nil)
		placesPtr = uintptr(places.Ptr())
		nav = kiofilewidgets.NewKUrlNavigatorWithKFilePlacesModel(places, "file:///tmp", nil)
	})
	_ = placesPtr

	gokiotest.CollectGarbage()

	gokiotest.Run(t, func() {
		if !nav.Alive() {
			t.Fatal("nav died across GC")
		}
		if got := nav.LocationUrl(); got != "file:///tmp" {
			t.Errorf("nav.LocationUrl() after GC = %q, want file:///tmp", got)
		}
		nav.Delete()
	})
}
