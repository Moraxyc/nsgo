package ui

import (
	"strings"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
)

// Settings is a settings surface: categories in a sidebar beside
// the selected one's groups of rows, and a search through every row. It
// fills its parent, which gives it a finite height and its background,
// and can sit in a dialog or a window's pane.

// SettingsCategory is a destination of Settings' sidebar. IDs are
// nonempty, unique and stable across languages; consecutive categories
// of a Section are listed under its title.
type SettingsCategory struct {
	ID, Title, Section, Description string
	// TitleFunc and DescriptionFunc replace Title and Description and may
	// change while Settings shows, in the navigation, heading and search.
	TitleFunc, DescriptionFunc func() string
	Icon                       func() *core.SVG
	Groups                     []SettingsGroup
	// Placeholder, set on a category with no page, stands for it in the
	// sidebar: a note that it is empty, not a destination.
	Placeholder core.Node
	// Dimmed fades it in the navigation while it returns true, for a
	// category whose subject is turned off; its page stays as it is.
	Dimmed func() bool
}

func (c SettingsCategory) title() string {
	return textValue(c.Title, c.TitleFunc)
}

func (c SettingsCategory) description() string {
	return textValue(c.Description, c.DescriptionFunc)
}

// SettingsGroup is related rows under an optional Title (or TitleFunc,
// which may change while Settings shows), with Actions at the end of its
// heading. Actions are not searched.
type SettingsGroup struct {
	ID, Title string
	TitleFunc func() string
	Items     []SettingsItem
	Actions   []core.Node
}

func (g SettingsGroup) title() string {
	return textValue(g.Title, g.TitleFunc)
}

// SettingsItem is a row: Title and Description with an optional Leading
// before them and the Control after, or below them when Stacked (wide
// controls). Content, when set, replaces the row
// with the app's own; Title, Description and Keywords are what search
// matches either way.
type SettingsItem struct {
	ID, Title, Description     string
	TitleFunc, DescriptionFunc func() string
	Keywords                   []string
	Leading, Control           core.Node
	Stacked                    bool
	Content                    core.Node
}

func (i SettingsItem) title() string {
	return textValue(i.Title, i.TitleFunc)
}

func (i SettingsItem) description() string {
	return textValue(i.Description, i.DescriptionFunc)
}

// SettingsResult is an item by its indices in the categories searched.
type SettingsResult struct{ Category, Group, Item int }

// SearchSettings returns the items, in order, whose category, group,
// title, description and keywords hold every whitespace-separated term
// of query, in any case: every item for an empty query.
func SearchSettings(categories []SettingsCategory, query string) []SettingsResult {
	terms := strings.Fields(strings.ToLower(query))
	var results []SettingsResult
	for ci, category := range categories {
		if len(terms) == 0 {
			for gi, group := range category.Groups {
				for ii := range group.Items {
					results = append(results, SettingsResult{ci, gi, ii})
				}
			}
			continue
		}
		categoryTitle, categoryDesc := category.title(), category.description()
		for gi, group := range category.Groups {
			groupTitle := group.title()
			for ii, item := range group.Items {
				haystack := strings.ToLower(strings.Join([]string{categoryTitle, category.Section, categoryDesc,
					groupTitle, item.title(), item.description(), strings.Join(item.Keywords, " ")}, " "))
				match := true
				for _, term := range terms {
					if !strings.Contains(haystack, term) {
						match = false
						break
					}
				}
				if match {
					results = append(results, SettingsResult{ci, gi, ii})
				}
			}
		}
	}
	return results
}

// Settings shows Categories. Category and Query are the app's state,
// its own where nil: an empty or unknown category shows the first, and
// choosing one clears the query. Narrow, the host's say from the width it
// gives, swaps the sidebar for a row of the categories above the page
// and stacks each row's control below its text.
//
// The texts are the app's: Title heads the sidebar and narrow pages,
// SearchLabel and SearchPlaceholder name the search field, ResultsTitle
// heads the results and EmptyText says there are none. OnClose, when
// set, adds a close button named CloseLabel. HideSearch drops the search
// field; HideSidebar the navigation, showing every category on one page;
// HideHeading the page's heading, for a host whose header says it.
type Settings struct {
	Categories                      []SettingsCategory
	Category, Query                 *core.Signal[string]
	Narrow                          func() bool
	Title, SearchLabel              string
	TitleFunc, SearchLabelFunc      func() string
	SearchPlaceholder               string
	SearchPlaceholderFunc           func() string
	ResultsTitle, EmptyText         string
	ResultsTitleFunc, EmptyTextFunc func() string
	OnClose                         func()
	CloseLabel                      string
	CloseLabelFunc                  func() string
	HideSearch, HideSidebar         bool
	HideHeading                     bool
	// HeaderActions end the shown page's title; SectionActions the heading
	// of a section of the sidebar, given its title.
	HeaderActions  func(cx *core.Scope) core.Node
	SectionActions func(cx *core.Scope, section string) core.Node
	TestID         string
}

