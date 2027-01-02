//go:build darwin && !ios

package macos

import (
	"maps"
	"sync"
	"time"

	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/apple"
)

// imageView is what a view showing an image holds, an apple.ImageView, which only EnableImages makes: a view's image is an interface, so an app that shows no Image links none of its loading and decoding.
type imageView interface {
	Configure(*driver.ImageConfig)
	SetStyle(*driver.ViewStyle)
	Layout(apple.CGSize)
	SetScreenSpace(uintptr)
	Start(ratio float64)
	HitTest(driver.Point) (hit, animated bool)
	Close()
}

// videoView is what a view showing a video holds, an *apple.Video, which only EnableVideo makes: keeping it behind an interface ensures apps without Video elements link none of apple.Video's methods, PiP or hit-test alpha code.
type videoView interface {
	Configure(*driver.VideoConfig)
	Seek(time.Duration)
	PictureInPictureCommand(uint32)
	SetHolder(objc.ID)
	Layout()
	View() objc.ID
	HitTestAlpha(driver.Point) bool
	SampleHitTestAlpha() bool
	ClearHitTestAlpha()
	Close()
}

// audioHost is what a surface's audio manager holds, an *apple.Audio, which only EnableAudio makes: keeping it behind an interface ensures apps without Audio link none of apple.Audio's methods.
type audioHost interface {
	Handle(uint32, *driver.AudioRequest)
	Close()
}

var (
	macDownloadDir  string
	macDownloadID   string
	macCacheDir     string
	macDownloadOnce sync.Once
	macNotifyOnce   sync.Once
	macPurchaseOnce sync.Once

	images              driver.Service[func(*view) imageView]
	authSessions        driver.Service[func(*surface, uint32, driver.AuthRequest)]
	clipboardImages     driver.Service[func([]byte)]
	clipboardReadImages driver.Service[func(*surface, objc.ID, uint32) bool]
	audios              driver.Service[func(*surface, *driver.MountItem)]
	permissions         driver.Service[func(*surface, uint32, driver.PermissionRequest)]
	sensorRuns          driver.Service[func(*surface, *driver.MountItem)]
	speeches            driver.Service[func(*surface, *driver.MountItem)]
	cameras             driver.Service[func(*surface, *driver.MountItem)]
	imageSizes          driver.Service[func(*surface, *driver.MountItem)]
	menuIcons           driver.Service[func(objc.ID, driver.MenuIcon)]
	purchases           driver.Service[func(*surface, *driver.MountItem)]
	nowPlayings         driver.Service[func(*surface, uint32, *driver.NowPlayingUpdate)]
	nowPlayingClears    driver.Service[func(*surface)]
	notifications       driver.Service[func(*surface, *driver.MountItem)]
	biometrics          driver.Service[func(*surface, *driver.MountItem)]
	speaks              driver.Service[func(*surface, *driver.MountItem)]
	discoveries         driver.Service[func(*surface, *driver.MountItem)]
	discoveryCloses     driver.Service[func(*surface)]
	appleSignIns        driver.Service[func(*surface, *driver.MountItem)]
	captures            driver.Service[func(*surface, driver.NodeID, uint32)]
	quickLooks          driver.Service[func(*surface, *driver.MountItem)]
	filePickers         driver.Service[func(*surface, *driver.MountItem)]
	pointerLocks        driver.Service[func(*surface, *driver.MountItem)]
	alerts              driver.Service[func(*surface, *driver.AlertConfig)]
	pointerLockReleases driver.Service[func(*surface, bool)]
	pointerLockMotions  driver.Service[func(*surface, float64, float64)]
	reviews             driver.Service[func()]
	diskSpaces          driver.Service[func(*surface, *driver.MountItem)]
	awakes              driver.Service[func(*surface, *driver.MountItem)]
	awakeReleases       driver.Service[func(*surface)]
	customCursors       driver.Service[func(*surface, *driver.CustomCursor) objc.ID] // given nil, stops an animated one
	canvasImageKeeps    driver.Service[func(*surface, string)]
	canvasImageReleases driver.Service[func(*surface, string)]
	canvasImageClear    driver.Service[func(*surface)]
	canvasImageLimit    driver.Service[func(int64)]
	canvasImageTrim     driver.Service[func()]
	renderDrawings      driver.Service[func(*surface, uint32, *driver.RenderDrawingRequest)]
	offscreenReleases   driver.Service[func(uint64)]
	trayApplies         driver.Service[func(*surface, driver.TrayConfig)]
	trayMenus           driver.Service[func(*surface, uint32, []driver.MenuEntry, uint32)]
	trayRemoves         driver.Service[func()]
	trayShows           driver.Service[func(*tray, *surface)]
)

