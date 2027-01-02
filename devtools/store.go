//go:build !nsgo_release || nsgodev || nsgoautomation || nsgotest || nsgodevtools

package devtools

import (
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	idev "github.com/nsgo-dev/nsgo/internal/devtools"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/logging"
)

const (
	maxBufferedLogs     = 500
	maxBufferedCommits  = 200
	maxBufferedMessages = 20
)

type logEntry struct {
	id      uint64
	at      time.Time
	level   LogLevel
	message string
}

type commitEntry struct {
	id      uint64
	graph   int
	surface int
	items   int
	took    time.Duration
	causes  *driver.Causes
	at      time.Time
}

type messageEntry struct {
	id  uint64
	at  time.Time
	msg Message
}

type stateSub struct {
	key string
	fn  func(any)
}

type pluginEntry struct {
	id  string
	ctx *Context
}

type dockRecord struct {
	token uint64
	entry DockEntry
}

type commandRecord struct {
	token uint64
	cmd   Command
}

type panelListener struct {
	surface       idev.Surface
	pendingMain   atomic.Bool
	pendingLogs   atomic.Bool
	pendingCommit atomic.Bool
	onMain        func()
	onLogs        func()
	onCommits     func()
}

func (l *panelListener) notifyMain() {
	if l.surface == nil || l.onMain == nil || !l.pendingMain.CompareAndSwap(false, true) {
		return
	}
	l.surface.Post(func() {
		l.pendingMain.Store(false)
		l.onMain()
	})
}

func (l *panelListener) notifyLogs() {
	if l.surface == nil || l.onLogs == nil || !l.pendingLogs.CompareAndSwap(false, true) {
		return
	}
	l.surface.Post(func() {
		l.pendingLogs.Store(false)
		l.onLogs()
	})
}

func (l *panelListener) notifyCommits() {
	if l.surface == nil || l.onCommits == nil || !l.pendingCommit.CompareAndSwap(false, true) {
		return
	}
	l.surface.Post(func() {
		l.pendingCommit.Store(false)
		l.onCommits()
	})
}

type panelStore struct {
	mu sync.Mutex

	installed bool
	cfg       config

	open           bool
	paletteOpen    bool
	revealed       bool
	activeDock     string
	dockBottom     bool
	highlight      bool
	layout         bool
	picking        bool
	profilerPaused bool

	pickSeq       uint64
	pickedSurface idev.Surface
	pickedNodeID  uint32

	nextToken     uint64
	nextLogID     uint64
	logs          []logEntry
	logHead       int
	errorCount    int
	nextCommitID  uint64
	commits       []commitEntry
	commitHead    int
	nextMessageID uint64
	messages      []messageEntry

	plugins  []pluginEntry
	docks    []dockRecord
	commands []commandRecord
	state    map[string]any
	stateSub []*stateSub

	listeners     map[*panelListener]struct{}
	surfaces      []idev.Surface
	inspectTarget idev.Surface

	removeLogObs     func()
	removeCommitObs  func()
	removeSurfaceObs func()
}

var store = &panelStore{
	cfg:        defaultConfig(),
	activeDock: dockElements,
	state:      map[string]any{},
	listeners:  map[*panelListener]struct{}{},
}

func init() {
	installImpl()
}

func installImpl(opts ...Option) {
	store.mu.Lock()
	cfg := store.cfg
	if !store.installed {
		cfg = defaultConfig()
	}
	cfg.startOpen = false
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	store.cfg = cfg
	if cfg.startOpen {
		store.open = true
		store.revealed = true
	} else if !store.open && cfg.visibility == VisibilityHidden {
		store.revealed = false
	}
	first := !store.installed
	store.installed = true
	if first {
		idev.Enabled = true
		driver.TraceCauses = true
		idev.MountPanel = store.mountPanel
		store.removeLogObs = logging.AddObserver(func(level logging.Level, message string) {
			store.appendLog(LogLevel(level), message)
		})
		store.removeCommitObs = idev.AddCommitListener(store.appendCommit)
		store.removeSurfaceObs = idev.AddSurfaceListener(store.broadcast)
	}
	store.mu.Unlock()
	store.broadcast()
}

