//go:build js

package web

import (
	"fmt"
	"io"
	"syscall/js"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/engine"
)

// Run in a browser, whose file inputs hold the files: nsgo test -target web.
func TestPickersAnswerEveryFileChosen(t *testing.T) {
	if !js.Global().Get("DataTransfer").Truthy() {
		t.Skip("no browser here: run with nsgo test -target web")
	}
	const chosen = 150
	events := make(chan driver.Event, 1)
	e := engine.Start(alertTestPlatform{}, func(*core.Scope) core.Node { return core.View{} }, engine.Options{Event: func(_ uint32, ev driver.Event) { events <- ev }})
	defer e.Close()
	// The user chooses 150 files as soon as the page opens the chooser.
	multiple := false
	click := js.FuncOf(func(input js.Value, _ []js.Value) any {
		multiple = input.Get("multiple").Bool()
		held := js.Global().Get("DataTransfer").New()
		for i := range chosen {
			held.Get("items").Call("add", js.Global().Get("File").New([]any{fmt.Sprint("file ", i)}, fmt.Sprintf("%03d.txt", i)))
		}
		input.Set("files", held.Get("files"))
		input.Call("dispatchEvent", js.Global().Get("Event").New("change"))
		return nil
	})
	defer click.Release()
	page := js.Global().Get("document")
	create := js.FuncOf(func(_ js.Value, args []js.Value) any {
		input := page.Call("createElement", args[0])
		input.Set("click", click)
		return input
	})
	defer create.Release()
	s := &surface{engine: e, doc: js.ValueOf(map[string]any{"createElement": create})}
	answer := func() driver.Event {
		t.Helper()
		select {
		case ev := <-events:
			return ev
		case <-time.After(10 * time.Second):
			t.Fatal("the pick did not answer")
			return driver.Event{}
		}
	}

	s.pickFiles(driver.FilesRequest{}, 1)
	files, _ := answer().Data.([]driver.File)
	if !multiple || len(files) != chosen {
		t.Fatalf("a pick without a limit: multiple %v, %d files", multiple, len(files))
	}
	r, err := files[chosen-1].Open()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if b, err := io.ReadAll(r); string(b) != "file 149" || err != nil {
		t.Errorf("the last file holds %q, %v", b, err)
	}

	s.pickImages(driver.PickRequest{Limit: 2}, 2)
	if ev := answer(); len(ev.Data.([]driver.PickedFile)) != 2 || ev.Index != chosen {
		t.Errorf("a pick of 2 images answered %d of %d", len(ev.Data.([]driver.PickedFile)), ev.Index)
	}
}
