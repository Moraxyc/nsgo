//go:build js && !nsgominiprogram && !nsgoharmony

package library

import (
	"embed"
	"errors"
	"io/fs"
)

// wasmFiles holds the library when the nsgo tool built the app. Its pattern also matches a .gitkeep, so that the plain go command compiles this package without the library.
//
//go:embed lib/js-wasm/*
var wasmFiles embed.FS

const wasmPath = "lib/js-wasm/ghostty-vt.wasm"

// Find returns the embedded browser module's identity; it needs no file system.
func Find() (string, error) {
	f, _, err := Wasm()
	if err != nil {
		return "", err
	}
	return "embedded:ghostty-vt.wasm", f.Close()
}

// Wasm opens the pinned WebAssembly library, used by the browser VT binding, and returns its size.
func Wasm() (fs.File, int, error) {
	f, err := wasmFiles.Open(wasmPath)
	if err != nil {
		return nil, 0, errors.New("terminal: this build carries no ghostty-vt.wasm: build it with the nsgo tool")
	}
	info, err := f.Stat()
	if err != nil {
		return nil, 0, err
	}
	return f, int(info.Size()), nil
}
