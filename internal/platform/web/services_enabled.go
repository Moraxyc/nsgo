//go:build js && wasm

package web

import (
	"syscall/js"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/canvas2d"
	"github.com/nsgo-dev/nsgo/internal/platform/canvasmesh"
)

// Optional services linked only when core calls their enablers.
var (
	webImages             driver.Service[func(*surface, *view, *driver.ImageConfig)]
	webImageSizes         driver.Service[func(*surface, *driver.MountItem)]
	webImageKeep          driver.Service[func(*surface, string)]
	webImageRelease       driver.Service[func(*surface, string)]
	webImageLimit         driver.Service[func(*surface, int64)]
	webImageTrim          driver.Service[func(*surface)]
	webCanvasImages       driver.Service[func(*surface, *view) func(driver.ImageSource, bool) (js.Value, float64, bool)]
	webCanvasTextures     driver.Service[func(*surface, *view) func(driver.ImageSource) canvasmesh.Texture]
	webTintRelease        driver.Service[func(js.Value)]
	webTintClear          driver.Service[func()]
	webRenderDrawings     driver.Service[func(*surface, uint32, *driver.RenderDrawingRequest)]
	webOffscreenCanvas    driver.Service[func(*surface, *driver.OffscreenCanvas, *view) (js.Value, float64, bool)]
	webReleaseOffscreens  driver.Service[func(*surface, uint64)]
	webAuthSessions       driver.Service[func(*surface, uint32, driver.AuthRequest)]
	webClipboardImages    driver.Service[func(*surface, []byte)]
	webAudios             driver.Service[func(*surface, *driver.MountItem)]
	webAudioActivate      driver.Service[func(*surface, js.Value)]
	webAudioClose         driver.Service[func(*surface)]
	webNowPlayings        driver.Service[func(*surface, uint32, *driver.NowPlayingUpdate)]
	webNowPlayingClear    driver.Service[func(*surface)]
	webPermissions        driver.Service[func(*surface, uint32, driver.PermissionRequest)]
	webSensors            driver.Service[func(*surface, *driver.MountItem)]
	webSensorsClose       driver.Service[func(*surface)]
	webSpeeches           driver.Service[func(*surface, *driver.MountItem)]
	webSpeaks             driver.Service[func(*surface, *driver.MountItem)]
	webCameras            driver.Service[func(*surface, *driver.MountItem)]
	webCameraClose        driver.Service[func(*surface)]
	webNotifications      driver.Service[func(*surface, *driver.MountItem)]
	webNotificationsClose driver.Service[func(*surface)]
	webCaptures           driver.Service[func(*surface, driver.NodeID, uint32)]
	webFilePickers        driver.Service[func(*surface, *driver.MountItem)]
	webPointerLocks       driver.Service[func(*surface, *driver.MountItem)]
	webPointerLockLose    driver.Service[func(*surface) bool]
	webPointerLockClose   driver.Service[func(*surface)]
	webDiskSpaces         driver.Service[func(*surface, uint32)]
	webAwakeKeep          driver.Service[func(*surface, uint32)]
	webAwakeRelease       driver.Service[func(*surface, uint32)]
	webAwakeClear         driver.Service[func(*surface)]
	webAlerts             driver.Service[func(*surface, *driver.AlertConfig)]
	webAlertsClose        driver.Service[func(*surface)]
	webPopupMenus         driver.Service[func(*surface, *driver.MountItem)]
	webPopupMenuClose     driver.Service[func(*surface)]
	webCursorFollows      driver.Service[func(*surface, *view)]
	webCursorClose        driver.Service[func(*surface)]
)

// EnableImages implements driver.ImageEnabler.
func (*surface) EnableImages() {
	webImages.Enable((*surface).setImage)
	webImageKeep.Enable((*surface).keepCanvasImage)
	webImageRelease.Enable((*surface).releaseCanvasImage)
	webImageLimit.Enable((*surface).setImageCacheLimit)
	webImageTrim.Enable((*surface).trimImageCaches)
}

// releaseTints frees the tinted copies canvases keep of img, which the surface lets go (canvas2d.ReleaseTints).
func releaseTints(img js.Value) {
	if release, ok := webTintRelease.Get(); ok && img.Truthy() {
		release(img)
	}
}

// clearTints frees every tinted copy canvases keep (canvas2d.ClearTints).
func clearTints() {
	if fn, ok := webTintClear.Get(); ok {
		fn()
	}
}

// EnableImageSizes implements driver.ImageSizeEnabler.
func (*surface) EnableImageSizes() { webImageSizes.Enable((*surface).imageInfo) }

// EnableCanvasImages implements driver.CanvasImageEnabler.
func (*surface) EnableCanvasImages() {
	canvas2d.EnableImages()
	webCanvasImages.Enable((*surface).canvasImageResolver)
	webTintRelease.Enable(canvas2d.ReleaseTints)
	webTintClear.Enable(canvas2d.ClearTints)
	webImageKeep.Enable((*surface).keepCanvasImage)
	webImageRelease.Enable((*surface).releaseCanvasImage)
	webImageLimit.Enable((*surface).setImageCacheLimit)
	webImageTrim.Enable((*surface).trimImageCaches)
}

// EnableCanvasVertices implements driver.CanvasVerticesEnabler.
func (*surface) EnableCanvasVertices() {
	canvas2d.EnableVertices()
	webCanvasTextures.Enable((*surface).canvasTextureResolver)
}

// EnableRenderDrawing implements driver.RenderDrawingEnabler.
func (*surface) EnableRenderDrawing() { webRenderDrawings.Enable((*surface).renderDrawing) }

