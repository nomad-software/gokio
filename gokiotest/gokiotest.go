// Package gokiotest runs tests of gokio bindings on a headless Qt event loop on
// the main thread. Production programs using gokio get their QApplication from
// their Qt binding (e.g. Qute) and call gokio.Attach().
package gokiotest

// #cgo pkg-config: Qt6Core Qt6Gui Qt6Widgets
// #cgo CXXFLAGS: -std=c++17 -fPIC -O1 -g0
// #include <stdlib.h>
// #include "testapp.h"
import "C"

import (
	"fmt"
	"os"
	"runtime"
	"runtime/debug"
	"testing"
	"time"
	"unsafe"

	"github.com/nomad-software/gokio"
	rt "github.com/nomad-software/gokio/internal/rt"
)

// TestMain runs a package's tests with a headless QApplication on the main
// thread. QT_QPA_PLATFORM defaults to offscreen, so tests need no display.
func TestMain(m *testing.M) {
	if os.Getenv("QT_QPA_PLATFORM") == "" {
		os.Setenv("QT_QPA_PLATFORM", "offscreen")
	}
	if os.Getenv("GOKIOTEST_USE_DBUS") == "" {
		os.Setenv("DBUS_SESSION_BUS_ADDRESS", "")
	}
	if tmp, err := os.MkdirTemp("", "gokiotest-xdg-*"); err == nil {
		defer os.RemoveAll(tmp)
		os.Setenv("XDG_DATA_HOME", tmp)
		os.Setenv("XDG_CONFIG_HOME", tmp)
		os.Setenv("XDG_CACHE_HOME", tmp)
	}
	done := make(chan int, 1)
	rt.AfterRescue = func() { os.Exit(<-done) }
	if !rt.AppExists() {
		createApp(os.Args)
	}
	gokio.Attach()
	C.gokiotest_app_set_quit_on_last_window_closed(false)
	go func() {
		code := m.Run()
		done <- code
		gokio.Post(func() { C.gokiotest_app_exit(C.int(code)) })
	}()
	C.gokiotest_app_exec()
	gokio.Detach()
	os.Exit(<-done)
}

func createApp(args []string) {
	if len(args) == 0 {
		args = []string{"gokiotest"}
	}
	cargs := make([]*C.char, len(args))
	for i, a := range args {
		cargs[i] = C.CString(a)
	}
	C.gokiotest_app_create(C.int(len(cargs)), &cargs[0])
	for _, p := range cargs {
		C.free(unsafe.Pointer(p))
	}
}

// Run executes f on the GUI thread and waits. A panic in f or in any handler
// triggered by f fails t cleanly instead of crashing the test binary.
func Run(t testing.TB, f func()) {
	t.Helper()
	var failure string
	exited := rt.PostSyncExit(func() {
		stop := rt.CapturePanics()
		defer func() {
			cp := stop()
			if p := recover(); p != nil {
				failure = fmt.Sprint(p)
				if _, ok := p.(runtime.Error); ok {
					failure += "\n" + string(debug.Stack())
				}
			}
			if cp != nil {
				if failure != "" {
					failure += "\n"
				}
				failure += cp.String()
			}
		}()
		f()
	})
	if failure != "" {
		t.Fatal(failure)
	}
	if exited {
		if t.Skipped() && !t.Failed() {
			t.SkipNow()
		}
		if !t.Failed() {
			t.Error("gokiotest.Run: the function called runtime.Goexit")
		}
		t.FailNow()
	}
}

// ProcessEvents processes pending Qt events on the GUI thread and re-raises any
// captured handler panic.
func ProcessEvents() {
	rt.GUIOnly("gokiotest.ProcessEvents")
	C.gokiotest_app_process_events()
	rt.RethrowCallbackPanic()
}

// CollectGarbage runs the GC until queued cleanups have been handed to the
// GUI thread, then lets the GUI thread free them. Call it outside Run.
func CollectGarbage() {
	if rt.IsGUIThread() {
		panic("gokiotest.CollectGarbage: call it outside Run, so the GUI thread can free objects")
	}
	for i := 0; i < 4; i++ {
		runtime.GC()
		time.Sleep(5 * time.Millisecond)
		gokio.PostSync(func() { rt.Drain() })
	}
}

// Freed returns how many objects GC cleanups have freed so far.
func Freed() int64 { return rt.Drained.Load() }

// WaitFor processes Qt events until cond returns true or timeout elapses.
// Must be called on the GUI thread (inside Run).
func WaitFor(cond func() bool, timeout time.Duration) bool {
	rt.GUIOnly("gokiotest.WaitFor")
	deadline := time.Now().Add(timeout)
	for {
		if cond() {
			return true
		}
		ProcessEvents()
		if cond() {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(5 * time.Millisecond)
	}
}
