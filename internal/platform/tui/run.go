//go:build (darwin && !ios) || (linux && !android) || windows

package tui

import (
	"fmt"
	"os"
	"os/signal"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/gdamore/tcell/v3"
	"github.com/gdamore/tcell/v3/color"
	_ "github.com/nsgo-dev/nsgo/desktop/locales"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/engine"
	"github.com/nsgo-dev/nsgo/internal/platform/knownfolder"
	"github.com/nsgo-dev/nsgo/internal/platform/queue"
	"github.com/nsgo-dev/nsgo/internal/syslocale"
)

// Options configure a terminal application. The terminal determines its
// size; the ordinary application width and height do not resize a console.
type Options struct {
	ID, Title  string
	Appearance driver.Appearance
	Components driver.NativeComponents
	OnError    func(error)
}

type surface struct {
	textEngine
	engine        *engine.Engine
	boundEngine   atomic.Pointer[engine.Engine]
	appliedSeq    uint64
	presentedSeq  uint64
	tree          *tree
	screen        tcell.Screen
	batches       queue.Batches
	wake          chan struct{}
	done          chan struct{}
	once          sync.Once
	mu            sync.Mutex
	tasks         []func()
	frameTimer    *time.Timer
	closed        bool
	frame         atomic.Bool
	frameReady    atomic.Bool
	testSize      bool
	width, height int
	previous      *grid
	buttons       tcell.ButtonMask
	pasting       bool
	paste         strings.Builder
	held          map[string]driver.NodeID
	// epoch is when the surface started, for the animations' clock;
	// ticking says a frame for them is due, and animating that they run.
	epoch     time.Time
	ticking   bool
	animating atomic.Bool
}

func terminalEnvironment() driver.Environment {
	osname := driver.OS(runtime.GOOS)
	if runtime.GOOS == "darwin" {
		osname = driver.OSMacOS
	}
	return driver.Environment{OS: osname, Idiom: driver.IdiomDesktop, Pointer: driver.PointerFine, HardwareKeyboard: true, TreeOrder: true, FocusStart: true, Simulated: true, Dark: true, FontScale: 1, PixelRatio: 1, Locale: syslocale.Terminal(), Lifecycle: driver.LifecycleActive, HardwareConcurrency: runtime.NumCPU(), CanvasBackend: driver.CanvasBackendTerminal}
}

func openScreen() (tcell.Screen, error) {
	s, err := tcell.NewScreen()
	if err != nil {
		return nil, fmt.Errorf("terminal: %w", err)
	}
	if err = s.Init(); err != nil {
		s.Fini()
		return nil, fmt.Errorf("terminal: %w (run in an interactive terminal)", err)
	}
	s.EnableMouse()
	s.EnablePaste()
	s.EnableFocus()
	return s, nil
}

func newSurface(screen tcell.Screen) *surface {
	w := &surface{screen: screen, wake: make(chan struct{}, 1), done: make(chan struct{}), epoch: time.Now()}
	w.tree = newTree(func(ev driver.Event) {
		if w.engine != nil {
			w.engine.Dispatch(ev)
		}
	})
	w.tree.dispatchWheel = func(ev driver.Event) bool {
		if w.engine != nil {
			return w.engine.DispatchWheel(ev, 250*time.Millisecond)
		}
		return false
	}
	w.tree.quit = w.stop
	w.tree.post = w.post
	w.tree.locale = terminalEnvironment().Locale
	if screen != nil {
		w.width, w.height = screen.Size()
		w.width, w.height = max(w.width, 1), max(w.height, 1)
		w.tree.title = screen.SetTitle
	} else {
		w.width, w.height = 80, 24
	}
	return w
}

func (w *surface) start(app engine.App, o engine.Options) {
	if o.Size.Width <= 0 || o.Size.Height <= 0 {
		o.Size = driver.Size{Width: driver.Points(w.width) * cellWidth, Height: driver.Points(w.height) * cellHeight}
	}
	w.width, w.height = max(int(o.Size.Width/cellWidth), 1), max(int(o.Size.Height/cellHeight), 1)
	w.tree.width, w.tree.height = w.width, w.height
	w.engine = engine.Start(w, app, o)
	w.engine.SetFrameWindow(true, true)
}

