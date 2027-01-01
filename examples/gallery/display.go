package main

import (
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"

	"github.com/nsgo-dev/nsgo/examples/gallery/locales"
	"github.com/nsgo-dev/nsgo/ui"
)

// What shows things: each ui form under its base form, with their props to
// set.

// demoPeople are the avatars' names.
var demoPeople = []string{"Ada Lovelace", "Grace Hopper", "Alan Turing", "Katherine Johnson", "Linus Pauling", "Edsger Dijkstra"}

// badgeVariants are the badge's looks, each labeled by its name.
var badgeVariants = options([]ui.BadgeVariant{ui.BadgeNeutral, ui.BadgeAccent, ui.BadgeSuccess, ui.BadgeWarn, ui.BadgeDanger},
	"Neutral", "Accent", "Success", "Warn", "Danger")

func badgeCard(cx *core.Scope) core.Node {
	return Playground{Title: "Badge", UIOnly: true, Stage: func() core.Node {
		var badges []core.Node
		for _, v := range badgeVariants {
			badges = append(badges, ui.Badge{Text: v.Label, Variant: v.Value})
		}
		return stageRow(badges...)
	}}
}

func avatarCard(cx *core.Scope) core.Node {
	size := core.NewSignal(cx, 48.0)
	status := core.NewSignal(cx, ui.AvatarOnline)
	picture := core.NewSignal(cx, false)
	return Playground{Title: "Avatar", Base: baseAvatarForm(cx, picture), Stage: func() core.Node {
		a := ui.Avatar{Name: demoPeople[0], Size: core.Points(size.Get()), Status: status.Get()}
		if picture.Get() {
			a.Image = core.ImageSource{Data: logoPNG}
		}
		return a
	}, BaseKnobs: []core.Node{boolKnob("Src", picture)}, Knobs: []core.Node{
		numberKnob("Size", size, 24, 80, 4),
		choiceKnob("Status", status, options([]ui.AvatarStatus{ui.AvatarNoStatus, ui.AvatarOnline, ui.AvatarOffline}, "None", "Online", "Offline")...),
	}}
}

func avatarGroupCard(cx *core.Scope) core.Node {
	tr := locales.For(cx)
	limit, size := core.NewSignal(cx, 4.0), core.NewSignal(cx, 36.0)
	var members []ui.AvatarGroupMember
	for _, name := range demoPeople {
		members = append(members, ui.AvatarGroupMember{Name: name})
	}
	return Playground{Title: "AvatarGroup", Base: baseAvatarGroupForm(cx, limit), Stage: func() core.Node {
		return ui.AvatarGroup{Members: members, Max: int(limit.Get()), Size: core.Points(size.Get()), Label: tr.ControlsMembers(),
			MoreLabel: func(n int) string { return fmt.Sprintf("+%d", n) }}
	}, BaseKnobs: []core.Node{numberKnob("Limit", limit, 1, 6, 1)}, Knobs: []core.Node{numberKnob("Size", size, 24, 56, 4)}}
}

// demoImage is the gallery's icon, as a picture to show.
func demoImage() core.ImageSource {
	return core.ImageSource{Data: logoPNG, Size: core.Size{Width: 512, Height: 512}}
}

func imagePlayground(cx *core.Scope) core.Node {
	tr := locales.For(cx)
	mode := core.NewSignal(cx, core.Cover)
	ratio := core.NewSignal(cx, 1.5)
	return Playground{Title: "Image", UIOnly: true, Fill: true, Stage: func() core.Node {
		return ui.Image{Source: demoImage(), Label: tr.DemoImage(), ResizeMode: mode.Get(), AspectRatio: float32(ratio.Get())}
	}, Knobs: []core.Node{
		choiceKnob("ResizeMode", mode, options([]core.ResizeMode{core.Cover, core.Contain, core.Center}, "Cover", "Contain", "Center")...),
		numberKnob("AspectRatio", ratio, 1, 3, 0.25),
	}}
}

