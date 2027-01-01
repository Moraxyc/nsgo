//go:build android && nsgotest

package android

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/linebreaktest"
	"github.com/nsgo-dev/nsgo/internal/testhost"
)

// TestTextRPCLineBreaks lays the engines' shared texts out with StaticLayout.
func TestTextRPCLineBreaks(t *testing.T) {
	linebreaktest.Check(t, lineBreakSurface(t), driver.Font{Size: 14, Weight: 400})
}

func TestTextRPCLineBreaksKeepWords(t *testing.T) {
	linebreaktest.CheckWords(t, lineBreakSurface(t), driver.Font{Size: 14, Weight: 400})
}

// TestTextRPCLineBreaksKeepSmallWords has tab stops nearer than the 20 pixels StaticLayout puts them apart by itself. It counts the tab a line of "tabs" hangs, which reaches past the column at one of these sizes.
func TestTextRPCLineBreaksKeepSmallWords(t *testing.T) {
	linebreaktest.CheckWords(t, lineBreakSurface(t), driver.Font{Size: 4, Weight: 400}, "tabs")
}

func TestTextRPCLineBreaksFillColumns(t *testing.T) {
	linebreaktest.CheckColumns(t, lineBreakSurface(t), driver.Font{Size: 14, Weight: 400})
}

// TestTextRPCLineBreaksFillTheirLines ends a text with one narrow character on a line of its own, which must not slip into the line before.
func TestTextRPCLineBreaksFillTheirLines(t *testing.T) {
	s := lineBreakSurface(t)
	for _, size := range []driver.Points{11, 14, 17} {
		for _, c := range []string{"-", "i", "."} {
			style := driver.TextStyle{Font: driver.Font{Size: size, Weight: 400}, Color: 0x000000ff, LineBreak: driver.LineBreakAnywhere}
			line := strings.Repeat(c, 40)
			p := s.Prepare(&driver.AttributedText{Text: line, Style: style})
			width := p.Measure(driver.Auto).Width + 0.5
			p.Release()
			got, _, _ := linebreaktest.Lines(t, s, driver.AttributedText{Text: line + c, Style: style}, width)
			if !slices.Equal(got, []string{line, c}) {
				t.Errorf("%v points: lines %q", size, got)
			}
		}
	}
}

// TestTextRPCLineBreaksKeepTheText copies a text broken into lines and reads what TalkBack says of it: both are the app's text.
func TestTextRPCLineBreaksKeepTheText(t *testing.T) {
	const text = "git status --short 你好 a/b/c 👩‍👩‍👧‍👦 0123456789"
	ready := make(chan *core.Scope, 1)
	var ref core.Ref
	live, err := testhost.Current().Open(func(cx *core.Scope) core.Node {
		ready <- cx
		return core.View{Style: core.Style{Width: core.Pct(100), Height: core.Pct(100), Padding: core.All(40), AlignItems: core.AlignStart}, Children: []core.Node{
			core.View{Selectable: true, Children: []core.Node{
				core.Text{TestID: "broken", Ref: &ref, Content: text, Style: core.Style{Width: core.Pt(60), FontSize: 16, LineBreak: core.LineBreakAnywhere}},
			}},
		}}
	}, testhost.Options{})
	if err != nil {
		t.Fatal(err)
	}
	s := live.(*testSurface)
	defer s.s.engine.Close()
	cx := <-ready
	s.Sync()
	var views []struct {
		Height float64
		Spoken string
	}
	for deadline := time.Now().Add(5 * time.Second); len(views) != 1 || views[0].Height == 0; time.Sleep(20 * time.Millisecond) {
		metrics, err := s.ask(map[string]any{"op": "view-metrics", "testID": "broken"})
		if time.Now().After(deadline) {
			t.Fatalf("the text did not lay out: %s %v", metrics, err)
		}
		if err == nil {
			views = nil
			json.Unmarshal([]byte(metrics), &views)
		}
	}
	if views[0].Height < 16*4 {
		t.Fatalf("the text is %v points high: its lines did not break", views[0].Height)
	}
	if views[0].Spoken != text {
		t.Errorf("TalkBack reads %q", views[0].Spoken)
	}
	at := make(chan driver.Point, 1)
	cx.Post(func() {
		b, _ := ref.Bounds()
		at <- driver.Point{X: b.Origin.X + 10, Y: b.Origin.Y + 10}
	})
	if err := s.Press(<-at, 800*time.Millisecond, driver.Modifiers{}); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		if err = s.do(map[string]any{"op": "copy-selection", "all": true}); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal(err)
		}
	}
	copied := make(chan string, 1)
	cx.Post(func() { cx.ReadClipboard(func(text string) { copied <- text }) })
	select {
	case got := <-copied:
		if got != text {
			t.Errorf("a copy is %q", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the clipboard did not answer")
	}
}

func lineBreakSurface(t *testing.T) *surface {
	t.Helper()
	live, err := testhost.Current().Open(func(*core.Scope) core.Node { return core.View{} }, testhost.Options{})
	if err != nil {
		t.Fatal(err)
	}
	live.Sync()
	s := live.(*testSurface).s
	if s.protocolFeatures.Load()&featLineBreak == 0 {
		t.Fatal("the runtime was built before texts chose where their lines break")
	}
	return s
}
