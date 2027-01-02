//go:build js && wasm

package web

import (
	"slices"
	"syscall/js"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestLocalStorageReportsStorageEvents(t *testing.T) {
	g := js.Global()
	if g.Get("StorageEvent").IsUndefined() {
		t.Skip("needs a browser")
	}
	area, session := g.Get("localStorage"), g.Get("sessionStorage")
	const id = "dev.example.tabs"
	b := newLocalStorage(id)
	if err := b.WriteErr(driver.StorageChange{Op: driver.StorageSet, Key: "k", Value: "mine"}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { area.Call("removeItem", "nsgo:"+id+":k") })
	reports := [][]string{}
	b.Watch(func(keys ...string) { reports = append(reports, slices.Clone(keys)) })
	t.Cleanup(b.close)
	event := func(key any, value any, area js.Value) {
		g.Call("dispatchEvent", g.Get("StorageEvent").New("storage", map[string]any{"key": key, "newValue": value, "storageArea": area}))
	}
	expect := func(what string, want ...[]string) {
		t.Helper()
		if !slices.EqualFunc(reports, want, slices.Equal) {
			t.Fatalf("%s: reports = %q, want %q", what, reports, want)
		}
		reports = nil
	}

	event("nsgo:"+id+":k", "theirs", area)
	expect("another tab's write", []string{"k"})
	// The event is older than this tab's write, whose value is kept.
	if v, ok, err := b.Read("k"); v != "mine" || !ok || err != nil {
		t.Fatalf("k = %q, %v, %v", v, ok, err)
	}
	event("nsgo:"+id+":\x00part\x00k", nil, area)
	expect("a partition's removal", []string{"\x00part\x00k"})
	event(nil, nil, area)
	expect("a cleared storage", nil)

	event("nsgo:"+id+".other:k", "v", area)
	event("k", "v", area)
	expect("other apps' keys")
	event("nsgo:"+id+":k", "v", session)
	event(nil, nil, session)
	expect("sessionStorage")

	page := func(persisted bool) {
		g.Call("dispatchEvent", g.Get("PageTransitionEvent").New("pageshow", map[string]any{"persisted": persisted}))
	}
	page(false)
	expect("a page first shown")
	page(true)
	expect("a page back from the cache", nil)

	b.close()
	event("nsgo:"+id+":k", "v", area)
	expect("a closed storage")
	b.Watch(func(...string) { t.Error("a closed storage reported") })
	event("nsgo:"+id+":k", "v", area)
}
