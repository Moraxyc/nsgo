//go:build js && wasm && nsgotest

package web

import (
	"fmt"
	"strings"
	"sync"
	"syscall/js"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

// probe is an app in a 300-point square at (40, 40) of a taller page, driven by the browser's own trusted input, and the log of what its views heard.
type probe struct {
	t     *testing.T
	s     *surface
	mount js.Value
	mu    sync.Mutex
	log   []string
}

// probeComponents are the native components a probe's app has.
var probeComponents driver.NativeComponents

func newProbe(t *testing.T, app func(p *probe, cx *core.Scope) core.Node) *probe {
	t.Helper()
	doc := js.Global().Get("document")
	if !doc.Truthy() || js.Global().Get("nsgoTest").Type() != js.TypeFunction {
		t.Skip("requires the browser test host: run with nsgo test -target web")
	}
	page := doc.Call("createElement", "style")
	page.Set("textContent", "body { margin: 0; min-height: 800px; }")
	doc.Get("head").Call("appendChild", page)
	js.Global().Call("scrollTo", 0, 0)
	m := doc.Call("createElement", "div")
	m.Set("id", "nsgo-probe")
	setStyle(m, map[string]string{"position": "absolute", "top": "40px", "left": "40px", "width": "300px", "height": "300px"})
	doc.Get("body").Call("appendChild", m)
	p := &probe{t: t, mount: m}
	p.s = open(func(cx *core.Scope) core.Node { return app(p, cx) }, Options{Mount: "#nsgo-probe", Components: probeComponents}, nil)
	t.Cleanup(func() {
		p.s.engine.Close()
		m.Call("remove")
		page.Call("remove")
	})
	p.s.engine.Sync()
	time.Sleep(150 * time.Millisecond)
	return p
}

func (p *probe) add(f string, a ...any) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.log = append(p.log, fmt.Sprintf(f, a...))
}

// take returns what was heard since the last take, once the browser and the app have settled.
func (p *probe) take() string {
	time.Sleep(60 * time.Millisecond)
	p.s.engine.Sync()
	p.mu.Lock()
	defer p.mu.Unlock()
	out := strings.Join(p.log, " ")
	p.log = nil
	return out
}

func (p *probe) want(what, want string) {
	p.t.Helper()
	if got := p.take(); got != want {
		p.t.Errorf("%s: heard %q, want %q", what, got, want)
	}
}

// find returns the element of the view with test ID id.
func (p *probe) find(id string) js.Value {
	p.t.Helper()
	el := p.mount.Call("querySelector", "[data-testid="+id+"]")
	if !el.Truthy() {
		p.t.Fatalf("no view %q", id)
	}
	return el
}

// op does the test host's op name at (x, y) in the app's points.
func (p *probe) op(name string, x, y float64, kv ...any) {
	p.t.Helper()
	if err := new(testSurface).do(with(map[string]any{"op": name, "x": x + 40, "y": y + 40}, kv...)); err != nil {
		p.t.Fatalf("%s: %v", name, err)
	}
}

// path does the test host's op name, a drag, along pts, each an x and a y in the app's points.
func (p *probe) path(name string, pts ...float64) {
	p.t.Helper()
	var path []map[string]any
	for i := 0; i < len(pts); i += 2 {
		path = append(path, map[string]any{"x": pts[i] + 40, "y": pts[i+1] + 40})
	}
	if err := new(testSurface).do(map[string]any{"op": name, "path": path}); err != nil {
		p.t.Fatalf("%s: %v", name, err)
	}
}

// tap taps a finger at (x, y).
func (p *probe) tap(x, y float64) {
	p.t.Helper()
	p.path("touchDrag", x, y, x, y)
}

func boxStyle(x, y, w, h core.Points) core.Style {
	return core.Style{Position: core.Absolute, Left: core.Pt(x), Top: core.Pt(y), Width: core.Pt(w), Height: core.Pt(h)}
}

// stage is a root filling the probe's app.
func stage(kids ...core.Node) core.Node {
	return core.View{Style: core.Style{Width: core.Pt(300), Height: core.Pt(300)}, Children: kids}
}

// presses is a view that logs the presses it hears under name.
func (p *probe) presses(name string, st core.Style, kids ...core.Node) core.View {
	return core.View{Style: st, Children: kids,
		OnPressDown: func(core.PressEvent) { p.add("down-%s", name) },
		OnPressUp:   func(core.PressEvent) { p.add("up-%s", name) },
		OnPress:     func(core.PressEvent) { p.add("press-%s", name) }}
}
