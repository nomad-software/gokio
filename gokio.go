// Package gokio provides KDE Frameworks 6 KIO bindings for Go with automatic
// ownership tracking, GC cleanup on the Qt GUI thread, and standalone C11/Lumen
// binding generation.
//
// gokio has zero dependency on any Qt binding library and binds no Qt types.
// Your application (for example, using Qute) owns QApplication and the Qt event
// loop; Qt object pointers (QObject*, QWidget*, QAction*, QMenu*, etc.) cross
// the gokio boundary as unsafe.Pointer.
//
// All KIO calls must run on the Qt GUI thread. From other goroutines use Post
// or PostSync.
package gokio

import (
	rt "github.com/nomad-software/gokio/internal/rt"
)

// Attach registers gokio's runtime hooks (event filter for reparenting and
// visibility pinning, and queued GC cleanup draining) with the already-running
// QCoreApplication/QApplication owned by the host (e.g. Qute).
//
// Call Attach once on the GUI thread after your Qt application has been created
// (it is idempotent).
func Attach() {
	if !rt.IsGUIThread() {
		panic("gokio.Attach: must be called on the Qt GUI thread")
	}
	rt.AppStarted()
}

// Detach marks the Qt event loop as exited so gokio drops any remaining queued
// GC cleanups instead of deleting objects after the host application is gone.
func Detach() { rt.AppExited() }

// Post queues f to run on the Qt GUI thread and returns immediately. Safe from
// any goroutine.
func Post(f func()) { rt.Post(f) }

// PostSync runs f on the Qt GUI thread and waits for it to finish. On the GUI
// thread it calls f directly.
func PostSync(f func()) { rt.PostSync(f) }

// PostSyncPanic is re-raised when PostSync's function panics off the GUI thread.
type PostSyncPanic = rt.PostSyncPanic

// CallbackPanic is a panic recovered from a Go handler called by Qt/KIO.
type CallbackPanic = rt.CallbackPanic

// IsGUIThread reports whether the caller runs on the Qt GUI thread.
func IsGUIThread() bool { return rt.IsGUIThread() }
