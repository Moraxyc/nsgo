//go:build darwin && !ios

package macos

import (
	"testing"

	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/apple"
)

func TestInputReportsDroppedComposition(t *testing.T) {
	for _, mode := range []struct {
		name      string
		multiline bool
	}{{"single-line", false}, {"multiline", true}} {
		t.Run(mode.name, func(t *testing.T) {
			onMain(func() {
				loadAppKit()
				window := objc.ID(apple.Class("NSWindow")).Send(selAlloc).Send(sel("initWithContentRect:styleMask:backing:defer:"),
					apple.Rect(0, 0, 300, 120), uint(0), uint(2), false)
				window.Send(sel("setReleasedWhenClosed:"), false)
				defer window.Send(selRelease)
				s := &surface{window: window, views: make([]*view, 2), animator: driver.NewAnimator(func(driver.Event) {})}
				v := s.create(driver.KindInput, 1)
				s.views[v.id] = v
				defer s.delete(v, false)
				window.Send(sel("contentView")).Send(selAddSubview, v.native)
				v.native.Send(selSetFrame, apple.Rect(0, 0, 300, 120))
				v.configure(&driver.InputConfig{Multiline: mode.multiline, Content: driver.Bounds{Size: driver.Size{Width: 300, Height: 120}}})
				in := v.input
				var events []driver.Event
				in.fs.Events = 1<<driver.EventChangeText | 1<<driver.EventCompositionChange
				in.fs.Dispatch = func(ev driver.Event) { events = append(events, ev) }
				in.value("ab", 0)
				window.Send(sel("makeFirstResponder:"), in.field)
				editor := in.editor()
				if editor == 0 {
					t.Fatal("input has no editor")
				}
				editor.Send(selSetSelRange, apple.NSRange{Location: 2})
				mark := sel("setMarkedText:selectedRange:replacementRange:")
				replacement := apple.NSRange{Location: nsNotFound}
				editor.Send(mark, apple.NSString("r"), apple.NSRange{Location: 1}, replacement)
				if !in.fs.Composing() || in.fs.Known() != "abr" {
					t.Fatalf("reported %q, composing %v; want abr and an active composition", in.fs.Known(), in.fs.Composing())
				}
				events = nil
				editor.Send(mark, apple.NSString(""), apple.NSRange{}, replacement)
				if got := in.text(); got != "ab" {
					t.Fatalf("editor holds %q after dropping marked text, want ab", got)
				}
				if len(events) != 2 || events[0].Kind != driver.EventChangeText || events[0].Text != "ab" ||
					events[1].Kind != driver.EventCompositionChange || !events[1].Finished {
					t.Errorf("after dropping marked text: got %v, want a text change to ab followed by composition end", events)
				}

				editor.Send(sel("insertText:replacementRange:"), apple.NSString("字"), replacement)
				check := func(marked string, replace apple.NSRange, want driver.TextRange) {
					t.Helper()
					events = nil
					editor.Send(mark, apple.NSString(marked), apple.NSRange{Location: uint(len(marked))}, replace)
					for _, e := range events {
						if e.Kind == driver.EventCompositionChange && e.Text == marked {
							if (replace.Length > 0 && (e.Shown == nil || *e.Shown != "ab字")) || (replace.Length == 0 && e.Shown != nil) {
								t.Error("expected the original field value only when starting a replacement")
							}
							if e.CompositionReplacement != want {
								t.Errorf("replacement = %v, want %v", e.CompositionReplacement, want)
							}
							return
						}
					}
					t.Error("missing composition update")
				}
				r := driver.TextRange{Start: 2, End: 3}
				check("w", apple.NSRange{Location: 2, Length: 1}, r)
				check("we", replacement, r)
				if in.text() != "abwe" {
					t.Errorf("updated replacement left %q", in.text())
				}
				events = nil
				editor.Send(mark, apple.NSString(""), apple.NSRange{}, replacement)
				if in.text() != "ab" || len(events) == 0 || !events[len(events)-1].Finished || events[len(events)-1].CompositionReplacement != (driver.TextRange{}) {
					t.Error("dropping the replacement did not clear its range")
				}
				check("x", replacement, driver.TextRange{})
				editor.Send(selUnmarkText)
			})
		})
	}
}

func makeMarkedAttributedString(text string, clauses []struct {
	loc, length uint
	style       int
	segment     int
	lineColor   objc.ID
}) objc.ID {
	a := textAttrs()
	s := objc.ID(apple.Class("NSMutableAttributedString")).Send(selAlloc).Send(sel("initWithString:"), apple.NSString(text))
	for _, cl := range clauses {
		r := apple.NSRange{Location: cl.loc, Length: cl.length}
		if a.underlineStyle != 0 {
			num := objc.ID(apple.Class("NSNumber")).Send(sel("numberWithInteger:"), cl.style)
			s.Send(selAddAttribute, a.underlineStyle, num, r)
		}
		if a.markedClauseSegment != 0 {
			num := objc.ID(apple.Class("NSNumber")).Send(sel("numberWithInteger:"), cl.segment)
			s.Send(selAddAttribute, a.markedClauseSegment, num, r)
		}
		if cl.lineColor != 0 && a.underlineColor != 0 {
			s.Send(selAddAttribute, a.underlineColor, cl.lineColor, r)
		}
	}
	return s
}