func setOpenImpl(open bool) {
	store.mu.Lock()
	if store.open == open && !store.paletteOpen {
		store.mu.Unlock()
		return
	}
	store.open = open
	if open {
		store.revealed = true
	} else {
		store.paletteOpen = false
	}
	store.mu.Unlock()
	store.broadcast()
}

func toggleImpl() {
	store.mu.Lock()
	store.open = !store.open
	if store.open {
		store.revealed = true
	} else {
		store.paletteOpen = false
	}
	store.mu.Unlock()
	store.broadcast()
}

func isOpenImpl() bool {
	store.mu.Lock()
	defer store.mu.Unlock()
	return store.open
}

func activateDockImpl(id string) {
	if id == "" {
		return
	}
	store.mu.Lock()
	store.activeDock = id
	store.open = true
	store.revealed = true
	store.paletteOpen = false
	store.mu.Unlock()
	store.broadcast()
}

func openPaletteImpl() {
	store.mu.Lock()
	store.open = true
	store.revealed = true
	store.paletteOpen = true
	store.mu.Unlock()
	store.broadcast()
}

func (s *panelStore) setPaletteOpen(open bool) {
	s.mu.Lock()
	if s.paletteOpen == open {
		s.mu.Unlock()
		return
	}
	s.paletteOpen = open
	s.mu.Unlock()
	s.broadcast()
}

func (s *panelStore) setActiveDock(id string) {
	s.mu.Lock()
	if s.activeDock == id && !s.paletteOpen {
		s.mu.Unlock()
		return
	}
	s.activeDock = id
	s.paletteOpen = false
	s.mu.Unlock()
	s.broadcast()
}

func usePluginImpl(plugin Plugin) func() {
	if plugin.Setup == nil {
		return func() {}
	}
	ctx := newContext("")
	var replaced *Context
	store.mu.Lock()
	if plugin.ID != "" {
		if idx := slices.IndexFunc(store.plugins, func(p pluginEntry) bool { return p.id == plugin.ID }); idx >= 0 {
			replaced = store.plugins[idx].ctx
			store.plugins[idx] = pluginEntry{id: plugin.ID, ctx: ctx}
		} else {
			store.plugins = append(store.plugins, pluginEntry{id: plugin.ID, ctx: ctx})
		}
	} else {
		store.plugins = append(store.plugins, pluginEntry{ctx: ctx})
	}
	store.mu.Unlock()

	if replaced != nil {
		replaced.dispose()
	}
	plugin.Setup(ctx)

	var once sync.Once
	return func() {
		once.Do(func() {
			store.mu.Lock()
			store.plugins = slices.DeleteFunc(store.plugins, func(p pluginEntry) bool { return p.ctx == ctx })
			store.mu.Unlock()
			ctx.dispose()
		})
	}
}

func registerDockImpl(entry DockEntry) func() {
	if entry.ID == "" || entry.Render == nil {
		return func() {}
	}
	if entry.Title == "" {
		entry.Title = entry.ID
	}
	if entry.Category == "" {
		entry.Category = CategoryCustom
	}
	store.mu.Lock()
	store.nextToken++
	tok := store.nextToken
	rec := dockRecord{token: tok, entry: entry}
	idx := slices.IndexFunc(store.docks, func(d dockRecord) bool { return d.entry.ID == entry.ID })
	if idx >= 0 {
		store.docks[idx] = rec
	} else {
		store.docks = append(store.docks, rec)
	}
	store.mu.Unlock()
	store.broadcast()

	var once sync.Once
	return func() {
		once.Do(func() {
			store.mu.Lock()
			before := len(store.docks)
			store.docks = slices.DeleteFunc(store.docks, func(d dockRecord) bool { return d.token == tok })
			removed := len(store.docks) != before
			if removed && store.activeDock == entry.ID {
				store.activeDock = dockElements
			}
			store.mu.Unlock()
			if removed {
				store.broadcast()
			}
		})
	}
}

