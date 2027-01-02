package miniprogram

import (
	"bytes"
	"encoding/json"
	"errors"
	"image"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// fakeHost records what the mounter hands the mini program.
type fakeHost struct {
	batches      [][]any
	submits      int
	released     []driver.NodeID
	events       []driver.Event
	services     []driver.ItemKind
	ticks        int
	pixelImages  bool
	pixelFrames  []*image.RGBA
	pixelTints   []driver.Color
	clipboard    []string
	clipboardErr error
	maskURL      string
	assetPaths   map[string]string
	onLoadAsset  func(driver.ImageSource, func(error)) bool
	paints       []fakePaint
	// canvasNodes has canvases draw on canvas nodes, those in nodes once their component handed them over; loading has an image a drawing draws load.
	canvasNodes bool
	nodes       map[driver.NodeID]bool
	loading     bool
	nodeDraws   []fakeNodeDraw
}

// fakeNodeDraw is a drawing drawn on a canvas node.
type fakeNodeDraw struct {
	id     driver.NodeID
	size   driver.Size
	ops    int
	scale  float64
	smooth bool
}

func (h *fakeHost) submit(ops []byte) {
	h.submits++
	if len(ops) == 0 {
		return
	}
	var batch []any
	if err := json.Unmarshal(ops, &batch); err != nil {
		panic(string(ops) + ": " + err.Error())
	}
	h.batches = append(h.batches, batch)
}
func (h *fakeHost) dispatch(ev driver.Event) { h.events = append(h.events, ev) }
func (h *fakeHost) service(it *driver.MountItem) {
	h.services = append(h.services, it.Kind)
	if it.Kind == driver.ItemSetClipboard {
		h.clipboard = append(h.clipboard, it.Value)
		if it.Count != 0 {
			h.dispatch(driver.Event{Kind: driver.EventClipboard, Count: it.Count, Data: driver.ClipboardResult{Err: h.clipboardErr}})
		}
	}
}
func (h *fakeHost) imageURL(src driver.ImageSource) string {
	if p, ok := strings.CutPrefix(src.URI, "asset:"); ok {
		rel := strings.TrimPrefix(p, "/")
		if resolved, ok := h.assetPaths[rel]; ok {
			return resolved
		}
		return "/resources/" + rel
	}
	return "img"
}
func (h *fakeHost) viewImageURL(_ driver.NodeID, src driver.ImageSource) string {
	return h.imageURL(src)
}
func (h *fakeHost) imageMaskURL(src driver.ImageSource) string {
	if h.maskURL != "" {
		return h.maskURL
	}
	return h.imageURL(src)
}
func (h *fakeHost) loadAsset(src driver.ImageSource, done func(error)) bool {
	if h.onLoadAsset != nil {
		return h.onLoadAsset(src, done)
	}
	return true
}
func (h *fakeHost) supportsPixelImages() bool { return h.pixelImages }
func (h *fakeHost) imagePixels(_ driver.NodeID, pixels *image.RGBA, tint driver.Color) {
	h.pixelFrames = append(h.pixelFrames, pixels)
	h.pixelTints = append(h.pixelTints, tint)
}
func (h *fakeHost) setClipboard(text string) { h.clipboard = append(h.clipboard, text) }

func (h *fakeHost) paint(_ driver.NodeID, _ *driver.Drawing, _ []driver.DrawOp, _ driver.Size, scale float64, smooth bool) string {
	h.paints = append(h.paints, fakePaint{scale, smooth})
	return "data:image/png;base64,"
}

func (h *fakeHost) supportsCanvasNodes() bool { return h.canvasNodes }

func (h *fakeHost) drawCanvas(id driver.NodeID, _ *driver.Drawing, ops []driver.DrawOp, size driver.Size, scale float64, smooth bool) bool {
	if !h.nodes[id] {
		return false
	}
	h.nodeDraws = append(h.nodeDraws, fakeNodeDraw{id, size, len(ops), scale, smooth})
	return !h.loading
}

// fakePaint is the resolution a canvas was painted at.
type fakePaint struct {
	scale  float64
	smooth bool
}

func (h *fakeHost) tick()                        { h.ticks++ }
func (h *fakeHost) releaseView(id driver.NodeID) { h.released = append(h.released, id) }

// last returns the operations of the last batch with code, as JSON.
func (h *fakeHost) ops(code string) []string {
	var out []string
	for _, b := range h.batches {
		for _, op := range b {
			if o := op.([]any); o[0] == code {
				data, _ := json.Marshal(o[1:])
				out = append(out, string(data))
			}
		}
	}
	return out
}

func frame(id driver.NodeID, x, y, w, h driver.Points) driver.MountItem {
	return driver.MountItem{Kind: driver.ItemFrame, ID: id, Frame: driver.Bounds{Origin: driver.Point{X: x, Y: y}, Size: driver.Size{Width: w, Height: h}}}
}

// mounted is a root view 1 holding view 2 and text 3.
func mounted() (*mounter, *fakeHost) {
	h := &fakeHost{}
	m := newMounter(h)
	m.mount(&driver.MountBatch{Root: 1, Items: []driver.MountItem{
		{Kind: driver.ItemCreate, ID: 1, View: driver.KindView},
		{Kind: driver.ItemCreate, ID: 2, View: driver.KindView},
		{Kind: driver.ItemCreate, ID: 3, View: driver.KindText},
		{Kind: driver.ItemInsert, ID: 2, Parent: 1},
		{Kind: driver.ItemInsert, ID: 3, Parent: 2},
		frame(1, 0, 0, 375, 600),
		frame(2, 10, 20, 200, 100),
		frame(3, 5, 6, 100, 20),
	}})
	return m, h
}

func TestBatchesBecomeOperations(t *testing.T) {
	_, h := mounted()
	if len(h.batches) != 1 {
		t.Fatalf("batches = %d", len(h.batches))
	}
	got := strings.Join(h.ops("c"), " ") + " " + strings.Join(h.ops("root"), " ") + " " + strings.Join(h.ops("i"), " ")
	if want := `[1,"view"] [2,"view"] [3,"text"] [1] [1,2,null] [2,3,null]`; got != want {
		t.Fatalf("structure = %s, want %s", got, want)
	}
	if f := h.ops("f"); f[len(f)-1] != "[3,5,6,100,20]" {
		t.Fatalf("frames = %v", f)
	}
}

// The content of a scroll view fills its padding box, whose size follows the border.
func TestScrollContentLeavesOutTheBorder(t *testing.T) {
	m, h := mounted()
	style := func(top, bottom driver.Points) driver.MountItem {
		return driver.MountItem{Kind: driver.ItemViewStyle, ID: 4, ViewStyle: &driver.ViewStyle{Opacity: 1, Borders: driver.Edges{Top: top, Right: 2, Bottom: bottom, Left: 4}}}
	}
	m.mount(&driver.MountBatch{Items: []driver.MountItem{
		{Kind: driver.ItemCreate, ID: 4, View: driver.KindScroll},
		{Kind: driver.ItemInsert, ID: 4, Parent: 1},
		frame(4, 0, 0, 200, 100),
		style(1, 3),
		{Kind: driver.ItemScrollContent, ID: 4, Size: driver.Size{Width: 200, Height: 100}},
	}})
	if got := h.ops("ss"); len(got) != 1 || got[0] != "[4,194,96]" {
		t.Fatalf("content sizes = %v, want [4,194,96]", got)
	}
	m.mount(&driver.MountBatch{Items: []driver.MountItem{style(10, 10)}})
	if got := h.ops("ss"); got[len(got)-1] != "[4,194,80]" {
		t.Fatalf("content sizes after the border grew = %v, want [4,194,80] last", got)
	}
}

func TestChildrenArePlacedInsideTheBorder(t *testing.T) {
	m, h := mounted()
	m.mount(&driver.MountBatch{Items: []driver.MountItem{
		{Kind: driver.ItemViewStyle, ID: 2, ViewStyle: &driver.ViewStyle{Opacity: 1, BorderWidth: 2, BorderColor: driver.RGB(0),
			CornerRadius: 4, Background: driver.RGB(0xffffff)}},
	}})
	f := h.ops("f")
	if f[len(f)-1] != "[3,3,4,100,20]" {
		t.Fatalf("child frame = %v", f)
	}
	s := h.ops("s")
	if !strings.Contains(s[len(s)-1], "border-width:2px") || !strings.Contains(s[len(s)-1], "border-radius:4px") {
		t.Fatalf("style = %v", s)
	}
}

func TestPressesReachTheViewsThatAskForThem(t *testing.T) {
	m, h := mounted()
	m.mount(&driver.MountBatch{Items: []driver.MountItem{
		{Kind: driver.ItemEvents, ID: 2, Events: 1<<driver.EventPress | 1<<driver.EventPressDown | 1<<driver.EventPressUp},
	}})
	if e := h.ops("e"); e[len(e)-1] != "[2,3]" {
		t.Fatalf("events = %v", e)
	}
	m.press(2, driver.EventPress, driver.Point{X: 30, Y: 50})
	m.press(3, driver.EventPress, driver.Point{X: 30, Y: 50})
	if len(h.events) != 1 || h.events[0].ID != 2 || h.events[0].Point != (driver.Point{X: 20, Y: 30}) {
		t.Fatalf("events = %+v", h.events)
	}
}

func TestTextRunsAndLinks(t *testing.T) {
	m, h := mounted()
	e := NewTextEngine(&approx{})
	at := plain("go to docs")
	at.Spans = []driver.TextSpan{{Start: 6, End: 10, Style: at.Style, Link: true}}
	l := e.Prepare(at).Layout(driver.Size{Width: 100, Height: 12})
	m.mount(&driver.MountBatch{Items: []driver.MountItem{
		{Kind: driver.ItemText, ID: 3, Text: &driver.TextContent{Text: at.Text, Layout: l, Spans: at.Spans}},
		{Kind: driver.ItemEvents, ID: 3, Events: 1 << driver.EventPress},
	}})
	if tx := h.ops("t"); len(tx) != 1 || !strings.Contains(tx[0], `"go to docs"`) {
		t.Fatalf("text = %v", tx)
	}
	// The text is at 15, 26 on the page; "docs" starts 30 points in.
	m.press(3, driver.EventPress, driver.Point{X: 15 + 5, Y: 30})
	m.press(3, driver.EventPress, driver.Point{X: 15 + 37, Y: 30})
	if len(h.events) != 1 || h.events[0].Index < 6 {
		t.Fatalf("link presses = %+v", h.events)
	}
}

func TestStaleValuesAreNotShown(t *testing.T) {
	h := &fakeHost{}
	m := newMounter(h)
	m.mount(&driver.MountBatch{Root: 1, Items: []driver.MountItem{
		{Kind: driver.ItemCreate, ID: 1, View: driver.KindInput},
		{Kind: driver.ItemEvents, ID: 1, Events: 1 << driver.EventChangeText},
	}})
	m.edited(1, "ab")
	m.mount(&driver.MountBatch{Items: []driver.MountItem{
		{Kind: driver.ItemInputValue, ID: 1, Value: "a", Count: 0},
		{Kind: driver.ItemInputValue, ID: 1, Value: "ab", Count: 1},
		{Kind: driver.ItemInputValue, ID: 1, Value: "AB", Count: 1},
	}})
	if v := h.ops("iv"); len(v) != 1 || v[0] != `[1,"AB"]` {
		t.Fatalf("values = %v", v)
	}
	if len(h.events) != 1 || h.events[0].Count != 1 || h.events[0].Text != "ab" {
		t.Fatalf("edits = %+v", h.events)
	}
}

func TestScrollsCountWhatTheyApplied(t *testing.T) {
	h := &fakeHost{}
	m := newMounter(h)
	m.mount(&driver.MountBatch{Root: 1, Items: []driver.MountItem{
		{Kind: driver.ItemCreate, ID: 1, View: driver.KindScroll},
		{Kind: driver.ItemCreate, ID: 2, View: driver.KindView},
		{Kind: driver.ItemInsert, ID: 2, Parent: 1},
		{Kind: driver.ItemEvents, ID: 1, Events: 1 << driver.EventScroll},
		{Kind: driver.ItemScrollTo, ID: 1, Point: driver.Point{Y: 100}},
		{Kind: driver.ItemStickyCells, ID: 1, Payload: []driver.StickyCell{{Cell: 2, Start: 0, End: 1000}}},
	}})
	m.scrolled(1, driver.Point{Y: 40})
	if len(h.events) != 1 || h.events[0].Count != 1 || h.events[0].Point.Y != 40 {
		t.Fatalf("scroll = %+v", h.events)
	}
	if a := h.ops("a"); len(a) == 0 || !strings.Contains(a[len(a)-1], "translate(0px, 40px)") {
		t.Fatalf("sticky = %v", a)
	}
}

func TestDragsPanOnceTheyActivate(t *testing.T) {
	m, h := mounted()
	m.mount(&driver.MountBatch{Items: []driver.MountItem{
		{Kind: driver.ItemEvents, ID: 2, Events: 1 << driver.EventPan},
	}})
	if e := h.ops("e"); e[len(e)-1] != "[2,24]" {
		t.Fatalf("events = %v", e)
	}
	f := func(x, y driver.Points) []finger { return []finger{{id: 7, page: driver.Point{X: x, Y: y}}} }
	m.touch(3, 1, driver.GestureBegan, f(50, 50), f(50, 50), 0)
	m.touch(2, 1, driver.GestureBegan, f(50, 50), f(50, 50), 0) // bubbled: dropped
	m.touch(3, 2, driver.GestureChanged, f(55, 50), f(55, 50), 10*time.Millisecond)
	if len(h.events) != 0 {
		t.Fatalf("panned before the slop: %+v", h.events)
	}
	m.touch(3, 3, driver.GestureChanged, f(70, 50), f(70, 50), 20*time.Millisecond)
	m.touch(3, 4, driver.GestureEnded, f(80, 50), nil, 30*time.Millisecond)
	if len(h.events) != 2 || h.events[0].Phase != driver.GestureBegan || h.events[1].Phase != driver.GestureEnded ||
		h.events[1].Point.X != 30 || h.events[1].Velocity.X <= 0 {
		t.Fatalf("pan = %+v", h.events)
	}
}

func TestModalsAreAnimatedInAndBackGoesThroughTheApp(t *testing.T) {
	m, h := mounted()
	m.mount(&driver.MountBatch{Items: []driver.MountItem{
		{Kind: driver.ItemCreate, ID: 4, View: driver.KindModal},
		{Kind: driver.ItemModal, ID: 4, Payload: &driver.ModalConfig{Animation: driver.ModalFade}},
		{Kind: driver.ItemInsert, ID: 4, Parent: 2},
		{Kind: driver.ItemHistory, Count: 1},
		{Kind: driver.ItemAlert, Payload: &driver.AlertConfig{Title: "Hi"}},
	}})
	if ka := h.ops("ka"); len(ka) != 1 || !strings.Contains(ka[0], `"opacity":0`) {
		t.Fatalf("presented = %v", ka)
	}
	if bk := h.ops("bk"); len(bk) != 1 || bk[0] != "[0,true]" {
		t.Fatalf("back = %v", bk)
	}
	if len(h.services) != 1 || h.services[0] != driver.ItemAlert {
		t.Fatalf("services = %v", h.services)
	}
}

func TestBackPressedRearmsHistory(t *testing.T) {
	m, h := mounted()
	m.mount(&driver.MountBatch{Items: []driver.MountItem{{Kind: driver.ItemHistory, Count: 2}}})
	if bk := h.ops("bk"); !slices.Equal(bk, []string{"[0,true]"}) {
		t.Fatalf("initial back ops = %v, want [[0,true]]", bk)
	}
	// First back press clears m.back so a remaining history entry re-arms the container.
	m.backPressed()
	if len(h.events) != 1 || h.events[0].Kind != driver.EventBack {
		t.Fatalf("events after first back = %+v, want [EventBack]", h.events)
	}
	m.mount(&driver.MountBatch{Items: []driver.MountItem{{Kind: driver.ItemHistory, Count: 1}}})
	if bk := h.ops("bk"); !slices.Equal(bk, []string{"[0,true]", "[0,true]"}) {
		t.Fatalf("re-armed back ops = %v, want two [0,true] ops", bk)
	}
	// Second back press drops history to 0: m.back is already false, so no redundant op.
	m.backPressed()
	m.mount(&driver.MountBatch{Items: []driver.MountItem{{Kind: driver.ItemHistory, Count: 0}}})
	if bk := h.ops("bk"); !slices.Equal(bk, []string{"[0,true]", "[0,true]"}) {
		t.Fatalf("final back ops = %v, want no extra op at depth 0", bk)
	}
	if len(h.events) != 2 || h.events[1].Kind != driver.EventBack {
		t.Fatalf("events after second back = %+v, want two EventBack", h.events)
	}
}

func TestStringsAreJSON(t *testing.T) {
	for _, s := range []string{"a\"b\\c\n\t", "\x01", "你好  ", string([]byte{0xff})} {
		var back string
		if err := json.Unmarshal(appendString(nil, s), &back); err != nil {
			t.Fatalf("%q: %v", s, err)
		}
		if s != string([]byte{0xff}) && back != s {
			t.Fatalf("%q came back %q", s, back)
		}
	}
}

func TestPixelImagesSendFramesOutsideTheTree(t *testing.T) {
	h := &fakeHost{pixelImages: true}
	m := newMounter(h)
	first := image.NewRGBA(image.Rect(0, 0, 2, 1))
	second := image.NewRGBA(first.Rect)
	config := driver.ImageConfig{Source: driver.ImageSource{Pixels: first}, ResizeMode: driver.Center}
	m.mount(&driver.MountBatch{Root: 1, Items: []driver.MountItem{
		{Kind: driver.ItemCreate, ID: 1, View: driver.KindImage},
		frame(1, 0, 0, 10, 5),
		{Kind: driver.ItemImage, ID: 1, Payload: &config},
	}})
	update := config
	update.Source = driver.ImageSource{Pixels: second, Version: 1}
	apply := func(c *driver.ImageConfig) {
		m.mount(&driver.MountBatch{Items: []driver.MountItem{
			{Kind: driver.ItemImage, ID: 1, Payload: c},
		}})
	}
	apply(&update)
	apply(&update)
	if got, want := h.pixelFrames, []*image.RGBA{first, second}; !slices.Equal(got, want) {
		t.Fatalf("uploaded %v, want each distinct copy once", got)
	}
	if got := h.ops("px"); len(got) != 1 || !strings.Contains(got[0], "left:4px;top:2px;width:2px;height:1px") {
		t.Fatalf("pixel canvas placements = %v", got)
	}
	apply(&driver.ImageConfig{Source: driver.ImageSource{URI: "img.png"}})
	if got := h.ops("px"); len(got) != 2 || got[1] != `[1,""]` || len(h.pixelFrames) != 3 || h.pixelFrames[2] != nil {
		t.Fatalf("replaced pixel canvas not released: placements %v, frames %v", got, h.pixelFrames)
	}
}

// TestCanvasesDrawOnTheirCanvasNode checks that where the host has canvas nodes a canvas is first shown as a picture and, once its drawing is redrawn liveCanvasRedraws times within liveCanvasWindow, mounts a canvas node and draws each change on it, sending no more pictures: first once its component hands the node over, which takes the picture away, then as its drawing changes, its box resizes and an image it waited for loads, until it has no drawing.
func TestCanvasesDrawOnTheirCanvasNode(t *testing.T) {
	h := &fakeHost{canvasNodes: true, nodes: map[driver.NodeID]bool{}}
	m := newMounter(h)
	now := time.Unix(0, 0)
	m.wallNow = func() time.Time { return now }
	drawing := &driver.Drawing{Ops: []driver.DrawOp{{Kind: driver.DrawBeginPath}, {Kind: driver.DrawFill}}}
	m.mount(&driver.MountBatch{Root: 1, Items: []driver.MountItem{
		{Kind: driver.ItemCreate, ID: 1, View: driver.KindCanvas},
		frame(1, 0, 0, 100, 50),
		{Kind: driver.ItemViewStyle, ID: 1, ViewStyle: &driver.ViewStyle{BorderWidth: 2}},
		{Kind: driver.ItemCanvas, ID: 1, Drawing: drawing},
	}})
	if len(h.ops("cn")) != 0 || len(h.paints) != 1 || len(h.ops("cv")) != 1 {
		t.Fatalf("first drawing: cn %v, cv %v, paints %v; want one picture", h.ops("cn"), h.ops("cv"), h.paints)
	}
	for range liveCanvasRedraws - 1 {
		m.mount(&driver.MountBatch{Items: []driver.MountItem{{Kind: driver.ItemCanvas, ID: 1, Drawing: &driver.Drawing{Ops: drawing.Ops}}}})
	}
	pictures := liveCanvasRedraws
	if len(h.ops("cn")) != 0 || len(h.paints) != pictures || len(h.ops("cv")) != pictures {
		t.Fatalf("redrawn %d times: cn %v, cv %v, paints %d; want pictures", liveCanvasRedraws-1, h.ops("cn"), h.ops("cv"), len(h.paints))
	}
	m.mount(&driver.MountBatch{Items: []driver.MountItem{{Kind: driver.ItemCanvas, ID: 1, Drawing: &driver.Drawing{Ops: drawing.Ops}}}})
	if got := h.ops("cn"); !slices.Equal(got, []string{"[1,true]"}) {
		t.Fatalf("canvas node operations = %v, want one mounting it once the drawing was redrawn again and again", got)
	}
	if len(h.nodeDraws) != 0 || !m.repaint[1] || len(h.ops("cv")) != pictures {
		t.Fatalf("drew %v before the node arrived, waiting %v, cv %v; want the picture kept", h.nodeDraws, m.repaint[1], h.ops("cv"))
	}
	h.nodes[1] = true
	m.canvasNodeReady(1)
	if len(h.nodeDraws) != 1 || h.nodeDraws[0].size != (driver.Size{Width: 96, Height: 46}) || h.nodeDraws[0].ops != 2 || m.repaint[1] {
		t.Fatalf("node draws = %+v, waiting %v; want the drawing inside the border", h.nodeDraws, m.repaint[1])
	}
	if cv := h.ops("cv"); len(cv) != pictures+1 || cv[pictures] != `[1,""]` {
		t.Fatalf("cv %v, want the picture taken away once the node drew", cv)
	}
	m.mount(&driver.MountBatch{Items: []driver.MountItem{frame(1, 0, 0, 200, 100)}})
	if last := h.nodeDraws[len(h.nodeDraws)-1]; last.size != (driver.Size{Width: 196, Height: 96}) {
		t.Fatalf("resized canvas drew at %v", last.size)
	}
	h.loading = true
	m.mount(&driver.MountBatch{Items: []driver.MountItem{{Kind: driver.ItemCanvas, ID: 1, Drawing: &driver.Drawing{Ops: drawing.Ops[:1]}}}})
	if !m.repaint[1] {
		t.Fatal("a drawing waiting for an image is not drawn again once it loads")
	}
	h.loading = false
	before := len(h.nodeDraws)
	m.repaintWaiting()
	if len(h.nodeDraws) != before+1 || h.nodeDraws[before].ops != 1 || m.repaint[1] {
		t.Fatalf("loaded image drew %v, waiting %v", h.nodeDraws[before:], m.repaint[1])
	}
	if len(h.paints) != pictures || len(h.ops("cv")) != pictures+1 {
		t.Fatalf("a canvas on a node sent pictures: %v, %v", h.paints, h.ops("cv"))
	}
	m.mount(&driver.MountBatch{Items: []driver.MountItem{{Kind: driver.ItemCanvas, ID: 1}}})
	if got := h.ops("cn"); !slices.Equal(got, []string{"[1,true]", "[1,false]"}) {
		t.Fatalf("canvas node operations = %v, want it unmounted without a drawing", got)
	}
	m.mount(&driver.MountBatch{Items: []driver.MountItem{{Kind: driver.ItemCanvas, ID: 1, Drawing: drawing}}})
	if got := h.ops("cn"); len(got) != 3 || got[2] != "[1,true]" {
		t.Fatalf("canvas node operations = %v, want it mounted again", got)
	}
	m.mount(&driver.MountBatch{Items: []driver.MountItem{{Kind: driver.ItemDelete, ID: 1}}})
	before = len(h.nodeDraws)
	m.canvasNodeReady(1)
	if len(h.nodeDraws) != before {
		t.Fatal("a deleted canvas drew on a node")
	}
}

// TestStillCanvasesStayPictures checks that a canvas drawn once, as an icon is, stays a picture where the host has canvas nodes, even as core redraws it now and then as its box resizes or its color changes, and that one whose drawing animates from the start goes on a node.
func TestStillCanvasesStayPictures(t *testing.T) {
	h := &fakeHost{canvasNodes: true, nodes: map[driver.NodeID]bool{2: true}}
	m := newMounter(h)
	now := time.Unix(0, 0)
	m.wallNow = func() time.Time { return now }
	m.mount(&driver.MountBatch{Root: 1, Items: []driver.MountItem{
		{Kind: driver.ItemCreate, ID: 1, View: driver.KindCanvas},
		frame(1, 0, 0, 24, 24),
		{Kind: driver.ItemCanvas, ID: 1, Drawing: &driver.Drawing{Ops: []driver.DrawOp{{Kind: driver.DrawFill}}}},
	}})
	// Core redraws an icon as its box resizes or its color changes, as when it is pressed and released, over and over but never many times a second.
	for i := range 3 * liveCanvasRedraws {
		now = now.Add(liveCanvasWindow / 3)
		items := []driver.MountItem{{Kind: driver.ItemCanvas, ID: 1, Drawing: &driver.Drawing{Ops: []driver.DrawOp{{Kind: driver.DrawFill}}}}}
		if i%2 == 0 {
			items = append([]driver.MountItem{frame(1, 0, 0, 24+driver.Points(i), 24+driver.Points(i))}, items...)
		}
		m.mount(&driver.MountBatch{Items: items})
	}
	if len(h.ops("cn")) != 0 || len(h.nodeDraws) != 0 || len(h.paints) < 1+3*liveCanvasRedraws {
		t.Fatalf("a still canvas: cn %v, node draws %v, paints %d; want pictures alone", h.ops("cn"), h.nodeDraws, len(h.paints))
	}
	paints := len(h.paints)
	m.mount(&driver.MountBatch{Items: []driver.MountItem{
		{Kind: driver.ItemCreate, ID: 2, View: driver.KindCanvas},
		{Kind: driver.ItemInsert, ID: 2, Parent: 1},
		frame(2, 0, 0, 10, 10),
		{Kind: driver.ItemCanvas, ID: 2, Drawing: &driver.Drawing{Ops: []driver.DrawOp{{Kind: driver.DrawFill}}, Slots: []driver.DrawSlot{{}}}},
	}})
	if got := h.ops("cn"); !slices.Equal(got, []string{"[2,true]"}) || len(h.nodeDraws) == 0 || len(h.paints) != paints {
		t.Fatalf("an animated canvas: cn %v, node draws %v, paints %v; want it on a node", got, h.nodeDraws, h.paints)
	}
}

// TestCanvasesArePicturesWithoutCanvasNodes checks that a host without canvas nodes keeps showing canvases as pictures.
func TestCanvasesArePicturesWithoutCanvasNodes(t *testing.T) {
	h := &fakeHost{}
	m := newMounter(h)
	m.mount(&driver.MountBatch{Root: 1, Items: []driver.MountItem{
		{Kind: driver.ItemCreate, ID: 1, View: driver.KindCanvas},
		frame(1, 0, 0, 10, 10),
		{Kind: driver.ItemCanvas, ID: 1, Drawing: &driver.Drawing{Ops: []driver.DrawOp{{Kind: driver.DrawFill}}}},
	}})
	cv := h.ops("cv")
	if len(h.ops("cn")) != 0 || len(cv) == 0 || cv[len(cv)-1] != `[1,"data:image/png;base64,"]` || len(h.paints) != 1 {
		t.Fatalf("cn %v, cv %v, paints %v; want one picture", h.ops("cn"), cv, h.paints)
	}
}

// TestImageSamplingReachesTheImage checks that a nearest-sampled image view scales its pixels as blocks: an encoded image's <image> and a pixel image's canvas take image-rendering: pixelated, and smooth ones take nothing.
func TestImageSamplingReachesTheImage(t *testing.T) {
	h := &fakeHost{pixelImages: true}
	m := newMounter(h)
	apply := func(c *driver.ImageConfig) {
		m.mount(&driver.MountBatch{Items: []driver.MountItem{{Kind: driver.ItemImage, ID: 1, Payload: c}}})
	}
	m.mount(&driver.MountBatch{Root: 1, Items: []driver.MountItem{
		{Kind: driver.ItemCreate, ID: 1, View: driver.KindImage},
		frame(1, 0, 0, 16, 16),
	}})
	apply(&driver.ImageConfig{Source: driver.ImageSource{URI: "a.png"}, Sampling: driver.ImageSamplingNearest})
	apply(&driver.ImageConfig{Source: driver.ImageSource{URI: "a.png"}})
	if got, want := h.ops("im"), []string{`[1,"img","aspectFill","image-rendering:pixelated"]`, `[1,"img","aspectFill",""]`}; !slices.Equal(got, want) {
		t.Fatalf("image operations = %v, want %v", got, want)
	}
	pixels := image.NewRGBA(image.Rect(0, 0, 2, 2))
	apply(&driver.ImageConfig{Source: driver.ImageSource{Pixels: pixels}, ResizeMode: driver.Stretch})
	apply(&driver.ImageConfig{Source: driver.ImageSource{Pixels: pixels}, ResizeMode: driver.Stretch, Sampling: driver.ImageSamplingNearest})
	got := h.ops("px")
	if len(got) != 2 || strings.Contains(got[0], "image-rendering") || !strings.Contains(got[1], ";image-rendering:pixelated") {
		t.Fatalf("pixel canvas placements = %v, want the second alone pixelated", got)
	}
}

func TestDevToolsOverlayPointerEventsAndApplyTiming(t *testing.T) {
	m, h := mounted()
	var applied *driver.MountBatch
	prev := driver.Applied
	driver.Applied = func(b *driver.MountBatch, _ time.Duration) { applied = b }
	t.Cleanup(func() { driver.Applied = prev })

	// Mount a DevTools-style Topmost overlay (PointerEventsBoxNone) containing a layout-audit canvas (PointerEventsNone) and an interactive readout button.
	batch := &driver.MountBatch{Items: []driver.MountItem{
		{Kind: driver.ItemCreate, ID: 10, View: driver.KindView},
		{Kind: driver.ItemCreate, ID: 11, View: driver.KindCanvas},
		{Kind: driver.ItemCreate, ID: 12, View: driver.KindView},
		{Kind: driver.ItemInsert, ID: 10, Parent: 1},
		{Kind: driver.ItemInsert, ID: 11, Parent: 10},
		{Kind: driver.ItemInsert, ID: 12, Parent: 10},
		frame(10, 0, 0, 375, 600),
		frame(11, 0, 0, 375, 600),
		frame(12, 8, 560, 120, 32),
		{Kind: driver.ItemViewProps, ID: 10, ViewProps: &driver.ViewProps{PointerEvents: driver.PointerEventsBoxNone}},
		{Kind: driver.ItemViewProps, ID: 11, ViewProps: &driver.ViewProps{PointerEvents: driver.PointerEventsNone}},
		{Kind: driver.ItemCanvas, ID: 11, Drawing: &driver.Drawing{Ops: []driver.DrawOp{{Kind: driver.DrawStroke}}}},
		{Kind: driver.ItemEvents, ID: 12, Events: 1 << driver.EventPress},
	}}
	driver.Apply(batch, m.mount)

	if applied != batch {
		t.Fatalf("driver.Applied did not record the mounted batch")
	}
	styles := map[int]string{}
	for _, raw := range h.ops("s") {
		var pair []any
		if err := json.Unmarshal([]byte(raw), &pair); err != nil {
			t.Fatal(err)
		}
		styles[int(pair[0].(float64))] = pair[1].(string)
	}
	if !strings.Contains(styles[10], "pointer-events:none;") {
		t.Errorf("overlay style = %q, want pointer-events:none;", styles[10])
	}
	if !strings.Contains(styles[11], "pointer-events:none;") {
		t.Errorf("audit canvas style = %q, want pointer-events:none;", styles[11])
	}
	if !strings.Contains(styles[12], "pointer-events:auto;") {
		t.Errorf("readout child style = %q, want pointer-events:auto;", styles[12])
	}
	if cv := h.ops("cv"); len(cv) == 0 || !strings.Contains(cv[len(cv)-1], "[11,") {
		t.Errorf("audit canvas did not paint: %v", cv)
	}
	m.press(12, driver.EventPress, driver.Point{X: 20, Y: 570})
	if len(h.events) != 1 || h.events[0].ID != 12 || h.events[0].Kind != driver.EventPress {
		t.Fatalf("readout press events = %+v", h.events)
	}
}

func TestTextAndInputsSendLanguageAndKeepAll(t *testing.T) {
	m, h := mounted()
	e := NewTextEngine(&approx{})
	at := plain("直 안녕")
	at.Style.Font.Language = "ja"
	ko := at.Style
	ko.Font.Language = "ko-KR"
	at.Spans = []driver.TextSpan{{Start: len("直 "), End: len(at.Text), Style: ko}}
	l := e.Prepare(at).Layout(driver.Size{Width: 200, Height: 20})
	m.mount(&driver.MountBatch{Items: []driver.MountItem{
		{Kind: driver.ItemText, ID: 3, Text: &driver.TextContent{Text: at.Text, Layout: l, Spans: at.Spans}},
		{Kind: driver.ItemCreate, ID: 4, View: driver.KindInput},
		{Kind: driver.ItemInput, ID: 4, Payload: &driver.InputConfig{
			Multiline:   true,
			Placeholder: "안녕하세요",
			Style:       driver.TextStyle{Font: driver.Font{Size: 14, Weight: 400, Language: "ko-KR"}, Color: driver.RGB(0)},
		}},
		{Kind: driver.ItemCreate, ID: 5, View: driver.KindInput},
		{Kind: driver.ItemInput, ID: 5, Payload: &driver.InputConfig{
			Placeholder: "直",
			Style:       driver.TextStyle{Font: driver.Font{Size: 14, Weight: 400, Language: "ja"}, Color: driver.RGB(0)},
		}},
	}})
	tx := h.ops("t")
	if len(tx) != 1 || !strings.Contains(tx[0], `"l":["ja","ko-KR"]`) {
		t.Fatalf("text op = %v, want l:[ja,ko-KR]", tx)
	}
	fds := h.ops("fd")
	if len(fds) != 2 {
		t.Fatalf("fd ops = %v, want 2", fds)
	}
	if !strings.Contains(fds[0], `"lang":"ko-KR"`) || !strings.Contains(fds[0], "word-break:keep-all;") || !strings.Contains(fds[0], "Apple SD Gothic Neo") {
		t.Errorf("multiline Korean input fd = %s", fds[0])
	}
	if !strings.Contains(fds[1], `"lang":"ja"`) || strings.Contains(fds[1], "word-break:keep-all;") || !strings.Contains(fds[1], "Hiragino Sans") {
		t.Errorf("single-line Japanese input fd = %s", fds[1])
	}

	readonly := &driver.InputConfig{Readonly: true, Placeholder: "copy me"}
	m.mount(&driver.MountBatch{Items: []driver.MountItem{{Kind: driver.ItemInput, ID: 5, Payload: readonly}}})
	fds = h.ops("fd")
	if len(fds) < 3 || !strings.Contains(fds[len(fds)-1], `"ro":true`) || strings.Contains(fds[len(fds)-1], `"off":true`) {
		t.Fatalf("readonly input fd = %v, want ro=true and off=false", fds)
	}

	readonlyMulti := &driver.InputConfig{Multiline: true, Readonly: true, Placeholder: "copy lines"}
	m.mount(&driver.MountBatch{Items: []driver.MountItem{{Kind: driver.ItemInput, ID: 4, Payload: readonlyMulti}}})
	fds = h.ops("fd")
	if len(fds) < 4 || !strings.Contains(fds[len(fds)-1], `"ml":true`) || !strings.Contains(fds[len(fds)-1], `"ro":true`) || strings.Contains(fds[len(fds)-1], `"off":true`) {
		t.Fatalf("readonly multiline input fd = %v, want ml=true, ro=true and off=false", fds)
	}
}

func TestReadonlyAndDisabledFieldsRejectNativeEdits(t *testing.T) {
	m, h := mounted()
	m.mount(&driver.MountBatch{Items: []driver.MountItem{
		{Kind: driver.ItemCreate, ID: 4, View: driver.KindInput},
		{Kind: driver.ItemInsert, ID: 4, Parent: 1},
		{Kind: driver.ItemInput, ID: 4, Payload: &driver.InputConfig{Multiline: true, Readonly: true}},
		{Kind: driver.ItemInputValue, ID: 4, Value: "line 1\nline 2"},
		{Kind: driver.ItemEvents, ID: 4, Events: 1<<driver.EventChangeText | 1<<driver.EventSubmitEditing},
		{Kind: driver.ItemCreate, ID: 5, View: driver.KindInput},
		{Kind: driver.ItemInsert, ID: 5, Parent: 1},
		{Kind: driver.ItemInput, ID: 5, Payload: &driver.InputConfig{Disabled: true}},
		{Kind: driver.ItemInputValue, ID: 5, Value: "locked"},
		{Kind: driver.ItemEvents, ID: 5, Events: 1<<driver.EventChangeText | 1<<driver.EventSubmitEditing},
	}})
	h.batches = nil
	h.events = nil

	// An attempted native edit on a read-only field leaves value/edits intact,
	// suppresses EventChangeText, and re-emits the held value.
	m.edited(4, "line 1\nline 2X")
	if got := m.view(4).value; got != "line 1\nline 2" {
		t.Fatalf("read-only value = %q, want %q", got, "line 1\nline 2")
	}
	if m.view(4).edits != 0 || len(h.events) != 0 {
		t.Fatalf("read-only edit produced edits=%d events=%+v", m.view(4).edits, h.events)
	}
	if ivs := h.ops("iv"); len(ivs) != 1 || ivs[0] != `[4,"line 1\nline 2"]` {
		t.Fatalf("read-only restore iv = %v", ivs)
	}

	// Submitting a read-only field reports the held value even if the native
	// event carried an attempted edit.
	m.field(4, driver.EventSubmitEditing, "line 1\nline 2X")
	if len(h.events) != 1 || h.events[0].Kind != driver.EventSubmitEditing || h.events[0].Text != "line 1\nline 2" {
		t.Fatalf("read-only submit events = %+v, want held value", h.events)
	}

	// A disabled field rejects both edits and submits.
	h.batches = nil
	h.events = nil
	m.edited(5, "changed")
	m.field(5, driver.EventSubmitEditing, "changed")
	if m.view(5).value != "locked" || len(h.events) != 0 {
		t.Fatalf("disabled field value=%q events=%+v", m.view(5).value, h.events)
	}
	if ivs := h.ops("iv"); len(ivs) != 1 || ivs[0] != `[5,"locked"]` {
		t.Fatalf("disabled restore iv = %v", ivs)
	}
}

func TestModalsReportShownAndDismissed(t *testing.T) {
	m, h := mounted()
	// ModalNone reports EventModalShown immediately upon insert.
	m.mount(&driver.MountBatch{Items: []driver.MountItem{
		{Kind: driver.ItemCreate, ID: 4, View: driver.KindModal},
		{Kind: driver.ItemModal, ID: 4, Payload: &driver.ModalConfig{Animation: driver.ModalNone}},
		{Kind: driver.ItemInsert, ID: 4, Parent: 2},
	}})
	if len(h.events) != 1 || h.events[0].Kind != driver.EventModalShown || h.events[0].ID != 4 {
		t.Fatalf("ModalNone events = %+v, want EventModalShown for 4", h.events)
	}
	// Deleting reports EventModalDismissed.
	h.events = nil
	m.mount(&driver.MountBatch{Items: []driver.MountItem{
		{Kind: driver.ItemDelete, ID: 4},
	}})
	if len(h.events) != 1 || h.events[0].Kind != driver.EventModalDismissed || h.events[0].ID != 4 {
		t.Fatalf("delete events = %+v, want EventModalDismissed for 4", h.events)
	}

	// ModalFade waits for its 200ms animation on tick before reporting EventModalShown.
	h.events = nil
	m.mount(&driver.MountBatch{Items: []driver.MountItem{
		{Kind: driver.ItemCreate, ID: 5, View: driver.KindModal},
		{Kind: driver.ItemModal, ID: 5, Payload: &driver.ModalConfig{Animation: driver.ModalFade}},
		{Kind: driver.ItemInsert, ID: 5, Parent: 2},
	}})
	if len(h.events) != 0 {
		t.Fatalf("ModalFade fired early: %+v", h.events)
	}
	m.tick(0)
	m.tick(100 * time.Millisecond)
	if len(h.events) != 0 {
		t.Fatalf("ModalFade fired at 100ms: %+v", h.events)
	}
	m.tick(200 * time.Millisecond)
	if len(h.events) != 1 || h.events[0].Kind != driver.EventModalShown || h.events[0].ID != 5 {
		t.Fatalf("ModalFade at 200ms: %+v, want EventModalShown for 5", h.events)
	}

	// Deleting mid-entrance cancels EventModalShown and emits EventModalDismissed.
	h.events = nil
	m.mount(&driver.MountBatch{Items: []driver.MountItem{
		{Kind: driver.ItemCreate, ID: 6, View: driver.KindModal},
		{Kind: driver.ItemModal, ID: 6, Payload: &driver.ModalConfig{Animation: driver.ModalFade}},
		{Kind: driver.ItemInsert, ID: 6, Parent: 2},
	}})
	m.mount(&driver.MountBatch{Items: []driver.MountItem{
		{Kind: driver.ItemDelete, ID: 6},
	}})
	m.tick(500 * time.Millisecond)
	if len(h.events) != 1 || h.events[0].Kind != driver.EventModalDismissed || h.events[0].ID != 6 {
		t.Fatalf("deleted mid-entrance: %+v, want only EventModalDismissed for 6", h.events)
	}
}

func TestCanvasPaintsAtItsResolutionScale(t *testing.T) {
	m, h := mounted()
	ops := []driver.DrawOp{{Kind: driver.DrawStroke}}
	driver.Apply(&driver.MountBatch{Items: []driver.MountItem{
		{Kind: driver.ItemCreate, ID: 10, View: driver.KindCanvas},
		{Kind: driver.ItemInsert, ID: 10, Parent: 1},
		frame(10, 0, 0, 100, 50),
		{Kind: driver.ItemCanvas, ID: 10, Drawing: &driver.Drawing{Ops: ops, Resolution: 0.5, Upscale: driver.ImageSamplingNearest}},
	}}, m.mount)
	// A new scale comes as the same ops in a new drawing, which paints again.
	for _, r := range []float32{0, 1.5} {
		driver.Apply(&driver.MountBatch{Items: []driver.MountItem{
			{Kind: driver.ItemCanvas, ID: 10, Drawing: &driver.Drawing{Ops: ops, Resolution: r}},
		}}, m.mount)
	}
	want := []fakePaint{{0.5, false}, {1, true}, {1, true}}
	if !slices.Equal(h.paints, want) {
		t.Fatalf("paints = %v, want %v", h.paints, want)
	}
}

func TestImageTintColorEmitsMaskAndRefreshesOnLoadAndResize(t *testing.T) {
	h := &fakeHost{pixelImages: true, maskURL: "data:image/png;base64,AAAA"}
	m := newMounter(h)
	m.mount(&driver.MountBatch{Root: 1, Items: []driver.MountItem{
		{Kind: driver.ItemCreate, ID: 1, View: driver.KindImage},
		frame(1, 0, 0, 100, 50),
		{Kind: driver.ItemImage, ID: 1, Payload: &driver.ImageConfig{
			Source:     driver.ImageSource{URI: "https://example.com/icon.png"},
			ResizeMode: driver.Contain,
			Sampling:   driver.ImageSamplingNearest,
		}},
	}})
	// Untinted image keeps the 4-argument op without mask CSS.
	if got := h.ops("im"); len(got) != 1 || got[0] != `[1,"img","aspectFit","image-rendering:pixelated"]` {
		t.Fatalf("untinted im = %v", got)
	}

	// Setting TintColor switches to a 5-argument op with mask CSS.
	m.mount(&driver.MountBatch{Items: []driver.MountItem{
		{Kind: driver.ItemViewStyle, ID: 1, ViewStyle: &driver.ViewStyle{Opacity: 1, TintColor: driver.RGB(0xff3300)}},
	}})
	ims := h.ops("im")
	last := ims[len(ims)-1]
	for _, want := range []string{
		`background-color:rgba(255,51,0,1);`,
		`mask-image:url(\"data:image/png;base64,AAAA\");`,
		`-webkit-mask-image:url(\"data:image/png;base64,AAAA\");`,
		`mask-size:contain;`,
		`mask-position:50% 50%;`,
		`image-rendering:pixelated;`,
	} {
		if !strings.Contains(last, want) {
			t.Fatalf("tinted im = %s, missing %q", last, want)
		}
	}

	// Reporting natural dimensions fits the mask exactly inside the 100x50 box (20x20 Contain -> 50x50 centered at x=25, y=0).
	m.mount(&driver.MountBatch{Items: []driver.MountItem{
		{Kind: driver.ItemEvents, ID: 1, Events: 1<<driver.EventLoad | 1<<driver.EventLoadEnd},
	}})
	m.imageLoaded(1, 20, 20)
	ims = h.ops("im")
	last = ims[len(ims)-1]
	if !strings.Contains(last, `mask-size:50px 50px;`) || !strings.Contains(last, `mask-position:25px 0px;`) {
		t.Fatalf("fitted tinted im = %s", last)
	}
	if len(h.events) != 2 || h.events[0].Kind != driver.EventLoad || h.events[1].Kind != driver.EventLoadEnd {
		t.Fatalf("imgload events = %+v", h.events)
	}

	// Resizing updates the fitted mask geometry.
	m.mount(&driver.MountBatch{Items: []driver.MountItem{frame(1, 0, 0, 40, 20)}})
	ims = h.ops("im")
	last = ims[len(ims)-1]
	if !strings.Contains(last, `mask-size:20px 20px;`) || !strings.Contains(last, `mask-position:10px 0px;`) {
		t.Fatalf("resized tinted im = %s", last)
	}

	// Clearing TintColor drops the mask CSS.
	m.mount(&driver.MountBatch{Items: []driver.MountItem{
		{Kind: driver.ItemViewStyle, ID: 1, ViewStyle: &driver.ViewStyle{Opacity: 1}},
	}})
	ims = h.ops("im")
	if got := ims[len(ims)-1]; got != `[1,"img","aspectFit","image-rendering:pixelated"]` {
		t.Fatalf("cleared tint im = %s", got)
	}

	// Pixel-buffer images also re-upload when TintColor changes.
	px := image.NewRGBA(image.Rect(0, 0, 4, 4))
	m.mount(&driver.MountBatch{Items: []driver.MountItem{
		{Kind: driver.ItemImage, ID: 1, Payload: &driver.ImageConfig{Source: driver.ImageSource{Pixels: px}}},
	}})
	m.mount(&driver.MountBatch{Items: []driver.MountItem{
		{Kind: driver.ItemViewStyle, ID: 1, ViewStyle: &driver.ViewStyle{Opacity: 1, TintColor: driver.RGBA(0x00ff00, 0.5)}},
	}})
	if len(h.pixelTints) != 2 || h.pixelTints[0] != 0 || h.pixelTints[1] != driver.RGBA(0x00ff00, 0.5) {
		t.Fatalf("pixel tints = %v", h.pixelTints)
	}
}

func TestImageAndVideoSubpackageLoading(t *testing.T) {
	t.Run("image waits for subpackage then emits im", func(t *testing.T) {
		var pending func(error)
		loaded := false
		h := &fakeHost{
			assetPaths: map[string]string{"sprites/hero.png": "/subpackages/art/resources/sprites/hero.png"},
			onLoadAsset: func(src driver.ImageSource, done func(error)) bool {
				if loaded || !strings.HasPrefix(src.URI, "asset:") {
					return true
				}
				pending = done
				return false
			},
		}
		m := newMounter(h)
		m.mount(&driver.MountBatch{Root: 1, Items: []driver.MountItem{
			{Kind: driver.ItemCreate, ID: 1, View: driver.KindImage},
			frame(1, 0, 0, 100, 50),
			{Kind: driver.ItemImage, ID: 1, Payload: &driver.ImageConfig{Source: driver.ImageSource{URI: "asset:sprites/hero.png"}, ResizeMode: driver.Contain}},
		}})
		if ims := h.ops("im"); len(ims) != 0 {
			t.Fatalf("emitted im before subpackage loaded: %v", ims)
		}
		if pending == nil {
			t.Fatal("loadAsset was not asked to load the subpackage")
		}
		loaded = true
		pending(nil)
		ims := h.ops("im")
		if len(ims) != 1 || ims[0] != `[1,"/subpackages/art/resources/sprites/hero.png","aspectFit",""]` {
			t.Fatalf("im ops after subpackage load = %v", ims)
		}
	})

	t.Run("image reports subpackage error", func(t *testing.T) {
		var pending func(error)
		h := &fakeHost{
			onLoadAsset: func(_ driver.ImageSource, done func(error)) bool {
				pending = done
				return false
			},
		}
		m := newMounter(h)
		m.mount(&driver.MountBatch{Root: 1, Items: []driver.MountItem{
			{Kind: driver.ItemCreate, ID: 1, View: driver.KindImage},
			{Kind: driver.ItemEvents, ID: 1, Events: 1<<driver.EventError | 1<<driver.EventLoadEnd},
			{Kind: driver.ItemImage, ID: 1, Payload: &driver.ImageConfig{Source: driver.ImageSource{URI: "asset:sprites/hero.png"}}},
		}})
		pending(errors.New("miniprogram: subpackage art, which holds sprites/hero.png, did not load: network"))
		if ims := h.ops("im"); len(ims) != 0 {
			t.Fatalf("emitted im on failed subpackage: %v", ims)
		}
		if len(h.events) != 2 || h.events[0].Kind != driver.EventError || !strings.Contains(h.events[0].Text, "subpackage art") || h.events[1].Kind != driver.EventLoadEnd {
			t.Fatalf("events = %+v, want EventError with subpackage error + EventLoadEnd", h.events)
		}
	})

	t.Run("deleted or replaced image ignores stale callback", func(t *testing.T) {
		var pending func(error)
		h := &fakeHost{
			onLoadAsset: func(src driver.ImageSource, done func(error)) bool {
				if src.URI == "asset:slow.png" {
					pending = done
					return false
				}
				return true
			},
		}
		m := newMounter(h)
		m.mount(&driver.MountBatch{Root: 1, Items: []driver.MountItem{
			{Kind: driver.ItemCreate, ID: 1, View: driver.KindImage},
			{Kind: driver.ItemEvents, ID: 1, Events: 1<<driver.EventError | 1<<driver.EventLoadEnd},
			{Kind: driver.ItemImage, ID: 1, Payload: &driver.ImageConfig{Source: driver.ImageSource{URI: "asset:slow.png"}}},
		}})
		m.mount(&driver.MountBatch{Items: []driver.MountItem{
			{Kind: driver.ItemImage, ID: 1, Payload: &driver.ImageConfig{Source: driver.ImageSource{URI: "asset:fast.png"}}},
		}})
		pending(errors.New("late failure"))
		if len(h.events) != 0 {
			t.Fatalf("stale callback dispatched events: %+v", h.events)
		}
		if ims := h.ops("im"); len(ims) != 1 || !strings.Contains(ims[0], "/resources/fast.png") {
			t.Fatalf("im ops = %v", ims)
		}
	})

	t.Run("video waits for subpackage and reports error", func(t *testing.T) {
		var pending func(error)
		loaded := false
		h := &fakeHost{
			assetPaths: map[string]string{"clips/intro.mp4": "/subpackages/media/resources/clips/intro.mp4"},
			onLoadAsset: func(_ driver.ImageSource, done func(error)) bool {
				if loaded {
					return true
				}
				pending = done
				return false
			},
		}
		m := newMounter(h)
		m.mount(&driver.MountBatch{Root: 1, Items: []driver.MountItem{
			{Kind: driver.ItemCreate, ID: 1, View: driver.KindVideo},
			{Kind: driver.ItemEvents, ID: 1, Events: 1 << driver.EventError},
			{Kind: driver.ItemVideo, ID: 1, Payload: &driver.VideoConfig{Source: "asset:clips/intro.mp4"}},
		}})
		if vds := h.ops("vd"); len(vds) != 0 {
			t.Fatalf("emitted vd before subpackage loaded: %v", vds)
		}
		pending(errors.New("subpackage media failed"))
		if len(h.events) != 1 || h.events[0].Kind != driver.EventError || !strings.Contains(h.events[0].Text, "subpackage media failed") {
			t.Fatalf("video failure events = %+v", h.events)
		}
		// Retry mount and succeed.
		m.mount(&driver.MountBatch{Items: []driver.MountItem{
			{Kind: driver.ItemVideo, ID: 1, Payload: &driver.VideoConfig{Source: "asset:clips/intro.mp4"}},
		}})
		loaded = true
		pending(nil)
		if vds := h.ops("vd"); len(vds) != 1 || !strings.Contains(vds[0], "/subpackages/media/resources/clips/intro.mp4") {
			t.Fatalf("vd ops after subpackage load = %v", vds)
		}
	})
}

func TestSendInputHidesCaretColorWhenHideCaret(t *testing.T) {
	h := &fakeHost{}
	m := newMounter(h)
	m.mount(&driver.MountBatch{Root: 1, Items: []driver.MountItem{
		{Kind: driver.ItemCreate, ID: 1, View: driver.KindInput},
		{Kind: driver.ItemInput, ID: 1, Payload: &driver.InputConfig{
			HideCaret:  true,
			CaretColor: driver.RGB(0x1f6feb),
		}},
	}})
	fds := h.ops("fd")
	if len(fds) != 1 {
		t.Fatalf("fd ops = %v, want 1", fds)
	}
	if !strings.Contains(fds[0], "caret-color:transparent;") || strings.Contains(fds[0], "rgba(31,111,235") {
		t.Fatalf("hidden caret fd op leaked caret color: %s", fds[0])
	}

	m.mount(&driver.MountBatch{Items: []driver.MountItem{
		{Kind: driver.ItemInput, ID: 1, Payload: &driver.InputConfig{
			HideCaret:  false,
			CaretColor: driver.RGB(0x1f6feb),
		}},
	}})
	fds = h.ops("fd")
	if len(fds) != 2 || !strings.Contains(fds[1], "caret-color:rgba(31,111,235,1);") {
		t.Fatalf("visible caret fd op = %v", fds)
	}
}

func TestMiniGameMountSkipsOpsAndCSS(t *testing.T) {
	h := &fakeHost{}
	m := newMounter(h)
	m.emitOps = false
	m.clock = func() time.Duration { return 42 * time.Millisecond }
	e := NewTextEngine(&approx{})
	at := plain("hello minigame")
	layout := e.Prepare(at).Layout(driver.Size{Width: 200, Height: 20})

	m.mount(&driver.MountBatch{Root: 1, Items: []driver.MountItem{
		{Kind: driver.ItemCreate, ID: 1, View: driver.KindView},
		{Kind: driver.ItemCreate, ID: 2, View: driver.KindText},
		{Kind: driver.ItemCreate, ID: 3, View: driver.KindImage},
		{Kind: driver.ItemCreate, ID: 4, View: driver.KindCanvas},
		{Kind: driver.ItemCreate, ID: 5, View: driver.KindInput},
		{Kind: driver.ItemCreate, ID: 6, View: driver.KindScroll},
		{Kind: driver.ItemInsert, ID: 2, Parent: 1},
		{Kind: driver.ItemInsert, ID: 3, Parent: 1},
		{Kind: driver.ItemInsert, ID: 4, Parent: 1},
		{Kind: driver.ItemInsert, ID: 5, Parent: 1},
		{Kind: driver.ItemInsert, ID: 6, Parent: 1},
		frame(1, 0, 0, 375, 600),
		frame(2, 10, 20, 200, 20),
		frame(3, 10, 50, 100, 100),
		frame(4, 10, 160, 100, 100),
		frame(5, 10, 270, 200, 36),
		frame(6, 10, 320, 355, 200),
		{Kind: driver.ItemViewStyle, ID: 1, ViewStyle: &driver.ViewStyle{
			Opacity:      1,
			Background:   driver.RGB(0x112233),
			CornerRadius: 12,
			BorderWidth:  2,
			BorderColor:  driver.RGB(0xffffff),
			Animation:    driver.KeyframeAnimation{Duration: time.Second, Iterations: 1},
		}},
		{Kind: driver.ItemViewProps, ID: 1, ViewProps: &driver.ViewProps{Label: "Root"}},
		{Kind: driver.ItemEvents, ID: 1, Events: 1 << driver.EventPress},
		{Kind: driver.ItemText, ID: 2, Text: &driver.TextContent{Text: at.Text, Layout: layout}},
		{Kind: driver.ItemImage, ID: 3, Payload: &driver.ImageConfig{Source: driver.ImageSource{URI: "asset:hero.png"}}},
		{Kind: driver.ItemCanvas, ID: 4, Drawing: &driver.Drawing{}},
		{Kind: driver.ItemInput, ID: 5, Payload: &driver.InputConfig{Placeholder: "Type"}},
		{Kind: driver.ItemInputValue, ID: 5, Value: "abc"},
		{Kind: driver.ItemScrollConfig, ID: 6, Payload: &driver.ScrollConfig{Horizontal: true}},
		{Kind: driver.ItemScrollContent, ID: 6, Size: driver.Size{Width: 1000, Height: 200}},
	}})

	if h.submits != 1 {
		t.Fatalf("submits = %d, want 1 (to trigger game.invalidate)", h.submits)
	}
	if len(h.batches) != 0 || cap(m.o.b) != 0 {
		t.Fatalf("m.o allocated in minigame mode: batches=%d cap(m.o.b)=%d", len(h.batches), cap(m.o.b))
	}
	if len(h.paints) != 0 {
		t.Fatalf("paint called %d times in minigame mode, want 0", len(h.paints))
	}
	v1 := m.view(1)
	if v1.css != "" || v1.acss != "" || v1.ax != "" {
		t.Fatalf("CSS/ax formatted in minigame mode: css=%q acss=%q ax=%q", v1.css, v1.acss, v1.ax)
	}
	if v1.animationStart != 42*time.Millisecond {
		t.Fatalf("animationStart = %v, want 42ms", v1.animationStart)
	}
	if m.view(2).layout != layout || m.view(3).image == nil || m.view(4).drawing == nil || m.view(5).value != "abc" || !m.view(6).horizontal {
		t.Fatal("mounter view state was not maintained with emitOps=false")
	}

	// Steady-state updates must perform zero allocations (no m.o buffer, no CSS strings).
	update := &driver.MountBatch{Items: []driver.MountItem{
		frame(2, 12, 24, 200, 20),
		{Kind: driver.ItemViewStyle, ID: 1, ViewStyle: &driver.ViewStyle{
			Opacity:      0.8,
			Background:   driver.RGB(0x223344),
			CornerRadius: 8,
			BorderWidth:  1,
			BorderColor:  driver.RGB(0xabcdef),
		}},
		{Kind: driver.ItemText, ID: 2, Text: &driver.TextContent{Text: at.Text, Layout: layout}},
		{Kind: driver.ItemCanvas, ID: 4, Drawing: &driver.Drawing{}},
		{Kind: driver.ItemScrollContent, ID: 6, Size: driver.Size{Width: 1200, Height: 200}},
	}}
	allocs := testing.AllocsPerRun(50, func() {
		m.mount(update)
	})
	if allocs != 0 {
		t.Fatalf("minigame steady-state mount allocs = %.1f, want 0", allocs)
	}
	if cap(m.o.b) != 0 {
		t.Fatalf("cap(m.o.b) = %d after steady-state mounts, want 0", cap(m.o.b))
	}
}

func TestDeleteReleasesViewTempFiles(t *testing.T) {
	m, h := mounted()
	m.mount(&driver.MountBatch{Items: []driver.MountItem{
		{Kind: driver.ItemCreate, ID: 4, View: driver.KindCanvas},
		{Kind: driver.ItemInsert, ID: 4, Parent: 1},
		frame(4, 0, 0, 40, 40),
		{Kind: driver.ItemCanvas, ID: 4, Drawing: &driver.Drawing{}},
	}})
	m.mount(&driver.MountBatch{Items: []driver.MountItem{
		{Kind: driver.ItemCanvas, ID: 4, Drawing: nil},
		{Kind: driver.ItemDelete, ID: 4},
	}})
	if !slices.Equal(h.released, []driver.NodeID{4, 4}) {
		t.Fatalf("released views = %v, want [4 4]", h.released)
	}
}

func BenchmarkMiniGameMount(b *testing.B) {
	h := &fakeHost{}
	m := newMounter(h)
	m.emitOps = false
	e := NewTextEngine(&approx{})
	at := plain("score 12345")
	layout := e.Prepare(at).Layout(driver.Size{Width: 200, Height: 20})

	m.mount(&driver.MountBatch{Root: 1, Items: []driver.MountItem{
		{Kind: driver.ItemCreate, ID: 1, View: driver.KindView},
		{Kind: driver.ItemCreate, ID: 2, View: driver.KindText},
		{Kind: driver.ItemCreate, ID: 3, View: driver.KindCanvas},
		{Kind: driver.ItemInsert, ID: 2, Parent: 1},
		{Kind: driver.ItemInsert, ID: 3, Parent: 1},
		frame(1, 0, 0, 375, 600),
		frame(2, 10, 10, 200, 20),
		frame(3, 0, 40, 375, 500),
	}})

	update := &driver.MountBatch{Items: []driver.MountItem{
		frame(2, 12, 14, 200, 20),
		{Kind: driver.ItemViewStyle, ID: 1, ViewStyle: &driver.ViewStyle{
			Opacity:      0.9,
			Background:   driver.RGB(0x102030),
			CornerRadius: 6,
		}},
		{Kind: driver.ItemText, ID: 2, Text: &driver.TextContent{Text: at.Text, Layout: layout}},
		{Kind: driver.ItemCanvas, ID: 3, Drawing: &driver.Drawing{}},
	}}

	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		m.mount(update)
	}
	if cap(m.o.b) != 0 {
		b.Fatalf("m.o.b allocated (%d bytes) in minigame mount", cap(m.o.b))
	}
}

