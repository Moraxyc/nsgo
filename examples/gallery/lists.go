package main

import (
	"fmt"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"slices"
	"strings"
	"time"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"

	"github.com/nsgo-dev/nsgo/examples/gallery/locales"
	"github.com/nsgo-dev/nsgo/ui"
)

var listTones = []Tone{ToneAccent, ToneInfo, ToneWarn, ToneUp, ToneDanger, ToneNeutral}

// toneNames are the tones as words, for badges.
var toneNames = map[Tone]string{ToneNeutral: "neutral", ToneAccent: "accent", ToneInfo: "info", ToneWarn: "warn", ToneDanger: "danger", ToneUp: "up", ToneDown: "down"}

// action is a small pill action for list headers (36 pt, 44 pt with its
// hit slop).
func action(cx *core.Scope, label string, name func() *core.SVG, onPress func()) core.Node {
	fin := ui.FinOf(cx)
	var children []core.Node
	if name != nil {
		children = append(children, core.Icon{SVGFunc: name, Style: core.Style{Width: core.Pt(14), Height: core.Pt(14), Color: core.ColorText}})
	}
	children = append(children, core.Text{Content: label, Style: core.Style{FontSize: 13, FontWeight: core.FontWeightSemibold, Color: core.ColorText}})
	btn := core.View{
		Style:     core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Height: core.Pt(36), Padding: core.Symmetric(0, 14), CornerRadius: 18, Gap: 6, Background: ui.ColorRaised, BorderWidth: 1, BorderColor: core.ColorBorder},
		StyleFunc: func() core.Style { return fin.Raised().Style() },
		Children:  children,
	}
	return ui.Press{OnPress: onPress, Label: label, HitSlop: 4, Children: []core.Node{btn}}
}

type gridItem struct {
	id     int
	height core.Points
	tone   Tone
}

// listGrid is columns (as many as fit in the desktop layout, at least
// 130 pt each), a header and a footer, padding and gaps, viewability.
func listGrid(cx *core.Scope) core.Node {
	tr := locales.For(cx)
	items := make([]gridItem, 90)
	for i := range items {
		items[i] = gridItem{i, 84 + core.Points(i%4)*22, listTones[i%len(listTones)]}
	}
	first, last := core.NewSignal(cx, -1), core.NewSignal(cx, -1)
	wide := shell.desktop()
	grid := func(columns int) core.Node {
		ref := &core.Ref{}
		pad, gap := core.Points(16), core.Points(8)
		if wide {
			pad, gap = 24, 12
		}
		return core.List{Ref: ref, TestID: "grid", Count: func() int { return len(items) }, NumColumns: columns, EstimatedSize: 110,
			Style: core.Style{FlexGrow: 1, Padding: core.All(pad)}, Gap: gap, ColumnGap: gap,
			ViewabilityConfig: core.ViewabilityConfig{ItemVisiblePercentThreshold: 50},
			OnViewableItemsChange: func(v core.ViewableItems) {
				if len(v.Viewable) == 0 {
					first.Set(-1)
					last.Set(-1)
					return
				}
				first.Set(v.Viewable[0].Index)
				last.Set(v.Viewable[len(v.Viewable)-1].Index)
			},
			Header: core.View{
				Style: ui.CardStyle.Merge(core.Style{Padding: core.All(16), Gap: 12, Margin: core.Edges{Bottom: 4}}),
				Children: []core.Node{
					core.HStack(
						core.Style{AlignItems: core.AlignEnd, Gap: 8},
						core.VStack(
							core.Style{FlexGrow: 1, Gap: 2},
							core.Text{Content: tr.ListsViewableItemsAtLeastHalf(), Style: core.Style{FontSize: 13, Color: core.ColorTextMuted}},
							core.Text{Spans: []core.Span{
								{ContentFunc: func() string {
									if first.Get() < 0 {
										return "—"
									}
									return fmt.Sprintf("%d–%d", first.Get(), last.Get())
								}},
								{ContentFunc: func() string {
									if first.Get() < 0 {
										return ""
									}
									return "  " + tr.ListsVisible(last.Get()-first.Get()+1)
								}, Style: core.Style{FontSize: 13, FontWeight: ui.Medium, Color: core.ColorAccent}},
							}, Style: core.Style{FontSize: 30, FontWeight: ui.Semibold, LetterSpacing: -0.5, Color: core.ColorText}},
						),
						core.Text{Content: tr.ListsItemsColumns(90, columns), Style: core.Style{FontSize: 13, Padding: core.Edges{Bottom: 6}, Color: ui.ColorFaint}},
					),
					ui.Meter{Value: func() float64 {
						if last.Get() < 0 {
							return 0
						}
						return float64(last.Get()+1) / float64(len(items))
					}, Variant: ui.MeterAccent},
					core.HStack(
						core.Style{AlignItems: core.AlignStretch, Gap: 8},
						action(cx, tr.ListsJumpTo60(), lucide.ArrowDown, func() { ref.ScrollToIndexAt(60, 0.5, 0, true) }),
						action(cx, tr.ListsEnd(), nil, func() { ref.ScrollToEnd(true) }),
					),
				},
			},
			Footer: core.Text{Content: tr.ListsEndOfTheList(), Style: core.Style{TextAlign: core.TextAlignCenter, FontSize: 13, Padding: core.All(16), Color: ui.ColorFaint}},
			Row: func(cx *core.Scope, r core.ListRow) core.Node {
				fin := ui.FinOf(cx)
				item := func() gridItem { return items[r.Index()] }
				return core.View{
					Style: core.Style{CornerRadius: ui.RadiusInset, BorderCurve: core.BorderCurveContinuous, Padding: core.All(12), JustifyContent: core.JustifySpaceBetween, Background: ui.ColorRaised},
					StyleFunc: func() core.Style {
						var border core.Color = core.ColorBorder
						if item().id == 60 {
							border = core.ColorAccent
						}
						return fin.Raised().Over(core.Style{Height: core.Pt(item().height), BorderWidth: 1, BorderColor: border})
					},
					Children: []core.Node{
						core.View{
							Style: core.Style{Width: core.Pt(18), Height: core.Pt(4), CornerRadius: 2},
							StyleFunc: func() core.Style {
								return core.Style{Background: item().tone.Role()}
							},
						},
						core.VStack(
							core.Style{},
							core.Text{ContentFunc: func() string { return itoa(item().id) }, Style: core.Style{FontSize: 22, FontWeight: core.FontWeightSemibold, Color: core.ColorText}},
							core.Text{ContentFunc: func() string { return fmt.Sprintf("%.0f pt", item().height) }, Style: core.Style{FontSize: 12, Color: ui.ColorFaint}},
						),
					},
				}
			}}
	}
	if !wide {
		return grid(3)
	}
	// Built again when the number of columns changes.
	columns := core.NewMemo(cx, func() int { return columnsFor(130, 10, shell.paneWidth(), 12) })
	return core.VStack(
		fillPage,
		core.Dynamic(func(cx *core.Scope) core.Node {
			n := columns.Get()
			return core.Func(func(*core.Scope) core.Node { return grid(n) })
		}),
	)
}