func (s Settings) title() string {
	return textValue(s.Title, s.TitleFunc)
}

func (s Settings) resultsTitle() string {
	return textValue(s.ResultsTitle, s.ResultsTitleFunc)
}

// Render implements core.Node.
func (s Settings) Render(cx *core.Scope) core.Node {
	if s.Category == nil {
		s.Category = core.NewSignal(cx, "")
	}
	if s.Query == nil {
		s.Query = core.NewSignal(cx, "")
	}
	narrow := s.Narrow
	if narrow == nil {
		narrow = func() bool { return false }
	}
	return core.Dynamic(func(cx *core.Scope) core.Node {
		n := narrow()
		return core.Func(func(cx *core.Scope) core.Node { return s.layout(cx, n) })
	})
}

// selected is the index of the category shown, -1 when there is none.
func (s Settings) selected() int {
	id := s.Category.Get()
	for i, c := range s.Categories {
		if c.ID == id {
			return i
		}
	}
	if len(s.Categories) == 0 {
		return -1
	}
	return 0
}

// query is what to search for, "" without the search field.
func (s Settings) query() string {
	if s.HideSearch {
		return ""
	}
	return strings.TrimSpace(s.Query.Get())
}

func (s Settings) choose(id string) {
	s.Category.Set(id)
	s.Query.Set("")
}

func (s Settings) layout(cx *core.Scope, narrow bool) core.Node {
	var page []core.Node
	if !s.HideHeading {
		page = append(page, s.heading(cx, func() string {
			switch {
			case s.query() != "":
				return s.resultsTitle()
			case narrow || s.HideSidebar:
				return s.title()
			}
			if i := s.selected(); i >= 0 {
				return s.Categories[i].title()
			}
			return s.title()
		}, true))
	}
	if narrow {
		var bar []core.Node
		if !s.HideSidebar {
			bar = append(bar, s.chips(cx))
		}
		if !s.HideSearch {
			bar = append(bar, s.search(cx))
		}
		if bar != nil {
			page = append(page, core.View{Style: core.Style{Gap: 8, Padding: core.Edges{Right: 12, Bottom: 12, Left: 12}}, Children: bar})
		}
	} else if s.HideSidebar && !s.HideSearch {
		page = append(page, core.View{Style: core.Style{Padding: core.Edges{Right: 12, Bottom: 12, Left: 12}}, Children: []core.Node{s.search(cx)}})
	}
	// Another category or query is another page, which shows from its top.
	scroll := &core.Ref{}
	type shown struct {
		category int
		query    string
	}
	core.Watch(cx, func() shown { return shown{s.selected(), s.query()} }, func(shown) {
		scroll.ScrollTo(core.Point{}, false)
	})
	page = append(page, core.Scroll{Ref: scroll, Style: FillRest, Children: []core.Node{core.Dynamic(func(cx *core.Scope) core.Node {
		results, selected, query := SearchSettings(s.Categories, s.query()), s.selected(), s.query()
		return core.Func(func(cx *core.Scope) core.Node { return s.rows(cx, narrow, results, selected, query != "") })
	})}})

	children := []core.Node{core.View{Style: FillRest, Children: page}}
	if !narrow && !s.HideSidebar {
		side := []core.Node{s.heading(cx, s.title, false)}
		if !s.HideSearch {
			side = append(side, core.View{Style: core.Style{Padding: core.Edges{Right: 12, Bottom: 16, Left: 12}}, Children: []core.Node{s.search(cx)}})
		}
		side = append(side, core.View{Style: FillRest, Children: []core.Node{s.sidebar(cx)}})
		children = append([]core.Node{
			core.View{TestID: "settings-sidebar", Style: core.Style{Width: core.Pt(216), FlexShrink: core.NoShrink, Background: core.ColorText.Faded(0.035)}, Children: side},
			core.View{Style: core.Style{Width: core.Pt(1), FlexShrink: core.NoShrink, Background: core.ColorBorder}},
		}, children...)
	}
	return core.View{TestID: s.TestID, Style: FillRest.Merge(core.Style{Direction: core.Row}), Children: children}
}