type fileCacheHost struct {
	fakeHost
	files  tempFileCache
	onDisk map[string]bool
}

func newFileCacheHost(maxEntries int, maxBytes int64) *fileCacheHost {
	h := &fileCacheHost{onDisk: map[string]bool{}}
	h.files = tempFileCache{
		maxEntries: maxEntries,
		maxBytes:   maxBytes,
		onUnlink:   func(path string) { delete(h.onDisk, path) },
	}
	return h
}

func (h *fileCacheHost) viewImageURL(id driver.NodeID, src driver.ImageSource) string {
	if len(src.Data) == 0 {
		h.files.unpinView(id)
		return h.imageURL(src)
	}
	key := src.Key()
	if h.files.viewPins[id] != key {
		h.files.unpinView(id)
	}
	path, ok := h.files.get(key)
	if !ok {
		h.files.evictFor(key, int64(len(src.Data)))
		path = h.files.nextPath("wxfile://usr", "nsgo-image-", ".png")
		h.onDisk[path] = true
		h.files.put(key, path, int64(len(src.Data)))
	}
	h.files.pinView(id, key)
	return path
}

func (h *fileCacheHost) releaseView(id driver.NodeID) {
	h.fakeHost.releaseView(id)
	h.files.unpinView(id)
	h.files.delete(canvasFileKey(id))
}

