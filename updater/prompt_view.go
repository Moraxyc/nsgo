//go:build !nsgo_steam

package updater

import (
	"strconv"
	"strings"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/updater/locales"
)

// promptKind is the view the update window shows.
type promptKind uint8

const (
	promptChecking promptKind = iota
	promptUpToDate
	promptUnavailable
	promptError
	promptAvailable
	promptDownloading
	promptInstalling
	promptReady
	promptInstallError
)

// promptView is what one state of the update window says.
type promptView struct {
	kind    promptKind
	heading string
	message string
	detail  string
	notes   string
	// version is the release offered, for Skip This Version.
	version string
	// installable says the offer downloads and installs a package; its
	// primary button reads Install Update instead of Update, which opens
	// the release's page.
	installable bool
	canSkip     bool
	// canAutoDownload shows the automatic downloads checkbox.
	canAutoDownload bool
}

// The window's sizes in points, matching MyGo's update window: a status
// view is 480 wide and a release view with notes 620 by 440. Errors with a
// detail line get room for it.
const (
	statusWidth   core.Points = 480
	statusHeight  core.Points = 164
	errorHeight   core.Points = 196
	releaseWidth  core.Points = 620
	releaseHeight core.Points = 440
)

// promptSize is the content size w and h of the window showing v.
func promptSize(v promptView) (w, h core.Points) {
	switch {
	case v.kind == promptAvailable && v.notes != "":
		return releaseWidth, releaseHeight
	case v.kind == promptError && v.detail != "":
		return statusWidth, errorHeight
	default:
		return statusWidth, statusHeight
	}
}

func checkingView(msgs locales.Messages) promptView {
	return promptView{kind: promptChecking, heading: msgs.Checking()}
}

func upToDateView(msgs locales.Messages, u Update) promptView {
	return promptView{kind: promptUpToDate, heading: msgs.UpToDate(), message: msgs.UpToDateMessage(u.App, u.Current)}
}

func unavailableView(msgs locales.Messages, message string) promptView {
	return promptView{kind: promptUnavailable, heading: msgs.Unavailable(), message: message}
}

func errorView(msgs locales.Messages, err error) promptView {
	detail := ""
	if err != nil {
		detail = err.Error()
	}
	return promptView{kind: promptError, heading: msgs.UpdateError(), message: msgs.UpdateErrorMessage(), detail: detail}
}

func downloadingView(msgs locales.Messages) promptView {
	return promptView{kind: promptDownloading, heading: msgs.Downloading()}
}

func installingView(msgs locales.Messages) promptView {
	return promptView{kind: promptInstalling, heading: msgs.Installing()}
}

func readyView(msgs locales.Messages, u Update) promptView {
	message := msgs.UpdateReadyMessage(u.App)
	if u.Version != "" && u.Version != u.Current {
		message = msgs.ReadyMessage(u.App, u.Version)
	}
	return promptView{kind: promptReady, heading: msgs.Ready(), message: message}
}

func installErrorView(msgs locales.Messages, u Update) promptView {
	return promptView{kind: promptInstallError, heading: msgs.InstallError(), message: msgs.InstallErrorMessage(u.App, u.Version)}
}

// offerView is the window offering u, with the Markdown notes already
// joined: a release view when they exist, else a status view.
func offerView(cx *core.Scope, msgs locales.Messages, u Update, notes string) promptView {
	if u.Restart {
		return readyView(msgs, u)
	}
	return promptView{
		kind:            promptAvailable,
		heading:         msgs.UpdateAvailable(u.App),
		message:         msgs.UpdateAvailableMessage(u.App, u.Version, u.Current),
		notes:           notes,
		version:         u.Version,
		installable:     u.Size > 0,
		canSkip:         u.Version != "",
		canAutoDownload: showAutomaticDownloads(cx, u),
	}
}

// showAutomaticDownloads reports whether the offered update shows the
// automatic downloads checkbox: only a package this copy installs itself,
// whose preference SetAutomaticDownloads saves, shows it, and only while it
// checks in the background, as only such a check downloads by itself.
func showAutomaticDownloads(cx *core.Scope, u Update) bool {
	if u.Size <= 0 {
		return false
	}
	s := core.UpdaterStatus(cx)
	return s.Managed == core.UpdaterSelf && s.AutomaticChecks && !s.NativePreferences && installs(cx)
}

// render builds the update window's content once; layout follows the
// current view inside it.
func (p *prompt) render(cx *core.Scope) core.Node {
	root := core.Style{
		Direction:  core.Column,
		Width:      core.Pct(100),
		Height:     core.Pct(100),
		FlexGrow:   1,
		Padding:    core.Edges{Top: 18, Right: 20, Bottom: 20, Left: 20},
		Gap:        12,
		Background: core.ColorBackground,
	}
	return core.View{
		TestID: "updater.window",
		Style:  root,
		Children: []core.Node{
			core.Dynamic(func(cx *core.Scope) core.Node { return p.layout(cx) }),
		},
	}
}

