//go:build !nsgo_steam

package updater

import (
	"errors"
	"strings"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
	"github.com/nsgo-dev/nsgo/updater/locales"
)

// updateWindowKey names the single update window an app has: opening a
// prompt while one is open replaces its content instead of opening another.
const updateWindowKey = "nsgo.updater"

// prompt is the update window of one app: its window, view signals and the
// update it currently offers. The app's root scope owns it and core keeps it
// (core.UpdaterWindow). Everything on it runs on the app's graph goroutine.
type prompt struct {
	cx      *core.Scope
	msgs    locales.Messages
	win     *core.Window
	scope   *core.Scope
	os      core.OS
	u       Update
	view    *core.Signal[promptView]
	checked *core.Signal[bool]
	icon    *core.Signal[promptIcon]
	// iconPNG is the app's icon while icon is iconPackaged.
	iconPNG []byte
	width   core.Points
	height  core.Points
	// chromeW and chromeH are the window's title bar and borders around
	// its content, learned from a reported frame when there is one.
	chromeW, chromeH core.Points
	// waits says the download it shows is one that started by itself, which
	// Cancel leaves running.
	waits    bool
	canceled bool
	disposed bool
}

// currentPrompt is the prompt the app shows, or nil.
func currentPrompt(cx *core.Scope) *prompt {
	p, _ := core.UpdaterWindow(cx).(*prompt)
	return p
}

func forgetPrompt(p *prompt) {
	if currentPrompt(p.cx) == p {
		core.SetUpdaterWindow(p.cx, nil)
	}
}

// busy reports whether p is showing an update that a new check must leave
// alone: a download or install in progress, or an installed update waiting
// for Relaunch.
func (p *prompt) busy() bool {
	if p == nil || p.canceled || p.disposed || p.win == nil || p.win.Closed() {
		return false
	}
	switch p.view.GetUntracked().kind {
	case promptDownloading, promptInstalling, promptReady:
		return true
	}
	return false
}

// busyPrompt returns the app's prompt while it shows a download, install or
// waiting relaunch, or nil.
func busyPrompt(cx *core.Scope) *prompt {
	if p := currentPrompt(cx); p.busy() {
		return p
	}
	return nil
}

// openCheckingPrompt opens the update window in its checking state for a
// check the user asked for, or nil where the app has no windows to show it.
func openCheckingPrompt(cx *core.Scope) *prompt {
	msgs := locales.For(cx)
	v := checkingView(msgs)
	p := openPrompt(cx, msgs, v, Update{})
	if p != nil {
		p.show(true)
	}
	return p
}

// openPrompt opens or reuses the app's update window showing v, hidden
// until its caller shows it. It belongs to the app, not to cx, whose window
// may close before the update ends. It returns nil where no window can open.
func openPrompt(cx *core.Scope, msgs locales.Messages, v promptView, u Update) *prompt {
	cx = core.UpdaterApp(cx)
	scope := cx.Child()
	p := &prompt{cx: cx, msgs: msgs, u: u, os: cx.Env().OS(), scope: scope}
	p.view = core.NewSignal(scope, v)
	p.checked = core.NewSignal(scope, Status(cx).AutomaticDownloads)
	p.icon = core.NewSignal(scope, iconPending)
	core.LoadUpdaterIcon(cx, func(png []byte) {
		if p.disposed {
			return
		}
		if p.iconPNG = png; len(png) == 0 {
			p.icon.Set(iconLetter)
			return
		}
		p.icon.Set(iconPackaged)
	})
	scope.Cleanup(func() { forgetPrompt(p) })
	p.width, p.height = promptSize(v)

	if old := currentPrompt(cx); old != nil && old.win != nil && !old.win.Closed() {
		p.win = old.win
		p.width, p.height = old.width, old.height
		p.chromeW, p.chromeH = old.chromeW, old.chromeH
		old.canceled = true
		forgetPrompt(old)
		old.disposeScope()
		core.SetUpdaterWindow(cx, p)
		p.win.Mount(p.content)
		p.fit(v)
		return p
	}

	win := desktop.OpenWindow(cx, desktop.WindowOptions{
		Title:  msgs.WindowTitle(),
		Width:  p.width,
		Height: p.height,
		Key:    updateWindowKey,
		Hidden: true,
		Constraints: core.WindowConstraints{
			NoResize:   true,
			NoMinimize: true,
			NoMaximize: true,
		},
	}, p.content)
	if win == nil {
		forgetPrompt(p)
		p.disposeScope()
		return nil
	}
	p.win = win
	win.OnClose(cx, func() {
		// The user or the system closed it; the prompt that shows in it now may be a later one.
		if p := currentPrompt(cx); p != nil && p.win == win {
			p.dismiss()
		}
	})
	core.SetUpdaterWindow(cx, p)
	return p
}

