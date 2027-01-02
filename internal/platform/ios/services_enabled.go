//go:build ios

package ios

import (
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
	Close()
}

// videoView is what a view showing a video holds, an *apple.Video, which only EnableVideo makes.
type videoView interface {
	Configure(*driver.VideoConfig)
	Seek(time.Duration)
	PictureInPictureCommand(uint32)
	SetHolder(objc.ID)
	Layout()
	SetPictureInPictureOwner(*apple.PictureInPicture, func())
	UpdatePictureInPictureFrame(bool) bool
	Close()
}

// audioHost is what a surface's audio manager holds, an *apple.Audio, which only EnableAudio makes.
type audioHost interface {
	Handle(uint32, *driver.AudioRequest)
	PausePlayers()
	Close()
}

// The services an app asks for, which their enablers store as core first sends their items (driver.Service).
var (
	images              driver.Service[func(*surface, *view) imageView]
	authSessions        driver.Service[func(*surface, *driver.MountItem)]
	clipboardImages     driver.Service[func([]byte)]
	audios              driver.Service[func(*surface, *driver.MountItem)]
	permissions         driver.Service[func(*surface, uint32, driver.PermissionRequest)]
	sensorRuns          driver.Service[func(*surface, *driver.MountItem)]
	speeches            driver.Service[func(*surface, *driver.MountItem)]
	cameras             driver.Service[func(*surface, *driver.MountItem)]
	imageSizes          driver.Service[func(*surface, *driver.MountItem)]
	canvasImageKeeps    driver.Service[func(*surface, string)]
	canvasImageReleases driver.Service[func(*surface, string)]
	canvasImageClear    driver.Service[func(*surface)]
	canvasImageLimit    driver.Service[func(int64)]
	canvasImageTrim     driver.Service[func()]
	renderDrawings      driver.Service[func(*surface, uint32, *driver.RenderDrawingRequest)]
	releaseOffscreens   driver.Service[func(uint64)]
	purchases           driver.Service[func(*surface, *driver.MountItem)]
	ageRanges           driver.Service[func(*surface, *driver.MountItem)]
	notifications       driver.Service[func(*surface, *driver.MountItem)]
	biometrics          driver.Service[func(*surface, *driver.MountItem)]
	speaks              driver.Service[func(*surface, *driver.MountItem)]
	discoveries         driver.Service[func(*surface, *driver.MountItem)]
	discoveryClose      driver.Service[func(*surface)]
	appleSignIns        driver.Service[func(*surface, *driver.MountItem)]
	captures            driver.Service[func(*surface, driver.NodeID, uint32)]
	filePickers         driver.Service[func(*surface, *driver.MountItem)]
	reviews             driver.Service[func(*surface)]
	diskSpaces          driver.Service[func(*surface, *driver.MountItem)]
	awakeKeep           driver.Service[func(*surface, uint32, driver.KeepAwake)]
	awakeRelease        driver.Service[func(*surface, uint32)]
	awakeReleaseAll     driver.Service[func(*surface)]
	bgTimeHold          driver.Service[func(*surface, uint32, string)]
	bgTimeRelease       driver.Service[func(*surface, uint32)]
	bgTimeReleaseAll    driver.Service[func(*surface)]
	nowPlayings         driver.Service[func(*surface, uint32, *driver.NowPlayingUpdate)]
	nowPlayingClears    driver.Service[func(*surface)]
	menuBitmaps         driver.Service[func(driver.MenuIcon, float64, int) objc.ID]
	iosCacheDir         string
)

// EnableImages implements driver.ImageEnabler.
func (*surface) EnableImages() {
	apple.EnableHTTP(iosCacheDir)
	images.Enable(func(s *surface, v *view) imageView {
		iv := apple.NewImageView(v.native.Send(selLayer))
		iv.Dispatch = v.report
		iv.Changed = s.dirtyPictureInPictures
		return iv
	})
}

// EnableViewMenuIcons implements driver.ViewMenuIconEnabler.
func (*surface) EnableViewMenuIcons() { menuBitmaps.Enable(menuBitmap) }

// EnableImageSizes implements driver.ImageSizeEnabler.
func (*surface) EnableImageSizes() {
	apple.EnableHTTP(iosCacheDir)
	imageSizes.Enable(func(s *surface, it *driver.MountItem) { apple.ImageInfo(it, s.engine.Dispatch) })
}

// EnableAuthSessions implements driver.AuthSessionEnabler.
func (*surface) EnableAuthSessions() {
	authSessions.Enable(func(s *surface, it *driver.MountItem) {
		if onTV() {
			if ev, ok := driver.NoAuthSession(it); ok {
				s.engine.Dispatch(ev)
			}
		} else if it.Auth() != nil {
			apple.HandleAuthSession(it.Count, *it.Auth(), s.uiWindow, s.engine.Dispatch)
		}
	})
}

// EnableClipboardImages implements driver.ClipboardImageEnabler.
func (*surface) EnableClipboardImages() { clipboardImages.Enable(setClipboardImage) }

