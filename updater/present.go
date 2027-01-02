//go:build !nsgo_steam

package updater

import (
	"errors"
	"strings"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/logging"
	"github.com/nsgo-dev/nsgo/updater/locales"
)

// present says what a check found in NSGo's update window, or in its
// alerts where the app has no windows: in the background only a newer
// release, which a copy with automatic downloads downloads and installs as
// the app quits without asking.
func present(cx *core.Scope, background bool, u Update) {
	presentWith(cx, background, u, nil)
}

// presentWith is present with p, the window a manual check already
// opened, when there is one.
func presentWith(cx *core.Scope, background bool, u Update, p *prompt) {
	if p != nil && p.canceled {
		return
	}
	if p == nil && busyPrompt(cx) != nil {
		return
	}
	if u.Shown {
		// The platform's updater shows it in its own window.
		if p != nil {
			p.dismiss()
		}
		return
	}
	msgs := locales.For(cx)
	switch {
	case u.Err != nil:
		logging.Errorf("updater: %v", u.Err)
		if !background && !showWindow(cx, p, msgs, errorView(msgs, u.Err), u, true) {
			cx.ShowAlert(core.AlertConfig{Title: msgs.UpdateError(), Message: msgs.UpdateErrorMessage(),
				Actions: okActions(msgs), Cancelable: true}, func(int) {})
		}
	case u.Managed == ManagedDevelopment || u.Managed == ManagedChannel || u.Managed == ManagedStore:
		if !background {
			message := unavailableMessage(msgs, u)
			if !showWindow(cx, p, msgs, unavailableView(msgs, message), u, true) {
				cx.ShowAlert(core.AlertConfig{Title: msgs.UpdateError(), Message: message,
					Actions: okActions(msgs), Cancelable: true}, func(int) {})
			}
		}
	case !u.Found():
		if !background && !showWindow(cx, p, msgs, upToDateView(msgs, u), u, true) {
			cx.ShowAlert(core.AlertConfig{Title: msgs.UpToDate(), Message: msgs.UpToDateMessage(u.App, u.Current),
				Actions: okActions(msgs), Cancelable: true}, func(int) {})
		}
	case installedAlready(cx, u):
		// Installed, and the user chose to relaunch later: a check they ask for offers the restart again rather than the download.
		if !background && !showWindow(cx, p, msgs, readyView(msgs, u), u, true) {
			offerWith(cx, u, background, p)
		}
	case background && u.Version != "" && u.Version == Status(cx).Skipped:
		// The user skipped this version; checks they ask for still offer it.
	case background && u.Size > 0 && Status(cx).AutomaticDownloads:
		// Downloaded without asking: Linux, Windows and macOS install it as the app quits, and Android, whose installer the user confirms, offers it once it is here.
		download(cx, u, func(app *core.Scope, err error) {
			if chosen := core.TakeChosenUpdate(app); chosen != nil {
				chosen(app)
				return
			}
			switch {
			case errors.Is(err, ErrGone):
				findAgainWith(cx, true, u, nil)
			case err != nil:
				offer(cx, u, true)
			case cx.Env().OS() == core.OSLinux || cx.Env().OS() == core.OSWindows || cx.Env().OS() == core.OSMacOS:
				installOnQuit(cx, true)
			default:
				offer(cx, u, true)
			}
		})
	default:
		offerWith(cx, u, background, p)
	}
}

// installedAlready reports whether u installed while the app runs and waits for its restart.
func installedAlready(cx *core.Scope, u Update) bool {
	installed, ok := core.InstalledUpdate(cx)
	return ok && sameUpdate(installed, u.check) && restartAfterInstall(cx, installed)
}

func okActions(msgs locales.Messages) []core.AlertAction {
	return []core.AlertAction{{Label: msgs.Ok(), Role: core.AlertDefault}}
}

func unavailableMessage(msgs locales.Messages, u Update) string {
	switch u.Managed {
	case ManagedDevelopment:
		return msgs.UpdateDevelopment()
	case ManagedStore:
		return msgs.UpdateStore(u.Store)
	default:
		return msgs.UpdateChannel()
	}
}

// showWindow shows v for u in p, or in a newly opened window when p is
// nil, returning false where no window can open so the caller falls back
// to an alert.
func showWindow(cx *core.Scope, p *prompt, msgs locales.Messages, v promptView, u Update, focus bool) bool {
	if p != nil {
		if p.canceled {
			return true
		}
		p.u = u
		p.pose(v, focus)
		return true
	}
	w := openPrompt(cx, msgs, v, u)
	if w == nil {
		return false
	}
	w.show(focus)
	return true
}

// offer asks whether to update to u now, saying what changed since the
// running version: each release's notes, newest first, read first from the
// files a manifest keeps long ones in, as Markdown in the update window or
// as plain text in an alert where the app has no windows. Update installs
// it, downloading it first unless it is ready, and restarts; elsewhere it
// opens its page.
func offer(cx *core.Scope, u Update, background bool) {
	offerWith(cx, u, background, nil)
}