func (p *prompt) disposeScope() {
	if p.disposed {
		return
	}
	p.disposed = true
	p.scope.Dispose()
}

// content mounts in the update window, binding the keys the current view
// takes.
func (p *prompt) content(wcx *core.Scope) core.Node {
	desktop.SetTitle(wcx, p.msgs.WindowTitle())
	wcx.OnKey("escape", p.escape)
	wcx.OnKey("enter", p.defaultAction)
	return p.render(wcx)
}

// pose shows v and its size, focusing the window when focus is true.
func (p *prompt) pose(v promptView, focus bool) {
	if p.canceled || p.win == nil || p.win.Closed() {
		return
	}
	p.view.Set(v)
	p.checked.Set(Status(p.cx).AutomaticDownloads)
	p.fit(v)
	p.show(focus)
}

func (p *prompt) show(focus bool) {
	if p.win == nil || p.win.Closed() {
		return
	}
	if focus {
		p.win.Show()
		p.win.Focus()
		return
	}
	if !p.win.Visible() {
		p.win.Show()
	}
}

// fit sizes the window to v's content size, keeping the center of the
// window it was and leaving placement to the platform where it reports no
// position.
func (p *prompt) fit(v promptView) {
	if p.win == nil || p.win.Closed() {
		return
	}
	w, h := promptSize(v)
	if w == p.width && h == p.height {
		return
	}
	f := p.win.Frame()
	chromeW, chromeH := p.chromeW, p.chromeH
	if f.Width > p.width && f.Height > p.height {
		chromeW, chromeH = f.Width-p.width, f.Height-p.height
		p.chromeW, p.chromeH = chromeW, chromeH
	} else if chromeW <= 0 && chromeH <= 0 {
		chromeH = p.titleBarHeight()
	}
	frame := core.WindowFrame{
		Width:    w + chromeW,
		Height:   h + chromeH,
		Animated: p.win.Visible() && !core.Untracked(p.cx, p.cx.Env().ReduceMotion),
	}
	if f.Move {
		frame.Move = true
		frame.X = f.X + (f.Width-frame.Width)/2
		frame.Y = f.Y + (f.Height-frame.Height)/2
	}
	p.width, p.height = w, h
	p.win.SetFrame(frame)
}

// titleBarHeight is the usual height of a window's title bar, used when the
// platform has not reported the window's frame yet.
func (p *prompt) titleBarHeight() core.Points {
	switch p.os {
	case core.OSMacOS:
		return 28
	case core.OSWindows:
		return 32
	default:
		return 38
	}
}

// dismiss closes the window because its view is done, whether the user
// answered it or the update moved on. It ends the download the user started
// in it; one that runs by itself goes on without the user's choice.
func (p *prompt) dismiss() {
	if p.canceled && p.disposed {
		return
	}
	if !p.canceled && !p.disposed && p.view.GetUntracked().kind == promptDownloading {
		if p.waits {
			core.ChooseUpdate(p.cx, nil)
		} else {
			core.CancelUpdateDownload(p.cx)
		}
	}
	p.canceled = true
	forgetPrompt(p)
	if p.win != nil && !p.win.Closed() {
		p.win.Close()
	}
	p.disposeScope()
}

// escape closes the window on Escape, except while an update is
// installing.
func (p *prompt) escape() {
	if p.canceled || p.view.Get().kind == promptInstalling {
		return
	}
	p.dismiss()
}

