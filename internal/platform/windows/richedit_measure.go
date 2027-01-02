//go:build windows

package windows

// A multiline input's height, from RichEdit itself: it breaks lines by a rule of its own, not DirectWrite's, such as filling a line before a long word where DirectWrite starts the word on the next, so a field measured with a Text's layout was too short or too tall for its editor.

import (
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/field"
)

// PrepareInput implements driver.InputTextEngine.
func (w *window) PrepareInput(t *driver.AttributedText, ratio float32) driver.PreparedInput {
	text := t.Text
	if strings.HasSuffix(text, "\n\u200b") {
		// The core holds the last, empty line open for DirectWrite; RichEdit counts it as it is.
		text = strings.TrimSuffix(text, "\u200b")
	}
	return &preparedInput{PreparedText: w.Prepare(t), scale: float64(ratio), text: text, style: t.Style}
}

// preparedInput is a multiline input's value: DirectWrite's, but as tall as RichEdit lays it out.
type preparedInput struct {
	driver.PreparedText
	scale float64
	text  string
	style driver.TextStyle

	// The last answer, as a layout asks more than once.
	width    driver.Points
	tall     driver.Points
	measured bool

	asked bool // whether inputMeasurer may keep an editor for it
}

// Measure returns the size of the value wrapped at maxWidth.
func (p *preparedInput) Measure(maxWidth driver.Points) driver.Size {
	size := p.PreparedText.Measure(maxWidth)
	if !maxWidth.IsAuto() {
		size.Height = p.Height(maxWidth)
	}
	return size
}

// Height implements driver.PreparedInput.
func (p *preparedInput) Height(maxWidth driver.Points) driver.Points {
	if p.measured && p.width == maxWidth {
		return p.tall
	}
	if !maxWidth.IsAuto() && richEditAvailable() {
		if h, ok := inputMeasurer.height(p, float32(maxWidth)); ok {
			p.width, p.tall, p.measured = maxWidth, driver.Points(h), true
			return p.tall
		}
	}
	return p.PreparedText.Measure(maxWidth).Height
}

// Release implements driver.PreparedText.
func (p *preparedInput) Release() {
	p.PreparedText.Release()
	if p.asked {
		p.asked = false
		inputMeasurer.do(func() { inputMeasurer.leave(p) })
	}
}

const (
	// measuringEditors is how many values are kept laid out at most, in each text mode. A key in a field whose value is lays out the changed paragraph alone; beyond these a value takes another's place, laid out whole.
	measuringEditors = 4
	// measuringEditorIdle is about how long a value no field has is kept for the one that replaces it, which the core prepares after it let go of the old one. Then it is cleared, as it is the user's text.
	measuringEditorIdle = time.Second
)

// richEditMeasurer lays inputs' values out in RichEdits that are never shown, on a thread of its own, as text services stay on the thread that made them and the engine measures on another than the windows'. The thread reads no messages, as RichEdit makes no window on it (TestMeasuringThreadHasNoWindows).
type richEditMeasurer struct {
	start sync.Once
	calls chan func()

	editors []*measuringEditor // the thread's, the last used at the end
}

// measuringEditor is a RichEdit that holds a value in its style, and which prepared inputs were measured in it as it is.
type measuringEditor struct {
	h     *richEditHost
	text  string
	style driver.TextStyle
	users map[*preparedInput]bool
}

// left reports whether e holds a value no field has.
func (e *measuringEditor) left() bool { return len(e.users) == 0 && e.text != "" }

var inputMeasurer richEditMeasurer

// height returns how tall RichEdit lays p's text out, wrapped at width.
func (m *richEditMeasurer) height(p *preparedInput, width float32) (height float32, ok bool) {
	p.asked = true
	m.do(func() {
		if e := m.editor(p, width); e != nil {
			height, ok = e.h.contentHeight()
		}
	})
	return height, ok
}

// do runs fn on the measuring thread and waits for it.
func (m *richEditMeasurer) do(fn func()) {
	m.start.Do(func() {
		m.calls = make(chan func())
		go m.serve()
	})
	done := make(chan struct{})
	m.calls <- func() {
		defer close(done)
		fn()
	}
	<-done
}