func registerCommandImpl(cmd Command) func() {
	if cmd.ID == "" {
		return func() {}
	}
	if cmd.Title == "" {
		cmd.Title = cmd.ID
	}
	store.mu.Lock()
	store.nextToken++
	tok := store.nextToken
	rec := commandRecord{token: tok, cmd: cmd}
	idx := slices.IndexFunc(store.commands, func(c commandRecord) bool { return c.cmd.ID == cmd.ID })
	if idx >= 0 {
		store.commands[idx] = rec
	} else {
		store.commands = append(store.commands, rec)
	}
	store.mu.Unlock()
	store.broadcast()

	var once sync.Once
	return func() {
		once.Do(func() {
			store.mu.Lock()
			before := len(store.commands)
			store.commands = slices.DeleteFunc(store.commands, func(c commandRecord) bool { return c.token == tok })
			removed := len(store.commands) != before
			store.mu.Unlock()
			if removed {
				store.broadcast()
			}
		})
	}
}

func findCommandRun(list []Command, id string) func() {
	for _, c := range list {
		if c.ID == id {
			return c.Run
		}
		if run := findCommandRun(c.Children, id); run != nil {
			return run
		}
	}
	return nil
}

func executeCommandImpl(id string) bool {
	if id == "" {
		return false
	}
	switch id {
	case cmdTogglePick:
		store.setPick(!store.snapshot().picking)
		return true
	case cmdToggleHighlight:
		store.setHighlight(!store.snapshot().highlight)
		return true
	case cmdToggleLayout:
		store.setLayout(!store.snapshot().layout)
		return true
	case cmdClearLogs:
		ClearLogs()
		return true
	case cmdClearCommits:
		store.clearCommits()
		return true
	case cmdToggleDock:
		store.toggleDockBottom()
		return true
	}

	store.mu.Lock()
	cmds := make([]Command, len(store.commands))
	for i, r := range store.commands {
		cmds[i] = r.cmd
	}
	store.mu.Unlock()

	run := findCommandRun(cmds, id)
	if run == nil {
		return false
	}
	run()
	return true
}

func pushMessageImpl(msg Message) {
	if msg.Title == "" && msg.Text == "" {
		return
	}
	store.mu.Lock()
	store.nextMessageID++
	store.messages = append(store.messages, messageEntry{
		id:  store.nextMessageID,
		at:  time.Now(),
		msg: msg,
	})
	if len(store.messages) > maxBufferedMessages {
		excess := len(store.messages) - maxBufferedMessages
		copy(store.messages, store.messages[excess:])
		clear(store.messages[maxBufferedMessages:])
		store.messages = store.messages[:maxBufferedMessages]
	}
	store.mu.Unlock()
	store.broadcast()
}

func clearMessagesImpl() {
	store.mu.Lock()
	store.messages = nil
	store.mu.Unlock()
	store.broadcast()
}

func (s *panelStore) dismissMessage(id uint64) {
	s.mu.Lock()
	s.messages = slices.DeleteFunc(s.messages, func(m messageEntry) bool { return m.id == id })
	s.mu.Unlock()
	s.broadcast()
}

func setStateImpl(key string, value any) {
	if key == "" {
		return
	}
	store.mu.Lock()
	store.state[key] = value
	var subs []func(any)
	for _, sub := range store.stateSub {
		if sub.key == key {
			subs = append(subs, sub.fn)
		}
	}
	store.mu.Unlock()
	for _, fn := range subs {
		fn(value)
	}
	store.broadcast()
}

func getStateImpl(key string) (any, bool) {
	store.mu.Lock()
	defer store.mu.Unlock()
	v, ok := store.state[key]
	return v, ok
}