func (p *prompt) layout(cx *core.Scope) core.Node {
	v := p.view.Get()
	release := v.kind == promptAvailable && v.notes != ""
	top := core.Style{
		Direction:  core.Row,
		FlexGrow:   1,
		FlexShrink: core.Shrink(1),
		MinHeight:  core.Pt(0),
		Gap:        18,
		AlignItems: core.AlignStart,
	}
	if release {
		top.AlignItems = core.AlignStretch
	}
	row := core.View{Style: top, Children: []core.Node{p.iconTile(), p.body(cx, v)}}
	footer := p.footer(v)
	return core.View{
		Style:    core.Style{Direction: core.Column, FlexGrow: 1, FlexShrink: core.Shrink(1), MinHeight: core.Pt(0), Gap: 12},
		Children: []core.Node{row, footer},
	}
}

// promptIcon says what stands at the window's start.
type promptIcon uint8

const (
	// iconPending leaves its place empty until the app's icon is read, so that the letter does not flash before it.
	iconPending promptIcon = iota
	iconPackaged
	// iconLetter is for an app without an icon, or with one that does not decode.
	iconLetter
)

const iconSize = 64

// iconTile is the app's packaged icon, or an accent tile with the first letter of the app's name.
func (p *prompt) iconTile() core.Node {
	return core.Dynamic(func(*core.Scope) core.Node {
		tile := core.View{
			TestID: "updater.icon",
			Style: core.Style{
				Width:          core.Pt(iconSize),
				Height:         core.Pt(iconSize),
				FlexShrink:     core.NoShrink,
				AlignItems:     core.AlignCenter,
				JustifyContent: core.JustifyCenter,
			},
		}
		switch p.icon.Get() {
		case iconPackaged:
			tile.Children = []core.Node{p.iconImage()}
		case iconLetter:
			tile.Style.CornerRadius, tile.Style.Background = 14, core.ColorAccent
			tile.Children = []core.Node{core.Text{
				Content: appInitial(),
				Style:   core.Style{FontSize: 30, LineHeight: 34, FontWeight: core.FontWeightSemibold, Color: core.ColorAccentText},
			}}
		}
		return tile
	})
}

// appInitial is the first character of the app's name, upper-cased.
func appInitial() string {
	name := strings.TrimSpace(core.App().Name)
	for _, r := range name {
		return strings.ToUpper(string(r))
	}
	return "?"
}

func (p *prompt) body(cx *core.Scope, v promptView) core.Node {
	s := core.Style{
		Direction:  core.Column,
		FlexGrow:   1,
		FlexShrink: core.Shrink(1),
		MinWidth:   core.Pt(0),
		MinHeight:  core.Pt(0),
		Gap:        4,
	}
	children := []core.Node{
		core.Text{
			TestID:  "updater.title",
			Content: v.heading,
			Style:   promptTypeTitle.Merge(core.Style{Color: core.ColorText}),
		},
	}
	if v.message != "" {
		children = append(children, core.Text{
			TestID:  "updater.message",
			Content: v.message,
			Style:   promptTypeBody.Merge(core.Style{Color: core.ColorTextMuted}),
		})
	}
	switch v.kind {
	case promptError:
		if v.detail != "" {
			children = append(children, core.Text{
				TestID:     "updater.detail",
				Content:    v.detail,
				MaxLines:   4,
				Selectable: core.SelectableOn,
				Style:      promptTypeCaption.Merge(core.Style{Color: core.ColorTextMuted}),
			})
		}
	case promptChecking, promptInstalling:
		children = append(children, p.progressBar(cx, true, v.heading))
	case promptDownloading:
		children = append(children, core.Text{
			TestID: "updater.progress.message",
			ContentFunc: func() string {
				s := core.UpdaterStatus(p.cx)
				if s.Total <= 0 {
					return ""
				}
				return p.msgs.Progress(byteCount(s.Loaded), byteCount(s.Total))
			},
			Style: promptTypeBody.Merge(core.Style{Color: core.ColorTextMuted}),
		})
		children = append(children, p.progressBar(cx, false, v.heading))
	case promptAvailable:
		if v.notes != "" {
			children = append(children, p.notesSection(cx, v))
		}
		if v.canAutoDownload {
			children = append(children, p.automaticCheckbox())
		}
	}
	return core.View{TestID: "updater.body", Style: s, Children: children}
}

func (p *prompt) progressBar(cx *core.Scope, indeterminate bool, label string) core.Node {
	if indeterminate {
		return core.View{
			Style:    core.Style{Padding: core.Edges{Top: 8}},
			Children: []core.Node{promptProgress(cx, func() bool { return true }, func() float32 { return 0 }, label)},
		}
	}
	return core.View{
		Style: core.Style{Padding: core.Edges{Top: 8}},
		Children: []core.Node{promptProgress(cx,
			func() bool { return core.UpdaterStatus(p.cx).Total <= 0 },
			func() float32 { return float32(core.UpdaterStatus(p.cx).Fraction() * 100) },
			label)},
	}
}

var byteCountUnits = []struct {
	suffix   string
	base     float64
	decimals int
}{
	{"KB", 1e3, 0},
	{"MB", 1e6, 1},
	{"GB", 1e9, 2},
	{"TB", 1e12, 2},
}