// swatch is a slide or a side of a comparison: a tinted tile around text.
func swatch(cx *core.Scope, t Tone, text string) core.Node {
	return core.View{
		Style:     core.Style{FlexGrow: 1, MinHeight: core.Pt(120), AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, CornerRadius: ui.RadiusInset},
		StyleFunc: func() core.Style { return core.Style{Background: t.Tint(cx)} },
		Children: []core.Node{
			core.Text{Content: text, Style: core.Style{FontSize: 15, FontWeight: core.FontWeightSemibold, Color: t.Role()}},
		},
	}
}

func imageCompareCard(cx *core.Scope) core.Node {
	tr := locales.For(cx)
	position := core.NewSignal(cx, 50.0)
	vertical := core.NewSignal(cx, false)
	return Playground{Title: "ImageCompare", UIOnly: true, Fill: true, Stage: func() core.Node {
		return ui.ImageCompare{Before: swatch(cx, ToneInfo, tr.KitBefore()), After: swatch(cx, ToneAccent, tr.KitAfter()), Vertical: vertical.Get(),
			Position: func() float32 { return float32(position.Get()) }, OnChange: func(p float32) { position.Set(float64(p)) },
			BeforeLabel: tr.KitBefore(), AfterLabel: tr.KitAfter(), Label: tr.DemoImage(), AspectRatio: 2}
	}, Knobs: []core.Node{numberKnob("Position", position, 0, 100, 1), boolKnob("Vertical", vertical)}}
}

func carouselCard(cx *core.Scope) core.Node {
	tr := locales.For(cx)
	index := core.NewSignal(cx, 0)
	width, count := core.NewSignal(cx, 220.0), core.NewSignal(cx, 5.0)
	looping := core.NewSignal(cx, false)
	return Playground{Title: "Carousel", Fill: true, Base: baseCarouselForm(cx, count, looping), Stage: func() core.Node {
		return ui.Carousel{Count: int(count.Get()), SlideWidth: core.Points(width.Get()), Looping: looping.Get(), Index: index.Get, Label: tr.DemoImage(),
			OnChange: index.Set,
			Slide: func(cx *core.Scope, i int) core.Node {
				return swatch(cx, tileTones[i%len(tileTones)], itoa(i+1))
			},
			SlideLabel:    func(i, n int) string { return fmt.Sprintf("%d / %d", i+1, n) },
			PreviousLabel: tr.LibBack(), NextLabel: tr.LibNext()}
	}, BaseKnobs: []core.Node{numberKnob("Count", count, 2, 8, 1), boolKnob("Looping", looping)}, Knobs: []core.Node{numberKnob("SlideWidth", width, 120, 320, 20)}}
}

func listCard(cx *core.Scope) core.Node {
	last := core.NewSignal(cx, "")
	tr := locales.For(cx)
	multiple := core.NewSignal(cx, false)
	return Playground{Title: "List", Event: last.Get, Fill: true, Base: baseListForm(cx, last), Stage: func() core.Node {
		many := multiple.Get()
		return core.Func(func(cx *core.Scope) core.Node {
			selection := ui.NewSelection(cx, many)
			return ui.List{Label: tr.ControlsMembers(), Selection: selection,
				Count: func() int { return len(demoPeople) }, Key: func(i int) any { return demoPeople[i] },
				RowLabel:   func(i int) string { return demoPeople[i] },
				OnActivate: func(i int) { last.Set("List: " + demoPeople[i]) },
				Row: func(cx *core.Scope, row core.ListRow) core.Node {
					return core.HStack(
						core.Style{Gap: 8},
						ui.Avatar{Name: demoPeople[core.Untracked(cx, row.Index)], Size: 22},
						core.Text{ContentFunc: func() string { return demoPeople[row.Index()] }, Style: core.Style{FontSize: 13, Color: core.ColorText}},
					)
				},
				Style: core.Style{Height: core.Pt(180)}}
		})
	}, Knobs: []core.Node{boolKnob("Multiple", multiple)}}
}