func subscribeStateImpl(key string, fn func(any)) func() {
	if key == "" || fn == nil {
		return func() {}
	}
	sub := &stateSub{key: key, fn: fn}
	store.mu.Lock()
	store.stateSub = append(store.stateSub, sub)
	store.mu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			store.mu.Lock()
			store.stateSub = slices.DeleteFunc(store.stateSub, func(s *stateSub) bool { return s == sub })
			store.mu.Unlock()
		})
	}
}

func logImpl(level LogLevel, message string) {
	store.appendLog(level, message)
}

func clearLogsImpl() {
	store.mu.Lock()
	hadErrors := store.errorCount > 0
	clear(store.logs)
	store.logs = store.logs[:0]
	store.logHead = 0
	store.errorCount = 0
	store.mu.Unlock()
	store.broadcastLogs()
	if hadErrors {
		store.broadcast()
	}
}

func (s *panelStore) appendLog(level LogLevel, message string) {
	s.mu.Lock()
	s.nextLogID++
	entry := logEntry{
		id:      s.nextLogID,
		at:      time.Now(),
		level:   level,
		message: message,
	}
	prevErr := s.errorCount
	if len(s.logs) < maxBufferedLogs {
		s.logs = append(s.logs, entry)
	} else {
		if s.logs[s.logHead].level == LogError {
			s.errorCount--
		}
		s.logs[s.logHead] = entry
		s.logHead++
		if s.logHead == maxBufferedLogs {
			s.logHead = 0
		}
	}
	if level == LogError {
		s.errorCount++
	}
	errChanged := s.errorCount != prevErr
	s.mu.Unlock()
	s.broadcastLogs()
	if errChanged {
		s.broadcast()
	}
}

func (s *panelStore) appendCommit(rec idev.CommitRecord) {
	s.mu.Lock()
	if s.profilerPaused {
		s.mu.Unlock()
		return
	}
	s.nextCommitID++
	entry := commitEntry{
		id:      s.nextCommitID,
		graph:   rec.Graph,
		surface: rec.Surface,
		items:   rec.Items,
		took:    rec.Took,
		causes:  rec.Causes,
		at:      rec.At,
	}
	if len(s.commits) < maxBufferedCommits {
		s.commits = append(s.commits, entry)
	} else {
		s.commits[s.commitHead] = entry
		s.commitHead++
		if s.commitHead == maxBufferedCommits {
			s.commitHead = 0
		}
	}
	open := s.open
	s.mu.Unlock()
	if open {
		s.broadcastCommits()
	}
}

func (s *panelStore) clearCommits() {
	s.mu.Lock()
	clear(s.commits)
	s.commits = s.commits[:0]
	s.commitHead = 0
	s.mu.Unlock()
	s.broadcastCommits()
}

func (s *panelStore) toggleProfilerPaused() {
	s.mu.Lock()
	s.profilerPaused = !s.profilerPaused
	s.mu.Unlock()
	s.broadcast()
}

func (s *panelStore) toggleDockBottom() {
	s.mu.Lock()
	s.dockBottom = !s.dockBottom
	s.mu.Unlock()
	s.broadcast()
}

func (s *panelStore) setHighlight(on bool) {
	s.mu.Lock()
	s.highlight = on
	targets := slices.Clone(s.surfaces)
	s.mu.Unlock()
	for _, surf := range targets {
		target := surf
		target.Post(func() { target.Highlight(on) })
	}
	s.broadcast()
}

func (s *panelStore) setLayout(on bool) {
	s.mu.Lock()
	s.layout = on
	targets := slices.Clone(s.surfaces)
	s.mu.Unlock()
	for _, surf := range targets {
		target := surf
		target.Post(func() { target.Layout(on) })
	}
	s.broadcast()
}

