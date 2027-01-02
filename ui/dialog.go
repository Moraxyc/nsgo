package ui

import (
	"time"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/base/locales"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
)

// Dialog is a modal surface over a dimmed app, or a sheet from the bottom
// in the compact form (SetAdapt): a title, a description, the app's
// children and its Footer of actions. As a surface it pops in and fades out, centered
// across and above the middle, nearer to it the more of the window's
// height it takes. As a bottom sheet it lifts above Env.KeyboardHeight
// without duplicating the bottom safe area, constrains its height to the
// remaining space, and dismisses the keyboard when closing.
//
// Content taller than the room between the title and the footer scrolls
// there, with both of them in place, unless Bare or a Style that lays the
// surface out other than as a column leaves the layout to the app. A Scroll
// or List in it takes the room left and scrolls itself.
type Dialog struct {
	Open         func() bool
	OnOpenChange func(open bool, reason base.Reason)
	// OnClose follows it being gone, once its motion ended.
	OnClose func()
	// OnCancel hears each try to close it by Escape, back, the backdrop or a sheet's swipe, before OnOpenChange, and also while NoCloseOnEscape or NoCloseOnBackdropPress keeps it open: with those it can ask before closing, such as over unsaved changes.
	OnCancel func()
	// OnConfirm is the default action Return runs before it closes with ReasonSelect, as base.Dialog's.
	OnConfirm func()
	// NoAutoFocus opens it with no control focused, as base.Dialog's.
	NoAutoFocus     bool
	Title           string
	TitleFunc       func() string
	Description     string
	DescriptionFunc func() string
	// Leading and Trailing sit at the start and end of the title row, such as a sheet's Cancel and Done. While either is set, the title is centered between two sides of one width, where it wraps rather than run under them.
	Leading  []core.Node
	Trailing []core.Node
	// TitleStyle overrides the title's typography on every presentation.
	TitleStyle     core.Style
	TitleStyleFunc func() core.Style
	Children       []core.Node
	// Footer holds the actions, at the end of a row on desktops, the
	// last first in a stack across a sheet.
	Footer                 []core.Node
	NoCloseOnEscape        bool
	NoCloseOnBackdropPress bool
	// Inset is the least distance from the window's edges on desktops, 20
	// when 0; a title bar the app draws in takes it further. The strip of
	// that title bar keeps moving the window under the backdrop.
	Inset core.Points
	// Bare leaves out the surface's padding, gap and width, for content that fills it, sizes it and is clipped inside its rim to the corners Style and StyleFunc give it.
	Bare bool
	// NoGrabber hides the touch sheet's grabber, which Bare leaves out too.
	NoGrabber bool
	// Detents are the heights the touch sheet rests at, as base.Sheet's;
	// none: as tall as its content. Detent controls the one it rests at,
	// DefaultDetent starts it uncontrolled, and OnDetentChange hears the
	// user move it. The centered dialog ignores them.
	Detents        []base.SheetDetent
	Detent         func() base.SheetDetent
	DefaultDetent  base.SheetDetent
	OnDetentChange func(base.SheetDetent)
	// ContentStyle and ContentStyleFunc override the touch sheet's padding and gap.
	ContentStyle     core.Style
	ContentStyleFunc func() core.Style
	// StartingStyle and EndingStyle override the touch sheet's entry and exit styles. Include a Transition for custom timing.
	StartingStyle core.Style
	EndingStyle   core.Style
	// Label names the dialog for assistive technology, Title when it and LabelFunc are not given, which reads Description after it. Role makes it an alert dialog, one asking for an answer, as a confirmation.
	Label     string
	LabelFunc func() string
	Role      core.Role
	// Busy says the dialog is still loading, for assistive technology, as while a request it confirmed runs.
	Busy   func() bool
	TestID string
	// TestIDFunc replaces TestID and follows the signals it reads.
	TestIDFunc func() string
	// BackdropStyle merges over the backdrop's default scrim on every presentation.
	BackdropStyle core.Style
	// BackdropStyleFunc merges over BackdropStyle and follows the signals it reads.
	BackdropStyleFunc func() core.Style
	// Style merges over the surface's.
	Style core.Style
	// StyleFunc merges over Style and follows the signals it reads.
	StyleFunc func() core.Style
}