// listRowPlayground shows compact two-line rows with aligned leading and
// subtitle icons, trailing text and a dimmed state.
func listRowPlayground(cx *core.Scope) core.Node {
	selected := core.NewSignal(cx, 0)
	dimmed := core.NewSignal(cx, false)
	rows := []struct {
		title, sub, time, status string
		icon, subIcon            func() *core.SVG
	}{
		{demoPeople[0], "nsgo-dev/nsgo", "2m", "Open", lucide.Folder, lucide.GitBranch},
		{demoPeople[1], "nsgo-dev/docs", "14m", "Review", lucide.File, lucide.GitBranch},
		{demoPeople[2], "nsgo-dev/gallery", "1h", "Done", lucide.Check, lucide.GitBranch},
	}
	return Playground{Title: "ListRow", UIOnly: true, Stage: func() core.Node {
		nodes := make([]core.Node, len(rows))
		for i, r := range rows {
			idx := i
			nodes[i] = ui.ListRow{
				Icon:             r.icon,
				Title:            r.title,
				Trailing:         core.Text{Content: r.time, Style: core.Style{FontSize: 11, Color: core.ColorTextMuted}},
				SubtitleIcon:     r.subIcon,
				Subtitle:         r.sub,
				SubtitleTrailing: core.Text{Content: r.status, Style: core.Style{FontSize: 11, Color: core.ColorTextMuted}},
				Selected:         func() bool { return selected.Get() == idx },
				Dimmed:           func() bool { return dimmed.Get() || idx == 2 },
				OnPress:          func() { selected.Set(idx) },
			}
		}
		return core.VStack(core.Style{Width: core.Pt(280), Gap: 2}, nodes...)
	}, Knobs: []core.Node{boolKnob("Dimmed", dimmed)}}
}

// masonryPlayground lays cards of people's notes, of as many lines as
// each name has letters past ten, out in columns.
func masonryPlayground(cx *core.Scope) core.Node {
	width, gap := core.NewSignal(cx, 160.0), core.NewSignal(cx, 12.0)
	card := func(name string) core.Node {
		return core.VStack(
			core.Style{Gap: 10, Padding: core.All(12), CornerRadius: ui.RadiusControl, BorderCurve: core.BorderCurveContinuous, BorderWidth: 1, BorderColor: ui.ColorLine},
			core.HStack(
				core.Style{Gap: 8},
				ui.Avatar{Name: name, Size: 22},
				core.Text{Content: name, Style: core.Style{FontSize: 13, FontWeight: core.FontWeightMedium, Color: core.ColorText}},
			),
			ui.Skeleton{Lines: 1 + len(name)%4},
		)
	}
	return Playground{Title: "Masonry", UIOnly: true, Fill: true, Stage: func() core.Node {
		return ui.Masonry{MinColumnWidth: core.Points(width.Get()), Gap: core.Points(gap.Get()),
			Count: func() int { return len(demoPeople) }, Key: func(i int) any { return demoPeople[i] },
			Item:  func(cx *core.Scope, index func() int) core.Node { return card(demoPeople[core.Untracked(cx, index)]) },
			Style: core.Style{Height: core.Pt(260)}}
	}, Knobs: []core.Node{numberKnob("MinColumnWidth", width, 100, 300, 10), numberKnob("Gap", gap, 0, 24, 2)}}
}