// EnableImageSizes implements driver.ImageSizeEnabler.
func (*surface) EnableImageSizes() {
	apple.EnableHTTP(macCacheDir)
	imageSizes.Enable(func(s *surface, it *driver.MountItem) { apple.ImageInfo(it, s.engine.Dispatch) })
}

// EnableImages implements driver.ImageEnabler.
func (*surface) EnableImages() {
	apple.EnableHTTP(macCacheDir)
	images.Enable(func(v *view) imageView {
		iv := apple.NewImageView(v.native.Send(selLayer))
		iv.Dispatch = v.report
		iv.AlphaChanged = func() { v.surface.pointer.tested = false }
		return iv
	})
}

// EnableAuthSessions implements driver.AuthSessionEnabler.
func (*surface) EnableAuthSessions() { authSessions.Enable((*surface).authSession) }

// EnableClipboardImages implements driver.ClipboardImageEnabler.
func (*surface) EnableClipboardImages() {
	clipboardImages.Enable(setClipboardImage)
	clipboardReadImages.Enable((*surface).readClipboardImage)
}

// EnableAudio implements driver.AudioEnabler.
func (*surface) EnableAudio() {
	apple.EnableHTTP(macCacheDir)
	audios.Enable(func(s *surface, it *driver.MountItem) {
		if s.audio == nil {
			s.audio = apple.NewAudio(s.engine.Dispatch)
		}
		s.audio.Handle(it.Count, it.Audio())
	})
}

// EnablePermissions implements driver.PermissionEnabler.
func (*surface) EnablePermissions() { permissions.Enable((*surface).permission) }

// EnableSensors implements driver.SensorEnabler.
func (*surface) EnableSensors() {
	sensorRuns.Enable(func(s *surface, it *driver.MountItem) { s.sensors.Handle(it, s.engine.Dispatch, false, true) })
}

// EnableSpeech implements driver.SpeechEnabler.
func (*surface) EnableSpeech() {
	speeches.Enable(func(s *surface, it *driver.MountItem) { apple.HandleSpeech(it.Count, *it.Speech(), s.engine.Dispatch) })
}

// EnableCamera implements driver.CameraEnabler.
func (*surface) EnableCamera() {
	cameras.Enable(func(s *surface, it *driver.MountItem) {
		if it.Kind == driver.ItemScanCode {
			s.scanCode(*it.Scan(), it.Count)
		} else {
			s.takePhoto(*it.Pick(), it.Count)
		}
	})
}

// EnableMenuIcons implements driver.MenuIconEnabler.
func (*surface) EnableMenuIcons() {
	apple.EnableHTTP(macCacheDir)
	menuIcons.Enable(setMenuIcon)
}

// EnableDownloads implements driver.DownloadEnabler.
func (*surface) EnableDownloads() {
	macDownloadOnce.Do(func() {
		if macDownloadDir != "" || macDownloadID != "" {
			// Core sends its first command as soon as this returns, often from the engine's goroutine before the main thread configures the host, so connect now and queue each command behind the configuration, which by then has connected the host for SendDownload to forward it to. Connecting before queueing the configuration keeps this channel from replacing the host's.
			driver.ConnectDownloads(func(command driver.DownloadCommand) error {
				command.Headers = maps.Clone(command.Headers)
				apple.OnMain(func() { driver.SendDownload(command) })
				return nil
			})
			apple.OnMain(func() { apple.ConfigureDownloads(macDownloadDir, macDownloadID, false) })
		}
	})
}

