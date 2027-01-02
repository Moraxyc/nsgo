//go:build darwin && !ios

package macos

import (
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"

	"github.com/nsgo-dev/nsgo/internal/platform/apple"
)

// systemHotKey is one of macOS's system shortcuts (System Settings >
// Keyboard > Keyboard Shortcuts), with the Carbon key code and modifier
// mask CopySymbolicHotKeys reports.
type systemHotKey struct {
	keyCode, modifiers uint32
	enabled            bool
	hasKey             bool
}

var symbolicHotKeys struct {
	once                  sync.Once
	ready                 bool
	copyHotKeys           func(out *uintptr) int32
	arrayGetCount         func(array uintptr) int
	arrayGetValueAtIndex  func(array uintptr, index int) uintptr
	dictGetValue          func(dict, key uintptr) uintptr
	getTypeID             func(value uintptr) uintptr
	arrayGetTypeID        func() uintptr
	dictGetTypeID         func() uintptr
	booleanGetTypeID      func() uintptr
	booleanGetValue       func(value uintptr) bool
	numberGetTypeID       func() uintptr
	numberGetValue        func(number uintptr, kind int, out unsafe.Pointer) bool
	keyCode, keyModifiers uintptr
	keyEnabled            uintptr
}

// loadSymbolicHotKeys loads Carbon's CopySymbolicHotKeys and the
// CoreFoundation functions that read its array, once; it reports whether
// they are there.
func loadSymbolicHotKeys() bool {
	symbolicHotKeys.once.Do(func() {
		cf, err := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_LAZY)
		if err != nil {
			return
		}
		carbonLib, err := purego.Dlopen("/System/Library/Frameworks/Carbon.framework/Carbon", purego.RTLD_LAZY)
		if err != nil {
			return
		}
		bind := func(fn any, lib uintptr, name string) bool {
			sym, err := purego.Dlsym(lib, name)
			if err != nil || sym == 0 {
				return false
			}
			purego.RegisterFunc(fn, sym)
			return true
		}
		if !bind(&symbolicHotKeys.copyHotKeys, carbonLib, "CopySymbolicHotKeys") ||
			!bind(&symbolicHotKeys.arrayGetCount, cf, "CFArrayGetCount") ||
			!bind(&symbolicHotKeys.arrayGetValueAtIndex, cf, "CFArrayGetValueAtIndex") ||
			!bind(&symbolicHotKeys.dictGetValue, cf, "CFDictionaryGetValue") ||
			!bind(&symbolicHotKeys.getTypeID, cf, "CFGetTypeID") ||
			!bind(&symbolicHotKeys.arrayGetTypeID, cf, "CFArrayGetTypeID") ||
			!bind(&symbolicHotKeys.dictGetTypeID, cf, "CFDictionaryGetTypeID") ||
			!bind(&symbolicHotKeys.booleanGetTypeID, cf, "CFBooleanGetTypeID") ||
			!bind(&symbolicHotKeys.booleanGetValue, cf, "CFBooleanGetValue") ||
			!bind(&symbolicHotKeys.numberGetTypeID, cf, "CFNumberGetTypeID") ||
			!bind(&symbolicHotKeys.numberGetValue, cf, "CFNumberGetValue") {
			return
		}
		symbolicHotKeys.keyCode = apple.CFString("kHISymbolicHotKeyCode")
		symbolicHotKeys.keyModifiers = apple.CFString("kHISymbolicHotKeyModifiers")
		symbolicHotKeys.keyEnabled = apple.CFString("kHISymbolicHotKeyEnabled")
		symbolicHotKeys.ready = symbolicHotKeys.keyCode != 0 && symbolicHotKeys.keyModifiers != 0 && symbolicHotKeys.keyEnabled != 0
	})
	return symbolicHotKeys.ready
}

// systemHotKeys copies macOS's system shortcuts, or returns nil when the
// list cannot be read.
func systemHotKeys() []systemHotKey {
	if !loadSymbolicHotKeys() {
		return nil
	}
	var array uintptr
	if status := symbolicHotKeys.copyHotKeys(&array); status != 0 || array == 0 {
		apple.Release(array)
		return nil
	}
	defer apple.Release(array)
	return parseSystemHotKeys(array)
}

// parseSystemHotKeys reads the symbolic hot keys in array, an array of
// dictionaries each with a key code, modifier mask and enabled flag. An
// entry missing its key, modifiers or enabled flag has no key to match
// and is not enabled.
func parseSystemHotKeys(array uintptr) []systemHotKey {
	if array == 0 || !loadSymbolicHotKeys() || symbolicHotKeys.getTypeID(array) != symbolicHotKeys.arrayGetTypeID() {
		return nil
	}
	n := symbolicHotKeys.arrayGetCount(array)
	entries := make([]systemHotKey, 0, n)
	for i := range n {
		var entry systemHotKey
		dict := symbolicHotKeys.arrayGetValueAtIndex(array, i)
		if dict != 0 && symbolicHotKeys.getTypeID(dict) == symbolicHotKeys.dictGetTypeID() {
			code, codeOK := symbolicHotKeyNumber(symbolicHotKeys.dictGetValue(dict, symbolicHotKeys.keyCode))
			mods, modsOK := symbolicHotKeyNumber(symbolicHotKeys.dictGetValue(dict, symbolicHotKeys.keyModifiers))
			if codeOK && modsOK {
				entry.keyCode, entry.modifiers, entry.hasKey = code, mods, true
			}
			entry.enabled = symbolicHotKeyEnabled(symbolicHotKeys.dictGetValue(dict, symbolicHotKeys.keyEnabled))
		}
		entries = append(entries, entry)
	}
	return entries
}

// symbolicHotKeyNumber reads a CFNumber as the unsigned 32-bit key code or
// modifier mask it holds, accepting SInt64 and SInt32 CFNumbers.
func symbolicHotKeyNumber(value uintptr) (uint32, bool) {
	if value == 0 || symbolicHotKeys.getTypeID(value) != symbolicHotKeys.numberGetTypeID() {
		return 0, false
	}
	const (
		sint32Type = 3 // kCFNumberSInt32Type
		sint64Type = 4 // kCFNumberSInt64Type
	)
	var n64 int64
	if symbolicHotKeys.numberGetValue(value, sint64Type, unsafe.Pointer(&n64)) {
		if n64 < 0 || n64 > 0xffffffff {
			return 0, false
		}
		return uint32(n64), true
	}
	var n32 int32
	if symbolicHotKeys.numberGetValue(value, sint32Type, unsafe.Pointer(&n32)) {
		if n32 < 0 {
			return 0, false
		}
		return uint32(n32), true
	}
	return 0, false
}

// symbolicHotKeyEnabled reads an entry's enabled flag, which may be a
// CFBoolean or a CFNumber.
func symbolicHotKeyEnabled(value uintptr) bool {
	if value == 0 {
		return false
	}
	switch symbolicHotKeys.getTypeID(value) {
	case symbolicHotKeys.booleanGetTypeID():
		return symbolicHotKeys.booleanGetValue(value)
	case symbolicHotKeys.numberGetTypeID():
		n, ok := symbolicHotKeyNumber(value)
		return ok && n != 0
	}
	return false
}

// systemHotKeyTaken reports whether the enabled entries include the
// combination code and mods.
func systemHotKeyTaken(entries []systemHotKey, code, mods uint32) bool {
	for _, entry := range entries {
		if entry.hasKey && entry.enabled && entry.keyCode == code && entry.modifiers == mods {
			return true
		}
	}
	return false
}