var people = [][3]string{
	{"Ada", "Lovelace", "Analytical Engine notes"},
	{"Alan", "Kay", "Smalltalk"},
	{"Barbara", "Liskov", "CLU, substitution"},
	{"Brian", "Kernighan", "AWK, The C book"},
	{"Claude", "Shannon", "Information theory"},
	{"Dennis", "Ritchie", "C, Unix"},
	{"Donald", "Knuth", "TeX, TAOCP"},
	{"Edsger", "Dijkstra", "Shortest paths"},
	{"Frances", "Allen", "Optimizing compilers"},
	{"Grace", "Hopper", "COBOL, the first compiler"},
	{"Guido", "van Rossum", "Python"},
	{"Ken", "Thompson", "Unix, UTF-8"},
	{"Linus", "Torvalds", "Linux, Git"},
	{"Margaret", "Hamilton", "Apollo flight software"},
	{"Niklaus", "Wirth", "Pascal, Oberon"},
}

// contactRow is a header or a person of the contacts list.
type contactRow struct {
	header            string
	count             int
	first, last, note string
	tone              Tone
	end               bool
}

// listContacts is section headers that stick to the top until the next
// one pushes them out.
func listContacts(cx *core.Scope) core.Node {
	// One list of header and name rows; the headers' indices stick.
	var rows []contactRow
	var headers []int
	for i := 0; i < len(people); {
		letter := people[i][0][:1]
		j := i
		for j < len(people) && people[j][0][:1] == letter {
			j++
		}
		headers = append(headers, len(rows))
		rows = append(rows, contactRow{header: letter, count: j - i})
		for k, p := range people[i:j] {
			rows = append(rows, contactRow{first: p[0], last: p[1], note: p[2], tone: listTones[(len(rows)+k)%(len(listTones)-1)], end: i+k == j-1})
		}
		i = j
	}
	return core.List{TestID: "contacts", Count: func() int { return len(rows) }, StickyHeaderIndices: headers, EstimatedSize: 60,
		Style: core.Style{FlexGrow: 1, Padding: core.Edges{Bottom: 24}},
		Row: func(cx *core.Scope, r core.ListRow) core.Node {
			row := func() contactRow { return rows[r.Index()] }
			return core.Show{When: func() bool { return row().header != "" },
				Then: func(*core.Scope) core.Node {
					// Opaque: rows scroll under it while it sticks.
					return core.HStack(
						core.Style{Height: core.Pt(34), Padding: core.Symmetric(0, 16), Gap: 10, Background: core.ColorBackground, Borders: core.Edges{Bottom: 1}, BorderColors: core.EdgeColors{Bottom: core.ColorBorder}},
						core.Text{ContentFunc: func() string { return row().header }, Style: core.Style{FontSize: 13, FontWeight: core.FontWeightBold, Color: core.ColorAccent}},
						core.View{Style: core.Style{FlexGrow: 1, Height: core.Pt(1), Background: ui.ColorLine}},
						core.Text{ContentFunc: func() string { return itoa(row().count) }, Style: core.Style{FontSize: 13, Color: ui.ColorFaint}},
					)
				},
				Else: func(*core.Scope) core.Node {
					return core.View{
						OnPress: func(core.PressEvent) {},
						Role:    core.RoleButton,
						Style:   core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 12, Padding: core.Edges{Left: 16}, Height: core.Pt(60)},
						Children: []core.Node{
							core.View{
								Style:     core.Style{Width: core.Pt(38), Height: core.Pt(38), CornerRadius: 19, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter},
								StyleFunc: func() core.Style { return core.Style{Background: row().tone.Tint(cx)} },
								Children: []core.Node{
									core.Text{ContentFunc: func() string { return row().first[:1] + row().last[:1] }, Style: core.Style{FontSize: 13, FontWeight: core.FontWeightSemibold}, StyleFunc: func() core.Style { return core.Style{Color: row().tone.Role()} }},
								},
							},
							core.View{
								Style: core.Style{FlexGrow: 1, AlignSelf: core.AlignStretch, JustifyContent: core.JustifyCenter, Gap: 2, Padding: core.Edges{Right: 16}},
								StyleFunc: func() core.Style {
									if !row().end {
										return core.Style{Borders: core.Edges{Bottom: 1}, BorderColor: ui.ColorLine}
									}
									return core.Style{}
								},
								Children: []core.Node{
									core.Text{Spans: []core.Span{{ContentFunc: func() string { return row().first + " " }}, {ContentFunc: func() string { return row().last }, Style: core.Style{FontWeight: ui.Semibold}}},
										Style: core.Style{FontSize: 13, Color: core.ColorText}},
									core.Text{ContentFunc: func() string { return row().note }, MaxLines: 1, Style: core.Style{FontSize: 13, Color: core.ColorTextMuted}},
								},
							},
						},
					}
				}}
		}}
}