func swipeActionsCard(cx *core.Scope) core.Node {
	last := core.NewSignal(cx, "")
	tr := locales.For(cx)
	items := core.NewSignalFunc(cx, slices.Clone(demoPeople[:4]), slices.Equal)
	group := ui.NewSwipeActionsGroup()
	return Playground{Title: "SwipeActions", Event: last.Get, Fill: true, Base: baseSwipeActionsForm(cx, last), Stage: func() core.Node {
		return core.VStack(
			core.Style{Gap: 8},
			core.List{
				Style:         core.Style{Height: core.Pt(184)},
				EstimatedSize: 44,
				Gap:           4,
				Count:         func() int { return len(items.Get()) },
				Key:           func(i int) any { return items.Get()[i] },
				Row: func(cx *core.Scope, row core.ListRow) core.Node {
					name := func() string {
						list := items.Get()
						if i := row.Index(); i >= 0 && i < len(list) {
							return list[i]
						}
						return ""
					}
					return ui.SwipeActions{
						Group:    group,
						ResetKey: func() any { return name() },
						Style:    core.Style{CornerRadius: ui.RadiusControl},
						LeadingFunc: func() []ui.SwipeAction {
							cur := name()
							if cur == "" {
								return nil
							}
							return []ui.SwipeAction{{
								Label:   tr.MenusArchive(),
								Icon:    lucide.Archive,
								Variant: ui.SwipeActionSuccess,
								OnPress: func() { last.Set(tr.MenusArchive() + ": " + cur) },
							}}
						},
						TrailingFunc: func() []ui.SwipeAction {
							cur := name()
							if cur == "" {
								return nil
							}
							return []ui.SwipeAction{{
								Label:   tr.MenusDelete(),
								Icon:    lucide.Trash,
								Variant: ui.SwipeActionDanger,
								OnPress: func() {
									last.Set(tr.MenusDelete() + ": " + cur)
									items.Update(func(list []string) []string {
										return slices.DeleteFunc(slices.Clone(list), func(s string) bool { return s == cur })
									})
								},
							}}
						},
						Child: core.HStack(
							core.Style{Height: core.Pt(44), Padding: core.Symmetric(0, 12), Gap: 8},
							core.Text{ContentFunc: name, Style: core.Style{FontSize: 13, Color: core.ColorText}},
						),
					}
				},
			},
			core.Show{
				When: func() bool { return len(items.Get()) < 4 },
				Then: func(*core.Scope) core.Node {
					return ui.Button{Text: tr.SystemRestore(), Variant: ui.ButtonSecondary, Size: ui.SizeSmall,
						OnPress: func() { items.Set(slices.Clone(demoPeople[:4])) }}
				},
			},
		)
	}}
}

// fileTree is the Tree card's project.
var fileTree = map[any][]any{"source": {"source/app", "source/lib"}, "source/app": {"main.go", "view.go"}, "source/lib": {"store.go"}, "docs": {"guide.md"}}

func treeCard(cx *core.Scope) core.Node {
	last := core.NewSignal(cx, "")
	tr := locales.For(cx)
	open := core.NewSignalFunc(cx, []string{"source"}, slices.Equal)
	selection := ui.NewSelection(cx, false)
	return Playground{Title: "Tree", Event: last.Get, Fill: true, Base: baseTreeForm(cx, last), Stage: func() core.Node {
		return ui.Tree{Label: tr.LibFiles(), Selection: selection, ToggleLabel: tr.KitExpand(),
			Roots: func() []any { return []any{"source", "docs", "README.md"} }, Children: func(k any) []any { return fileTree[k] },
			Expanded: func(k any) bool { return slices.Contains(open.Get(), k.(string)) },
			OnExpand: func(k any, on bool) {
				next := slices.DeleteFunc(slices.Clone(open.GetUntracked()), func(s string) bool { return s == k })
				if on {
					next = append(next, k.(string))
				}
				open.Set(next)
			},
			OnActivate: func(k any) { last.Set(fmt.Sprintf("Tree: %v", k)) },
			RowLabel:   func(k any) string { return k.(string) },
			Row: func(cx *core.Scope, item ui.TreeItem) core.Node {
				return core.HStack(
					core.Style{Gap: 6},
					core.Icon{SVGFunc: func() *core.SVG {
						if item.Branch() {
							return lucide.Folder()
						}
						return lucide.File()
					}, Style: core.Style{Width: core.Pt(14), Height: core.Pt(14), Color: core.ColorTextMuted}},
					core.Text{ContentFunc: func() string { return fmt.Sprint(item.Key()) }, Style: core.Style{FontSize: 13, Color: core.ColorText}},
				)
			},
			Style: core.Style{Height: core.Pt(220)}}
	}}
}