// Run owns the alternate screen and raw mode until the app quits, receives
// an interrupt, or its terminal disappears. Deferred restoration also runs
// while a panic unwinds the application loop.
func Run(app engine.App, o Options) error {
	screen, err := openScreen()
	if err != nil {
		return err
	}
	data, cache, logs := engine.AppDirs(o.ID)
	interrupts := make(chan os.Signal, 1)
	signal.Notify(interrupts, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer signal.Stop(interrupts)
	return runScreenWithComponents(screen, app, o.Title, o.Components, engine.Options{
		Environment: terminalEnvironment(),
		Appearance:  o.Appearance,
		Host:        engine.HostOptions{OnError: o.OnError},
		DataDir:     data,
		CacheDir:    cache,
		LogsDir:     logs,
		ConfigDir:   engine.AppConfigDir(o.ID, data),
		UserDir:     engine.SystemUserDir(knownfolder.Path),
	}, interrupts)
}

func runScreen(screen tcell.Screen, app engine.App, title string, opts engine.Options, signals <-chan os.Signal) error {
	return runScreenWithComponents(screen, app, title, nil, opts, signals)
}

func runScreenWithComponents(screen tcell.Screen, app engine.App, title string, components driver.NativeComponents, opts engine.Options, signals <-chan os.Signal) error {
	defer screen.Fini()
	w := newSurface(screen)
	w.tree.setComponents(components)
	w.bridgeClipboard()
	screen.SetTitle(safeText(title))
	w.start(app, opts)
	defer w.tree.close()
	defer w.engine.Close()
	return w.loop(signals)
}

// bridgeClipboard joins the app's clipboard to the user's terminal's, so
// copies reach other apps and reads see theirs where the terminal answers.
// Tests keep the process's copy alone, as other hosts' tests do.
func (w *surface) bridgeClipboard() {
	screen := w.screen
	w.tree.system = systemClipboard{
		write: func(text string) { screen.SetClipboard([]byte(text)) },
		read: func() bool {
			if !screen.HasClipboard() {
				return false
			}
			screen.GetClipboard()
			round := w.tree.clipboardRound
			time.AfterFunc(clipboardWait, func() {
				w.post(func() {
					if w.tree.clipboardRound == round {
						w.tree.clipboardAnswer("", false)
					}
				})
			})
			return true
		},
	}
}

func (w *surface) stop() {
	w.once.Do(func() {
		w.mu.Lock()
		w.closed = true
		w.tasks = nil
		if w.frameTimer != nil {
			w.frameTimer.Stop()
			w.frameTimer = nil
		}
		w.frame.Store(false)
		w.frameReady.Store(false)
		w.mu.Unlock()
		close(w.done)
	})
}
func (w *surface) stopped() bool {
	select {
	case <-w.done:
		return true
	default:
		return false
	}
}
func (w *surface) notify() {
	select {
	case w.wake <- struct{}{}:
	default:
	}
}
func (w *surface) surfaceEngine() *engine.Engine {
	if eng := w.boundEngine.Load(); eng != nil {
		return eng
	}
	return w.engine
}

func (w *surface) markApplied(seq uint64) {
	w.appliedSeq = max(w.appliedSeq, seq)
	if seq == 0 {
		return
	}
	if eng := w.surfaceEngine(); eng != nil {
		eng.MarkApplied(eng.SurfaceID(), seq)
	}
}

func (w *surface) markPresented(seq uint64) {
	if seq == 0 || seq <= w.presentedSeq {
		return
	}
	w.presentedSeq = seq
	if eng := w.surfaceEngine(); eng != nil {
		eng.MarkPresented(eng.SurfaceID(), seq)
	}
}

// BindEngine implements engine.EngineBinder.
func (w *surface) BindEngine(e *engine.Engine) {
	w.boundEngine.Store(e)
}

// BarrierCapabilities implements engine.BarrierReporter.
func (w *surface) BarrierCapabilities() engine.BarrierCapabilities {
	return engine.BarrierCapabilities{Applied: true, Presented: true}
}

func (w *surface) Mount(b *driver.MountBatch) {
	w.MountCommit(0, b)
}

// MountCommit implements engine.SequencedMounter.
func (w *surface) MountCommit(seq uint64, b *driver.MountBatch) {
	if w.batches.PushCommit(seq, b) {
		w.notify()
	}
}
func (w *surface) RequestFrame() {
	w.mu.Lock()
	if w.closed || w.frame.Load() {
		w.mu.Unlock()
		return
	}
	w.frame.Store(true)
	w.frameTimer = time.AfterFunc(time.Second/60, func() {
		w.mu.Lock()
		if w.closed {
			w.mu.Unlock()
			return
		}
		w.frameTimer = nil
		w.frameReady.Store(true)
		w.mu.Unlock()
		w.notify()
	})
	w.mu.Unlock()
}
func (*surface) SubmitGPU(frame driver.GPUFrame) {
	if frame.OnComplete != nil {
		frame.OnComplete()
	}
}
func (w *surface) post(fn func()) {
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return
	}
	w.tasks = append(w.tasks, fn)
	w.mu.Unlock()
	w.notify()
}
func (w *surface) drain() {
	for _, c := range w.batches.DrainCommits() {
		w.tree.apply(c.Batch)
		w.markApplied(c.Seq)
		if w.stopped() {
			return
		}
	}
	w.mu.Lock()
	tasks := w.tasks
	w.tasks = nil
	w.mu.Unlock()
	for _, f := range tasks {
		if w.stopped() {
			return
		}
		f()
	}
}