type chatLine struct {
	id         int
	text, time string
	mine       bool
}

var chatLines = []string{
	"Did the build go out?",
	"Yes, 2.4 is live on both stores",
	"Crash rate?",
	"Flat. 0.02 %",
	"Nice. The list scrolls so much smoother now",
	"Recycling plus native layout, no engine work per frame",
	"Ship it",
}

// listChat is an inverted list: it starts at the newest message and keeps
// its place as older ones load.
func listChat(cx *core.Scope) core.Node {
	tr := locales.For(cx)
	fin := ui.FinOf(cx)
	env := cx.Env()
	next := 0
	stamp := func(n int) string { return fmt.Sprintf("%02d:%02d", 9+(n/60)%12, n%60) }
	message := func(text string, mine bool) chatLine {
		m := chatLine{next, text, stamp(next), mine}
		next++
		return m
	}
	var initial []chatLine
	for i := range 30 {
		initial = append(initial, message(chatLines[i%len(chatLines)], i%3 == 0))
	}
	messages := core.NewSignalFunc(cx, initial, func(a, b []chatLine) bool { return false })
	draft := core.NewSignal(cx, "")
	older := core.NewSignal(cx, 0)
	chat := new(core.Ref)
	send := func() {
		d := draft.GetUntracked()
		if strings.TrimSpace(d) == "" {
			return
		}
		chat.AnimateLayout(core.LayoutSpringPreset)
		messages.Update(func(m []chatLine) []chatLine { return append([]chatLine{message(d, true)}, m...) })
		draft.Set("")
	}
	loadOlder := func() {
		// Ten pages of history are all the room has.
		if older.GetUntracked() >= 10 {
			return
		}
		n := len(messages.GetUntracked())
		older.Update(func(o int) int { return o + 1 })
		messages.Update(func(m []chatLine) []chatLine {
			m = slices.Clone(m)
			for i := range 20 {
				m = append(m, message(fmt.Sprintf("Older message %d", n+i+1), i%4 == 0))
			}
			return m
		})
	}
	return core.VStack(
		fillPage.Merge(core.Style{PaddingEnv: core.EnvEdges{Bottom: core.EnvKeyboard}}),
		core.HStack(
			core.Style{Gap: 8, Padding: core.Edges{Right: 16, Bottom: 8, Left: 16}},
			core.View{Style: core.Style{Width: core.Pt(8), Height: core.Pt(8), CornerRadius: 4, Background: core.ColorSuccess}},
			core.Text{Content: tr.ListsReleaseRoom(), Style: core.Style{FlexGrow: 1, FontSize: 13, Color: core.ColorTextMuted}},
			core.Text{ContentFunc: func() string { return tr.ListsMessagesPages(len(messages.Get()), older.Get()) }, Style: core.Style{FontSize: 13, Color: ui.ColorFaint}},
		),
		core.List{Ref: chat, TestID: "chat", Count: func() int { return len(messages.Get()) }, Key: func(i int) any { return messages.GetUntracked()[i].id },
			Inverted: true, EstimatedSize: 52, Style: core.Style{FlexGrow: 1, Padding: core.Symmetric(12, 16)}, Gap: 6,
			Behavior: core.ScrollBehavior{KeyboardDismissMode: core.KeyboardDismissInteractive}, OnLoadMore: loadOlder, LoadMoreThreshold: 0.5,
			Row: func(cx *core.Scope, r core.ListRow) core.Node {
				fin := ui.FinOf(cx)
				m := func() chatLine { return messages.Get()[r.Index()] }
				return core.View{
					Style: core.Style{MaxWidth: core.Pct(78), Gap: 3},
					StyleFunc: func() core.Style {
						a := core.AlignStart
						if m().mine {
							a = core.AlignEnd
						}
						return core.Style{AlignSelf: a, AlignItems: a}
					},
					Children: []core.Node{
						core.View{
							Style: core.Style{Padding: core.Symmetric(9, 14), BorderCurve: core.BorderCurveContinuous},
							StyleFunc: func() core.Style {
								if m().mine {
									return fin.Accent().Over(core.Style{CornerRadii: core.Corners{TopLeft: 18, TopRight: 18, BottomRight: 6, BottomLeft: 18}, Background: ui.ColorAccentFill})
								}
								return fin.Raised().Over(core.Style{CornerRadii: core.Corners{TopLeft: 18, TopRight: 18, BottomRight: 18, BottomLeft: 6}, Background: ui.ColorRaised, BorderWidth: 1, BorderColor: core.ColorBorder})
							},
							Children: []core.Node{
								core.Text{ContentFunc: func() string { return m().text }, Style: core.Style{FontSize: 13}, StyleFunc: func() core.Style {
									if m().mine {
										return core.Style{Color: core.ColorAccentText}
									}
									return core.Style{Color: core.ColorText}
								}},
							},
						},
						core.Text{ContentFunc: func() string { return m().time }, Style: core.Style{FontSize: 11, Padding: core.Symmetric(0, 4), Color: ui.ColorFaint}},
					},
				}
			}},
		core.View{
			Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 8, Background: core.ColorSurface, Borders: core.Edges{Top: 1}, BorderColors: core.EdgeColors{Top: core.ColorBorder}},
			StyleFunc: func() core.Style {
				bottom := core.Points(8)
				if env.KeyboardHeight() == 0 {
					bottom += env.SafeArea().Bottom
				}
				return core.Style{Padding: core.Edges{Top: 8, Right: 16, Bottom: bottom, Left: 16}}
			},
			Children: []core.Node{
				base.Input{Value: draft.Get, OnChange: draft.Set, OnSubmit: func(string) { send() }, SubmitBehavior: core.SubmitBehaviorSubmit, Placeholder: tr.ListsMessage(),
					ReturnKeyType: core.ReturnKeySend, TestID: "chat-draft",
					StyleFunc: func() core.Style {
						return fin.Field().Over(core.Style{PlaceholderColor: ui.ColorFaint, SelectionColor: core.ColorAccent, FlexGrow: 1, FlexShrink: core.Shrink(1), Height: core.Pt(44), FontSize: 13,
							Color: core.ColorText, Background: ui.ColorField, BorderWidth: 1, BorderColor: ui.ColorFieldBorder, CornerRadius: 22, Padding: core.Symmetric(0, 16)})
					}},
				ui.IconButton{Variant: ui.IconButtonPrimary, Icon: lucide.ArrowUp, Label: tr.ListsSend(), OnPress: send},
			},
		},
	)
}