// EnableAudio implements driver.AudioEnabler.
func (*surface) EnableAudio() {
	apple.EnableHTTP(iosCacheDir)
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
	sensorRuns.Enable(func(s *surface, it *driver.MountItem) { s.sensors.Handle(it, s.engine.Dispatch, !onTV(), !onTV()) })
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

// EnableCanvasImages implements driver.CanvasImageEnabler.
func (*surface) EnableCanvasImages() {
	apple.EnableCanvasImages()
	canvasImageKeeps.Enable(func(s *surface, key string) { apple.KeepCanvasImage(s, key) })
	canvasImageReleases.Enable(func(s *surface, key string) { apple.ReleaseCanvasImage(s, key) })
	canvasImageClear.Enable(func(s *surface) { apple.ReleaseCanvasImages(s) })
	canvasImageLimit.Enable(apple.SetImageCacheLimit)
	canvasImageTrim.Enable(apple.TrimCanvasImages)
}

// EnableRenderDrawing implements driver.RenderDrawingEnabler.
func (*surface) EnableRenderDrawing() {
	renderDrawings.Enable(func(s *surface, count uint32, req *driver.RenderDrawingRequest) {
		apple.RenderDrawingAsync(req, count, s.engine.Dispatch)
	})
}

// EnableOffscreen implements driver.OffscreenEnabler.
func (*surface) EnableOffscreen() { releaseOffscreens.Enable(apple.ReleaseOffscreen) }

// EnablePurchases implements driver.PurchaseEnabler.
func (*surface) EnablePurchases() {
	purchases.Enable(func(s *surface, it *driver.MountItem) {
		apple.HandlePurchase(it, s.activeWindowScene(), s.engine.Dispatch)
	})
}

// EnableAgeRange implements driver.AgeRangeEnabler.
func (*surface) EnableAgeRange() {
	ageRanges.Enable(func(s *surface, it *driver.MountItem) {
		presentation := s.topController()
		if presentation == 0 {
			presentation = s.viewController()
		}
		if presentation == 0 {
			presentation = s.activeWindowScene()
		}
		apple.HandleAgeRange(it, presentation, s.engine.Dispatch)
	})
}

// EnableNotifications implements driver.NotificationEnabler.
func (*surface) EnableNotifications() {
	apple.EnableHTTP(iosCacheDir)
	notifications.Enable((*surface).notifyNotification)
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
	discoveryClose.Enable(func(s *surface) { s.discovery.Close() })
}

// EnableAppleSignIn implements driver.AppleSignInEnabler.
func (*surface) EnableAppleSignIn() {
	appleSignIns.Enable(func(s *surface, it *driver.MountItem) {
		apple.HandleAppleSignIn(it, s.native.Send(sel("window")), s.engine.Dispatch)
	})
}

// EnableCapture implements driver.CaptureEnabler.
func (*surface) EnableCapture() { captures.Enable((*surface).capture) }

// EnableFilePickers implements driver.FilePickerEnabler.
func (*surface) EnableFilePickers() {
	filePickers.Enable(func(s *surface, it *driver.MountItem) {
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
			apple.HandleOpenDirectory(it.Value, it.On, it.Count, false, s.engine.Dispatch)
		case driver.ItemReleaseDirectory:
			apple.HandleReleaseDirectory(it.Value, it.Count, s.engine.Dispatch)
		case driver.ItemOpenFile:
			s.openFile(*it.Open(), it.Count)
		case driver.ItemShare:
			s.share(*it.Share(), it.Count)
		case driver.ItemSaveFile:
			switch {
			case it.Save().Photo:
				s.savePhoto(*it.Save(), it.Count)
			case it.Save().Video:
				s.saveVideo(*it.Save(), it.Count)
			default:
				s.saveFile(*it.Save(), it.Count)
			}
		}
	})
}

// EnableReview implements driver.ReviewEnabler.
func (*surface) EnableReview() {
	reviews.Enable(func(s *surface) {
		if !onTV() {
			apple.RequestReview(s.activeWindowScene())
		}
	})
}

// EnableDiskSpace implements driver.DiskSpaceEnabler.
func (*surface) EnableDiskSpace() {
	diskSpaces.Enable(func(s *surface, it *driver.MountItem) {
		go apple.DiskSpace(it.Value, it.Count, !onTV(), s.engine.Dispatch)
	})
}

// EnableAwake implements driver.AwakeEnabler.
func (*surface) EnableAwake() {
	awakeKeep.Enable((*surface).keepAwake)
	awakeRelease.Enable((*surface).releaseAwake)
	awakeReleaseAll.Enable((*surface).releaseAllAwake)
}

// EnableBackgroundTime implements driver.BackgroundTimeEnabler.
func (*surface) EnableBackgroundTime() {
	bgTimeHold.Enable((*surface).holdBackgroundTime)
	bgTimeRelease.Enable((*surface).releaseBackgroundTime)
	bgTimeReleaseAll.Enable((*surface).releaseAllBackgroundTime)
}

// EnableNowPlaying implements driver.NowPlayingEnabler.
func (*surface) EnableNowPlaying() {
	apple.EnableHTTP(iosCacheDir)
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
