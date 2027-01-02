package watchos

import (
	"errors"
	"fmt"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

const (
	noWatchWebView = "watchOS has no web views"
	noWatchVideo   = "watchOS has no video player"
	noWatchNative  = "watchOS hosts only SF Symbol native views"
	noWatchShader  = "watchOS has no shader surface"
)

// errWatchUnsupported is the underlying error watchOS reports for services it does not provide.
var errWatchUnsupported = fmt.Errorf("unsupported on watchOS: %w", errors.ErrUnsupported)

// unsupportedWebEvent answers an ItemWeb or WebLoad on watchOS with a WebFailure wrapping errors.ErrUnsupported.
func unsupportedWebEvent(id driver.NodeID, src driver.WebSource) driver.Event {
	url := src.Src
	if url == "" {
		url = src.BaseURL
	}
	return driver.Event{
		Kind:       driver.EventError,
		ID:         id,
		Text:       noWatchWebView,
		Navigation: &driver.WebNavigation{URL: url},
		Data:       driver.WebFailure{Err: errors.ErrUnsupported},
	}
}

// unsupportedWebCommandEvent answers an ItemWebCommand on watchOS:
// WebSnapshotPage/WebFindText answer with driver.NoWebAnswer, WebLoad answers
// with an EventError wrapping errors.ErrUnsupported, and an Evaluate script
// answers immediately with WebEvaluateUnsupported. Other commands are no-ops.
func unsupportedWebCommandEvent(it *driver.MountItem) (driver.Event, bool) {
	switch it.WebCommand {
	case driver.WebSnapshotPage, driver.WebFindText:
		return driver.NoWebAnswer(it)
	case driver.WebLoad:
		if src, ok := it.Data().(*driver.WebSource); ok && src != nil {
			return unsupportedWebEvent(it.ID, *src), true
		}
	case driver.WebInjectJavaScript:
		if marker, ok := driver.WebEvaluateMarker(it.Value); ok {
			return driver.Event{
				Kind: driver.EventMessage,
				ID:   it.ID,
				Text: driver.WebEvaluateUnsupported(marker, noWatchWebView),
			}, true
		}
	}
	return driver.Event{}, false
}

// unsupportedVideoEvent answers an ItemVideo on watchOS with a VideoErrorNoPlayer EventError wrapping errors.ErrUnsupported.
func unsupportedVideoEvent(id driver.NodeID) driver.Event {
	return driver.Event{
		Kind:  driver.EventError,
		ID:    id,
		Text:  noWatchVideo,
		Index: int(driver.VideoErrorNoPlayer),
		Data:  errors.ErrUnsupported,
	}
}

// unsupportedNativeEvent answers a non-symbol ItemNative on watchOS with an EventError wrapping errors.ErrUnsupported.
func unsupportedNativeEvent(id driver.NodeID) driver.Event {
	return driver.Event{
		Kind: driver.EventError,
		ID:   id,
		Text: noWatchNative,
		Data: errors.ErrUnsupported,
	}
}

// unsupportedShaderEvent answers an ItemShader on watchOS with an EventError wrapping errors.ErrUnsupported.
func unsupportedShaderEvent(id driver.NodeID) driver.Event {
	return driver.Event{
		Kind: driver.EventError,
		ID:   id,
		Text: noWatchShader,
		Data: errors.ErrUnsupported,
	}
}

// unsupportedServiceEvent answers a service request watchOS does not support
// with the driver event whose core handler reports errors.ErrUnsupported (or
// the empty/failed result for callbacks without an error parameter).
func unsupportedServiceEvent(it *driver.MountItem) (driver.Event, bool) {
	switch it.Kind {
	case driver.ItemSpeech:
		if req := it.Speech(); req != nil && req.Command == driver.SpeechStart {
			return driver.Event{
				Kind:  driver.EventSpeech,
				Count: it.Count,
				Data:  &driver.SpeechEvent{Phase: driver.SpeechEnded, Error: driver.SpeechUnavailable},
			}, true
		}
		return driver.Event{}, false
	case driver.ItemBiometricAvailability, driver.ItemBiometricAuthenticate:
		return driver.NoBiometric(it), true
	case driver.ItemWebCookies:
		return driver.NoWebCookies(it), true
	case driver.ItemInstallPackage:
		return driver.NoPackageInstaller(it.Count), true
	case driver.ItemCapture:
		return driver.Event{Kind: driver.EventFiles, Count: it.Count, Text: driver.NoCapture}, true
	case driver.ItemOpenDirectory, driver.ItemReleaseDirectory:
		return driver.Event{Kind: driver.EventFiles, Count: it.Count, Text: driver.NoDirectoryPersistence}, true
	case driver.ItemSetClipboard, driver.ItemSetClipboardItems, driver.ItemSetClipboardFiles:
		if it.Count != 0 {
			return driver.Event{
				Kind:  driver.EventClipboard,
				Count: it.Count,
				Data:  driver.ClipboardResult{Err: errWatchUnsupported},
			}, true
		}
		return driver.Event{}, false
	case driver.ItemClearClipboard, driver.ItemSetClipboardImage:
		return driver.Event{}, false
	case driver.ItemReadClipboard:
		ev := driver.Event{Kind: driver.EventClipboard, Count: it.Count}
		switch it.Clipboard {
		case driver.ClipboardReadImage, driver.ClipboardReadItems, driver.ClipboardReadChangeCount, driver.ClipboardReadFormats:
			ev.Data = driver.ClipboardResult{Err: errWatchUnsupported}
		}
		return ev, true
	case driver.ItemPickImages:
		return driver.Event{Kind: driver.EventPick, Count: it.Count}, true
	case driver.ItemTakePhoto:
		return driver.Event{Kind: driver.EventPick, Count: it.Count, Text: driver.NoCamera}, true
	case driver.ItemScanCode:
		return driver.Event{Kind: driver.EventPick, Count: it.Count, Text: driver.NoScanCamera}, true
	case driver.ItemPickMedia:
		return driver.Event{Kind: driver.EventFiles, Count: it.Count, Text: driver.NoMediaPicker}, true
	case driver.ItemPickFiles:
		return driver.Event{Kind: driver.EventFiles, Count: it.Count, Text: driver.NoFilePicker}, true
	case driver.ItemPickDirectories:
		return driver.Event{Kind: driver.EventFiles, Count: it.Count, Text: driver.NoDirectoryPicker}, true
	case driver.ItemOpenFile:
		return driver.Event{Kind: driver.EventFiles, Count: it.Count, Text: driver.NoFileOpener}, true
	case driver.ItemRevealFile:
		return driver.Event{Kind: driver.EventFiles, Count: it.Count, Text: driver.NoFileRevealer}, true
	case driver.ItemTrashFile:
		return driver.Event{Kind: driver.EventFiles, Count: it.Count, Text: driver.NoTrash}, true
	case driver.ItemShare:
		return driver.Event{Kind: driver.EventFiles, Count: it.Count, Text: driver.NoShareSheet}, true
	case driver.ItemSaveFile:
		return driver.Event{Kind: driver.EventFiles, Count: it.Count, Text: driver.NoSaveDialog}, true
	case driver.ItemPickScreenColor:
		return driver.Event{Kind: driver.EventFiles, Count: it.Count}, true
	}
	return driver.Event{}, false
}