func TestInputReportsCompositionSelectionAndClauses(t *testing.T) {
	for _, mode := range []struct {
		name      string
		multiline bool
	}{{"single-line", false}, {"multiline", true}} {
		t.Run(mode.name, func(t *testing.T) {
			onMain(func() {
				loadAppKit()
				window := objc.ID(apple.Class("NSWindow")).Send(selAlloc).Send(sel("initWithContentRect:styleMask:backing:defer:"),
					apple.Rect(0, 0, 300, 120), uint(0), uint(2), false)
				window.Send(sel("setReleasedWhenClosed:"), false)
				defer window.Send(selRelease)
				s := &surface{window: window, views: make([]*view, 2), animator: driver.NewAnimator(func(driver.Event) {})}
				v := s.create(driver.KindInput, 1)
				s.views[v.id] = v
				defer s.delete(v, false)
				window.Send(sel("contentView")).Send(selAddSubview, v.native)
				v.native.Send(selSetFrame, apple.Rect(0, 0, 300, 120))
				v.configure(&driver.InputConfig{Multiline: mode.multiline, Content: driver.Bounds{Size: driver.Size{Width: 300, Height: 120}}})
				in := v.input
				var comps []driver.Event
				in.fs.Events = 1<<driver.EventChangeText | 1<<driver.EventCompositionChange | 1<<driver.EventSelectionChange
				in.fs.Dispatch = func(ev driver.Event) {
					if ev.Kind == driver.EventCompositionChange {
						comps = append(comps, ev)
					}
				}
				in.value("ab", 0)
				window.Send(sel("makeFirstResponder:"), in.field)
				editor := in.editor()
				if editor == 0 {
					t.Fatal("input has no editor")
				}
				editor.Send(selSetSelRange, apple.NSRange{Location: 2})
				mark := sel("setMarkedText:selectedRange:replacementRange:")
				replacement := apple.NSRange{Location: nsNotFound}
				red := objc.ID(apple.Class("NSColor")).Send(sel("redColor"))

				attr1 := makeMarkedAttributedString("zhongwen", []struct {
					loc, length uint
					style       int
					segment     int
					lineColor   objc.ID
				}{
					{0, 5, nsUnderlineStyleThick, 0, red},
					{5, 3, nsUnderlineStyleSingle, 1, 0},
				})
				defer attr1.Send(selRelease)
				editor.Send(mark, attr1, apple.NSRange{Location: 8}, replacement)
				if len(comps) == 0 {
					t.Fatal("expected initial EventCompositionChange")
				}
				first := comps[len(comps)-1]
				if first.Finished || first.Text != "zhongwen" || !first.HasCompositionSelection || first.CompositionSelection != (driver.TextRange{Start: 8, End: 8}) {
					t.Fatalf("initial comp = %+v, want text=zhongwen sel=8..8", first)
				}
				if len(first.Clauses) != 2 || !first.Clauses[0].Thick || first.Clauses[0].Range != (driver.TextRange{Start: 0, End: 5}) || first.Clauses[0].LineColor == 0 ||
					first.Clauses[1].Thick || first.Clauses[1].Range != (driver.TextRange{Start: 5, End: 8}) {
					t.Fatalf("initial clauses = %+v", first.Clauses)
				}

				// Move selection inside marked text (simulating Left x3 and Left to start).
				comps = nil
				editor.Send(selSetSelRange, apple.NSRange{Location: 2 + 5})
				if len(comps) != 1 || !comps[0].HasCompositionSelection || comps[0].CompositionSelection != (driver.TextRange{Start: 5, End: 5}) || len(comps[0].Clauses) != 2 {
					t.Fatalf("after moving caret to 5: comps = %+v", comps)
				}
				comps = nil
				editor.Send(selSetSelRange, apple.NSRange{Location: 2})
				if len(comps) != 1 || !comps[0].HasCompositionSelection || comps[0].CompositionSelection != (driver.TextRange{Start: 0, End: 0}) {
					t.Fatalf("after moving caret to 0: comps = %+v", comps)
				}

				// Attribute-only update on the same text and caret position must report updated clauses.
				comps = nil
				attr2 := makeMarkedAttributedString("zhongwen", []struct {
					loc, length uint
					style       int
					segment     int
					lineColor   objc.ID
				}{
					{0, 5, nsUnderlineStyleSingle, 0, 0},
					{5, 3, nsUnderlineStyleThick, 1, red},
				})
				defer attr2.Send(selRelease)
				editor.Send(mark, attr2, apple.NSRange{Location: 0}, replacement)
				if len(comps) != 1 || len(comps[0].Clauses) != 2 || comps[0].Clauses[0].Thick || !comps[0].Clauses[1].Thick {
					t.Fatalf("after attribute-only clause switch: comps = %+v", comps)
				}

				// Unmarking ends the composition and clears clauses and selection.
				comps = nil
				editor.Send(selUnmarkText)
				if len(comps) != 1 || !comps[0].Finished || comps[0].HasCompositionSelection || comps[0].Clauses != nil {
					t.Fatalf("after unmarkText: comps = %+v", comps)
				}
			})
		})
	}
}