// Render implements core.Node.
func (d Dialog) Render(cx *core.Scope) core.Node { return compactForms(cx, d.render) }

// render is the dialog in a small window's forms (Adapt.Compact) or not.
func (d Dialog) render(cx *core.Scope, compact bool) core.Node {
	label := d.Label
	labelFunc := d.LabelFunc
	if label == "" && labelFunc == nil {
		label = d.Title
		if d.TitleFunc != nil {
			labelFunc = d.TitleFunc
		}
	}
	// own is the app's style of what holds the content: the surface, or in a sheet the padded content inside it.
	own := d.Style
	if compact {
		own = d.ContentStyle
	}
	scrolls := !d.Bare && own.Display == 0 && own.Direction == 0 && !own.RowByDefault
	content, described := d.Children, false
	// undescribed says that DescriptionFunc gives nothing now, which then takes no room.
	var undescribed func() bool
	if d.DescriptionFunc != nil {
		undescribed = func() bool { return d.DescriptionFunc() == "" }
	}
	var body []core.Node
	if d.Title != "" || d.TitleFunc != nil || d.Description != "" || d.DescriptionFunc != nil {
		var head []core.Node
		if d.Title != "" || d.TitleFunc != nil {
			title := core.Text{Content: d.Title, ContentFunc: d.TitleFunc, Role: core.RoleHeader, Style: TypeTitle.Merge(core.Style{Color: core.ColorText}).Merge(d.TitleStyle), StyleFunc: d.TitleStyleFunc}
			if d.Leading != nil || d.Trailing != nil {
				// Two sides that grow alike keep the title in the middle; the title shrinks and wraps between them.
				side := func(id string, justify core.Justify, children []core.Node) core.Node {
					return core.View{TestID: id, Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, JustifyContent: justify, FlexGrow: 1, FlexBasis: core.Pt(0), MinWidth: core.AutoMinimum, Gap: 8}, Children: children}
				}
				title.Style = core.Style{FlexShrink: core.Shrink(1), TextAlign: core.TextAlignCenter}.Merge(title.Style)
				head = append(head, core.View{Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, MinHeight: core.Pt(32), Gap: 8}, Children: []core.Node{
					side("dialog-title-leading", core.JustifyStart, d.Leading), title, side("dialog-title-trailing", core.JustifyEnd, d.Trailing),
				}})
			} else {
				head = append(head, title)
			}
		}
		if d.Description != "" || d.DescriptionFunc != nil {
			description := core.Text{Content: d.Description, ContentFunc: d.DescriptionFunc, Style: TypeBody.Merge(core.Style{Color: core.ColorTextMuted}), StyleFunc: hiddenWhile(undescribed)}
			// A long message scrolls with the content, except on a surface that aligns its parts, where the title stays aligned with it.
			if scrolls && (own.AlignItems == 0 || own.AlignItems == core.AlignStretch) {
				content = append([]core.Node{description}, content...)
				described = true
			} else {
				head = append(head, description)
			}
		}
		if len(head) > 0 {
			box := core.View{Style: core.Style{Gap: dialogHeadGap}, Children: head}
			if d.Title == "" && d.TitleFunc == nil {
				box.StyleFunc = hiddenWhile(undescribed)
			}
			body = append(body, box)
		}
	}
	titled := len(body) > 0
	// hold adds the content to body, scrolling in style, that of what holds it, when it may.
	hold := func(style func() core.Style) {
		if !scrolls {
			body = append(body, content...)
		} else if len(content) > 0 {
			body = append(body, dialogContent{Titled: titled, Described: described, Undescribed: undescribed, Footed: len(d.Footer) > 0, Style: style, Children: content})
		}
	}
	if compact {
		grabber := !d.Bare && !d.NoGrabber
		hold(func() core.Style {
			style := sheetContentStyle(grabber).Merge(d.ContentStyle)
			if d.ContentStyleFunc != nil {
				style = style.Merge(d.ContentStyleFunc())
			}
			return style
		})
		if len(d.Footer) > 0 {
			body = append(body, core.View{Style: core.Style{Direction: core.ColumnReverse, Gap: 8, Margin: core.Edges{Top: 8}},
				Children: d.Footer})
		}
		children := body
		if !d.Bare {
			children = sheetContent(body, grabber, d.ContentStyle, d.ContentStyleFunc)
		}
		sheet := base.Sheet{Open: d.Open, OnOpenChange: d.OnOpenChange, OnClose: d.OnClose, OnCancel: d.OnCancel, OnConfirm: d.OnConfirm, NoAutoFocus: d.NoAutoFocus, NoCloseOnEscape: d.NoCloseOnEscape,
			Role:                   d.Role,
			NoCloseOnBackdropPress: d.NoCloseOnBackdropPress, CloseOnSwipe: !d.NoCloseOnBackdropPress, StartingStyle: d.StartingStyle, EndingStyle: d.EndingStyle,
			Detents: d.Detents, Detent: d.Detent, DefaultDetent: d.DefaultDetent, OnDetentChange: d.OnDetentChange,
			BackdropStyleFunc: func() core.Style { return d.backdropStyle(scrim) }, PopupStyleFunc: func() core.Style {
				panel := sheetPanel(cx, core.PlaceBottom)
				if len(d.Detents) > 0 {
					// Its detents size it, the largest up to the top safe area.
					panel.MaxHeight = core.Length{}
				}
				return d.surfaceStyle(panel)
			},
			Children: children, Label: label, LabelFunc: labelFunc, AccessibilityDescription: d.Description, AccessibilityDescriptionFunc: d.DescriptionFunc, Busy: d.Busy, TestID: d.TestID, TestIDFunc: d.TestIDFunc}
		if grabber {
			sheet.Grabber, sheet.GrabberLabelFunc = true, func() string { return locales.SheetGrabber(cx) }
			sheet.GrabberStyle = sheetGrabber.Merge(core.Style{Margin: core.Edges{Top: 8}})
		}
		return sheet
	}
	popup := core.Style{Width: core.Pt(440), Padding: core.All(20), Gap: 12, Transition: dialogPop}
	if d.Bare {
		// The surface clips its body inside its rim, as Overflow clips to the padding box, keeping its shadow outside.
		popup = core.Style{Transition: dialogPop, Overflow: core.Hidden}
	}
	hold(func() core.Style { return d.surfaceStyle(popup) })
	if len(d.Footer) > 0 {
		body = append(body, core.View{Style: core.Style{Direction: core.Row, Wrap: core.Wrap, JustifyContent: core.JustifyEnd,
			Gap: 8, Margin: core.Edges{Top: 8}}, Children: d.Footer})
	}
	// The spacers measure the spare height, from which the next layout parts it so that the fuller the window, the closer to the middle (dialogAbove).
	var above, below core.Points
	spare := core.NewSignal(cx, core.Points(0))
	spacer := func(height *core.Points, share func(float32) float32) core.View {
		return core.View{PointerEvents: core.PointerEventsNone, OnLayout: func(b core.Bounds) {
			*height = b.Size.Height
			// What is measured is on whole pixels, so moving the dialog can change the sum by one, and following that would move it back and forth without an end.
			if sum := above + below; max(sum-spare.GetUntracked(), spare.GetUntracked()-sum) > 1 {
				spare.Set(sum)
			}
		},
			StyleFunc: func() core.Style {
				part := dialogAbove(spare.Get(), cx.Env().Window().Height, dialogInset(cx, d.Inset))
				return core.Style{FlexGrow: share(part), MinHeight: core.Pt(0)}
			}}
	}
	return base.Dialog{Open: d.Open, OnOpenChange: d.OnOpenChange, OnClose: d.OnClose, OnCancel: d.OnCancel, OnConfirm: d.OnConfirm, NoAutoFocus: d.NoAutoFocus, Animation: core.ModalNone, NoCloseOnEscape: d.NoCloseOnEscape,
		Role: d.Role, Label: label, LabelFunc: labelFunc, AccessibilityDescription: d.Description, AccessibilityDescriptionFunc: d.DescriptionFunc,
		NoCloseOnBackdropPress: d.NoCloseOnBackdropPress, BackdropStyle: core.Style{Transition: dialogFade},
		BackdropStyleFunc:     func() core.Style { return d.backdropStyle(FinOf(cx).Scrim().Style()) },
		BackdropStartingStyle: core.Style{Opacity: core.Alpha(0)}, BackdropEndingStyle: core.Style{Opacity: core.Alpha(0)},
		PopupStyle: popup, StartingStyle: dialogStarting, EndingStyle: dialogEnding,
		PopupStyleFunc: func() core.Style {
			window, inset := cx.Env().Window(), dialogInset(cx, d.Inset)
			finish := FinOf(cx).Dialog()
			return d.surfaceStyle(finish.Over(dialogShape.Merge(core.Style{Background: Alpha(finish.Background, 0.96), Color: core.ColorText,
				MaxWidth: core.Pt(max(0, window.Width-2*inset)), MaxHeight: core.Pt(max(0, window.Height-2*inset)), FlexShrink: core.NoShrink})))
		},
		LayerStyle: core.Style{JustifyContent: core.JustifyStart}, Before: []core.Node{spacer(&above, func(f float32) float32 { return f })},
		After:    []core.Node{spacer(&below, func(f float32) float32 { return 1 - f }), dialogDragStrip(cx)},
		Children: body, Busy: d.Busy, TestID: d.TestID, TestIDFunc: d.TestIDFunc}
}

