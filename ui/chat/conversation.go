package chat

import (
	"sync/atomic"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/base/textview"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/ui"
)

// The composer card's height with one line of draft and no attachments, until a glass composer measures it, how far the edge's progressive blur fades out beyond its bars, and how far a floating composer stays off the bottom edge.
const (
	chatRestingCard core.Points = 96
	chatEdgeFade    core.Points = 24
	chatFloatMargin core.Points = 8
)

// ConversationState is a transcript's scrolling and its composer's measurements. Keep one per transcript, and share it with the turns and the glass composer in it. The transcript scrolls without virtualizing, which keeps selection across turns, so the app bounds its history and loads older turns with OnLoadMoreAtStart.
type ConversationState struct {
	scroll                 *core.Ref
	following              *core.Signal[bool]
	composer, card, footer *core.Signal[core.Points]
	composers              *core.Signal[int]
	search                 *textview.Search
	// bar is the find bar's box; focusBack is where the focus was as it opened, in cx's tree.
	bar, focusBack *core.Ref
	// view is the conversation; finds counts those shown that bind Mod+F, and uses the times it came to have the focus after another did.
	view        *core.Ref
	finds, uses *core.Signal[int]
	// cx is the scope that renders the conversation once it shows, whose window may not be the one of the scope that made the state.
	cx    *core.Scope
	lastY core.Points
	// viewport is the scroll view's height as it last reported a scroll, content the transcript's as last laid out, and loadedAt the transcript's as OnLoadMoreAtStart last ran, -1 once the transcript left its threshold.
	viewport, content, loadedAt core.Points
}

// NewConversationState makes a state at the latest turn.
func NewConversationState(cx *core.Scope) *ConversationState {
	s := &ConversationState{scroll: &core.Ref{}, following: core.NewSignal(cx, true), composer: core.NewSignal(cx, core.Points(140)),
		card: core.NewSignal(cx, chatRestingCard), footer: core.NewSignal(cx, core.Points(0)), composers: core.NewSignal(cx, 0), search: textview.NewSearch(cx), bar: &core.Ref{}, view: &core.Ref{}, finds: core.NewSignal(cx, 0), uses: core.NewSignal(cx, 0), cx: cx, loadedAt: -1}
	// A search closed through Search().Close keeps no focus to give back, which a later Escape would take.
	cx.Effect(func() {
		if !s.search.IsOpen() {
			s.focusBack = nil
		}
	})
	return s
}

// AtLatest reports whether the transcript follows its end.
func (s *ConversationState) AtLatest() bool { return s.following.Get() }

// JumpToLatest returns to the end and follows it again.
func (s *ConversationState) JumpToLatest() {
	s.following.Set(true)
	s.scroll.ScrollToEnd(false)
}

// StopFollowing stops following the end until the user returns to it or JumpToLatest, so a reply that streams in does not pull the transcript away from what the app scrolls to, such as a turn it reveals. The jump button shows meanwhile.
func (s *ConversationState) StopFollowing() {
	if s != nil {
		s.following.Set(false)
	}
}

// Scroll is the transcript's scroll view, for a bar over it (View.EdgeBar).
func (s *ConversationState) Scroll() *core.Ref { return s.scroll }

// ComposerHeight is the room the floating composer takes at the bottom, for what the app overlays on an empty conversation.
func (s *ConversationState) ComposerHeight() core.Points { return s.composer.Get() }

// Search returns the transcript's search, which Conversation and FloatingConversation provide to every TextView in their children and open with Mod+F in a find bar. Of several conversations in a window, the key goes to the one with the keyboard focus in it, or in a Composer whose State it is, else to the one that had the focus last. An app opens and closes the bar with OpenSearch and CloseSearch, which give the focus back as Mod+F and Escape do; Search().Open and Close do not.
func (s *ConversationState) Search() *textview.Search { return s.search }

// SearchOpen reports whether the transcript's find bar is open.
func (s *ConversationState) SearchOpen() bool { return s.search.IsOpen() }