func (w *surface) loop(signals <-chan os.Signal) error {
	defer w.stop()
	var events chan tcell.Event
	if w.screen != nil {
		events = w.screen.EventQ()
	}
	for {
		if w.stopped() {
			return nil
		}
		select {
		case <-w.done:
			return nil
		case <-signals:
			return nil
		case <-w.wake:
			w.drain()
			if w.stopped() {
				return nil
			}
			w.mu.Lock()
			ready := w.frameReady.Swap(false)
			if ready {
				w.frame.Store(false)
			}
			w.mu.Unlock()
			if ready && w.engine != nil {
				w.engine.Frame()
			}
		case event, ok := <-events:
			if !ok {
				return nil
			}
			if err := w.event(event); err != nil {
				return err
			}
			if w.stopped() {
				return nil
			}
		}
		w.paint()
	}
}

func termColor(c driver.Color) color.Color {
	if c&255 == 0 {
		return color.Default
	}
	return color.NewRGBColor(int32(c>>24), int32(c>>16&255), int32(c>>8&255))
}

// tick asks for the next frame of the animations, a display frame on.
func (w *surface) tick() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed || w.ticking {
		return
	}
	w.ticking = true
	time.AfterFunc(time.Second/60, func() {
		w.mu.Lock()
		w.ticking = false
		w.mu.Unlock()
		w.notify()
	})
}

func underlineStyleOf(s driver.TextDecorationStyle) tcell.UnderlineStyle {
	switch s {
	case driver.DecorationDouble:
		return tcell.UnderlineStyleDouble
	case driver.DecorationDotted:
		return tcell.UnderlineStyleDotted
	case driver.DecorationDashed:
		return tcell.UnderlineStyleDashed
	case driver.DecorationWavy, driver.DecorationZigzag:
		return tcell.UnderlineStyleCurly
	default:
		return tcell.UnderlineStyleSolid
	}
}

func cellStyle(c *cell) tcell.Style {
	style := tcell.StyleDefault.Foreground(termColor(c.fg)).Background(termColor(c.bg)).
		Bold(c.bold).Italic(c.italic).StrikeThrough(c.strike).Reverse(c.reverse).Dim(c.dim)
	if c.underline {
		style = style.Underline(underlineStyleOf(c.underlineStyle), termColor(c.underlineColor))
	}
	return style
}

func (w *surface) paint() {
	running := w.tree.step(time.Since(w.epoch))
	w.animating.Store(running)
	if running {
		w.tick()
	}
	g := w.tree.render(w.width, w.height)
	if w.screen != nil {
		for y := range g.height {
			for x := range g.width {
				c := g.at(x, y)
				if c.width == 0 {
					continue
				}
				if old := w.previous; old != nil && old.width == g.width && old.height == g.height && *old.at(x, y) == *c {
					continue
				}
				w.screen.Put(x, y, c.text, cellStyle(c))
			}
		}
		w.screen.ShowCursor(g.cursorX, g.cursorY)
		w.screen.Show()
	}
	w.previous = g
	if w.appliedSeq > w.presentedSeq {
		w.markPresented(w.appliedSeq)
	}
}