func TestMountedByteImagesSurviveOverBudgetWriteRemountAndDelete(t *testing.T) {
	h := newFileCacheHost(4, 256)
	m := newMounter(h)

	// Mount root (1), two parent containers (2, 3), and two byte-sourced images (10, 11).
	imgA := bytes.Repeat([]byte("A"), 80)
	imgB := bytes.Repeat([]byte("B"), 80)
	imgBig := bytes.Repeat([]byte("X"), 512) // exceeds 256-byte budget on its own

	m.mount(&driver.MountBatch{Root: 1, Items: []driver.MountItem{
		{Kind: driver.ItemCreate, ID: 1, View: driver.KindView},
		{Kind: driver.ItemCreate, ID: 2, View: driver.KindView},
		{Kind: driver.ItemCreate, ID: 3, View: driver.KindView},
		{Kind: driver.ItemInsert, ID: 2, Parent: 1},
		{Kind: driver.ItemInsert, ID: 3, Parent: 1},
		{Kind: driver.ItemCreate, ID: 10, View: driver.KindImage},
		{Kind: driver.ItemInsert, ID: 10, Parent: 2},
		{Kind: driver.ItemImage, ID: 10, Payload: &driver.ImageConfig{Source: driver.ImageSource{Data: imgA}}},
		{Kind: driver.ItemCreate, ID: 11, View: driver.KindImage},
		{Kind: driver.ItemInsert, ID: 11, Parent: 2},
		{Kind: driver.ItemImage, ID: 11, Payload: &driver.ImageConfig{Source: driver.ImageSource{Data: imgB}}},
	}})

	pathA, okA := h.files.peek(driver.ImageSource{Data: imgA}.Key())
	pathB, okB := h.files.peek(driver.ImageSource{Data: imgB}.Key())
	if !okA || !okB || !h.onDisk[pathA] || !h.onDisk[pathB] {
		t.Fatalf("initial mounted images missing on disk: A=%q(%v) B=%q(%v)", pathA, h.onDisk[pathA], pathB, h.onDisk[pathB])
	}

	// Mount an over-budget byte-sourced image (12): must NOT unlink A or B.
	m.mount(&driver.MountBatch{Items: []driver.MountItem{
		{Kind: driver.ItemCreate, ID: 12, View: driver.KindImage},
		{Kind: driver.ItemInsert, ID: 12, Parent: 2},
		{Kind: driver.ItemImage, ID: 12, Payload: &driver.ImageConfig{Source: driver.ImageSource{Data: imgBig}}},
	}})
	pathBig, okBig := h.files.peek(driver.ImageSource{Data: imgBig}.Key())
	if !okBig || !h.onDisk[pathBig] {
		t.Fatalf("over-budget image missing on disk: %q", pathBig)
	}
	if !h.onDisk[pathA] || !h.onDisk[pathB] {
		t.Fatalf("over-budget write unlinked mounted image(s): A=%v B=%v", h.onDisk[pathA], h.onDisk[pathB])
	}

	// Remount image 10 under parent 3 (ItemRemove + ItemInsert without resending ItemImage):
	// the component reloads its stored src, which must still be present on disk.
	m.mount(&driver.MountBatch{Items: []driver.MountItem{
		{Kind: driver.ItemRemove, ID: 10},
		{Kind: driver.ItemInsert, ID: 10, Parent: 3},
	}})
	if !h.onDisk[pathA] {
		t.Fatalf("remounted image 10 path %q was unlinked", pathA)
	}

	// Mount 3 more distinct images (total 6 > maxEntries=4): all 6 stay on disk while mounted.
	extraPaths := make([]string, 3)
	for i := range 3 {
		id := driver.NodeID(20 + i)
		data := bytes.Repeat([]byte{byte('C' + i)}, 40)
		m.mount(&driver.MountBatch{Items: []driver.MountItem{
			{Kind: driver.ItemCreate, ID: id, View: driver.KindImage},
			{Kind: driver.ItemInsert, ID: id, Parent: 3},
			{Kind: driver.ItemImage, ID: id, Payload: &driver.ImageConfig{Source: driver.ImageSource{Data: data}}},
		}})
		extraPaths[i], _ = h.files.peek(driver.ImageSource{Data: data}.Key())
	}
	for _, p := range append([]string{pathA, pathB, pathBig}, extraPaths...) {
		if !h.onDisk[p] {
			t.Fatalf("mounted image path %q was evicted while mounted", p)
		}
	}

	// Switching image 12 to an external URL releases its over-budget pin and unlinks pathBig.
	m.mount(&driver.MountBatch{Items: []driver.MountItem{
		{Kind: driver.ItemImage, ID: 12, Payload: &driver.ImageConfig{Source: driver.ImageSource{URI: "https://example.com/photo.jpg"}}},
	}})
	if h.onDisk[pathBig] {
		t.Fatalf("over-budget path %q was not unlinked after view changed source", pathBig)
	}
	if !h.onDisk[pathA] || !h.onDisk[pathB] {
		t.Fatalf("mounted images A/B lost when image 12 changed source: A=%v B=%v", h.onDisk[pathA], h.onDisk[pathB])
	}

	// Deleting view 10 releases its pin; with 5 entries > maxEntries=4, pathA is immediately unlinked.
	m.mount(&driver.MountBatch{Items: []driver.MountItem{
		{Kind: driver.ItemDelete, ID: 10},
	}})
	if h.onDisk[pathA] {
		t.Fatalf("deleted view 10 path %q was not unlinked while over entry ceiling", pathA)
	}
	if !h.onDisk[pathB] {
		t.Fatalf("mounted view 11 path %q was unexpectedly unlinked", pathB)
	}
}