// searching reports whether the find bar is open with a query, which unfolds the turns and reasoning sharing the state so that their text is searched.
func (s *ConversationState) searching() bool { return s.search.IsOpen() && s.search.Query() != "" }

// OpenSearch opens the find bar, as Mod+F does, noting where the focus is to give it back as the bar closes, such as for a Find button.
func (s *ConversationState) OpenSearch() {
	if !s.search.IsOpen() {
		s.focusBack = core.FocusedRef(s.cx)
		s.search.Open()
	}
}

// CloseSearch closes the find bar, as Escape does, giving the focus back to where it was as the bar opened unless it already left the bar.
func (s *ConversationState) CloseSearch() {
	back := s.focusBack
	s.focusBack = nil
	if back != nil && s.bar.HoldsFocus() {
		back.Focus()
	}
	s.search.Close()
}

// scrolled follows the user: moving up leaves the end, and reaching it follows again. The content growing under a following view does not count.
func (s *ConversationState) scrolled(e core.ScrollEvent) {
	end := e.Offset.Y+e.Size.Height >= e.ContentSize.Height-2
	switch {
	case end:
		s.following.Set(true)
	case e.Offset.Y < s.lastY-1:
		s.following.Set(false)
	}
	s.lastY = e.Offset.Y
}

// scrolledNearStart asks for older turns as the user scrolls (loadNearStart). Reports from before a scroll the transcript asked for applied do not count.
func (s *ConversationState) scrolledNearStart(e core.ScrollEvent, threshold float32, load func()) {
	if load == nil || e.Stale {
		return
	}
	s.viewport = e.Size.Height
	s.loadNearStart(e.Offset.Y, threshold, load)
}

// loadNearStart runs load as the transcript, scrolled to offset, is within threshold viewports of its start (1 when 0) while the user has left the end, or while it all fits: not as it opens, before it reaches its end. It runs once per approach, and again when the content's height changed while the transcript stayed there, as List's runs again when its count changed, so a page of older turns too short to leave the zone, or one that still fits, asks for the next.
func (s *ConversationState) loadNearStart(offset core.Points, threshold float32, load func()) {
	if threshold <= 0 {
		threshold = 1
	}
	if offset > s.viewport*core.Points(threshold) {
		s.loadedAt = -1
		return
	}
	fits := s.content <= s.viewport
	if s.content != s.loadedAt && (fits || !s.following.GetUntracked()) {
		s.loadedAt = s.content
		load()
	}
}

// onScroll is the transcript's OnScroll: it follows the user and asks for older turns near the start.
func (s *ConversationState) onScroll(threshold float32, load func()) func(core.ScrollEvent) {
	return func(e core.ScrollEvent) {
		s.scrolled(e)
		s.scrolledNearStart(e, threshold, load)
	}
}

// laidOut is the transcript's OnLayout: it keeps a following transcript at its end, notes its height, and asks for older turns again as a transcript that still fits changes height, which does not scroll it and so reports no scroll.
func (s *ConversationState) laidOut(threshold float32, load func()) func(core.Bounds) {
	return func(b core.Bounds) {
		s.content = b.Size.Height
		if s.following.GetUntracked() {
			s.scroll.ScrollToEnd(false)
		}
		if load != nil && s.viewport > 0 && s.content <= s.viewport {
			s.loadNearStart(0, threshold, load)
		}
	}
}

// resized is the viewport's OnLayout: it keeps a following transcript at its end as the viewport gets shorter, such as beside a composer that grows, which moves no content and so reports neither a layout of the transcript nor a scroll.
func (s *ConversationState) resized(core.Bounds) {
	if s.following.GetUntracked() {
		s.scroll.ScrollToEnd(false)
	}
}

