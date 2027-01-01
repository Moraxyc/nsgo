package ui

import (
	"cmp"
	"slices"
	"strconv"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/base/locales"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
)

// Select picks one of Options from a field that opens them as a list:
// over it, the chosen row on the field, where the keys move through them
// and letters jump, or as a sheet in the touch form (SetAdapt). The field
// shows the chosen option's label, or Placeholder while Value matches none,
// and the list marks it with its row's selected face. The rows are made as
// they scroll in, so a list may be long. Options' Icon and Content go unused.
// As Adapt.System says, on iOS it is the system's pop-up button, plain at the
// end of a FormRow, where it ends with the row's values, and in a NavPage's
// header, and glass elsewhere, unless it is Searchable, sets OnClear
// or an option in Options has a Group, Leading or Trailing.
type Select[T comparable] struct {
	// Ref is the field's; LabelledBy and Invalid are a core.View's.
	Ref        *core.Ref
	LabelledBy []*core.Ref
	Invalid    func() bool
	Options    []Option[T]
	// OptionsFunc, when set, returns the options in place of Options and updates the open list in place when the values it reads change, keeping the field's value and focus. A Value no longer offered shows Placeholder; OnChange is not called for it.
	OptionsFunc func() []Option[T]
	Value       func() T
	OnChange    func(value T)
	// Placeholder shows while no option is chosen. PlaceholderFunc replaces
	// it with text that follows the signals it reads.
	Placeholder     string
	PlaceholderFunc func() string
	// Searchable shows a field above the rows that filters them by label,
	// with SearchPlaceholder in it and Empty while none matches.
	Searchable        bool
	SearchPlaceholder string
	// SearchPlaceholderFunc and EmptyFunc bind the search and no-results text.
	SearchPlaceholderFunc func() string
	Empty                 string
	EmptyFunc             func() string
	// Query, DefaultQuery and OnQueryChange are the search's, as
	// base.Select's.
	Query         func() *string
	DefaultQuery  string
	OnQueryChange func(query string)
	// OnClear, when set, shows a button in the field while an option is
	// chosen, which asks to choose none.
	OnClear  func()
	Disabled func() bool
	// Label names the field for assistive technology. An empty label uses the current placeholder.
	Label     string
	LabelFunc func() string
	// TestID names the field. An option's row takes the option's TestID, or without one this TestID, "-" and its index.
	TestID string
	// Placement sets the popup's preferred side; PlaceDefault aligns the
	// chosen row over the field when one is chosen.
	Placement core.Placement
	// Align lines the popup up with the field along its side, at its start
	// when 0.
	Align core.Align
	// Style merges over the field's, 200 pt wide: its height, padding and
	// type reach the field, as an Input's do, so a smaller one lines up
	// with a SizeSmall Button.
	Style core.Style
	// PopupStyle merges over the dropdown popup's surface (for example
	// Width, MinWidth or MaxWidth for narrow or FitContent fields with
	// virtualized or searchable lists). Ignored when presented as a sheet.
	PopupStyle core.Style
	// OnFocusIn and OnFocusOut are base.Select's.
	OnFocusIn, OnFocusOut func()
}

// optionItems are options as a list's, valued by their index.
func optionItems[T comparable](options []Option[T]) func() []base.SelectItem {
	return optionItemsFunc(func() []Option[T] { return options })
}

func optionItemsFunc[T comparable](options func() []Option[T]) func() []base.SelectItem {
	return func() []base.SelectItem {
		options := options()
		items := make([]base.SelectItem, len(options))
		for i, o := range options {
			items[i] = base.SelectItem{Value: strconv.Itoa(i), Title: o.label(), Group: o.Group, Disabled: o.Disabled != nil && o.Disabled()}
		}
		return items
	}
}

// optionRow draws an option of a list.
func optionRow[T comparable](_ *core.Scope, o Option[T], id string) core.Node {
	capN := 1
	if o.Leading != nil {
		capN++
	}
	if o.Trailing != nil {
		capN++
	}
	children := make([]core.Node, 0, capN)
	if o.Leading != nil {
		children = append(children, o.Leading)
	}
	children = append(children, core.Text{ContentFunc: o.label, MaxLines: 1, Style: menuItemTextDefaultStyle})
	if o.Trailing != nil {
		children = append(children, o.Trailing)
	}
	return core.View{TestID: id, Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 6, FlexGrow: 1}, Children: children}
}

// Render implements core.Node.
func (s Select[T]) Render(cx *core.Scope) core.Node {
	own := func(cx *core.Scope) core.Node { return compactForms(cx, s.render) }
	if s.Searchable || s.OnClear != nil || s.Style.Background != 0 || slices.ContainsFunc(s.Options, func(o Option[T]) bool { return o.Group != "" || o.Leading != nil || o.Trailing != nil }) {
		return own(cx)
	}
	return systemForm(cx, core.SystemButtonAvailable, own, s.system)
}