func TestBulkDetachPreservesOrderAndModals(t *testing.T) {
	h := &fakeHost{}
	m := newMounter(h)

	// Mount root (1), 6 children (2..7), a modal (8), and a subtree (parent 9 with children 10, 11).
	initItems := []driver.MountItem{
		{Kind: driver.ItemCreate, ID: 1, View: driver.KindView},
	}
	for id := driver.NodeID(2); id <= 7; id++ {
		initItems = append(initItems,
			driver.MountItem{Kind: driver.ItemCreate, ID: id, View: driver.KindView},
			driver.MountItem{Kind: driver.ItemInsert, ID: id, Parent: 1},
		)
	}
	initItems = append(initItems,
		driver.MountItem{Kind: driver.ItemCreate, ID: 8, View: driver.KindModal},
		driver.MountItem{Kind: driver.ItemInsert, ID: 8, Parent: 1},
		driver.MountItem{Kind: driver.ItemCreate, ID: 9, View: driver.KindView},
		driver.MountItem{Kind: driver.ItemInsert, ID: 9, Parent: 1},
		driver.MountItem{Kind: driver.ItemCreate, ID: 10, View: driver.KindView},
		driver.MountItem{Kind: driver.ItemInsert, ID: 10, Parent: 9},
		driver.MountItem{Kind: driver.ItemCreate, ID: 11, View: driver.KindView},
		driver.MountItem{Kind: driver.ItemInsert, ID: 11, Parent: 9},
		driver.MountItem{Kind: driver.ItemCreate, ID: 12, View: driver.KindView},
	)
	m.mount(&driver.MountBatch{Root: 1, Items: initItems})
	if len(m.modals) != 1 || m.modals[0].id != 8 {
		t.Fatalf("modals after init = %v, want [8]", m.modals)
	}

	// Bulk remove/delete: remove 2, delete 3, delete 5, remove 6, delete modal 8,
	// delete child-before-parent 10, 11, 9, then insert 12 before 7.
	m.mount(&driver.MountBatch{
		Root: 1,
		Items: []driver.MountItem{
			{Kind: driver.ItemRemove, ID: 2},
			{Kind: driver.ItemDelete, ID: 3},
			{Kind: driver.ItemDelete, ID: 5},
			{Kind: driver.ItemRemove, ID: 6},
			{Kind: driver.ItemDelete, ID: 8},
			{Kind: driver.ItemDelete, ID: 10},
			{Kind: driver.ItemDelete, ID: 11},
			{Kind: driver.ItemDelete, ID: 9},
			{Kind: driver.ItemInsert, ID: 12, Parent: 1, Before: 7},
		},
	})

	root := m.view(1)
	wantIDs := []driver.NodeID{4, 12, 7}
	gotIDs := make([]driver.NodeID, len(root.children))
	for i, c := range root.children {
		gotIDs[i] = c.id
		if c.parent != root {
			t.Errorf("child %d parent = %v, want root", c.id, c.parent)
		}
	}
	if !slices.Equal(gotIDs, wantIDs) {
		t.Fatalf("root.children = %v, want %v", gotIDs, wantIDs)
	}
	if len(m.modals) != 0 {
		t.Fatalf("modals after bulk delete = %v, want empty", m.modals)
	}
	for _, id := range []driver.NodeID{2, 6} {
		v := m.view(id)
		if v == nil || v.parent != nil {
			t.Errorf("removed view %d: v=%v parent=%v", id, v, v.parent)
		}
	}
	for _, id := range []driver.NodeID{3, 5, 8, 9, 10, 11} {
		if m.view(id) != nil {
			t.Errorf("deleted view %d still in m.views", id)
		}
	}

	// Trailing bulk delete at end of batch must flush cleanly.
	m.mount(&driver.MountBatch{
		Root: 1,
		Items: []driver.MountItem{
			{Kind: driver.ItemDelete, ID: 4},
			{Kind: driver.ItemDelete, ID: 12},
			{Kind: driver.ItemDelete, ID: 7},
		},
	})
	if len(root.children) != 0 {
		t.Fatalf("root.children after clearing = %d, want 0", len(root.children))
	}
}