// Conversation is a bounded scroll viewport with a jump button, which floats over it so showing it never changes the viewport's height. Give its parent a bounded height. Label its button with JumpLabel. It follows the end, and yields as the user scrolls up. ContentWidth caps the transcript's reading width, centered; zero fills the conversation.
//
// OnLoadMoreAtStart asks for older turns, as List's does: it runs once each time the user scrolls within LoadMoreAtStartThreshold viewports (1 when 0) of the start, again after leaving that zone and coming back, and again when the transcript's height changed while it stayed there, such as when a page of older turns arrived that left it there. Turns the app then puts before the others, in an Each keyed by turn, keep the turn the user reads in place (Scroll.AnchorContent).
type Conversation struct {
	State                    *ConversationState
	JumpLabel                string
	ContentWidth             core.Points
	Children                 []core.Node
	OnLoadMoreAtStart        func()
	LoadMoreAtStartThreshold float32
	// NoFindKey leaves Mod+F to the app, which opens the find bar with State's OpenSearch.
	NoFindKey bool
	TestID    string
}

// Render implements core.Node.
func (v Conversation) Render(cx *core.Scope) core.Node {
	s := v.State
	setupSearch(cx, s, v.NoFindKey)
	return core.View{Ref: s.view, TestID: v.TestID, Style: ui.FillRest, OnLayout: s.resized, OnFocusIn: s.used, Children: []core.Node{
		core.Scroll{Ref: s.scroll, OnScroll: s.onScroll(v.LoadMoreAtStartThreshold, v.OnLoadMoreAtStart), AnchorContent: true, Style: ui.FillRest, Children: []core.Node{
			chatTranscript(s.laidOut(v.LoadMoreAtStartThreshold, v.OnLoadMoreAtStart), v.ContentWidth, core.Edges{Top: 22, Right: 20, Bottom: 22, Left: 20}, v.Children, nil),
		}},
		core.Show{When: func() bool { return !s.AtLatest() }, Then: func(cx *core.Scope) core.Node {
			return chatJumpButton(cx, s, v.JumpLabel, func() core.Points { return ui.ButtonHeight/2 - 6 }, false)
		}},
		findBar(s, 0, nil),
	}}
}

// chatTranscript centers the turns in the reading width, 48 pt apart.
func chatTranscript(laidOut func(core.Bounds), width core.Points, pad core.Edges, children []core.Node, clearance func() core.Style) core.Node {
	colStyle := chatColumn(width)
	colStyle.Gap = 48
	body := core.View{Style: colStyle, Children: children}
	var column []core.Node
	if clearance != nil {
		column = []core.Node{body, core.View{Style: core.Style{FlexShrink: core.NoShrink}, StyleFunc: clearance}}
	} else {
		column = []core.Node{body}
	}
	return core.View{OnLayout: laidOut, Style: core.Style{MinWidth: core.Pt(0), FlexShrink: core.NoShrink, AlignItems: core.AlignCenter, Padding: pad}, Children: column}
}

// chatColumn is a reading column's style: the full width, capped at width when it is positive.
func chatColumn(width core.Points) core.Style {
	st := core.Style{Width: core.Pct(100), MinWidth: core.Pt(0)}
	if width > 0 {
		st.MaxWidth = core.Pt(width)
	}
	return st
}

var (
	chatJumpHoverStyle       = core.Style{Background: ui.Alpha(core.ColorBackground, 0.85)}
	chatJumpLightShadowStyle = core.Style{Shadows: []core.BoxShadow{ui.Shadow(0, 1, 2, 0, ui.Black(0.08))}}
	chatJumpDarkShadowStyle  = core.Style{Shadows: []core.BoxShadow{ui.Shadow(0, 1, 2, 0, ui.Black(0.22))}}
	chatTransparentFillRest  = func() core.Style { s := ui.FillRest; s.Background = core.Transparent; return s }()
)

