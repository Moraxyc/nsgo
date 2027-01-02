package ui

import (
	"slices"
	"strconv"
	"time"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
)

// TabsVariant is a tab list's look.
type TabsVariant uint8

const (
	// TabsSegmented sets the selected tab on a raised thumb in a recessed
	// capsule: the default.
	TabsSegmented TabsVariant = iota
	// TabsUnderline marks the selected tab with an accent underline.
	TabsUnderline
)

// TabsIndicatorFit says what an underline indicator follows.
type TabsIndicatorFit uint8

const (
	// TabsIndicatorTab fits the indicator to the selected tab, inset by six points.
	TabsIndicatorTab TabsIndicatorFit = iota
	// TabsIndicatorContent fits the indicator to the selected tab's content.
	TabsIndicatorContent
)

// tabsSlide is how the indicator moves to the selected tab.
var (
	tabsSlide           = core.Transition{Duration: 180 * time.Millisecond, Easing: core.EaseOut, Properties: core.TransitionLayout}
	tabSelectedStyle    = core.Style{Color: core.ColorText}
	tabsDarkPillShadows = []core.BoxShadow{Shadow(0, 1, 2, 0, Black(0.16))}
	displayNoneStyle    = core.Style{Display: core.DisplayNone}
)

// Tabs picks one of Options: a tab list whose content the app shows beside
// it, or a segmented control. One indicator marks the selected tab and
// slides to the next, resizing to it. As Adapt.System says, on iOS a
// TabsSegmented one is the system's segmented control (core.SystemSegmented),
// which shows an option's label, or its Icon when it has none, unless it sets
// TabStyle or IndicatorStyle or an option in Options has Content.
type Tabs[T comparable] struct {
	Variant TabsVariant
	Options []Option[T]
	// OptionsFunc, when set, returns the options in place of Options and updates tabs in place when the values it reads change, keeping the selected tab and focus where their values remain offered.
	OptionsFunc func() []Option[T]
	Value       func() T
	// OnChange receives the value of a pressed tab other than the selected
	// one.
	OnChange func(T)
	// Equal fills the width with tabs of one width, instead of each
	// fitting its content.
	Equal bool
	Size  Size
	// IndicatorColor colors an underline indicator. The accent is used when nil.
	IndicatorColor func() core.Color
	// IndicatorFit chooses whether an underline indicator follows the tab or its content.
	IndicatorFit TabsIndicatorFit
	// Label names the list for assistive technology.
	Label     string
	LabelFunc func() string
	TestID    string
	// TabStyle merges over each tab's style; its Selected merges over the selected tab's.
	TabStyle core.Style
	// IndicatorStyle merges over the indicator's style, after its position and size.
	IndicatorStyle core.Style
	Style          core.Style
}

// Render implements core.Node.
func (t Tabs[T]) Render(cx *core.Scope) core.Node {
	if t.Variant != TabsSegmented || !t.TabStyle.IsZero() || !t.IndicatorStyle.IsZero() || slices.ContainsFunc(t.Options, func(o Option[T]) bool { return o.Content != nil }) {
		return t.own(cx)
	}
	return systemForm(cx, core.SystemSegmentedAvailable, t.own, t.system)
}