// byteCount formats n bytes as Sparkle's download progress does with macOS's
// byte count formatter: decimal units, whole KB, one decimal MB and two for
// GB and TB, with zero shown as 0 B rather than Zero KB.
func byteCount(n int64) string {
	if n <= 0 {
		return "0 B"
	}
	if n < 1e3 {
		return strconv.FormatInt(n, 10) + " B"
	}
	for i, unit := range byteCountUnits {
		text := strconv.FormatFloat(float64(n)/unit.base, 'f', unit.decimals, 64)
		if i < len(byteCountUnits)-1 {
			if value, err := strconv.ParseFloat(text, 64); err == nil && value >= 1000 {
				continue
			}
		}
		return text + " " + unit.suffix
	}
	return ""
}

func (p *prompt) notesSection(cx *core.Scope, v promptView) core.Node {
	heading := core.Text{
		TestID:  "updater.notes.label",
		Content: p.msgs.ReleaseNotes(),
		Style:   promptTypeCaption.Merge(core.Style{FontWeight: core.FontWeightSemibold, Color: core.ColorTextMuted}),
	}
	scroll := promptScroll("updater.notes.scroll", promptNotesText(cx, v.notes))
	box := core.View{
		TestID: "updater.notes",
		Style: core.Style{
			Direction:    core.Column,
			FlexGrow:     1,
			FlexShrink:   core.Shrink(1),
			MinHeight:    core.Pt(0),
			BorderWidth:  1,
			BorderColor:  core.ColorBorder,
			CornerRadius: 8,
			Background:   core.ColorSurface,
			Overflow:     core.Hidden,
		},
		Children: []core.Node{scroll},
	}
	return core.View{
		TestID: "updater.notes.area",
		Style: core.Style{
			Direction:  core.Column,
			FlexGrow:   1,
			FlexShrink: core.Shrink(1),
			MinHeight:  core.Pt(0),
			Gap:        4,
			Padding:    core.Edges{Top: 8},
		},
		Children: []core.Node{heading, box},
	}
}

func (p *prompt) automaticCheckbox() core.Node {
	return core.View{
		TestID: "updater.automatic.row",
		Style:  core.Style{Padding: core.Edges{Top: 8}},
		Children: []core.Node{
			promptCheckbox(
				p.msgs.AutomaticDownloads(),
				"updater.automatic",
				func() bool { return p.checked != nil && p.checked.Get() },
				p.setAutomaticDownloads,
			),
		},
	}
}

func (p *prompt) footer(v promptView) core.Node {
	var aside, actions []core.Node
	switch v.kind {
	case promptChecking, promptDownloading:
		actions = append(actions, promptButton(p.msgs.Cancel(), false, "updater.button.cancel", false, false, p.dismiss))
	case promptInstalling:
		actions = append(actions, promptButton(p.msgs.Cancel(), false, "updater.button.cancel", true, false, nil))
	case promptUpToDate, promptUnavailable, promptError:
		actions = append(actions, promptButton(p.msgs.Ok(), true, "updater.button.ok", false, true, p.dismiss))
	case promptAvailable:
		if v.canSkip {
			aside = append(aside, promptButton(p.msgs.SkipVersion(), false, "updater.button.skip", false, false, p.skip))
		}
		actions = append(actions, promptButton(p.msgs.RemindLater(), false, "updater.button.remind", false, false, p.dismiss))
		label := p.msgs.Update()
		if v.installable {
			label = p.msgs.InstallUpdate()
		}
		actions = append(actions, promptButton(label, true, "updater.button.install", false, true, p.install))
	case promptReady:
		actions = append(actions, promptButton(p.msgs.Later(), false, "updater.button.later", false, false, p.dismiss))
		actions = append(actions, promptButton(p.msgs.Relaunch(), true, "updater.button.relaunch", false, true, p.relaunch))
	case promptInstallError:
		actions = append(actions, promptButton(p.msgs.Later(), false, "updater.button.later", false, false, p.dismiss))
		actions = append(actions, promptButton(p.msgs.OpenPage(), true, "updater.button.open", false, true, p.openPage))
	}
	right := core.View{
		TestID:   "updater.actions",
		Style:    core.Style{Direction: core.Row, Gap: 10, AlignItems: core.AlignCenter, FlexShrink: core.NoShrink},
		Children: actions,
	}
	children := []core.Node{core.View{Style: core.Style{FlexGrow: 1}}}
	if len(aside) > 0 {
		left := core.View{
			Style:    core.Style{Direction: core.Row, Gap: 10, AlignItems: core.AlignCenter, FlexShrink: core.NoShrink},
			Children: aside,
		}
		children = append([]core.Node{left}, children...)
	}
	children = append(children, right)
	return core.View{
		TestID:   "updater.footer",
		Style:    core.Style{Direction: core.Row, Gap: 10, AlignItems: core.AlignCenter, FlexShrink: core.NoShrink, MinHeight: core.Pt(28)},
		Children: children,
	}
}