// chatJumpButton is the jump to the latest turn: a 32-point circle, on glass over a floating conversation, bottom points up.
func chatJumpButton(cx *core.Scope, s *ConversationState, label string, bottom func() core.Points, glass bool) core.Node {
	style := core.Style{Group: "chat-jump", Width: core.Pt(32), Height: core.Pt(32), CornerRadius: 16, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, FocusVisible: ui.FocusRing(2)}
	var styleFunc func() core.Style
	if glass {
		style.Background = ui.Alpha(core.ColorBackground, 0.75)
		style.BackdropFilters = chatGlassBackdrop
		style.GlassEffect = core.GlassRegular
		style.Hover = &chatJumpHoverStyle
		styleFunc = func() core.Style {
			if cx.Dark() {
				return chatJumpDarkShadowStyle
			}
			return chatJumpLightShadowStyle
		}
	} else {
		style.Background = core.ColorSurfaceHover
	}
	button := base.Button{Label: label, OnPress: func(core.PressEvent) { s.JumpToLatest() },
		Style: style, StyleFunc: styleFunc,
		Children: []core.Node{core.Icon{SVGFunc: lucide.ArrowDown, Style: core.Style{Width: core.Pt(16), Height: core.Pt(16), Color: core.ColorText}}}}
	return core.View{PointerEvents: core.PointerEventsBoxNone, Style: core.Style{Position: core.Absolute, Left: core.Pt(0), Right: core.Pt(0), AlignItems: core.AlignCenter},
		StyleFunc: func() core.Style { return core.Style{Bottom: core.Pt(bottom())} },
		Children:  []core.Node{ui.Tooltip{Text: label, Trigger: button}}}
}

// chatGlass is the composer's surface: Liquid Glass where the system has it, else a blur of what is behind it, under tint.
func chatGlass(tint core.Color) core.Style {
	return core.Style{Background: tint, BackdropFilters: chatGlassBackdrop, GlassEffect: core.GlassRegular}
}

// chatGlassEdge is the border of a glass surface: none where the system's glass draws its own rim, keeping the surface's size, else rim, as on the watch, which draws no glass, and in a web build that runs as such a system.
func chatGlassEdge(cx *core.Scope, rim core.Color) core.Color {
	switch cx.Env().OS() {
	case core.OSMacOS, core.OSIOS, core.OSWindows:
		if !cx.Env().Simulated() && cx.Env().Idiom() != core.IdiomWatch {
			return core.Transparent
		}
	}
	return rim
}

// FloatingConversation lets the transcript scroll behind the composer, leaving trailing room so the latest turn stays clear of it. The transcript blurs progressively from the bottom edge up to the middle of the composer card at rest, or the whole card on iOS, where nothing else covers the transcript behind it, without following the card as it grows. Give its parent a bounded height; Composer typically builds a Composer with Glass set. It manages no title bar: TopInset clears a bar the host overlays, which the transcript scrolls under. ContentWidth caps the reading width of the transcript and the composer, centered; zero fills the conversation. OnLoadMoreAtStart and LoadMoreAtStartThreshold are Conversation's.
type FloatingConversation struct {
	State                    *ConversationState
	JumpLabel                string
	ContentWidth             core.Points
	Children                 []core.Node
	Composer                 []core.Node
	TopInset                 core.Points
	OnLoadMoreAtStart        func()
	LoadMoreAtStartThreshold float32
	// NoFindKey leaves Mod+F to the app, which opens the find bar with State's OpenSearch.
	NoFindKey bool
	TestID    string
}