// EnableOffscreen implements driver.OffscreenEnabler.
func (*surface) EnableOffscreen() {
	webOffscreenCanvas.Enable((*surface).offscreenCanvas)
	webReleaseOffscreens.Enable((*surface).releaseOffscreen)
}

// EnableAuthSessions implements driver.AuthSessionEnabler.
func (*surface) EnableAuthSessions() { webAuthSessions.Enable((*surface).authSession) }

// EnableClipboardImages implements driver.ClipboardImageEnabler.
func (*surface) EnableClipboardImages() { webClipboardImages.Enable((*surface).setClipboardImage) }

// EnableAudio implements driver.AudioEnabler.
func (*surface) EnableAudio() {
	webAudios.Enable(func(s *surface, it *driver.MountItem) {
		r := it.Audio()
		if r.Command == driver.AudioObserve {
			if s.audioGesture && !s.audioAllowedSent {
				s.audioAllowedSent = true
				s.engine.Dispatch(driver.Event{Kind: driver.EventAudio, Data: &driver.AudioEvent{Phase: driver.AudioAllowed}})
			}
			return
		}
		if s.audio == nil && (r.Command == driver.AudioLoad || r.Command == driver.AudioOpen || r.Command == driver.AudioReadLatency) {
			s.audio = newWebAudio(s.doc, s.engine.Dispatch, s.audioGesture)
		}
		if s.audio != nil {
			s.audio.handle(it.Count, r)
		}
	})
	webAudioActivate.Enable((*surface).activateAudio)
	webAudioClose.Enable((*surface).closeAudio)
}

// EnableNowPlaying implements driver.NowPlayingEnabler.
func (*surface) EnableNowPlaying() {
	webNowPlayings.Enable((*surface).setNowPlaying)
	webNowPlayingClear.Enable((*surface).clearNowPlaying)
}

// EnablePermissions implements driver.PermissionEnabler.
func (*surface) EnablePermissions() { webPermissions.Enable((*surface).permission) }

// EnableSensors implements driver.SensorEnabler.
func (*surface) EnableSensors() {
	webSensors.Enable((*surface).sensor)
	webSensorsClose.Enable((*surface).closeSensors)
}

// EnableSpeech implements driver.SpeechEnabler.
func (*surface) EnableSpeech() {
	webSpeeches.Enable(func(s *surface, it *driver.MountItem) {
		speech(it.Count, *it.Speech(), s.engine.Dispatch)
	})
}

// EnableSpeak implements driver.SpeakEnabler.
func (*surface) EnableSpeak() {
	webSpeaks.Enable(func(s *surface, it *driver.MountItem) {
		speak(it.Count, *it.Speak(), s.engine.Dispatch)
	})
}

// EnableCamera implements driver.CameraEnabler.
func (*surface) EnableCamera() {
	webCameras.Enable(func(s *surface, it *driver.MountItem) {
		if it.Kind == driver.ItemScanCode {
			s.scanCode(*it.Scan(), it.Count)
		} else {
			s.takePhoto(*it.Pick(), it.Count)
		}
	})
	webCameraClose.Enable((*surface).closeCamera)
}

// EnableNotifications implements driver.NotificationEnabler.
func (s *surface) EnableNotifications() {
	webNotifications.Enable((*surface).notify)
	webNotificationsClose.Enable((*surface).closeNotifications)
	if s != nil {
		s.startNotificationWorker()
	}
}

// EnableCapture implements driver.CaptureEnabler.
func (*surface) EnableCapture() { webCaptures.Enable((*surface).capture) }

// EnableFilePickers implements driver.FilePickerEnabler.
func (*surface) EnableFilePickers() {
	webFilePickers.Enable(func(s *surface, it *driver.MountItem) {
		switch it.Kind {
		case driver.ItemPickImages:
			s.pickImages(*it.Pick(), it.Count)
		case driver.ItemPickMedia:
			s.pickFiles(it.Media().FilesRequest(), it.Count)
		case driver.ItemPickFiles:
			s.pickFiles(*it.Files(), it.Count)
		case driver.ItemPickDirectories:
			s.pickDirectories(it.Count)
		case driver.ItemPickScreenColor:
			s.pickScreenColor(it.Count)
		case driver.ItemShare:
			s.share(*it.Share(), it.Count)
		case driver.ItemSaveFile:
			s.saveFile(*it.Save(), it.Count)
		}
	})
}

// EnablePointerLock implements driver.PointerLockEnabler.
func (*surface) EnablePointerLock() {
	webPointerLocks.Enable((*surface).setPointerLock)
	webPointerLockLose.Enable((*surface).losePointerLock)
	webPointerLockClose.Enable((*surface).closePointerLock)
}

// EnableCustomCursors implements driver.CustomCursorEnabler.
func (*surface) EnableCustomCursors() {
	webCursorFollows.Enable((*surface).followCursor)
	webCursorClose.Enable((*surface).closeCursor)
}

// EnableDiskSpace implements driver.DiskSpaceEnabler.
func (*surface) EnableDiskSpace() { webDiskSpaces.Enable((*surface).diskSpace) }

// EnableAwake implements driver.AwakeEnabler.
func (*surface) EnableAwake() {
	webAwakeKeep.Enable((*surface).keepDisplayAwake)
	webAwakeRelease.Enable((*surface).releaseDisplayAwake)
	webAwakeClear.Enable((*surface).clearDisplayHolds)
}

// EnableAlerts implements driver.AlertEnabler.
func (*surface) EnableAlerts() {
	webAlerts.Enable((*surface).showAlert)
	webAlertsClose.Enable((*surface).closeAlerts)
}

// EnablePopupMenus implements driver.PopupMenuEnabler.
func (*surface) EnablePopupMenus() {
	webPopupMenus.Enable((*surface).showPopup)
	webPopupMenuClose.Enable((*surface).closePopup)
}
