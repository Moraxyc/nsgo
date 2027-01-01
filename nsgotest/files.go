package nsgotest

import (
	"path/filepath"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

type saveKey struct {
	tree *core.Tree
	id   uint32
}

type saveDestination struct {
	request driver.SaveRequest
	path    string
}

// SetPickError makes the app's file, media and folder picks and its save dialogs (core.Scope.PickFiles, PickMedia, PickDirectories, SaveFile and ChooseSaveDestination) fail with err, such as core.ErrNoFileChooser, until it is set to nil. FilePicks, MediaPicks, DirectoryPicks and Saves still record each, and PickFiles, PickMedia, PickDirectories and SaveFile are not asked. Scope.PickImages tells the app no error, so it answers as before. It applies where those answer: headless and under `nsgo test -target` macos, windows and linux.
func (a *App) SetPickError(err error) { a.pickErr = err }

func (a *App) chooseSaveDestination(it driver.MountItem) {
	save := fileSave(*it.Save())
	a.Saves = append(a.Saves, save)
	if a.target != nil {
		return
	}
	if a.pickErr != nil {
		a.post(driver.Event{Kind: driver.EventFiles, Count: it.Count, Text: a.pickErr.Error()})
		return
	}
	path := ""
	if a.SaveFile != nil {
		path = a.SaveFile(save)
	}
	switch {
	case path == "":
		a.post(driver.Event{Kind: driver.EventFiles, Count: it.Count})
	case it.Save().Preflight:
		if a.saveDestinations == nil {
			a.saveDestinations = make(map[saveKey]saveDestination)
		}
		a.saveDestinations[saveKey{a.responseTree, it.Count}] = saveDestination{*it.Save(), path}
		a.post(driver.Event{Kind: driver.EventSavePreflight, Count: it.Count, Text: path})
	default:
		a.post(finishSave(*it.Save(), it.Count, path))
	}
}

func (a *App) answerSavePreflight(it driver.MountItem) {
	key := saveKey{a.responseTree, it.Count}
	destination, ok := a.saveDestinations[key]
	if !ok {
		return
	}
	delete(a.saveDestinations, key)
	if it.On {
		a.post(finishSave(destination.request, it.Count, destination.path))
	} else {
		a.post(driver.Event{Kind: driver.EventFiles, Count: it.Count, Data: destination.path, Text: it.Value})
	}
}

func finishSave(r driver.SaveRequest, id uint32, path string) driver.Event {
	if ((r.Photo || r.Video) && !filepath.IsAbs(path)) || r.SourceURI != "" {
		return driver.Event{Kind: driver.EventFiles, Count: id, Data: path, Finished: true}
	}
	return driver.SaveResult(r, id, path)
}