// ranges are the time ranges the horizontal scroll view offers.
func ranges(tr locales.Messages) []string {
	return []string{tr.ListsToday(), tr.ListsYesterday(), tr.ListsThisWeek(), tr.ListsThisMonth(), tr.ListsThisYear(), tr.ListsAllTime(), tr.ListsCustom()}
}

type listEntry struct {
	n    int
	tone Tone
}

// listMore is horizontal scrolling, pull to refresh on a plain scroll
// view, a sticky heading and an empty list.
func listMore(cx *core.Scope) core.Node {
	tr := locales.For(cx)
	fin := ui.FinOf(cx)
	refreshing := core.NewSignal(cx, false)
	custom := core.NewSignal(cx, false)
	pull := core.NewAnimatedValue(cx, 0)
	refreshed := core.NewSignal(cx, 0)
	rng := core.NewSignal(cx, tr.ListsThisWeek())
	items := core.NewSignalFunc(cx, []listEntry(nil), slices.Equal)
	refresh := func() {
		refreshing.Set(true)
		cx.AfterFunc(time.Second, func() {
			refreshed.Update(func(n int) int { return n + 1 })
			refreshing.Set(false)
		})
	}
	refreshKey := BindRefresh(cx, refresh)
	entries := new(core.Ref)
	edit := func(change func()) {
		entries.AnimateLayout(core.LayoutEaseInEaseOutPreset)
		change()
	}
	codeSpan := func(s string) core.Span {
		return core.Span{Content: s, Style: core.Style{FontFamily: ui.Mono, Color: core.ColorText}}
	}
	var chips []core.Node
	for _, l := range ranges(tr) {
		on := func() bool { return rng.Get() == l }
		chips = append(chips, base.Tab{Selected: on, OnPress: func(core.PressEvent) { rng.Set(l) }, Label: l,
			Style: core.Style{Margin: core.All(-4), Padding: core.All(4), Transition: core.Transition{Duration: 150e6, Easing: core.EaseOut, Properties: core.TransitionTransform},
				Active: &core.Style{Transform: core.Transform{Scale: 0.97}}},
			Children: []core.Node{
				core.View{
					Style: core.Style{Height: core.Pt(36), Padding: core.Symmetric(0, 14), CornerRadius: 18, JustifyContent: core.JustifyCenter},
					StyleFunc: func() core.Style {
						if on() {
							return fin.Light().Over(core.Style{Background: ui.ColorLight})
						}
						return fin.Raised().Over(core.Style{Background: ui.ColorRaised, BorderWidth: 1, BorderColor: core.ColorBorder})
					},
					Children: []core.Node{
						core.Text{Content: l, Style: core.Style{FontSize: 13, FontWeight: core.FontWeightSemibold}, StyleFunc: func() core.Style {
							if on() {
								return core.Style{Color: ui.ColorOnLight}
							}
							return core.Style{Color: core.ColorTextMuted}
						}},
					},
				},
			}})
	}
	pullChildren := []core.Node{
		core.HStack(
			core.Style{Gap: 12},
			core.Dynamic(func(*core.Scope) core.Node {
				if refreshing.Get() {
					return core.View{
						Style:     core.Style{Width: core.Pt(40), Height: core.Pt(40), CornerRadius: 12, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, BorderWidth: 1, BorderColor: core.ColorBorder, Background: ui.ColorRaised},
						StyleFunc: func() core.Style { return fin.Raised().Style() },
						Children: []core.Node{
							core.Icon{SVGFunc: lucide.ArrowDown, Style: core.Style{Width: core.Pt(20), Height: core.Pt(20), Color: core.ColorAccent}},
						},
					}
				}
				return IconTile{Icon: lucide.ArrowDown, Size: 40}
			}),
			core.VStack(
				core.Style{FlexGrow: 1, Gap: 2},
				core.Text{ContentFunc: func() string {
					if refreshing.Get() {
						return tr.ListsRefreshing()
					}
					if refreshKey != "" {
						return Hint(cx, tr.ListsPullThePageDown(), tr.ListsRefreshOr()+refreshKey)
					}
					return Hint(cx, tr.ListsPullThePageDown(), tr.ListsRefreshBelow())
				}, Style: core.Style{FontSize: 13, Color: core.ColorText}},
				core.Text{ContentFunc: func() string {
					if custom.Get() {
						return tr.ListsAnIndicatorTheAppDraws()
					}
					return tr.ListsTheSystemSpinnerOnA()
				}, Style: core.Style{FontSize: 13, Color: core.ColorTextMuted}},
			),
			core.VStack(
				core.Style{AlignItems: core.AlignEnd},
				core.Text{ContentFunc: func() string { return itoa(refreshed.Get()) }, Style: core.Style{FontSize: 28, FontWeight: core.FontWeightSemibold, Color: core.ColorText}},
				core.Text{Content: "refreshes", Style: core.Style{FontSize: 12, Color: ui.ColorFaint}},
			),
		),
	}
	pullChildren = append(pullChildren, ui.Tabs[bool]{Equal: true, Options: []ui.Option[bool]{{Value: false, Label: tr.ListsSystemSpinner()}, {Value: true, Label: tr.ListsCustomIndicator()}}, Value: custom.Get, OnChange: custom.Set})
	// The mouse does not pull scroll views down: desktops refresh here.
	if cx.Env().Desktop() {
		pullChildren = append(pullChildren, ui.Button{Text: tr.ListsRefresh(), Variant: ui.ButtonSecondary, Disabled: refreshing.Get, OnPress: refresh})
	}
	page := core.Scroll{TestID: "more", Style: core.Style{FlexGrow: 1}, Refreshing: refreshing.Get, OnRefresh: refresh, PullValue: pull,
		BehaviorFunc: func() core.ScrollBehavior {
			if custom.Get() {
				return core.ScrollBehavior{RefreshIndicator: pullIndicator}
			}
			return core.ScrollBehavior{}
		}, Children: []core.Node{
			core.VStack(
				core.Style{Padding: core.All(16), Gap: 16},
				core.HStack(
					core.Style{AlignItems: core.AlignBaseline, Gap: 8, Margin: core.Edges{Top: -8, Right: -16, Left: -16}, Padding: core.Symmetric(8, 16), Position: core.Sticky, Top: core.Pt(0), Background: core.ColorBackground, Borders: core.Edges{Bottom: 1}, BorderColors: core.EdgeColors{Bottom: core.ColorBorder}},
					core.Text{Content: tr.ListsMoreListFeatures(), Style: core.Style{FlexGrow: 1, FontSize: 13, FontWeight: core.FontWeightSemibold, Color: core.ColorText}},
					core.Text{Content: "Position: Sticky", Style: core.Style{FontSize: 13, FontFamily: ui.Mono, Color: ui.ColorFaint}},
				),
				Section{Title: tr.ListsPullToRefresh(), Children: pullChildren},
				Section{Title: tr.ListsHorizontalScrollView(), NoteFunc: rng.Get, Children: []core.Node{
					core.VStack(
						core.Style{Margin: core.Symmetric(0, -14)},
						core.Scroll{Horizontal: true, HideIndicator: true, Children: []core.Node{
							base.Tabs{Label: tr.ListsRange(), Style: core.Style{Direction: core.Row, Gap: 8, Padding: core.Symmetric(4, 14)}, Children: chips},
						}},
					),
				}},
				Section{Title: tr.ListsHorizontalList(), Note: tr.Lists1000RecycledCards(), Children: []core.Node{
					core.VStack(
						core.Style{Margin: core.Symmetric(0, -14)},
						core.List{Count: func() int { return 1000 }, Horizontal: true, EstimatedSize: 130, HideIndicator: true,
							Style: core.Style{Height: core.Pt(124), Padding: core.Symmetric(0, 14)}, Gap: 10,
							Row: func(cx *core.Scope, r core.ListRow) core.Node {
								fin := ui.FinOf(cx)
								t := func() Tone { return listTones[r.Index()%(len(listTones)-1)] }
								load := func() float64 { return float64((r.Index()*37)%100) / 100 }
								return core.View{
									Style:     core.Style{Width: core.Pt(120), Height: core.Pt(124), CornerRadius: ui.RadiusInset, BorderCurve: core.BorderCurveContinuous, Padding: core.All(12), JustifyContent: core.JustifySpaceBetween, Background: ui.ColorRaised, BorderWidth: 1, BorderColor: core.ColorBorder},
									StyleFunc: func() core.Style { return fin.Raised().Style() },
									Children: []core.Node{
										core.Text{ContentFunc: func() string { return tr.ListsCard(r.Index() + 1) }, Style: core.Style{FontSize: 12, Color: core.ColorTextMuted}},
										core.Text{Spans: []core.Span{
											{ContentFunc: func() string { return itoa(int(load()*100 + 0.5)) }},
											{Content: " %", Style: core.Style{FontSize: 13, FontWeight: ui.Medium}},
										}, Style: core.Style{FontSize: 26, FontWeight: ui.Semibold, Color: core.ColorText}},
										core.Dynamic(func(*core.Scope) core.Node { return ui.Meter{Value: load, Variant: t().Meter()} }),
									},
								}
							}},
					),
				}},
				Section{Title: tr.ListsAnEmptyList(), NoteFunc: func() string { return tr.A11yItems(len(items.Get())) }, Children: []core.Node{
					core.HStack(
						core.Style{AlignItems: core.AlignStretch, Gap: 8},
						ui.Cell{Child: ui.Button{Text: tr.ListsAdd(), Icon: lucide.Plus, OnPress: func() {
							edit(func() {
								items.Update(func(s []listEntry) []listEntry {
									return append(slices.Clone(s), listEntry{len(s) + 1, listTones[len(s)%(len(listTones)-1)]})
								})
							})
						}}},
						ui.Cell{Child: ui.Button{Text: tr.ListsClear(), Variant: ui.ButtonSecondary, Disabled: func() bool { return len(items.Get()) == 0 }, OnPress: func() { edit(func() { items.Set(nil) }) }}},
					),
					core.List{Ref: entries, Viewport: core.ListViewportParent, TestID: "empty-list", Count: func() int { return len(items.Get()) }, EstimatedSize: 48,
						Style:     core.Style{CornerRadius: ui.RadiusControl, Background: core.ColorSurface, BorderWidth: 1, BorderColor: ui.ColorLine},
						StyleFunc: func() core.Style { return core.Style{Shadows: fin.Card().Shadows} },
						Empty: core.VStack(
							core.Style{AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, Gap: 10, Height: core.Pt(194)},
							IconTile{Icon: lucide.List, Size: 40},
							core.Text{Content: Hint(cx, tr.ListsNothingHereYetTapAdd(), tr.ListsNothingHereYetClickAdd()), Style: core.Style{FontSize: 13, Color: core.ColorTextMuted}},
						),
						Separator: func(*core.Scope) core.Node {
							return core.View{Style: core.Style{Height: core.Pt(1), Margin: core.Edges{Left: 14}, Background: ui.ColorLine}}
						},
						Row: func(cx *core.Scope, r core.ListRow) core.Node {
							e := func() listEntry { return items.Get()[r.Index()] }
							return core.HStack(
								core.Style{Height: core.Pt(48), Gap: 10, Padding: core.Symmetric(0, 14)},
								core.View{
									Style: core.Style{Width: core.Pt(8), Height: core.Pt(8), CornerRadius: 2.5},
									StyleFunc: func() core.Style {
										return core.Style{Background: e().tone.Role()}
									},
								},
								core.Text{ContentFunc: func() string { return tr.ListsItem(e().n) }, Style: core.Style{FlexGrow: 1, FontSize: 13, Color: core.ColorText}},
								core.Dynamic(func(*core.Scope) core.Node { t := e().tone; return ui.Badge{Text: toneNames[t], Variant: t.Badge()} }),
							)
						}},
					core.Text{Spans: []core.Span{
						codeSpan(tr.ListsEmpty()), {Content: tr.ListsWhileEmptySeparatorsBetweenRows()}, codeSpan("AnimateLayout"),
						{Content: tr.ListsInThePage()}, codeSpan("ListViewportParent"), {Content: tr.ListsTheListIsAsTall()},
					}, Style: core.Style{FontSize: 13, Color: core.ColorTextMuted}},
				}},
			),
		}}
	return core.VStack(
		fillPage,
		page,
		core.Show{When: custom.Get, Then: func(cx *core.Scope) core.Node { return customIndicator(cx, pull, refreshing.Get) }},
	)
}