// render is the select in a small window's forms (Adapt.Compact) or not.
func (s Select[T]) render(cx *core.Scope, compact bool) core.Node {
	options := func() []Option[T] {
		if s.OptionsFunc != nil {
			return s.OptionsFunc()
		}
		return s.Options
	}
	open := core.NewSignal(cx, false)
	if s.Disabled != nil {
		cx.Effect(func() {
			if s.Disabled() {
				cx.Untrack(func() { open.Set(false) })
			}
		})
	}
	shown := func() bool { return open.Get() && (s.Disabled == nil || !s.Disabled()) }
	chosen := core.NewMemo(cx, func() int {
		options := options()
		if s.Value != nil {
			v := s.Value()
			return slices.IndexFunc(options, func(o Option[T]) bool { return o.Value == v })
		}
		return -1
	})
	leading := core.Dynamic(func(*core.Scope) core.Node {
		options := options()
		if i := chosen.Get(); i >= 0 && i < len(options) && options[i].Leading != nil {
			return options[i].Leading
		}
		return core.Group(nil)
	})
	title := func() string {
		options := options()
		if i := chosen.Get(); i >= 0 && i < len(options) {
			return options[i].label()
		}
		return ""
	}
	root, field := pickerStyle(s.Style)
	text := pickerText(cx, field, title, s.Placeholder, s.PlaceholderFunc)
	if tint := barKey.Use(cx); tint != nil {
		look := text.StyleFunc
		text.StyleFunc = func() core.Style {
			if title() == "" {
				return look()
			}
			return core.Style{Color: tint()}
		}
	}
	face := pickerField(cx, field, leading, text, lucide.ChevronDown, shown)
	present := presentation(compact)
	row := listRowStyle(present)
	group := listGroupStyle()
	popup, backdrop := pickerSurface(cx, present)
	if present != base.PresentSheet && !s.PopupStyle.IsZero() {
		surface := popup
		popup = func() core.Style { return surface().Merge(s.PopupStyle) }
	}
	label, labelFunc := textBinding(s.Label, s.LabelFunc, s.Placeholder, s.PlaceholderFunc)
	var end core.Style
	if present != base.PresentSheet {
		end = popupFaded
	}
	b := base.Select{OnFocusIn: s.OnFocusIn, OnFocusOut: s.OnFocusOut, Items: optionItemsFunc(options), Disabled: s.Disabled, Presentation: present, Placement: s.Placement, Align: s.Align, Open: open.Get, OnOpenChange: func(v bool, _ base.Reason) { open.Set(v) },
		Value: func() *string {
			if i := chosen.Get(); i >= 0 {
				return new(strconv.Itoa(i))
			}
			return nil
		},
		OnChange: func(v *string) {
			if v == nil {
				if s.OnClear != nil {
					s.OnClear()
				}
				return
			}
			if i, err := strconv.Atoi(*v); err == nil && s.OnChange != nil {
				options := options()
				if i < 0 || i >= len(options) {
					return
				}
				s.OnChange(options[i].Value)
			}
		},
		Offset: 4, Margin: 8, RootStyle: root,
		Style:   core.Style{Group: "button", CornerRadius: RadiusControl, FocusVisible: FocusRing(2)},
		Trigger: face, PopupStyleFunc: popup, BackdropStyle: backdrop, EndingStyle: end, ListStyle: core.Style{MaxHeight: core.Pt(320)},
		ItemStyle: row, GroupStyle: group, Ref: s.Ref, LabelledBy: s.LabelledBy, Invalid: s.Invalid, Label: label, LabelFunc: labelFunc, TestID: s.TestID,
		RenderItem: func(e base.SelectEntry) core.Node {
			options := options()
			if e.Index < 0 || e.Index >= len(options) {
				return nil
			}
			o := options[e.Index]
			id := o.TestID
			if id == "" && s.TestID != "" {
				id = s.TestID + "-" + strconv.Itoa(e.Index)
			}
			return optionRow(cx, o, id)
		}}
	if s.Searchable {
		b.Searchable = func() bool { return true }
		b.SearchPlaceholder, b.SearchPlaceholderFunc, b.SearchField = s.SearchPlaceholder, s.SearchPlaceholderFunc, searchField
		b.Query, b.DefaultQuery, b.OnQueryChange = s.Query, s.DefaultQuery, s.OnQueryChange
		b.SearchLabelFunc = func() string {
			return cmp.Or(textValue(s.SearchPlaceholder, s.SearchPlaceholderFunc), locales.ListSearch(cx))
		}
		empty := emptyList(cx, "")
		empty.ContentFunc = func() string {
			return cmp.Or(textValue(s.Empty, s.EmptyFunc), locales.ListNothingFound(cx))
		}
		b.Empty = empty
	}
	if s.OnClear != nil {
		b.Cleanable, b.ClearButton, b.ClearButtonStyle, b.ClearButtonLabelFunc = true, clearMark(cx), clearStyle, func() string { return locales.ListClear(cx) }
	}
	return b
}