func modifiers(m tcell.ModMask) driver.Modifiers {
	return driver.Modifiers{Control: m&tcell.ModCtrl != 0, Alt: m&tcell.ModAlt != 0, Shift: m&tcell.ModShift != 0, Platform: m&tcell.ModMeta != 0}
}

func keyOf(ev *tcell.EventKey) (string, string) {
	if ev.Key() == tcell.KeyRune {
		if ev.Str() == " " {
			return "space", " "
		}
		return strings.ToLower(ev.Str()), ev.Str()
	}
	switch ev.Key() {
	case tcell.KeyEnter:
		return "enter", ""
	case tcell.KeyTab, tcell.KeyBacktab:
		return "tab", ""
	case tcell.KeyEscape:
		return "escape", ""
	case tcell.KeyBackspace, tcell.KeyBackspace2:
		return "backspace", ""
	case tcell.KeyPgUp:
		return "pageup", ""
	case tcell.KeyPgDn:
		return "pagedown", ""
	case tcell.KeyPrint:
		return "printscreen", ""
	}
	if ev.Key() >= tcell.KeyCtrlA && ev.Key() <= tcell.KeyCtrlZ {
		return string(rune('a' + ev.Key() - tcell.KeyCtrlA)), ""
	}
	return strings.ToLower(tcell.KeyNames[ev.Key()]), ""
}

func (w *surface) event(ev tcell.Event) error {
	switch ev := ev.(type) {
	case *tcell.EventResize:
		if w.testSize {
			w.previous = nil
			w.screen.Sync()
			return nil
		}
		w.width, w.height = ev.Size()
		w.width, w.height = max(w.width, 1), max(w.height, 1)
		w.tree.width, w.tree.height = w.width, w.height
		w.previous = nil
		w.screen.Sync()
		if w.engine != nil {
			w.engine.Resize(driver.Size{Width: driver.Points(w.width) * cellWidth, Height: driver.Points(w.height) * cellHeight}, driver.Geometry{})
		}
	case *tcell.EventError:
		return fmt.Errorf("terminal: %w", ev)
	case *tcell.EventFocus:
		if w.engine != nil {
			w.engine.SetFrameWindow(true, ev.Focused)
		}
		if !ev.Focused {
			w.tree.aux.Cancel()
			w.tree.pressed = nil
			w.buttons = 0
			for name, id := range w.held {
				if w.engine != nil {
					w.engine.Dispatch(driver.Event{Kind: driver.EventKeyUp, ID: id, Text: name})
				}
			}
			clear(w.held)
		} else {
			w.previous = nil
			w.screen.EnableMouse()
			w.screen.EnablePaste()
			w.screen.EnableFocus()
		}
	case *tcell.EventClipboard:
		w.tree.clipboardAnswer(string(ev.Data()), true)
	case *tcell.EventPaste:
		w.pasting = ev.Start()
		if ev.End() {
			if v := w.tree.typingIn(); v != nil {
				w.tree.pasteText(v, w.paste.String())
			}
			w.paste.Reset()
		}
	case *tcell.EventKey:
		if ev.Pressed() && !modifiers(ev.Modifiers()).HoldsShortcut(false) {
			w.engine.InputModality(driver.ModalityKeyboard)
		}
		name, text := keyOf(ev)
		mods := modifiers(ev.Modifiers())
		if ev.Key() >= tcell.KeyCtrlA && ev.Key() <= tcell.KeyCtrlZ && name != "tab" && name != "enter" && name != "backspace" {
			mods.Control = true
		}
		if ev.Key() == tcell.KeyBacktab {
			mods.Shift = true
		}
		if w.pasting {
			if ev.Pressed() {
				if name == "enter" {
					text = "\n"
				}
				if name == "tab" {
					text = "\t"
				}
				w.paste.WriteString(text)
			}
			return nil
		}
		if !ev.Pressed() {
			w.reportKey(name, mods, false, false)
			return nil
		}
		if w.tree.overlay() {
			// An alert or a menu takes every key from the app.
			w.tree.key(name, text, mods, ev.Repeat() > 1)
			return nil
		}
		consumed := w.reportKey(name, mods, true, ev.Repeat() > 1)
		if !consumed && !w.tree.key(name, text, mods, ev.Repeat() > 1) && isBareCtrlC(name, mods) {
			w.stop()
		}
		// Older protocols have no releases: bracket each observed press,
		// rather than leaving KeysDown stuck until the next focus change.
		if w.screen == nil || w.screen.KeyboardProtocol() == tcell.LegacyKeyboard || w.screen.KeyboardProtocol() == tcell.XTermKeyboard {
			w.reportKey(name, mods, false, false)
		}
	case *tcell.EventMouse:
		w.engine.InputModality(driver.ModalityPointer)
		x, y := ev.Position()
		p := driver.Point{X: (driver.Points(x) + 0.5) * cellWidth, Y: (driver.Points(y) + 0.5) * cellHeight}
		mods := modifiers(ev.Modifiers())
		buttons := ev.Buttons()
		w.tree.aux.Move(p)
		// Terminals report the secondary (Button2) and middle (Button3) buttons.
		for _, b := range [...]struct {
			mask tcell.ButtonMask
			btn  driver.MouseButton
		}{{tcell.Button2, driver.MouseButtonRight}, {tcell.Button3, driver.MouseButtonMiddle}} {
			if buttons&b.mask != 0 && w.buttons&b.mask == 0 {
				w.tree.auxDown(b.btn, p)
			}
		}
		if buttons&tcell.Button2 != 0 && w.buttons&tcell.Button2 == 0 {
			w.tree.contextMenu(p, mods)
		}
		if buttons&tcell.WheelUp != 0 {
			w.tree.wheel(p, driver.Point{Y: -3 * cellHeight}, mods)
		}
		if buttons&tcell.WheelDown != 0 {
			w.tree.wheel(p, driver.Point{Y: 3 * cellHeight}, mods)
		}
		if buttons&tcell.WheelLeft != 0 {
			w.tree.wheel(p, driver.Point{X: -6 * cellWidth}, mods)
		}
		if buttons&tcell.WheelRight != 0 {
			w.tree.wheel(p, driver.Point{X: 6 * cellWidth}, mods)
		}
		if buttons&tcell.Button1 != 0 && w.buttons&tcell.Button1 == 0 {
			w.tree.mouseDown(p, mods)
		}
		if buttons&tcell.Button1 == 0 && w.buttons&tcell.Button1 != 0 {
			w.tree.mouseUp(p, mods)
		}
		if buttons&tcell.Button2 == 0 && w.buttons&tcell.Button2 != 0 {
			w.tree.auxUp(driver.MouseButtonRight, p, mods)
		}
		if buttons&tcell.Button3 == 0 && w.buttons&tcell.Button3 != 0 {
			w.tree.auxUp(driver.MouseButtonMiddle, p, mods)
		}
		w.tree.hover(p, mods)
		w.buttons = buttons
	}
	return nil
}