// pullIndicator is how tall the custom indicator is: where a pull
// refreshes, and the room it keeps while refreshing.
const pullIndicator = 72

// customIndicator is a pull-to-refresh indicator the app draws, in the
// gallery's look, over the top of a scroll view: a round chip that travels
// in with the pull (its PullValue), grows and fades in, turns its arrow
// over once the pull reaches the height where it refreshes, and spins
// while it refreshes. The pull drives all of it on the frame clock.
func customIndicator(cx *core.Scope, pull *core.AnimatedValue, refreshing func() bool) core.Node {
	fin := ui.FinOf(cx)
	turn := core.NewAnimatedValue(cx, 0)
	var spin *core.AnimationRun
	cx.Effect(func() {
		if spin != nil {
			spin.Stop()
			spin = nil
		}
		if refreshing() && !cx.Env().ReduceMotion() {
			turn.Set(0)
			spin = cx.StartAnimation(core.Loop(core.Timing(turn, 1, core.TimingConfig{Duration: ms(900), Easing: core.BezierEasing(core.Linear)}), 0), nil)
		}
	})
	lerp := func(in core.AnimatedNode, from, to [2]float64) core.AnimatedNode {
		return core.Interpolate(in, core.Interpolation{Input: from[:], Output: to[:], Extrapolate: core.ExtrapolateClamp})
	}
	shown := func(on bool) core.Style {
		if on {
			return core.Style{Opacity: core.Alpha(1)}
		}
		return core.Style{Opacity: core.Alpha(0)}
	}
	v := core.VStack(
		core.Style{Height: core.Pt(pullIndicator), AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, Position: core.Absolute, Top: core.Pt(0), Left: core.Pt(0), Right: core.Pt(0)},
		core.View{
			Style: core.Style{Width: core.Pt(40), Height: core.Pt(40), CornerRadius: 20, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, Animated: &core.AnimatedStyle{
				Opacity:    lerp(pull, [2]float64{0, 24}, [2]float64{0, 1}),
				TranslateY: lerp(pull, [2]float64{0, pullIndicator}, [2]float64{-28, 0}),
				Scale:      lerp(pull, [2]float64{0, pullIndicator}, [2]float64{0.6, 1}),
			}, BorderWidth: 1, BorderColor: core.ColorBorder, Background: ui.ColorRaised},
			StyleFunc: func() core.Style { return fin.Raised().Style() },
			Children: []core.Node{
				core.View{
					Style:     core.Style{Position: core.Absolute, Animated: &core.AnimatedStyle{Rotate: lerp(pull, [2]float64{pullIndicator * 0.5, pullIndicator}, [2]float64{0, 180})}},
					StyleFunc: func() core.Style { return shown(!refreshing()) },
					Children: []core.Node{
						core.Icon{SVGFunc: lucide.ArrowDown, Style: core.Style{Width: core.Pt(18), Height: core.Pt(18), Color: core.ColorAccent}},
					},
				},
				core.View{
					Style:     core.Style{Width: core.Pt(20), Height: core.Pt(20), CornerRadius: 10, Position: core.Absolute, Animated: &core.AnimatedStyle{Rotate: lerp(turn, [2]float64{0, 1}, [2]float64{0, 360})}, BorderWidth: 2, BorderColor: core.ColorAccent.Faded(0.25), BorderColors: core.EdgeColors{Top: core.ColorAccent}},
					StyleFunc: func() core.Style { return shown(refreshing()) },
				},
			},
		},
	)
	v.PointerEvents = core.PointerEventsNone
	return v
}

