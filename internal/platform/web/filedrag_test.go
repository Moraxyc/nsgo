//go:build js && wasm

package web

import (
	"slices"
	"strings"
	"syscall/js"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
)

func TestDownloadURL(t *testing.T) {
	old, names := resourceBase, resourceNames
	resourceBase, resourceNames = "/app/", map[string]string{"img/a b.png": "a-123.png"}
	t.Cleanup(func() { resourceBase, resourceNames = old, names })
	const base = "https://nsgo.dev/docs/page"
	for raw, want := range map[string]string{
		"https://cdn.dev/x/take%201.mov?t=1":     "video/quicktime:take 1.mov:https://cdn.dev/x/take%201.mov?t=1",
		"../files/notes.txt":                     "text/plain:notes.txt:https://nsgo.dev/files/notes.txt",
		"asset:img/a b.png":                      "image/png:a b.png:https://nsgo.dev/app/a-123.png",
		"blob:https://nsgo.dev/1-2#a%3Ab%2F.txt": "text/plain:a_b_.txt:blob:https://nsgo.dev/1-2",
		"https://nsgo.dev":                       "application/octet-stream:download:https://nsgo.dev",
	} {
		got := downloadURL(raw, base)
		// A type may carry its charset.
		mime, rest, _ := strings.Cut(got, ":")
		mime, _, _ = strings.Cut(mime, ";")
		if got = mime + ":" + rest; got != want {
			t.Errorf("downloadURL(%q) = %q, want %q", raw, got, want)
		}
	}
}

// A drag of a view's files holds the first for the browser to save, drops the page's own on its views, and tells the view how it ended.
func TestFileDragOut(t *testing.T) {
	g := js.Global()
	if !g.Get("document").Truthy() {
		t.Skip("run with nsgo test -target web")
	}
	file := droppedURL(g.Get("File").New([]any{"hello"}, "a b.txt", map[string]any{"type": "text/x-note"}))
	var cx *core.Scope
	var files *core.Signal[[]string]
	var disabled *core.Signal[bool]
	var ended []core.DragOperation
	var dropped []string
	pans := 0
	_, mount := documentFixture(t, func(scope *core.Scope) core.Node {
		cx = scope
		files = core.NewSignalFunc(cx, []string(nil), slices.Equal[[]string])
		disabled = core.NewSignal(cx, false)
		return core.View{Children: []core.Node{
			core.View{TestID: "source", Style: core.Style{Height: core.Pt(50)}, Disabled: disabled.Get, OnPan: func(core.PanEvent) { pans++ },
				Desktop: core.DesktopViewProps{DragFiles: files.Get, OnDragFilesEnd: func(op core.DragOperation) { ended = append(ended, op) }}},
			core.View{TestID: "dest", Style: core.Style{Height: core.Pt(80)}, OnFileDrop: func(uris []string) { dropped = uris }},
		}}
	})
	find := func(id string) js.Value { return mount.Call("querySelector", "[data-testid="+id+"]") }
	documentWait(t, func() bool { return find("source").Truthy() && find("dest").Truthy() })
	source, dest := find("source"), find("dest")
	if source.Get("draggable").Bool() {
		t.Error("a view with no files is draggable")
	}
	cx.Post(func() { files.Set([]string{file, "https://nsgo.dev/b.png"}) })
	documentWait(t, func() bool { return source.Get("draggable").Bool() })

	var transfer js.Value
	drag := func(el js.Value, name string) js.Value {
		ev := g.Get("DragEvent").New(name, map[string]any{"bubbles": true, "cancelable": true, "dataTransfer": transfer})
		el.Call("dispatchEvent", ev)
		return ev
	}
	pointer := func(name string, x int) {
		source.Call("dispatchEvent", g.Get("PointerEvent").New(name, map[string]any{"bubbles": true, "cancelable": true, "pointerId": 1, "pointerType": "mouse", "button": 0, "buttons": 1, "clientX": x, "clientY": 10}))
	}
	pointer("pointerdown", 10)
	pointer("pointermove", 60)

	transfer = g.Get("DataTransfer").New()
	if drag(source, "dragstart").Get("defaultPrevented").Bool() {
		t.Error("the drag was prevented")
	}
	pointer("pointercancel", 60)
	address, _, _ := strings.Cut(file, "#")
	if got, want := transfer.Call("getData", "DownloadURL").String(), "text/x-note:a b.txt:"+address; got != want {
		t.Errorf("the drag carries %q, want %q", got, want)
	}
	if !drag(dest, "dragover").Get("defaultPrevented").Bool() {
		t.Error("the page's view does not take its own file")
	}
	drag(dest, "drop")
	documentWait(t, func() bool { return len(dropped) > 0 })
	if !slices.Equal(dropped, []string{file}) {
		t.Errorf("dropped %q, want %q", dropped, file)
	}
	drag(source, "dragend")
	documentWait(t, func() bool { return len(ended) == 1 })
	if pans != 0 {
		t.Errorf("the drag of files panned %d times", pans)
	}

	// A drag that ended is no longer the page's own.
	if drag(dest, "dragover").Get("defaultPrevented").Bool() {
		t.Error("a view takes a drag without files")
	}

	cx.Post(func() { disabled.Set(true) })
	documentWait(t, func() bool { return source.Get("ariaDisabled").String() == "true" })
	transfer = g.Get("DataTransfer").New()
	if ev := drag(source, "dragstart"); !ev.Get("defaultPrevented").Bool() || transfer.Call("getData", "DownloadURL").String() != "" {
		t.Error("a disabled view drags its files out")
	}
	cx.Post(func() { disabled.Set(false); files.Set(nil) })
	documentWait(t, func() bool { return !source.Get("draggable").Bool() })
}

// The view hears a copy only when the destination made one.
func TestFileDragEnd(t *testing.T) {
	var ended []core.DragOperation
	s, mount := documentFixture(t, func(*core.Scope) core.Node {
		return core.View{TestID: "source", Style: core.Style{Height: core.Pt(50)},
			Desktop: core.DesktopViewProps{DragFiles: func() []string { return []string{"https://nsgo.dev/b.png"} },
				OnDragFilesEnd: func(op core.DragOperation) { ended = append(ended, op) }}}
	})
	var el js.Value
	documentWait(t, func() bool { el = mount.Call("querySelector", "[data-testid=source]"); return el.Truthy() })
	for i, effect := range []string{"copy", "none"} {
		s.fileDrag = &fileDrag{source: s.viewOf(el)}
		s.endFileDrag(effect)
		documentWait(t, func() bool { return len(ended) == i+1 })
	}
	if want := []core.DragOperation{core.DragCopied, core.DragCancelled}; !slices.Equal(ended, want) {
		t.Errorf("ended %v, want %v", ended, want)
	}
}
