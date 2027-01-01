//go:build js && wasm && !nsgominiprogram && !nsgoharmony

package syslocale

import "syscall/js"

// System returns the browser's preferred language, a BCP 47 tag; "" outside a browser.
func System() string {
	navigator := js.Global().Get("navigator")
	if navigator.Type() != js.TypeObject {
		return ""
	}
	if language := navigator.Get("language"); language.Type() == js.TypeString {
		return language.String()
	}
	return ""
}