// pageRow is an entry or a week heading of the page's first list.
type pageRow struct {
	week int
	id   int
	tone Tone
}

func pageEntries(from, n int) []pageRow {
	out := make([]pageRow, n)
	for i := range out {
		out[i] = pageRow{id: from + i, tone: listTones[(from+i)%(len(listTones)-1)]}
	}
	return out
}

// entryRow is one row of the page's lists.
func entryRow(cx *core.Scope, e func() pageRow, label string) core.Node {
	fin := ui.FinOf(cx)
	return core.View{
		Style:     core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Height: core.Pt(56), Gap: 12, Padding: core.Symmetric(0, 14), CornerRadius: ui.RadiusInset, BorderCurve: core.BorderCurveContinuous, Background: ui.ColorRaised, BorderWidth: 1, BorderColor: core.ColorBorder},
		StyleFunc: func() core.Style { return fin.Raised().Style() },
		Children: []core.Node{
			core.View{
				Style: core.Style{Width: core.Pt(8), Height: core.Pt(8), CornerRadius: 2.5},
				StyleFunc: func() core.Style {
					return core.Style{Background: e().tone.Role()}
				},
			},
			core.Text{ContentFunc: func() string { return fmt.Sprintf("%s %d", label, e().id+1) }, Style: core.Style{FlexGrow: 1, FontSize: 13, Color: core.ColorText}},
			core.Dynamic(func(*core.Scope) core.Node { t := e().tone; return ui.Badge{Text: toneNames[t], Variant: t.Badge()} }),
		},
	}
}