func (w *surface) reportKey(name string, mods driver.Modifiers, down, repeat bool) bool {
	if !down {
		if id, ok := w.held[name]; ok {
			delete(w.held, name)
			w.engine.Dispatch(driver.Event{Kind: driver.EventKeyUp, ID: id, Text: name, Modifiers: mods})
		}
		return false
	}
	v := w.tree.focus
	passes := passesAround(v, name, mods)
	if v != nil && v.kind == driver.KindInput && !passes {
		return false
	}
	var id driver.NodeID
	if passes || v != nil && v.events.Has(driver.EventKeyDown) {
		id = v.id
	} else if !w.tree.heldKeys {
		return false
	}
	if w.held == nil {
		w.held = map[string]driver.NodeID{}
	}
	if old, exists := w.held[name]; exists {
		id, repeat = old, true
	} else {
		w.held[name] = id
	}
	kind := driver.EventKeyUp
	if down {
		kind = driver.EventKeyDown
	}
	ev := driver.Event{Kind: kind, ID: id, Text: name, Modifiers: mods, Repeat: repeat}
	if down && id != 0 {
		return w.engine.DispatchKeyDown(ev)
	}
	w.engine.Dispatch(ev)
	return false
}

// passesAround reports whether key name, going down with mods, passes on from text field v, focused (driver.InputPassesKey), to a view around it that hears keys, which hears it before the field does.
func passesAround(v *view, name string, mods driver.Modifiers) bool {
	if v == nil || v.kind != driver.KindInput || !driver.InputPassesKey(name, mods, v.input.Multiline, false) {
		return false
	}
	for p := v.parent; p != nil; p = p.parent {
		if p.events.Has(driver.EventKeyDown) {
			return true
		}
	}
	return false
}