// heading is a pane's title, with the close button where close says.
func (s Settings) heading(cx *core.Scope, title func() string, close bool) core.Node {
	text := core.Text{
		ContentFunc: title,
		MaxLines:    1,
		Role:        core.RoleHeader,
		Style:       core.Style{FontSize: 13, FontWeight: Bold, FlexGrow: 1, FlexShrink: core.Shrink(1), Color: core.ColorText},
	}
	children := []core.Node{text}
	if close && s.HeaderActions != nil {
		children = append(children, s.HeaderActions(cx))
	}
	if close && s.OnClose != nil {
		closeLabel, closeLabelFunc := textPair(s.CloseLabel, s.CloseLabelFunc)
		children = append(children, IconButton{Icon: lucide.X, Label: closeLabel, LabelFunc: closeLabelFunc, OnPress: s.OnClose, TestID: "settings-close"})
	}
	return core.View{Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 8, MinHeight: core.Pt(56), FlexShrink: core.NoShrink,
		Padding: core.Symmetric(12, 16)}, Children: children}
}

// search is the search field, with a magnifier at its start.
func (s Settings) search(cx *core.Scope) core.Node {
	placeholder, placeholderFunc := textPair(s.SearchPlaceholder, s.SearchPlaceholderFunc)
	label, labelFunc := textPair(s.SearchLabel, s.SearchLabelFunc)
	return core.View{
		Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 6, Height: core.Pt(32),
			Padding: core.Symmetric(0, 10), CornerRadius: 8, BorderCurve: core.BorderCurveContinuous,
			BorderWidth: 1, BorderColor: ColorFieldBorder, Background: ColorField},
		StyleFunc: func() core.Style { return FinOf(cx).Field().Style() },
		Children: []core.Node{
			core.Icon{SVGFunc: lucide.Search, Style: core.Style{Width: core.Pt(14), Height: core.Pt(14), Color: ColorFaint}},
			base.Input{Value: s.Query.Get, OnChange: s.Query.Set, Placeholder: placeholder, PlaceholderFunc: placeholderFunc, Label: label, LabelFunc: labelFunc, TestID: "settings-search",
				Style: core.Style{FlexGrow: 1, FlexShrink: core.Shrink(1), MinWidth: core.Pt(0), FontSize: 13,
					Color: core.ColorText, PlaceholderColor: ColorFaint, SelectionColor: core.ColorAccent}},
		}}
}

// sidebar lists the categories, consecutive ones of a section under its
// title.
func (s Settings) sidebar(cx *core.Scope) core.Node {
	var sections []SidebarSection
	for i, c := range s.Categories {
		if i == 0 || c.Section != s.Categories[i-1].Section {
			section := SidebarSection{Title: c.Section}
			if s.SectionActions != nil {
				section.Actions = s.SectionActions(cx, c.Section)
			}
			sections = append(sections, section)
		}
		last := &sections[len(sections)-1]
		if c.Placeholder != nil {
			last.Note = c.Placeholder
			continue
		}
		last.Items = append(last.Items, SidebarItem{ID: c.ID, Text: c.Title, TextFunc: c.TitleFunc, Icon: c.Icon, Dimmed: c.Dimmed, TestID: "settings-nav-" + c.ID})
	}
	label, labelFunc := textPair(s.Title, s.TitleFunc)
	return Sidebar{Label: label, LabelFunc: labelFunc, Sections: sections, OnSelect: s.choose, Selected: func() string {
		if i := s.selected(); i >= 0 {
			return s.Categories[i].ID
		}
		return ""
	}}
}

// chips are the narrow layout's categories, a row that scrolls across.
func (s Settings) chips(_ *core.Scope) core.Node {
	chips := make([]core.Node, 0, len(s.Categories))
	for i, c := range s.Categories {
		on := func() bool { return s.selected() == i }
		label, labelFunc := textPair(c.Title, c.TitleFunc)
		chips = append(chips, Press{OnPress: func() { s.choose(c.ID) }, Label: label, LabelFunc: labelFunc, Selected: on, TestID: "settings-nav-" + c.ID,
			Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 6, Height: core.Pt(32), Padding: core.Symmetric(0, 12),
				CornerRadius: 16, BorderWidth: 1},
			StyleFunc: func() core.Style {
				if on() {
					return core.Style{Background: Alpha(core.ColorText, 0.1), BorderColor: transparent}
				}
				return core.Style{BorderColor: core.ColorBorder}
			},
			Children: dimmed(c.Dimmed, core.Icon{SVGFunc: c.Icon, Style: core.Style{Width: core.Pt(14), Height: core.Pt(14), Color: core.ColorAccent}}, textNode(label, labelFunc, 13, Medium, core.ColorText))})
	}
	return core.Scroll{Horizontal: true, HideIndicator: true, Style: core.Style{FlexGrow: 0},
		Children: []core.Node{core.View{Style: core.Style{Direction: core.Row, Gap: 6}, Children: chips}}}
}