// pageBar is the height of the page's bar, which hides as the page
// scrolls down.
const pageBar = 44

// listPage is headers and two lists on one page: the lists have no scroll
// view of their own (ListViewportParent), the page scrolls them as one,
// and only their rows near its viewport exist. A bar over the page hides
// as it scrolls down and comes back as it scrolls up (DiffClamp), and the
// first list's week headings stick just below it, wherever it is
// (StickyHeaderOffsetValue set to how much of it shows).
func listPage(cx *core.Scope) core.Node {
	tr := locales.For(cx)
	scroll := core.NewAnimatedValue(cx, 0)
	// How much of the bar is hidden, following the page's scrolling.
	hidden := core.DiffClamp(scroll, 0, pageBar)
	// How much of it shows: where the week headings stick.
	shown := core.Add(core.Mul(hidden, core.Constant(-1)), core.Constant(pageBar))
	// 200 entries, a week heading before every 20.
	var recent []pageRow
	var weeks []int
	for _, e := range pageEntries(0, 200) {
		if e.id%20 == 0 {
			weeks = append(weeks, len(recent))
			recent = append(recent, pageRow{week: e.id/20 + 1})
		}
		recent = append(recent, e)
	}
	indexOf := func(id int) int {
		return slices.IndexFunc(recent, func(r pageRow) bool { return r.week == 0 && r.id == id })
	}
	archive := core.NewSignalFunc(cx, pageEntries(0, 100), func(a, b []pageRow) bool { return false })
	ref := &core.Ref{}
	loadMore := func() {
		if a := archive.GetUntracked(); len(a) < 500 {
			archive.Set(append(slices.Clone(a), pageEntries(len(a), 100)...))
		}
	}
	heading := func(title string, noteFn func() string) core.Node {
		return core.HStack(
			core.Style{AlignItems: core.AlignBaseline, Gap: 8, Padding: core.Edges{Top: 8, Right: 4, Left: 4}},
			core.Text{Content: title, Style: core.Style{FlexGrow: 1, FontSize: 15, FontWeight: core.FontWeightSemibold, Color: core.ColorText}},
			core.Text{ContentFunc: noteFn, Style: core.Style{FontSize: 13, Color: ui.ColorFaint}},
		)
	}
	page := core.Scroll{TestID: "page", OffsetValues: core.AnimatedXY{Y: scroll}, Style: core.Style{FlexGrow: 1}, Children: []core.Node{
		core.VStack(
			core.Style{Padding: core.Edges{Top: 16 + pageBar, Right: 16, Bottom: 16, Left: 16}, Gap: 10, Width: core.Pct(100), MaxWidth: core.Pt(720), AlignSelf: core.AlignCenter},
			Section{Title: tr.ListsOnePageTwoLists(), Note: "ListViewportParent", Children: []core.Node{
				core.Text{Content: tr.ListsTheListsBelowLieIn(), Style: core.Style{FontSize: 13, Color: core.ColorTextMuted}},
				core.HStack(
					core.Style{AlignItems: core.AlignStretch, Gap: 8},
					action(cx, tr.ListsRecent150(), lucide.ArrowDown, func() { ref.ScrollToIndexAt(indexOf(149), 0.5, 0, true) }),
					action(cx, tr.ListsEndOfRecent(), nil, func() { ref.ScrollToEnd(true) }),
				),
			}},
			heading(tr.ListsRecent(), label(tr.Lists200Rows())),
			core.List{Ref: ref, Viewport: core.ListViewportParent, Count: func() int { return len(recent) }, EstimatedSize: 56, StickyHeaderIndices: weeks, StickyHeaderOffsetValue: shown, Gap: 6,
				Row: func(cx *core.Scope, r core.ListRow) core.Node {
					tr := locales.For(cx)
					row := func() pageRow { return recent[r.Index()] }
					return core.Show{When: func() bool { return row().week > 0 }, Else: func(*core.Scope) core.Node { return entryRow(cx, row, tr.ListsRecent()) },
						// A week's heading: it sticks to the top of the page
						// while its rows scroll under it.
						Then: func(*core.Scope) core.Node {
							return core.HStack(
								core.Style{Height: core.Pt(34), Gap: 10, Padding: core.Symmetric(0, 4), Background: core.ColorBackground},
								core.Text{ContentFunc: func() string { return tr.ListsWeek(row().week) }, Style: core.Style{FontSize: 13, FontWeight: core.FontWeightBold, Color: core.ColorAccent}},
								core.View{Style: core.Style{FlexGrow: 1, Height: core.Pt(1), Background: ui.ColorLine}},
							)
						}}
				}},
			heading(tr.ListsArchive(), func() string { return tr.ListsRows(len(archive.Get())) }),
			core.List{Viewport: core.ListViewportParent, Count: func() int { return len(archive.Get()) }, EstimatedSize: 56, Gap: 6, OnLoadMore: loadMore,
				Footer: core.Text{ContentFunc: func() string {
					if len(archive.Get()) < 500 {
						return tr.ListsLoadingMore()
					}
					return tr.ListsEndOfTheArchive()
				}, Style: core.Style{TextAlign: core.TextAlignCenter, FontSize: 13, Padding: core.All(16), Color: ui.ColorFaint}},
				Row: func(cx *core.Scope, r core.ListRow) core.Node {
					tr := locales.For(cx)
					return entryRow(cx, func() pageRow { return archive.Get()[r.Index()] }, tr.ListsArchived())
				}},
		),
	}}
	bar := core.HStack(
		core.Style{Height: core.Pt(pageBar), Gap: 8, Padding: core.Symmetric(0, 20), Position: core.Absolute, Top: core.Pt(0), Left: core.Pt(0), Right: core.Pt(0), Animated: &core.AnimatedStyle{TranslateY: core.Mul(hidden, core.Constant(-1))}, Background: core.ColorBackground, Borders: core.Edges{Bottom: 1}, BorderColors: core.EdgeColors{Bottom: core.ColorBorder}},
		core.Text{Content: tr.ListsRecentAndArchived(), Style: core.Style{FlexGrow: 1, FontSize: 13, FontWeight: core.FontWeightSemibold, Color: core.ColorText}},
		core.Text{Content: tr.ListsHidesAsYouScrollDown(), Style: core.Style{FontSize: 13, Color: ui.ColorFaint}},
	)
	return core.VStack(fillPage.Merge(core.Style{Overflow: core.Hidden}), page, bar)
}