// A spring says how long it runs by its Response, with no Duration, and moves a frame by physics on the frame clock rather than a CSS transition.
func TestLayoutSpringWithoutDurationMovesFrame(t *testing.T) {
	spring := &driver.LayoutTransition{Curve: driver.LayoutSpring, Response: 250 * time.Millisecond, DampingRatio: 0.4}
	m, h := mounted()
	h.batches = nil
	moved := frame(2, 50, 0, 10, 10)
	moved.Payload = spring
	m.mount(&driver.MountBatch{Items: []driver.MountItem{moved}})
	if tr := h.ops("tr"); len(tr) != 0 {
		t.Fatalf("tr = %v, want no CSS transition for LayoutSpring", tr)
	}
	if len(m.layoutMotions) != 1 || !m.ticking {
		t.Fatalf("layoutMotions = %d, ticking = %v; want active spring on frame clock", len(m.layoutMotions), m.ticking)
	}
	// The next plain frame ends it and snaps directly to the target frame.
	h.batches = nil
	m.mount(&driver.MountBatch{Items: []driver.MountItem{frame(2, 0, 0, 10, 10)}})
	if len(m.layoutMotions) != 0 {
		t.Fatalf("layoutMotions after a plain frame = %d, want 0", len(m.layoutMotions))
	}
	if f := h.ops("f"); len(f) != 1 || f[0] != "[2,0,0,10,10]" {
		t.Fatalf("f after a plain frame = %v, want [2,0,0,10,10]", f)
	}
}