// formFieldCard is ui.FormField: rows of a FormSection that edit text.
func formFieldCard(cx *core.Scope) core.Node {
	tr := locales.For(cx)
	name, email, password := core.NewSignal(cx, ""), core.NewSignal(cx, ""), core.NewSignal(cx, "")
	return Playground{Title: "FormField", Adapt: adaptTouch, UIOnly: true, Stage: func() core.Node {
		return ui.FormSection{Style: core.Style{Width: core.Pt(320)}, Children: []core.Node{
			ui.FormField{TestID: "form-field-name", Title: tr.FormName(), Input: base.Input{Value: name.Get, OnChange: name.Set, Placeholder: "Ada Lovelace"}},
			ui.FormField{Title: tr.FormEMail(), Input: base.Input{Value: email.Get, OnChange: email.Set, KeyboardType: core.KeyboardEmail,
				AutoCapitalize: core.AutoCapitalizeNone, Placeholder: "ada@example.com"}},
			ui.FormField{Title: tr.FormPassword(), Input: base.Input{Value: password.Get, OnChange: password.Set, Masked: true, Placeholder: tr.FormAtLeast8Characters()}},
		}}
	}}
}

func formSectionCard(cx *core.Scope) core.Node {
	tr := locales.For(cx)
	last := core.NewSignal(cx, "")
	name, notify, theme := core.NewSignal(cx, ""), core.NewSignal(cx, true), core.NewSignal(cx, core.AppearanceSystem)
	return Playground{Title: "FormSection", Adapt: adaptTouch | adaptSystem, UIOnly: true, Event: last.Get, Stage: func() core.Node {
		return ui.FormSection{Title: tr.FormAccount(), Footer: tr.FormSectionFooter(), Style: core.Style{Width: core.Pt(320)}, Children: []core.Node{
			ui.FormField{Title: tr.FormName(), Input: base.Input{Value: name.Get, OnChange: name.Set, Placeholder: tr.FormEnterYourName()}},
			ui.FormRow{Icon: lucide.Bell, Symbol: "bell.fill", TileColor: core.ColorDanger, Title: tr.FormNotifications(),
				Control: ui.Switch{Label: tr.FormNotifications(), Checked: notify.Get, OnChange: notify.Set}},
			ui.FormRow{Icon: lucide.Palette, Symbol: "circle.lefthalf.filled", Title: tr.Theme(),
				Control: ui.Select[core.Appearance]{Label: tr.Theme(), Value: theme.Get, OnChange: theme.Set, Style: core.Style{Width: core.Pt(140)},
					Options: options([]core.Appearance{core.AppearanceSystem, core.AppearanceLight, core.AppearanceDark}, tr.ThemeSystem(), tr.ThemeLight(), tr.ThemeDark())}},
			ui.FormRow{Icon: lucide.Globe, Symbol: "globe", Title: tr.FormWebsite(), Value: func() string { return "nsgo.dev" }, ValueStyle: core.Style{Color: core.ColorAccent},
				Accessory: ui.FormRowAccessoryExternal, OnPress: func() { last.Set("FormRow: " + tr.FormWebsite()) }},
			ui.FormRow{Title: tr.FormSignOut(), Variant: ui.FormRowDanger, OnPress: func() { last.Set("FormRow: " + tr.FormSignOut()) }},
		}}
	}}
}