// backdropStyle applies the app's overrides inside the backdrop's style binding, shared by the centered dialog and the sheet.
func (d Dialog) backdropStyle(style core.Style) core.Style {
	style = style.Merge(d.BackdropStyle)
	if d.BackdropStyleFunc != nil {
		style = style.Merge(d.BackdropStyleFunc())
	}
	return style
}

// surfaceStyle applies the app's overrides inside the panel's style binding, shared by the centered dialog and the sheet.
func (d Dialog) surfaceStyle(style core.Style) core.Style {
	style = style.Merge(d.Style)
	if d.StyleFunc != nil {
		style = style.Merge(d.StyleFunc())
	}
	return style
}

// dialogHeadGap is the room between a dialog's title and its description.
const dialogHeadGap core.Points = 4

// dialogContent is what a dialog holds between its title and its footer, scrolling once it is taller than the room left there. Laid out in Style, the style of the box around them, its children stand where they would in that box, and the scroll view reaches over the padding and gaps around them, so its bar is at the surface's edge and nothing a child draws around itself, such as a focus ring, is cut off.
type dialogContent struct {
	// Titled and Footed say what stands over and under it, and Described that its first child is the description, closer to the title.
	Titled, Described, Footed bool
	// Undescribed, when set, says that the description is empty now and hidden.
	Undescribed func() bool
	Style       func() core.Style
	Children    []core.Node
}