// TestInsertTransitionFadesItsView checks that an insert's transition fades in the view it inserts alone.
func TestInsertTransitionFadesItsView(t *testing.T) {
	item := func(kind driver.ItemKind, id, parent driver.NodeID) driver.MountItem {
		return driver.MountItem{Kind: kind, ID: id, Parent: parent, View: driver.KindView}
	}
	for _, tc := range []struct {
		name   string
		create driver.LayoutTransition
		want   string
	}{
		{"timed", driver.LayoutTransition{Duration: 200 * time.Millisecond}, `"d":200,`},
		{"delayed", driver.LayoutTransition{Duration: 200 * time.Millisecond, Delay: 50 * time.Millisecond}, `"d":200,"delay":50,`},
		{"spring", driver.LayoutTransition{Curve: driver.LayoutSpring, Response: 250 * time.Millisecond, DampingRatio: 1}, `"d":`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, h := mounted()
			h.batches = nil
			card := item(driver.ItemInsert, 4, 1)
			card.Payload = &tc.create
			m.mount(&driver.MountBatch{Items: []driver.MountItem{
				// A new card holding a new view, in a view that was there.
				item(driver.ItemCreate, 4, 0),
				item(driver.ItemCreate, 5, 0),
				frame(4, 0, 0, 100, 40),
				frame(5, 0, 0, 50, 20),
				item(driver.ItemInsert, 5, 4),
				card,
				// A view that was there moves to the end.
				item(driver.ItemInsert, 2, 1),
			}})
			ka := h.ops("ka")
			if len(ka) != 1 || !strings.HasPrefix(ka[0], "[4,") || !strings.Contains(ka[0], tc.want) {
				t.Fatalf("appearing = %v, want view 4 alone with %s", ka, tc.want)
			}
		})
	}
}