// own is the tab list in ui's look.
func (t Tabs[T]) own(cx *core.Scope) core.Node {
	underline := t.Variant == TabsUnderline
	staticOpts, optsFn := t.Options, t.OptionsFunc
	options := func() []Option[T] {
		if optsFn != nil {
			return optsFn()
		}
		return staticOpts
	}
	valFn := t.Value
	selectedMemo := core.NewMemo(cx, func() int {
		if valFn == nil {
			return 0
		}
		v := valFn()
		return slices.IndexFunc(options(), func(o Option[T]) bool { return o.Value == v })
	})
	selected := selectedMemo.Get
	list := core.Style{Direction: core.Row, Gap: 4}
	height, text, pad := t.Size.Height(), t.Size.text(), t.Size.inset()-2
	tab := core.Style{Direction: core.Row, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, Gap: 6,
		Padding: core.Symmetric(pad-4, pad), CornerRadius: RadiusControl, FontSize: text.FontSize, LineHeight: text.LineHeight, FontWeight: Regular}
	if !underline {
		list.Background = Alpha(core.ColorText, 0.06)
		list.Padding, list.Gap, list.CornerRadius = core.All(2), 2, RadiusFull
		tab.Height, tab.Padding, tab.CornerRadius = core.Pt(height), core.Symmetric(0, pad), height/2
	}
	if t.Equal {
		// A grid's tracks are one width whether the list fills its parent or
		// fits the widest tab.
		list.Display = core.DisplayGrid
	} else if !underline {
		list.AlignSelf = core.AlignStart
	}
	width := core.NewSignal(cx, core.Points(0))
	frames := map[T]*core.Signal[core.Bounds]{}
	contents := map[T]*core.Signal[core.Bounds]{}
	frame := func(value T) *core.Signal[core.Bounds] {
		if f := frames[value]; f != nil {
			return f
		}
		f := core.NewSignal(cx, core.Bounds{})
		frames[value] = f
		return f
	}
	contentFrame := func(value T) *core.Signal[core.Bounds] {
		if f := contents[value]; f != nil {
			return f
		}
		f := core.NewSignal(cx, core.Bounds{})
		contents[value] = f
		return f
	}
	// Only a change of tab slides: the indicator follows a tab that a
	// resize moves at once.
	sliding := core.NewSignal(cx, false)
	last := core.Untracked(cx, selected)
	cx.Effect(func() {
		if i := selected(); i != last {
			last = i
			sliding.Set(true)
		}
	})
	env := cx.Env()
	hasIndicatorStyle := !t.IndicatorStyle.IsZero()
	var indicatorStyle core.Style
	if hasIndicatorStyle {
		indicatorStyle = t.IndicatorStyle
	}
	indicatorFit := t.IndicatorFit
	indicatorColor := t.IndicatorColor
	indicator := core.View{PointerEvents: core.PointerEventsNone, OnTransitionEnd: func() { sliding.Set(false) }, StyleFunc: func() core.Style {
		var f core.Bounds
		selectedIndex := selected()
		if selectedIndex >= 0 {
			o := options()[selectedIndex]
			f = frame(o.Value).Get()
		}
		left := f.Origin.X
		// Right to left, Left is the distance from the list's right.
		if env.RTL() {
			left = width.Get() - f.Origin.X - f.Size.Width
		}
		s := core.Style{Position: core.Absolute}
		if sliding.Get() {
			s.Transition = tabsSlide
		}
		if underline {
			const inset, height = 6, 2
			indicatorLeft, indicatorWidth := left+inset, max(0, f.Size.Width-2*inset)
			if indicatorFit == TabsIndicatorContent && selectedIndex >= 0 {
				content := contentFrame(options()[selectedIndex].Value).Get()
				indicatorWidth = content.Size.Width
				if env.RTL() {
					indicatorLeft = width.Get() - f.Origin.X - content.Origin.X - content.Size.Width
				} else {
					indicatorLeft = f.Origin.X + content.Origin.X
				}
			}
			s.Left, s.Top, s.Width, s.Height = core.Pt(indicatorLeft), core.Pt(f.Origin.Y+f.Size.Height-height), core.Pt(indicatorWidth), core.Pt(height)
			color := core.ColorAccent
			if indicatorColor != nil {
				color = indicatorColor()
			}
			s.CornerRadius, s.Background = height/2, color
			if hasIndicatorStyle {
				return s.Merge(indicatorStyle)
			}
			return s
		}
		s.Left, s.Top, s.Width, s.Height = core.Pt(left), core.Pt(f.Origin.Y), core.Pt(f.Size.Width), core.Pt(f.Size.Height)
		s.CornerRadius = f.Size.Height / 2
		if cx.Dark() {
			s.Background = Alpha(core.ColorText, 0.14)
			s.Shadows = tabsDarkPillShadows
			if hasIndicatorStyle {
				return s.Merge(indicatorStyle)
			}
			return s
		}
		s = FinOf(cx).Pill().Over(s)
		if hasIndicatorStyle {
			return s.Merge(indicatorStyle)
		}
		return s
	}}
	// Selection keeps the weight, so it never moves the labels.
	mergedTab := tab
	mergedTab.Color = Alpha(core.ColorText, 0.6)
	mergedTab.Selected = &tabSelectedStyle
	mergedTab.FocusVisible = FocusRing(-2)
	mergedTab.Disabled = Dimmed()
	hasTabStyle := !t.TabStyle.IsZero()
	if hasTabStyle {
		mergedTab = mergedTab.Merge(t.TabStyle)
		if t.TabStyle.Selected != nil {
			chosen := tabSelectedStyle.Merge(*t.TabStyle.Selected)
			mergedTab.Selected = &chosen
		}
	}
	var contentWrapStyle core.Style
	if underline && indicatorFit == TabsIndicatorContent {
		look := tab
		if hasTabStyle {
			look = look.Merge(t.TabStyle)
		}
		contentWrapStyle = core.Style{Direction: look.Direction, AlignItems: look.AlignItems, Gap: look.Gap}
	}
	tabSize := t.Size
	onChange := t.OnChange
	tabs := []core.Node{indicator, core.Each(options, func(o Option[T]) T { return o.Value }, func(rowCx *core.Scope, item func() Option[T], index func() int) core.Node {
		o := item()
		label := func() string { return item().label() }
		f := frame(o.Value)
		var content *core.Signal[core.Bounds]
		if underline && indicatorFit == TabsIndicatorContent {
			content = contentFrame(o.Value)
		}
		var children []core.Node
		if o.Content != nil {
			children = []core.Node{o.Content}
		} else {
			hasLabel := optsFn != nil || o.LabelFunc != nil || o.Label != ""
			capN := 0
			if o.Icon != nil {
				capN++
			}
			if hasLabel {
				capN++
			}
			if capN > 0 {
				children = make([]core.Node, 0, capN)
				if o.Icon != nil {
					sz := tabSize.mark()
					children = append(children, core.Icon{SVGFunc: o.Icon, Style: core.Style{Width: core.Pt(sz), Height: core.Pt(sz)}})
				}
				if hasLabel {
					children = append(children, core.Text{ContentFunc: label, MaxLines: 1,
						StyleFunc: func() core.Style {
							if label() == "" {
								return displayNoneStyle
							}
							return core.Style{}
						}})
				}
			}
		}
		if content != nil {
			// The wrapper lays the content out as the tab would, so only the indicator measures it.
			children = []core.Node{core.View{Style: contentWrapStyle, OnLayout: content.Set, Children: children}}
		}
		return base.Tab{Selected: func() bool { return selected() == index() }, Disabled: func() bool { return item().Disabled != nil && item().Disabled() },
			OnPress: func(core.PressEvent) {
				if onChange != nil && core.Untracked(cx, selected) != index() {
					onChange(item().Value)
				}
			},
			OnLayout: f.Set, Style: mergedTab, Children: children, LabelFunc: label, TestID: o.TestID}
	})}
	hasStyle := !t.Style.IsZero()
	var listStyleFunc func() core.Style
	if t.Equal {
		var tabListStyle core.Style
		if hasStyle {
			tabListStyle = t.Style
		}
		listStyleFunc = func() core.Style {
			s := core.Style{GridTemplateColumns: core.GridTracks("repeat(" + strconv.Itoa(max(1, len(options()))) + ", minmax(0, 1fr))")}
			if hasStyle {
				return s.Merge(tabListStyle)
			}
			return s
		}
	}
	if hasStyle {
		list = list.Merge(t.Style)
	}
	// The tabs always run in a row, so Up and Down stay the page's.
	return base.Tabs{Axis: new(base.Horizontal), Style: list, StyleFunc: listStyleFunc, OnLayout: func(b core.Bounds) { width.Set(b.Size.Width) }, Children: tabs, Label: t.Label, LabelFunc: t.LabelFunc, TestID: t.TestID}
}