// hiddenWhile is a StyleFunc that takes a view out of the layout while empty holds, nil without empty.
func hiddenWhile(empty func() bool) func() core.Style {
	if empty == nil {
		return nil
	}
	return func() core.Style {
		if empty() {
			return core.Style{Display: core.DisplayNone}
		}
		return core.Style{}
	}
}

// Render implements core.Node.
func (c dialogContent) Render(*core.Scope) core.Node {
	// around is the room the scroll view reaches over, up to the title and the footer or the surface's rim, and the gap between the children.
	around := func() (room core.Edges, gap core.Points) {
		s := c.Style()
		room, gap = s.Padding, s.Gap
		if s.RowGap != 0 {
			gap = s.RowGap
		}
		if c.Titled {
			room.Top = gap
		}
		if c.Footed {
			room.Bottom = gap
		}
		return room, gap
	}
	// Children that show nothing leave no gap of their own under the title: an empty view stands at each end, the gap between them the one under the title, and the last holds the room under the children in place of padding, taking back the gap over it.
	changes := c.Described && c.Undescribed != nil
	ends := c.Titled && (!c.Described || changes)
	children := c.Children
	if ends {
		first := core.View{}
		if changes {
			// Over a description it would push that one off the title.
			first.StyleFunc = hiddenWhile(func() bool { return !c.Undescribed() })
		}
		children = append(append([]core.Node{first}, children...), core.View{StyleFunc: func() core.Style {
			room, gap := around()
			return core.Style{Height: core.Pt(room.Bottom), Margin: core.Edges{Top: -gap}}
		}})
	}
	return core.Scroll{FlexContent: true, Children: children, StyleFunc: func() core.Style {
		room, gap := around()
		pad := room
		switch {
		case ends:
			pad.Top, pad.Bottom = 0, 0
			if changes && !c.Undescribed() {
				pad.Top = dialogHeadGap
			}
		case c.Titled:
			pad.Top = dialogHeadGap
		}
		return core.Style{AlignSelf: core.AlignStretch, AlignItems: c.Style().AlignItems, Gap: gap, Padding: pad,
			Margin: core.Edges{Top: -room.Top, Right: -room.Right, Bottom: -room.Bottom, Left: -room.Left}}
	}}
}