func (s *panelStore) onSurfaceLayout(from idev.Surface, on bool) {
	s.mu.Lock()
	if s.layout == on {
		s.mu.Unlock()
		return
	}
	s.layout = on
	others := make([]idev.Surface, 0, len(s.surfaces))
	for _, surf := range s.surfaces {
		if surf != from {
			others = append(others, surf)
		}
	}
	s.mu.Unlock()
	for _, surf := range others {
		target := surf
		target.Post(func() { target.Layout(on) })
	}
	s.broadcast()
}

func (s *panelStore) inspect(target idev.Surface, id uint32) {
	s.mu.Lock()
	var prev idev.Surface
	if id != 0 {
		if s.inspectTarget != nil && s.inspectTarget != target {
			prev = s.inspectTarget
		}
		s.inspectTarget = target
	} else if s.inspectTarget == target {
		s.inspectTarget = nil
	}
	s.mu.Unlock()
	if prev != nil {
		prev.Post(func() { prev.Inspect(0) })
	}
	if target != nil {
		target.Post(func() { target.Inspect(id) })
	}
}

func (s *panelStore) setPick(on bool) {
	s.mu.Lock()
	s.picking = on
	targets := slices.Clone(s.surfaces)
	s.mu.Unlock()
	for _, surf := range targets {
		target := surf
		if on {
			target.Post(func() {
				target.Pick(true, nil, func(id uint32) {
					s.mu.Lock()
					s.picking = false
					s.inspectTarget = target
					s.pickedSurface = target
					s.pickedNodeID = id
					s.pickSeq++
					s.activeDock = dockElements
					s.open = true
					s.revealed = true
					s.paletteOpen = false
					others := make([]idev.Surface, 0, len(s.surfaces))
					for _, x := range s.surfaces {
						if x != target {
							others = append(others, x)
						}
					}
					s.mu.Unlock()
					for _, x := range others {
						other := x
						other.Post(func() { other.Pick(false, nil, nil) })
					}
					s.broadcast()
				})
			})
		} else {
			target.Post(func() { target.Pick(false, nil, nil) })
		}
	}
	s.broadcast()
}

func (s *panelStore) registerSurface(surf idev.Surface) {
	s.mu.Lock()
	if !slices.Contains(s.surfaces, surf) {
		s.surfaces = append(s.surfaces, surf)
	}
	highlight := s.highlight
	layout := s.layout
	s.mu.Unlock()
	if highlight {
		surf.Highlight(true)
	}
	if layout {
		surf.Layout(true)
	}
	if idev.MountOverlay == nil {
		surf.WatchLayout(func(on bool) { s.onSurfaceLayout(surf, on) })
	}
	s.broadcast()
}

func (s *panelStore) unregisterSurface(surf idev.Surface) {
	s.mu.Lock()
	s.surfaces = slices.DeleteFunc(s.surfaces, func(x idev.Surface) bool { return x == surf })
	if s.inspectTarget == surf {
		s.inspectTarget = nil
	}
	if s.pickedSurface == surf {
		s.pickedSurface = nil
		s.pickedNodeID = 0
	}
	s.mu.Unlock()
	s.broadcast()
}

func (s *panelStore) subscribe(surf idev.Surface, onMain, onLogs, onCommits func()) func() {
	l := &panelListener{surface: surf, onMain: onMain, onLogs: onLogs, onCommits: onCommits}
	s.mu.Lock()
	s.listeners[l] = struct{}{}
	s.mu.Unlock()
	return func() {
		s.mu.Lock()
		delete(s.listeners, l)
		s.mu.Unlock()
	}
}

func (s *panelStore) snapshotListeners(buf *[4]*panelListener) []*panelListener {
	n := len(s.listeners)
	if n == 0 {
		return nil
	}
	var list []*panelListener
	if n <= len(buf) {
		list = buf[:0]
	} else {
		list = make([]*panelListener, 0, n)
	}
	for l := range s.listeners {
		list = append(list, l)
	}
	return list
}