// rows are the page: the selected category's rows, every category's
// without navigation, or the results while searching. Narrow, each
// group's rows sit on a FormSection's card under its title.
func (s Settings) rows(cx *core.Scope, narrow bool, results []SettingsResult, selected int, searching bool) core.Node {
	all := searching || s.HideSidebar
	var nodes, section []core.Node
	var sectionTitle string
	var sectionTitleFunc func() string
	flush := func() {
		if section != nil {
			nodes = append(nodes, FormSection{Title: sectionTitle, TitleFunc: sectionTitleFunc, Children: section})
		}
		section, sectionTitle, sectionTitleFunc = nil, "", nil
	}
	lastCategory, lastGroup := -1, -1
	for _, r := range results {
		if !all && r.Category != selected {
			continue
		}
		category := s.Categories[r.Category]
		group := category.Groups[r.Group]
		item := group.Items[r.Item]
		newGroup := r.Category != lastCategory || r.Group != lastGroup
		if newGroup {
			flush()
		}
		if r.Category != lastCategory {
			if searching || all && len(s.Categories) > 1 {
				title := textNode(category.Title, category.TitleFunc, 13, Bold, core.ColorText)
				title.Role = core.RoleHeader
				nodes = append(nodes, title)
			}
			switch {
			case category.DescriptionFunc != nil:
				fn := category.DescriptionFunc
				nodes = append(nodes, core.Show{When: func() bool { return fn() != "" },
					Then: func(*core.Scope) core.Node {
						return core.Text{ContentFunc: fn, Style: core.Style{FontSize: 13, Color: core.ColorTextMuted}}
					}})
			case category.Description != "":
				nodes = append(nodes, core.Text{Content: category.Description, Style: core.Style{FontSize: 13, Color: core.ColorTextMuted}})
			}
		}
		switch {
		case !newGroup:
		case narrow && group.Actions == nil:
			sectionTitle, sectionTitleFunc = textPair(group.Title, group.TitleFunc)
		case group.Title != "" || group.TitleFunc != nil || group.Actions != nil:
			heading := func() core.Node {
				title := textNode(group.Title, group.TitleFunc, 13, Regular, core.ColorText)
				title.Style.FlexGrow, title.Style.FlexShrink = 1, core.Shrink(1)
				row := core.View{Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 12},
					Children: append([]core.Node{title}, group.Actions...)}
				if !narrow {
					row.Style.Padding, row.Style.Borders = core.Edges{Bottom: 12}, core.Edges{Bottom: 1}
					row.Style.BorderColor = core.ColorBorder
				}
				return row
			}
			if group.TitleFunc != nil && group.Actions == nil {
				fn := group.TitleFunc
				nodes = append(nodes, core.Show{When: func() bool { return fn() != "" }, Then: func(*core.Scope) core.Node { return heading() }})
			} else {
				nodes = append(nodes, heading())
			}
		}
		lastCategory, lastGroup = r.Category, r.Group
		testID := "settings-" + category.ID + "-" + item.ID
		var row core.Node
		switch {
		case item.Content != nil:
			row = core.View{TestID: testID, Children: []core.Node{item.Content}}
		case narrow:
			row = s.formRow(cx, item, testID)
		default:
			row = s.row(cx, item, item.Stacked, testID)
		}
		if narrow {
			section = append(section, row)
		} else {
			nodes = append(nodes, row)
		}
	}
	flush()
	if len(nodes) == 0 {
		emptyText, emptyTextFunc := textPair(s.EmptyText, s.EmptyTextFunc)
		nodes = append(nodes, core.Text{Content: emptyText, ContentFunc: emptyTextFunc, Style: core.Style{FontSize: 13, Color: core.ColorTextMuted}})
	}
	return core.View{Style: core.Style{Padding: core.All(20), Gap: 20}, Children: nodes}
}