// RadiusDialog rounds a dialog on desktops.
const RadiusDialog core.Points = 16

// dialogShape is a desktop dialog's corners and rim, before the app's Style.
var dialogShape = core.Style{CornerRadius: RadiusDialog, BorderCurve: core.BorderCurveContinuous, BorderWidth: 1}

// A dialog's layers move so: the dim fades, and the surface pops
// in and fades out where it is. Under reduced motion they come and go at
// once.
var (
	dialogFade = core.Transition{Duration: 180 * time.Millisecond, Easing: core.EaseOut, Properties: core.TransitionOpacity}
	dialogPop  = core.Transition{Duration: 180 * time.Millisecond, Easing: core.EaseOut,
		Properties: core.TransitionOpacity | core.TransitionTransform}
	dialogStarting = core.Style{Opacity: core.Alpha(0), Transform: core.Transform{Scale: 0.96, TranslateY: 8}}
	dialogEnding   = core.Style{Opacity: core.Alpha(0), Transform: core.Transform{Scale: 0.98}}
)

// dialogAbove is the part of the spare height above a dialog in a window
// of height window: a third while the dialog is small against the most it
// may take within inset, rising to a half, centering it, as it fills that.
func dialogAbove(spare, window, inset core.Points) float32 {
	room := window - 2*inset
	if room <= 0 {
		return 0.5
	}
	fill := min(max(1-float32((spare-2*inset)/room), 0), 1)
	return 1.0/3 + fill/6
}

// dialogInset is how far a dialog stays from the window's edges: inset, 20
// when 0, at least the title bar the app draws in.
func dialogInset(cx *core.Scope, inset core.Points) core.Points {
	if inset <= 0 {
		inset = 20
	}
	return max(inset, desktop.TitleBar(cx).Top)
}

// dialogDragStrip keeps the title bar the app draws in moving the window
// under a dialog's backdrop.
func dialogDragStrip(cx *core.Scope) core.Node {
	return core.View{Desktop: core.DesktopViewProps{WindowDrag: core.WindowDragOn}, StyleFunc: func() core.Style {
		return core.Style{Position: core.Absolute, Top: core.Pt(0), Left: core.Pt(0), Right: core.Pt(0), Height: core.Pt(desktop.TitleBar(cx).Top)}
	}}
}
