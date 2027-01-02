//go:build linux && !android

package linux

import (
	"runtime"
	"sync"

	"github.com/ebitengine/purego"
)

var (
	gMainContextNew               func() uintptr
	gMainContextUnref             func(context uintptr)
	gMainContextPushThreadDefault func(context uintptr)
	gMainContextPopThreadDefault  func(context uintptr)

	bindMainContext = sync.OnceFunc(func() {
		purego.RegisterLibFunc(&gMainContextNew, glibLib, "g_main_context_new")
		purego.RegisterLibFunc(&gMainContextUnref, glibLib, "g_main_context_unref")
		purego.RegisterLibFunc(&gMainContextPushThreadDefault, glibLib, "g_main_context_push_thread_default")
		purego.RegisterLibFunc(&gMainContextPopThreadDefault, glibLib, "g_main_context_pop_thread_default")
	})
)

// withOwnMainContext runs fn on the calling goroutine, locked to its thread, with a GLib main context of its own as that thread's default: what fn starts calls back where fn iterates context.
//
// Code off the GTK thread that waits for GLib must do it here. GLib's global context, 0, is the GTK loop's: iterating it elsewhere runs GTK's callbacks on that thread, blocks for as long as the loop owns the context, and lets g_main_context_invoke call back at once on a thread GTK does not expect.
func withOwnMainContext(fn func(context uintptr)) {
	bindMainContext()
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	context := gMainContextNew()
	defer gMainContextUnref(context)
	gMainContextPushThreadDefault(context)
	defer gMainContextPopThreadDefault(context)
	fn(context)
}