// defaultAction presses the view's primary button on Enter.
func (p *prompt) defaultAction() {
	if p.canceled {
		return
	}
	switch p.view.Get().kind {
	case promptUpToDate, promptUnavailable, promptError:
		p.dismiss()
	case promptAvailable:
		p.install()
	case promptReady:
		p.relaunch()
	case promptInstallError:
		p.openPage()
	}
}

// install starts downloading the offered update, then installs it once
// downloaded and shows the Ready view, whose Relaunch restarts the app. While
// a copy with automatic downloads fetches it by itself, the window shows that
// download and goes on once it ended.
func (p *prompt) install() {
	if p.canceled {
		return
	}
	v := p.view.Get()
	if v.kind != promptAvailable {
		return
	}
	u := p.u
	if u.Size <= 0 {
		p.openPage()
		return
	}
	p.pose(downloadingView(p.msgs), true)
	if p.cx.UpdateActive() {
		p.waits = true
		core.ChooseUpdate(p.cx, func(*core.Scope) {
			p.waits = false
			p.download(u)
		})
		return
	}
	p.download(u)
}

// download downloads u, unless it is ready, and installs it.
func (p *prompt) download(u Update) {
	if p.canceled {
		return
	}
	download(p.cx, u, func(app *core.Scope, err error) {
		if p.canceled {
			if err == nil {
				discardStaged(app)
			}
			return
		}
		if errors.Is(err, ErrGone) {
			findAgainWith(app, false, u, p)
			return
		}
		if err != nil {
			p.pose(installErrorView(p.msgs, u), true)
			return
		}
		p.pose(installingView(p.msgs), true)
		installStaged(app, func(app *core.Scope, staged core.UpdateCheck, _ string, err error) {
			if err == nil {
				core.SetInstalledUpdate(app, staged)
			}
			if p.canceled {
				return
			}
			if err != nil {
				p.pose(installErrorView(p.msgs, u), true)
				return
			}
			p.pose(readyView(p.msgs, u), true)
		})
	})
}

// relaunch closes the window and asks the app to restart, running the
// staged update as it quits.
func (p *prompt) relaunch() {
	if p.canceled || p.view.Get().kind != promptReady {
		return
	}
	p.dismiss()
	p.cx.RequestRestart()
}

// openPage closes the window and opens the release's page.
func (p *prompt) openPage() {
	if p.canceled {
		return
	}
	if k := p.view.Get().kind; k != promptAvailable && k != promptInstallError {
		return
	}
	page := p.u.Page
	p.cx.OpenURL(page, nil)
	p.dismiss()
}

// skip remembers the offered version as skipped, so background checks do
// not offer it again while checks the user asks for still do, and closes
// the window.
func (p *prompt) skip() {
	if p.canceled {
		return
	}
	v := p.view.Get()
	if v.kind != promptAvailable || v.version == "" {
		return
	}
	skipVersion(p.cx, v.version)
	core.ClearUpdaterAvailable(p.cx)
	p.dismiss()
}

// setAutomaticDownloads saves the checkbox's choice and shows what was
// saved.
func (p *prompt) setAutomaticDownloads(on bool) {
	if p.canceled {
		return
	}
	SetAutomaticDownloads(p.cx, on)
	p.checked.Set(Status(p.cx).AutomaticDownloads)
}

// joinNotes joins the releases' notes into one Markdown document, newest
// first, with each version as a heading only when more than one release
// has notes.
func joinNotes(releases []Release, notes []string) string {
	var texts []string
	for _, markdown := range notes {
		if text := strings.TrimSpace(markdown); text != "" {
			texts = append(texts, text)
		}
	}
	if len(texts) <= 1 {
		return strings.Join(texts, "")
	}
	parts := make([]string, 0, len(texts))
	for i, markdown := range notes {
		text := strings.TrimSpace(markdown)
		if text == "" {
			continue
		}
		if i < len(releases) && releases[i].Version != "" {
			text = "## " + releases[i].Version + "\n\n" + text
		}
		parts = append(parts, text)
	}
	return strings.Join(parts, "\n\n")
}