// EnablePurchases implements driver.PurchaseEnabler.
func (s *surface) EnablePurchases() {
	macPurchaseOnce.Do(func() {
		if own != nil && own.engine != nil {
			apple.SetPurchaseUpdates(own.engine.Dispatch)
		} else if s != nil && s.engine != nil {
			apple.SetPurchaseUpdates(s.engine.Dispatch)
		}
	})
	purchases.Enable(func(s *surface, it *driver.MountItem) {
		apple.HandlePurchase(it, s.window, s.engine.Dispatch)
	})
}

// EnableNowPlaying implements driver.NowPlayingEnabler.
func (*surface) EnableNowPlaying() {
	apple.EnableHTTP(macCacheDir)
	nowPlayings.Enable(func(s *surface, revision uint32, update *driver.NowPlayingUpdate) {
		if update == nil {
			apple.ClearNowPlaying(s)
			return
		}
		if !s.closed {
			apple.SetNowPlaying(s, revision, update, s.engine.Dispatch)
		}
	})
	nowPlayingClears.Enable(func(s *surface) { apple.ClearNowPlaying(s) })
}

// EnableNotifications implements driver.NotificationEnabler.
func (s *surface) EnableNotifications() {
	apple.EnableHTTP(macCacheDir)
	macNotifyOnce.Do(func() {
		if own != nil && own.engine != nil {
			apple.SetNotificationPress(own.engine.Dispatch)
		} else if s != nil && s.engine != nil {
			apple.SetNotificationPress(s.engine.Dispatch)
		}
	})
	notifications.Enable((*surface).notify)
}

// EnableBiometric implements driver.BiometricEnabler.
func (*surface) EnableBiometric() {
	biometrics.Enable(func(s *surface, it *driver.MountItem) {
		apple.HandleBiometric(it, s.engine.Dispatch)
	})
}

// EnableSpeak implements driver.SpeakEnabler.
func (*surface) EnableSpeak() {
	speaks.Enable(func(s *surface, it *driver.MountItem) {
		apple.HandleSpeak(it.Count, *it.Speak(), s.engine.Dispatch)
	})
}

// EnableDiscovery implements driver.DiscoveryEnabler.
func (*surface) EnableDiscovery() {
	discoveries.Enable(func(s *surface, it *driver.MountItem) {
		s.discovery.Handle(it, s.engine.Dispatch)
	})
	discoveryCloses.Enable(func(s *surface) { s.discovery.Close() })
}

// EnableAppleSignIn implements driver.AppleSignInEnabler.
func (*surface) EnableAppleSignIn() {
	appleSignIns.Enable(func(s *surface, it *driver.MountItem) {
		apple.HandleAppleSignIn(it, s.window, s.engine.Dispatch)
	})
}

// EnableCapture implements driver.CaptureEnabler.
func (*surface) EnableCapture() {
	captures.Enable((*surface).capture)
}

// EnableQuickLook implements driver.QuickLookEnabler.
func (*surface) EnableQuickLook() {
	quickLooks.Enable(func(s *surface, it *driver.MountItem) {
		if it.Kind == driver.ItemLookUp {
			s.lookUp(it.Value, it.Frame)
		} else {
			quickLook(it.QuickLook())
		}
	})
}

// EnableFilePickers implements driver.FilePickerEnabler.
func (*surface) EnableFilePickers() {
	filePickers.Enable((*surface).handleFilePicker)
}

func (s *surface) handleFilePicker(it *driver.MountItem) {
	switch it.Kind {
	case driver.ItemPickImages:
		s.pickImages(*it.Pick(), it.Count)
	case driver.ItemPickMedia:
		s.pickMedia(*it.Media(), it.Count)
	case driver.ItemPickFiles:
		s.pickFiles(*it.Files(), it.Count)
	case driver.ItemPickDirectories:
		s.pickDirectories(*it.Directories(), it.Count)
	case driver.ItemOpenDirectory:
		apple.HandleOpenDirectory(it.Value, it.On, it.Count, true, s.engine.Dispatch)
	case driver.ItemReleaseDirectory:
		apple.HandleReleaseDirectory(it.Value, it.Count, s.engine.Dispatch)
	case driver.ItemPickScreenColor:
		s.pickScreenColor(it.Count)
	case driver.ItemOpenFile:
		s.openFile(*it.Open(), it.Count)
	case driver.ItemRevealFile:
		s.revealFile(*it.Open(), it.Count)
	case driver.ItemTrashFile:
		s.trashFile(*it.Open(), it.Count)
	case driver.ItemShare:
		s.share(*it.Share(), it.Count)
	case driver.ItemSaveFile:
		s.saveFile(*it.Save(), it.Count)
	}
}