// Render implements core.Node.
func (v FloatingConversation) Render(cx *core.Scope) core.Node {
	s := v.State
	setupSearch(cx, s, v.NoFindKey)
	inset := max(0, v.TopInset)
	// Only the scroll view clips: the composer's glass and shadow reach past its margins.
	return core.View{Ref: s.view, TestID: v.TestID, Style: ui.FillRest, OnLayout: s.resized, OnFocusIn: s.used, Children: []core.Node{
		// A transparent background keeps the edge a bare blur: its usual tint would wash out the transcript.
		core.Scroll{Ref: s.scroll, OnScroll: s.onScroll(v.LoadMoreAtStartThreshold, v.OnLoadMoreAtStart), AnchorContent: true, EdgeEffects: core.EdgeEffects{Top: core.EdgeEffectSoft, Bottom: core.EdgeEffectSoft}, TestID: "chat-transcript",
			Behavior: core.ScrollBehavior{KeyboardDismissMode: core.KeyboardDismissInteractive},
			Style:    chatTransparentFillRest, Children: []core.Node{
				chatTranscript(s.laidOut(v.LoadMoreAtStartThreshold, v.OnLoadMoreAtStart), v.ContentWidth, core.Edges{Top: 22 + inset, Right: 20, Left: 20}, v.Children, func() core.Style {
					return core.Style{Height: core.Pt(s.composer.Get() + 22)}
				}),
			}},
		// The transcript blurs behind the footer and the card's lower half only while a composer stands there, so with none, such as once a conversation ends, its last lines stay sharp at the end.
		core.Show{When: func() bool { return s.composers.Get() > 0 }, Then: func(cx *core.Scope) core.Node {
			return core.View{EdgeBar: core.EdgeBar{Scroll: s.scroll, Side: core.SideBottom}, PointerEvents: core.PointerEventsNone, TestID: "chat-edge",
				Style: core.Style{Position: core.Absolute, Left: core.Pt(0), Right: core.Pt(0), Bottom: core.Pt(0)},
				StyleFunc: func() core.Style {
					return core.Style{Height: core.Pt(floatingEdge(cx, s.footer.Get(), s.card.Get()))}
				}}
		}},
		core.Show{When: func() bool { return !s.AtLatest() }, Then: func(cx *core.Scope) core.Node {
			return chatJumpButton(cx, s, v.JumpLabel, func() core.Points { return s.composer.Get() + 12 }, true)
		}},
		findBar(s, inset, s.composer.Get),
		core.View{PointerEvents: core.PointerEventsBoxNone, OnLayout: func(b core.Bounds) { s.composer.Set(b.Size.Height) }, TestID: "chat-composer",
			Style: core.Style{Position: core.Absolute, Left: core.Pt(0), Right: core.Pt(0), Bottom: core.Pt(0), AlignItems: core.AlignCenter},
			StyleFunc: func() core.Style {
				return core.Style{Padding: core.Edges{Right: 20, Bottom: FloatingMargin(cx, s.footer.Get()), Left: 20}}
			},
			Children: []core.Node{core.View{Style: chatColumn(v.ContentWidth), Children: v.Composer}}},
	}}
}

// setupSearch provides the transcript's search to its text views, opens it with Mod+F unless noKey and stops following the end as a match is revealed, so a streaming reply does not pull the transcript away from it.
func setupSearch(cx *core.Scope, s *ConversationState, noKey bool) {
	textview.ProvideSearch(cx, s.search)
	s.cx = cx
	if !noKey {
		s.bindFind(cx)
	}
	last := 0
	cx.Effect(func() {
		selected := s.search.Selected()
		if selected != 0 && selected != last {
			s.StopFollowing()
		}
		last = selected
	})
}

// findKey opens a conversation's find bar.
const findKey = "mod+f"

// lastUsed is the conversation that mounted or had the keyboard focus last, whose findKey is the newest bound of the conversations'.
var lastUsed atomic.Pointer[ConversationState]

// bindFind binds findKey to s: ahead of every other binding while the focus is in it, and else by the order the conversations were used in. Binding it again, rather than one binding that asks which was used last, leaves a conversation the user cannot see to the core's rules for keys.
func (s *ConversationState) bindFind(cx *core.Scope) {
	s.finds.Update(func(n int) int { return n + 1 })
	lastUsed.Store(s)
	cx.Cleanup(func() {
		s.finds.Update(func(n int) int { return n - 1 })
		lastUsed.CompareAndSwap(s, nil)
	})
	opts := core.KeyOptions{When: core.KeyAlways}
	unbind := cx.OnKeySequenceWith([]string{findKey}, opts, s.OpenSearch)
	mounted := s.uses.GetUntracked()
	cx.Effect(func() {
		if s.uses.Get() != mounted {
			unbind()
			cx.OnKeyWith(findKey, opts, s.OpenSearch)
		}
	})
	cx.OnKeyWith(findKey, core.KeyOptions{When: core.KeyAlways, FocusWithin: s.view}, s.OpenSearch)
}

