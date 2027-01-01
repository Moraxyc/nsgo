//go:build (android && !cgo) || (nsgoandroidhost && !android)

package android

// startBinderThreads has nothing to start: without cgo the backend calls no
// C, and the host runtime is a desktop process.
func startBinderThreads() {}