func (s *panelStore) broadcast() {
	var buf [4]*panelListener
	s.mu.Lock()
	list := s.snapshotListeners(&buf)
	s.mu.Unlock()
	for _, l := range list {
		l.notifyMain()
	}
}

func (s *panelStore) broadcastLogs() {
	var buf [4]*panelListener
	s.mu.Lock()
	list := s.snapshotListeners(&buf)
	s.mu.Unlock()
	for _, l := range list {
		l.notifyLogs()
	}
}

func (s *panelStore) broadcastCommits() {
	var buf [4]*panelListener
	s.mu.Lock()
	list := s.snapshotListeners(&buf)
	s.mu.Unlock()
	for _, l := range list {
		l.notifyCommits()
	}
}

func (s *panelStore) logsSnapshot() []logEntry {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := len(s.logs)
	if n == 0 {
		return nil
	}
	out := make([]logEntry, n)
	if s.logHead == 0 {
		copy(out, s.logs)
	} else {
		tail := copy(out, s.logs[s.logHead:])
		copy(out[tail:], s.logs[:s.logHead])
	}
	return out
}

func (s *panelStore) commitsSnapshot() []commitEntry {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := len(s.commits)
	if n == 0 {
		return nil
	}
	out := make([]commitEntry, n)
	if s.commitHead == 0 {
		copy(out, s.commits)
	} else {
		tail := copy(out, s.commits[s.commitHead:])
		copy(out[tail:], s.commits[:s.commitHead])
	}
	return out
}

type storeSnapshot struct {
	cfg            config
	open           bool
	paletteOpen    bool
	revealed       bool
	activeDock     string
	dockBottom     bool
	highlight      bool
	layout         bool
	picking        bool
	profilerPaused bool
	pickSeq        uint64
	pickedSurface  idev.Surface
	pickedNodeID   uint32
	docks          []DockEntry
	commands       []Command
	messages       []messageEntry
	surfaces       []idev.Surface
	errorCount     int
}

func (s *panelStore) snapshot() storeSnapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	surfaces := idev.Surfaces()
	for _, x := range s.surfaces {
		if !slices.Contains(surfaces, x) {
			surfaces = append(surfaces, x)
		}
	}
	docks := make([]DockEntry, len(s.docks))
	for i, r := range s.docks {
		docks[i] = r.entry
	}
	cmds := make([]Command, len(s.commands))
	for i, r := range s.commands {
		cmds[i] = r.cmd
	}
	return storeSnapshot{
		cfg:            s.cfg,
		open:           s.open,
		paletteOpen:    s.paletteOpen,
		revealed:       s.revealed,
		activeDock:     s.activeDock,
		dockBottom:     s.dockBottom,
		highlight:      s.highlight,
		layout:         s.layout,
		picking:        s.picking,
		profilerPaused: s.profilerPaused,
		pickSeq:        s.pickSeq,
		pickedSurface:  s.pickedSurface,
		pickedNodeID:   s.pickedNodeID,
		docks:          docks,
		commands:       cmds,
		messages:       slices.Clone(s.messages),
		surfaces:       surfaces,
		errorCount:     s.errorCount,
	}
}

func (s *panelStore) mountPanel(surf idev.Surface, existing any) (any, func()) {
	panelNode := core.Func(func(cx *core.Scope) core.Node {
		return renderPanelRoot(cx, surf)
	})
	cleanup := func() {
		s.unregisterSurface(surf)
	}
	switch v := existing.(type) {
	case nil:
		return core.UpdateHighlights{NoUpdates: true, Extra: panelNode}, cleanup
	case core.UpdateHighlights:
		if v.Extra != nil {
			v.Extra = core.Group{v.Extra, panelNode}
		} else {
			v.Extra = panelNode
		}
		return v, cleanup
	case core.Node:
		return core.Group{v, core.UpdateHighlights{NoUpdates: true, Extra: panelNode}}, cleanup
	default:
		return core.UpdateHighlights{NoUpdates: true, Extra: panelNode}, cleanup
	}
}