// row is an item's title and description, its Leading before them and
// its Control after them, or below them when stacked.
func (s Settings) row(_ *core.Scope, item SettingsItem, stacked bool, testID string) core.Node {
	var texts []core.Node
	switch {
	case item.TitleFunc != nil:
		fn := item.TitleFunc
		texts = append(texts, core.Show{When: func() bool { return fn() != "" },
			Then: func(*core.Scope) core.Node {
				return core.Text{ContentFunc: fn, Style: core.Style{FontSize: 13, Color: core.ColorText}}
			}})
	case item.Title != "":
		texts = append(texts, core.Text{Content: item.Title, Style: core.Style{FontSize: 13, Color: core.ColorText}})
	}
	switch {
	case item.DescriptionFunc != nil:
		fn := item.DescriptionFunc
		texts = append(texts, core.Show{When: func() bool { return fn() != "" },
			Then: func(*core.Scope) core.Node {
				return core.Text{ContentFunc: fn, Style: core.Style{FontSize: 11.375, LineHeight: 16, Color: core.ColorTextMuted}}
			}})
	case item.Description != "":
		texts = append(texts, core.Text{Content: item.Description, Style: core.Style{FontSize: 11.375, LineHeight: 16, Color: core.ColorTextMuted}})
	}
	var text core.Node = core.View{Style: core.Style{FlexGrow: 1, FlexShrink: core.Shrink(1), MinWidth: core.Pt(0), Gap: 4}, Children: texts}
	if item.Leading != nil {
		text = core.View{Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 12, FlexGrow: 1, FlexShrink: core.Shrink(1), MinWidth: core.Pt(0)},
			Children: []core.Node{core.View{Style: core.Style{FlexShrink: core.NoShrink}, Children: []core.Node{item.Leading}}, text}}
	}
	children := []core.Node{text}
	if item.Control != nil {
		children = append(children, core.View{Style: core.Style{FlexShrink: core.NoShrink}, Children: []core.Node{item.Control}})
	}
	style := core.Style{Gap: 12}
	if !stacked {
		style.Direction, style.AlignItems = core.Row, core.AlignCenter
	}
	return core.View{TestID: testID, Style: style, Children: children}
}

// formRow is an item as a FormSection's row: a FormRow, or for a Leading
// or a Stacked control the row padded as one.
func (s Settings) formRow(cx *core.Scope, item SettingsItem, testID string) core.Node {
	if item.Leading == nil && !item.Stacked {
		title, titleFunc := textPair(item.Title, item.TitleFunc)
		detail, detailFunc := textPair(item.Description, item.DescriptionFunc)
		return FormRow{Title: title, TitleFunc: titleFunc, Detail: detail, DetailFunc: detailFunc, Control: item.Control, TestID: testID}
	}
	row := s.row(cx, item, item.Stacked, testID).(core.View)
	m := formMeasuresOf(cx)
	row.Style.MinHeight, row.Style.Padding = core.Pt(m.height), core.Symmetric(8, m.pad)
	row.Style.JustifyContent = core.JustifyCenter
	return row
}

// SettingsDialog is Settings in a Dialog, hosted so: the surface
// holds nothing else, and Content builds the Settings, told when the width
// it is given is narrow.
type SettingsDialog struct {
	Open         func() bool
	OnOpenChange func(open bool, reason base.Reason)
	OnClose      func()
	Content      func(narrow func() bool) core.Node
	// Inset is Dialog's.
	Inset core.Points
	// Label names the dialog for assistive technology.
	Label     string
	LabelFunc func() string
	// Busy and TestIDFunc are the Dialog's.
	Busy       func() bool
	TestID     string
	TestIDFunc func() string
}

// Render implements core.Node.
func (d SettingsDialog) Render(cx *core.Scope) core.Node {
	env := cx.Env()
	width := func() core.Points {
		w := env.Window().Width
		return min(800, w*.88, max(0, w-2*dialogInset(cx, d.Inset)))
	}
	label, labelFunc := textPair(d.Label, d.LabelFunc)
	return Dialog{Open: d.Open, OnOpenChange: d.OnOpenChange, OnClose: d.OnClose, Inset: d.Inset, Bare: true, Label: label, LabelFunc: labelFunc, Busy: d.Busy, TestID: d.TestID, TestIDFunc: d.TestIDFunc,
		Children: []core.Node{core.View{StyleFunc: func() core.Style {
			return core.Style{Width: core.Pt(width()), Height: core.Pt(min(720, env.Window().Height*.85)), MinHeight: core.Pt(0), FlexShrink: core.Shrink(1)}
		}, Children: []core.Node{d.Content(func() bool { return width() < 680 })}}}}
}