// listsDemo is core.List: columns, sticky sections, an inverted chat, two
// lists in one page, horizontal lists and an empty one.
func listsDemo(cx *core.Scope) core.Node {
	tr := locales.For(cx)
	tab := core.NewSignal(cx, "grid")
	head := core.Style{Padding: core.Symmetric(8, 16)}
	if shell.desktop() {
		head = core.Style{Padding: core.Edges{Top: 16, Right: 24, Bottom: 4, Left: 24}, Width: core.Pct(100), MaxWidth: core.Pt(600)}
	}
	views := map[string]func(*core.Scope) core.Node{"grid": listGrid, "sections": listContacts, "chat": listChat, "page": listPage, "more": listMore}
	return core.VStack(
		fillPage.Merge(core.Style{Background: core.ColorBackground}),
		core.VStack(
			head,
			ui.Tabs[string]{Equal: true, Options: []ui.Option[string]{
				{Value: "grid", Label: tr.ListsGrid()}, {Value: "sections", Label: tr.ListsSections()}, {Value: "chat", Label: tr.ListsChat()}, {Value: "page", Label: tr.ListsPage()}, {Value: "more", Label: tr.ListsMore()},
			}, Value: tab.Get, OnChange: tab.Set},
		),
		core.Dynamic(func(cx *core.Scope) core.Node {
			v := views[tab.Get()]
			return Appear{Flex: true, Children: []core.Node{core.Func(v)}}
		}),
	)
}