// TestFrameContinuesLayoutTransition checks that a frame that continues a view's layout transition gets the time that is left of it, and that one that says nothing, or comes after its end, moves the view at once.
func TestFrameContinuesLayoutTransition(t *testing.T) {
	h := &fakeHost{}
	m := newMounter(h)
	now := time.Unix(0, 0)
	m.wallNow = func() time.Time { return now }
	goesOn := func(x driver.Points) driver.MountItem {
		it := frame(1, x, 0, 100, 50)
		it.Payload = driver.LayoutContinue{}
		return it
	}
	apply := func(it driver.MountItem) string {
		t.Helper()
		before := len(h.ops("tr"))
		m.mount(&driver.MountBatch{Items: []driver.MountItem{it}})
		if ops := h.ops("tr"); len(ops) > before {
			return ops[len(ops)-1]
		}
		return ""
	}
	m.mount(&driver.MountBatch{Root: 1, Items: []driver.MountItem{{Kind: driver.ItemCreate, ID: 1, View: driver.KindView}, frame(1, 0, 0, 100, 50)}})
	if op := apply(goesOn(10)); op != "" {
		t.Errorf("a view at rest gets the transition %s", op)
	}
	moving := frame(1, 100, 0, 100, 50)
	moving.Payload = &driver.LayoutTransition{Curve: driver.LayoutLinear, Duration: 400 * time.Millisecond}
	apply(moving)
	now = now.Add(100 * time.Millisecond)
	if op := apply(goesOn(120)); !strings.Contains(op, "left 300ms linear 0ms") {
		t.Errorf("a continued frame's transition = %s, want the 300 ms left", op)
	}
	now = now.Add(100 * time.Millisecond)
	if op := apply(goesOn(140)); !strings.Contains(op, "left 200ms linear 0ms") {
		t.Errorf("a frame continued again has the transition %s, want the 200 ms left", op)
	}
	if op := apply(frame(1, 150, 0, 100, 50)); op != `[1,""]` {
		t.Errorf("a plain frame's transition = %s, want none", op)
	}
	moving.Frame.Origin.X = 200
	apply(moving)
	now = now.Add(time.Second)
	if op := apply(goesOn(220)); op != `[1,""]` {
		t.Errorf("a frame after the transition's end has the transition %s, want none", op)
	}
	spring := &driver.LayoutTransition{Curve: driver.LayoutSpring, Response: 250 * time.Millisecond, DampingRatio: 0.4}
	moving.Frame.Origin.X, moving.Payload = 300, spring
	apply(moving)
	m.tick(16 * time.Millisecond)
	m.tick(64 * time.Millisecond)
	if op := apply(goesOn(320)); op != "" {
		t.Errorf("a continued spring emitted CSS transition %s, want physics redirect with no CSS tr", op)
	}
	if len(m.layoutMotions) != 1 || m.view(1).layoutMotion.Target().Origin.X != 320 {
		t.Fatalf("continued spring motion = %+v, want active redirect toward x=320", m.view(1).layoutMotion)
	}
}