// used notes that the keyboard focus came to the conversation or its composer. Only one that takes over from another binds its key again, so an app's only one keeps its place among the app's bindings.
func (s *ConversationState) used() {
	if s.finds.GetUntracked() > 0 && lastUsed.Swap(s) != s {
		s.uses.Update(func(n int) int { return n + 1 })
	}
}

// FloatingMargin keeps a floating composer off the bottom edge: its footer, footer points tall, may stand in the safe area, which holds nothing but the home indicator, while the software keyboard hides it.
func FloatingMargin(cx *core.Scope, footer core.Points) core.Points {
	env := cx.Env()
	if env.KeyboardHeight() > 0 {
		return chatFloatMargin
	}
	return chatFloatMargin + max(0, env.SafeArea().Bottom-footer)
}

// floatingEdge is how far a floating composer's bottom edge blur reaches.
func floatingEdge(cx *core.Scope, footer, card core.Points) core.Points {
	// The software keyboard hides the footer.
	if cx.Env().KeyboardHeight() > 0 {
		footer = 0
	}
	reach := FloatingMargin(cx, footer) + footer
	if cx.Env().OS() == core.OSIOS {
		return reach + card
	}
	return max(0, reach+card/2-chatEdgeFade)
}

// FloatingEdgeBar blurs scroll, a view that scrolls under a resting floating composer with a footer, in ComposerStacked, as FloatingConversation blurs its transcript.
func FloatingEdgeBar(cx *core.Scope, scroll *core.Ref) core.Node {
	return core.View{EdgeBar: core.EdgeBar{Scroll: scroll, Side: core.SideBottom}, PointerEvents: core.PointerEventsNone,
		Style: core.Style{Position: core.Absolute, Left: core.Pt(0), Right: core.Pt(0), Bottom: core.Pt(0)},
		StyleFunc: func() core.Style {
			return core.Style{Height: core.Pt(floatingEdge(cx, FooterHeight, chatRestingCard))}
		}}
}

// GlassPanel is a compact card on the composer's glass, for status the host floats over a conversation, such as command output or errors. Its height follows its content. Flush lays the children edge to edge, clipped to its inner corners, and StyleFunc merges over the surface's.
type GlassPanel struct {
	Children  []core.Node
	Flush     bool
	StyleFunc func() core.Style
	TestID    string
}

// Render implements core.Node.
func (p GlassPanel) Render(cx *core.Scope) core.Node {
	const radius = 8
	surface := core.Style{MinWidth: core.Pt(0), Padding: core.Symmetric(8, 12), CornerRadius: radius, BorderWidth: 1,
		Background: ui.Alpha(core.ColorSurface, 0.6), BackdropFilters: chatGlassBackdrop, GlassEffect: core.GlassRegular}
	children := p.Children
	if p.Flush {
		// Clipped inside the surface, which keeps its shadow.
		surface.Padding = core.Edges{}
		children = []core.Node{core.View{Style: core.Style{MinWidth: core.Pt(0), Overflow: core.Hidden, CornerRadius: radius - 1}, Children: children}}
	}
	return core.View{TestID: p.TestID, Style: surface,
		StyleFunc: func() core.Style {
			st := core.Style{BorderColor: chatGlassEdge(cx, core.ColorBorder)}
			if p.StyleFunc != nil {
				st = st.Merge(p.StyleFunc())
			}
			return st
		}, Children: children}
}