// offerWith is offer with p, a window an earlier state of this check
// already opened, when there is one.
func offerWith(cx *core.Scope, u Update, background bool, p *prompt) {
	loadNotes(cx, u.Releases, func(notes []string) {
		if cx.Disposed() || (p != nil && p.canceled) || (p == nil && busyPrompt(cx) != nil) {
			return
		}
		msgs := locales.For(cx)
		if p != nil {
			p.u = u
			p.pose(offerView(cx, msgs, u, joinNotes(u.Releases, notes)), !background)
			return
		}
		if w := openPrompt(cx, msgs, offerView(cx, msgs, u, joinNotes(u.Releases, notes)), u); w != nil {
			w.show(!background)
			return
		}
		message := msgs.UpdateAvailableMessage(u.App, u.Version, u.Current)
		if u.Restart && (u.Version == "" || u.Version == u.Current) {
			message = msgs.UpdateReadyMessage(u.App)
		}
		cx.ShowAlert(core.AlertConfig{
			Title:   msgs.UpdateAvailable(u.App),
			Message: updateMessage(message, u.Releases, notes),
			Actions: []core.AlertAction{{Label: msgs.Update(), Role: core.AlertDefault},
				{Label: msgs.Later(), Role: core.AlertCancel}},
			Cancelable: true,
		}, func(index int) {
			switch {
			case index != 0:
			case u.Restart:
				cx.RequestRestart()
			case u.Size > 0:
				update(cx, u)
			default:
				cx.OpenURL(u.Page, nil)
			}
		})
	})
}

// loadNotes reads the Markdown of each release's notes, those in files at once, and done hears them in order, "" for a release whose notes have none or could not be read, which leaves them out rather than the offer.
func loadNotes(cx *core.Scope, releases []Release, done func([]string)) {
	notes := make([]string, len(releases))
	pending := 1
	finish := func() {
		if pending--; pending == 0 {
			done(notes)
		}
	}
	for i, r := range releases {
		if r.Notes.Markdown != "" || r.Notes.Size == 0 {
			notes[i] = r.Notes.Markdown
			continue
		}
		pending++
		LoadNotes(cx, r.Notes, func(markdown string, err error) {
			if err != nil {
				logging.Warnf("updater: the notes of %s: %v", r.Version, err)
			}
			notes[i] = markdown
			finish()
		})
	}
	finish()
}

// update downloads u, unless it is ready, and installs it, after the user chose Update in an alert, which is their approval; package managers still ask for their own elevation or install permission. A failure offers the release's page, where the user can get the package themselves. Update chosen while a copy with automatic downloads fetches one without asking installs it once that ended (present); chosen again while the chosen one downloads or installs, it is ignored.
func update(cx *core.Scope, u Update) {
	if cx.UpdateActive() {
		core.ChooseUpdate(cx, func(app *core.Scope) { update(app, u) })
		return
	}
	download(cx, u, func(app *core.Scope, err error) {
		if errors.Is(err, ErrGone) {
			findAgain(app, false, u)
			return
		}
		if err != nil {
			showInstallError(app, u)
			return
		}
		install(app, func(app *core.Scope, err error) {
			if err != nil {
				showInstallError(app, u)
			}
		})
	})
}

// findAgain checks again once gone's package was gone from every source (ErrGone) and presents what it found, so the user approves a newer release before it installs. Finding gone again, as in a feed not yet updated, fails as the download did.
func findAgain(cx *core.Scope, background bool, gone Update) {
	findAgainWith(cx, background, gone, nil)
}

// findAgainWith is findAgain for the prompt p, showing what it finds in
// that window rather than an alert.
func findAgainWith(cx *core.Scope, background bool, gone Update, p *prompt) {
	Find(cx, background, func(u Update) {
		if p != nil && p.canceled {
			return
		}
		if u.Found() && sameUpdate(u.check, gone.check) {
			if p != nil {
				p.u = gone
				p.pose(installErrorView(locales.For(cx), gone), !background)
			} else if !background {
				showInstallError(cx, gone)
			}
			return
		}
		presentWith(cx, background, u, p)
	})
}

// maxNotes is how many characters of the releases' notes an alert shows; longer notes end in an ellipsis, as the releases' pages have them whole and the update window shows them in full.
const maxNotes = 2000

// updateMessage is an alert's message: the line offering the version, then the notes, Markdown as plain text, of each of releases, newest first, under its version when more than one has notes, cut to maxNotes characters.
func updateMessage(offer string, releases []Release, notes []string) string {
	var parts []string
	for i, markdown := range notes {
		if text := plainText(markdown); text != "" {
			parts = append(parts, releases[i].Version+"\n"+text)
		}
	}
	text := strings.Join(parts, "\n\n")
	switch len(parts) {
	case 0:
		return offer
	case 1:
		_, text, _ = strings.Cut(parts[0], "\n")
	}
	if r := []rune(text); len(r) > maxNotes {
		text = strings.TrimSpace(string(r[:maxNotes])) + "…"
	}
	return offer + "\n\n" + text
}

func showInstallError(app *core.Scope, u Update) {
	msgs := locales.For(app)
	app.ShowAlert(core.AlertConfig{
		Title:   msgs.InstallError(),
		Message: msgs.InstallErrorMessage(u.App, u.Version),
		Actions: []core.AlertAction{{Label: msgs.OpenPage(), Role: core.AlertDefault},
			{Label: msgs.Later(), Role: core.AlertCancel}},
		Cancelable: true,
	}, func(index int) {
		if index == 0 {
			app.OpenURL(u.Page, nil)
		}
	})
}