// formListCard is ui.FormList: a page of sections that scrolls, iOS's own table with System on, whose people come 40 at a time and can be archived and deleted by a swipe or a menu.
func formListCard(cx *core.Scope) core.Node {
	tr := locales.For(cx)
	last := core.NewSignal(cx, "")
	notify, theme := core.NewSignal(cx, true), core.NewSignal(cx, core.AppearanceSystem)
	const page = 40
	count, loading := core.NewSignal(cx, page), core.NewSignal(cx, false)
	gone := core.NewSignalFunc(cx, map[int]bool{}, nil)
	people := func() []int {
		var out []int
		for i := range count.Get() {
			if !gone.Get()[i] {
				out = append(out, i)
			}
		}
		return out
	}
	choice := func(a core.Appearance, title string) core.Node {
		return ui.FormRow{Title: title, Role: core.RoleRadio, Accessory: ui.FormRowAccessoryCheck, Checked: func() bool { return theme.Get() == a }, OnPress: func() { theme.Set(a) }}
	}
	return Playground{Title: "FormList", Adapt: adaptTouch | adaptSystem, UIOnly: true, Fill: true, Event: last.Get, Stage: func() core.Node {
		return ui.FormList{Label: "FormList", Style: core.Style{Height: core.Pt(420)}, LoadingMore: loading.Get,
			OnLoadMore: func() {
				if count.Get() >= 10*page {
					return
				}
				loading.Set(true)
				cx.AfterFunc(600*time.Millisecond, func() { count.Set(count.Get() + page); loading.Set(false) })
			},
			Children: []core.Node{
				ui.FormSection{Title: tr.FormAccount(), Footer: tr.FormSectionFooter(), Children: []core.Node{
					ui.FormRow{Icon: lucide.Bell, Symbol: "bell.fill", TileColor: core.ColorDanger, Title: tr.FormNotifications(),
						Control: ui.Switch{Label: tr.FormNotifications(), Checked: notify.Get, OnChange: notify.Set}},
					ui.FormRow{Icon: lucide.Globe, Symbol: "globe", Title: tr.FormWebsite(), Value: func() string { return "nsgo.dev" },
						Accessory: ui.FormRowAccessoryExternal, OnPress: func() { last.Set("FormRow: " + tr.FormWebsite()) }},
				}},
				ui.FormSection{Title: tr.Theme(), Children: []core.Node{choice(core.AppearanceSystem, tr.ThemeSystem()), choice(core.AppearanceLight, tr.ThemeLight()), choice(core.AppearanceDark, tr.ThemeDark())}},
				ui.FormSection{Children: []core.Node{core.Each(people, func(i int) int { return i }, func(_ *core.Scope, item func() int, _ func() int) core.Node {
					i := item()
					name := demoPeople[i%len(demoPeople)]
					say := func(what string) func() { return func() { last.Set(what + ": " + name) } }
					remove := func() {
						next := maps.Clone(gone.Get())
						next[i] = true
						gone.Set(next)
						last.Set(tr.MenusDelete() + ": " + name)
					}
					return ui.FormRow{Icon: lucide.CircleUser, Symbol: "person.crop.circle", IconVariant: ui.FormRowIconPlain, Title: name, Detail: tr.ListsItem(i + 1), OnPress: say("FormRow"),
						Menu: []core.Node{
							ui.MenuItem{Text: tr.MenusArchive(), Icon: lucide.Archive, Symbol: "archivebox", OnSelect: say(tr.MenusArchive())},
							ui.MenuItem{Text: tr.MenusDelete(), Icon: lucide.Trash, Symbol: "trash", Variant: ui.MenuItemDanger, OnSelect: remove},
						},
						SwipeLeading:  []ui.SwipeAction{{Name: "archive", Label: tr.MenusArchive(), Icon: lucide.Archive, Symbol: "archivebox", Variant: ui.SwipeActionSuccess, OnPress: say(tr.MenusArchive())}},
						SwipeTrailing: []ui.SwipeAction{{Name: "delete", Label: tr.MenusDelete(), Icon: lucide.Trash, Symbol: "trash", Variant: ui.SwipeActionDanger, OnPress: remove}},
					}
				})}},
			}}
	}}
}