// EnablePointerLock implements driver.PointerLockEnabler.
func (*surface) EnablePointerLock() {
	pointerLocks.Enable((*surface).pointerLock)
	pointerLockReleases.Enable((*surface).releasePointer)
	pointerLockMotions.Enable((*surface).pointerMotion)
}

// EnableReview implements driver.ReviewEnabler.
func (*surface) EnableReview() {
	reviews.Enable(func() { apple.RequestReview(0) })
}

// EnableDiskSpace implements driver.DiskSpaceEnabler.
func (*surface) EnableDiskSpace() {
	diskSpaces.Enable(func(s *surface, it *driver.MountItem) {
		go apple.DiskSpace(it.Value, it.Count, true, s.engine.Dispatch)
	})
}

// EnableAwake implements driver.AwakeEnabler.
func (*surface) EnableAwake() {
	awakes.Enable(func(s *surface, it *driver.MountItem) {
		if it.Kind == driver.ItemKeepAwake {
			if it.Awake() != nil && !s.closed {
				s.awake.take(it.Count, *it.Awake())
			}
		} else {
			s.awake.release(it.Count)
		}
	})
	awakeReleases.Enable(func(s *surface) { s.awake.releaseAll() })
}

// EnableCustomCursors implements driver.CustomCursorEnabler.
func (*surface) EnableCustomCursors() {
	apple.EnableHTTP(macCacheDir)
	customCursors.Enable((*surface).customNSCursor)
}

// EnableTrays implements driver.TrayEnabler.
func (*surface) EnableTrays() {
	trayApplies.Enable((*surface).applyTray)
	trayMenus.Enable((*surface).trayMenu)
	trayRemoves.Enable(removeTrays)
	trayShows.Enable((*tray).show)
}

// EnableCanvasImages implements driver.CanvasImageEnabler.
func (*surface) EnableCanvasImages() {
	apple.EnableHTTP(macCacheDir)
	apple.EnableCanvasImages()
	canvasImageKeeps.Enable(func(s *surface, key string) { apple.KeepCanvasImage(s, key) })
	canvasImageReleases.Enable(func(s *surface, key string) { apple.ReleaseCanvasImage(s, key) })
	canvasImageClear.Enable(func(s *surface) { apple.ReleaseCanvasImages(s) })
	canvasImageLimit.Enable(apple.SetImageCacheLimit)
	canvasImageTrim.Enable(apple.TrimCanvasImages)
}

// EnableCanvasVertices implements driver.CanvasVerticesEnabler.
func (*surface) EnableCanvasVertices() {
	apple.EnableCanvasVertices()
}

// EnableRenderDrawing implements driver.RenderDrawingEnabler.
func (*surface) EnableRenderDrawing() {
	apple.EnableHTTP(macCacheDir)
	renderDrawings.Enable(func(s *surface, count uint32, req *driver.RenderDrawingRequest) {
		apple.RenderDrawingAsync(req, count, s.engine.Dispatch)
	})
}

// EnableOffscreen implements driver.OffscreenEnabler.
func (*surface) EnableOffscreen() {
	offscreenReleases.Enable(apple.ReleaseOffscreen)
}

// EnableAlerts implements driver.AlertEnabler.
func (*surface) EnableAlerts() { alerts.Enable((*surface).alert) }

func (s *surface) releasePointerIfLocked(report bool) {
	if release, ok := pointerLockReleases.Get(); ok {
		release(s, report)
	}
}

// applyMenuIcon attaches icon to an NSMenuItem once an app has given a menu item an icon (EnableMenuIcons): until then no menu has one, and the decoders stay unlinked.
func applyMenuIcon(it objc.ID, icon driver.MenuIcon) {
	if set, ok := menuIcons.Get(); ok && !icon.Empty() {
		set(it, icon)
	}
}