func (m *richEditMeasurer) serve() {
	runtime.LockOSThread()
	var idle <-chan time.Time
	for {
		select {
		case fn := <-m.calls:
			fn()
			if idle == nil && slices.ContainsFunc(m.editors, (*measuringEditor).left) {
				idle = time.After(measuringEditorIdle)
			}
		case <-idle:
			idle = nil
			for _, e := range m.editors {
				if e.left() {
					// Emptied but not closed: ShutdownTextServices crashes on this thread.
					e.h.setText("")
					e.text = ""
				}
			}
		}
	}
}

// leave has no editor kept for p.
func (m *richEditMeasurer) leave(p *preparedInput) {
	for _, e := range m.editors {
		delete(e.users, p)
	}
}

// editor returns an editor that holds p's text in its style, wrapped at width: one that does already, the unused one that has the least to change, a new one, or the one used longest ago.
func (m *richEditMeasurer) editor(p *preparedInput, width float32) *measuringEditor {
	rich := richEditRich(driver.InputConfig{Multiline: true, Style: p.style})
	best, least := -1, 0
	oldest, alike := -1, 0 // of those in its text mode, which an editor keeps
	for i, e := range m.editors {
		if e.h.rich != rich {
			continue
		}
		if alike++; oldest < 0 {
			oldest = i
		}
		same := e.style.Equal(p.style)
		if same && e.text == p.text {
			best = i
			break
		}
		if len(e.users) > 0 {
			continue
		}
		change := len(e.text) + len(p.text)
		if same {
			start, end, insert := field.Replaced(e.text, p.text)
			change = end - start + len(insert)
		}
		if best < 0 || change < least {
			best, least = i, change
		}
	}
	if best < 0 && alike >= measuringEditors {
		best = oldest
	}
	var e *measuringEditor
	if best < 0 {
		e = &measuringEditor{users: map[*preparedInput]bool{}}
	} else {
		e = m.editors[best]
		m.editors = slices.Delete(m.editors, best, best+1)
	}
	if !e.hold(p, width) {
		return nil
	}
	m.editors = append(m.editors, e)
	return e
}

// hold gives e p's text in its style, wrapped at width, and reports whether it could.
func (e *measuringEditor) hold(p *preparedInput, width float32) bool {
	restyled := !e.style.Equal(p.style)
	// What only the shown field does, such as its spell checking, is left out.
	config := driver.InputConfig{Multiline: true, Readonly: true, NoAutoCorrect: true, HideCaret: true, Style: p.style}
	switch {
	case e.h == nil:
		e.h = makeRichEditHost(&richEditHost{in: &textInput{config: config}, measureScale: p.scale})
		if e.h == nil {
			return false
		}
		e.h.suppressNotify++
		e.h.activate()
		restyled = true
	case restyled:
		e.h.in.config = config
		e.h.applyAllConfig(false)
	}
	e.h.measureScale = p.scale
	set := func() {
		// Empty until it has its width, as each change of a long text's costs a layout, the slowest at a new editor's, which has none and breaks after each character.
		e.h.setText("")
		e.h.resize(width, 1)
		// Set as a field opens with it, not inserted, which is four times as fast but breaks some Thai and Hindi lines elsewhere.
		e.h.setText(p.text)
	}
	switch {
	case restyled:
		// The text too, for RichEdit to pick the fonts of characters the style's lacks.
		set()
	case e.text != p.text:
		// What changed alone, as in the field: RichEdit lays out only those paragraphs again.
		e.h.replaceText(e.text, p.text)
		e.h.sendMessage(emEmptyUndoBuffer, 0, 0)
		if e.h.getText() != p.text {
			// Replacing the last line break leaves one.
			set()
		}
	}
	e.h.resize(width, 1)
	if restyled || e.text != p.text {
		clear(e.users)
	}
	e.text, e.style = p.text, p.style
	e.users[p] = true
	return true
}
