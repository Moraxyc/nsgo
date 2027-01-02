package driver

import "sync/atomic"

// Feature enablers let each backend link its shader, canvas, video, web view, native-component and GPU-view code only into apps that use one (docs/architecture/layers.md, What an app links).
//
// Core's element mount methods type-assert the tree's TextEngine (unwrapping wrappers via PlatformUnwrapper) to the matching interface and call its method before the batch commits. When an app never uses that element, no reachable call site mentions the interface method, so Go's linker drops the backend's implementation and everything reachable only through it.

// PlatformUnwrapper returns the wrapped backend platform so core can reach its optional feature enablers without the wrapper referencing them.
type PlatformUnwrapper interface {
	UnwrapPlatform() any
}

// ShaderEnabler is implemented by backends whose shader handling links on demand.
type ShaderEnabler interface {
	EnableShaders()
}

// CanvasEnabler is implemented by backends whose canvas drawing links on demand.
type CanvasEnabler interface {
	EnableCanvas()
}

// CanvasShaderEnabler is implemented by backends whose canvases shade
// with programs (Drawing.DrawShader, Drawing.SetShader) through code that
// links on demand.
type CanvasShaderEnabler interface {
	EnableCanvasShaders()
}

// CanvasImageEnabler is implemented by backends whose canvas image drawing
// (DrawImage, DrawAtlas, KeepImage, SetImageCacheLimit) links on demand.
type CanvasImageEnabler interface {
	EnableCanvasImages()
}

// CanvasVerticesEnabler is implemented by backends whose canvas triangle-mesh
// rasterization (DrawVertices / canvasmesh) links on demand.
type CanvasVerticesEnabler interface {
	EnableCanvasVertices()
}

// RenderDrawingEnabler is implemented by backends whose offscreen drawing
// capture (ItemRenderDrawing) links on demand.
type RenderDrawingEnabler interface {
	EnableRenderDrawing()
}

// OffscreenEnabler is implemented by backends whose offscreen canvas targets
// (ItemReleaseOffscreen) link on demand.
type OffscreenEnabler interface {
	EnableOffscreen()
}

var (
	canvasImagesHook   atomic.Pointer[func(any)]
	canvasVerticesHook atomic.Pointer[func(any)]
)

var (
	enableCanvasImagesFn = func(p any) {
		if e, ok := p.(CanvasImageEnabler); ok {
			e.EnableCanvasImages()
		}
	}
	enableCanvasVerticesFn = func(p any) {
		if e, ok := p.(CanvasVerticesEnabler); ok {
			e.EnableCanvasVertices()
		}
	}
)

// MarkCanvasImagesUsed records that a reachable drawing or shader uses images,
// allowing MaybeEnableCanvasImages to enable canvas image decoding on demand.
func MarkCanvasImagesUsed() {
	canvasImagesHook.CompareAndSwap(nil, &enableCanvasImagesFn)
}

// MaybeEnableCanvasImages enables canvas image decoding on p if any reachable
// Drawing call has added an image.
func MaybeEnableCanvasImages(p any) {
	if fn := canvasImagesHook.Load(); fn != nil {
		(*fn)(p)
	}
}

// MaybeEnableCanvasVertices enables canvas triangle-mesh rasterization on p if
// any reachable Drawing call has recorded DrawVertices.
func MaybeEnableCanvasVertices(p any) {
	if fn := canvasVerticesHook.Load(); fn != nil {
		(*fn)(p)
	}
}

// VideoEnabler is implemented by backends whose video player links on demand.
type VideoEnabler interface {
	EnableVideo()
}

// WebViewEnabler is implemented by backends whose web view links on demand.
type WebViewEnabler interface {
	EnableWebView()
}

// NativeEnabler is implemented by backends whose native-component bridge links on demand.
type NativeEnabler interface {
	EnableNative()
}

// GPUEnabler is implemented by backends whose GPU view handling links on demand.
type GPUEnabler interface {
	EnableGPU()
}

// Service enablers let a backend link a service's handling only into apps that ask for it, as the feature enablers do for elements: core's call that sends the service's first item type-asserts the platform to the enabler and calls it before the batch commits.

// Service holds the handler of a service an app asks for, which the backend's enabler stores as core first sends the service's item: until then the backend reaches none of the service's code, so an app that never asks links none of it.
type Service[F any] struct{ handle atomic.Pointer[F] }

// Enable stores f, unless an earlier call stored one.
func (s *Service[F]) Enable(f F) {
	if s.handle.Load() == nil {
		s.handle.Store(&f)
	}
}

// Get returns the handler, or false before the service is enabled.
func (s *Service[F]) Get() (F, bool) {
	if f := s.handle.Load(); f != nil {
		return *f, true
	}
	var zero F
	return zero, false
}

// AuthSessionEnabler is implemented by backends whose sign-in sessions (ItemAuthSession) link on demand.
type AuthSessionEnabler interface {
	EnableAuthSessions()
}

// ClipboardImageEnabler is implemented by backends whose image copying (ItemSetClipboardImage) links on demand.
type ClipboardImageEnabler interface {
	EnableClipboardImages()
}

// AudioEnabler is implemented by backends whose sounds and players (ItemAudio) link on demand.
type AudioEnabler interface {
	EnableAudio()
}

// PermissionEnabler is implemented by backends whose permission checks, prompts and guides (ItemPermission) link on demand.
type PermissionEnabler interface {
	EnablePermissions()
}

// SensorEnabler is implemented by backends whose motion and location sensors (ItemSensor) link on demand.
type SensorEnabler interface {
	EnableSensors()
}

// SpeechEnabler is implemented by backends whose speech recognition (ItemSpeech) links on demand.
type SpeechEnabler interface {
	EnableSpeech()
}

// CameraEnabler is implemented by backends whose camera, which takes photos (ItemTakePhoto) and scans codes (ItemScanCode), links on demand.
type CameraEnabler interface {
	EnableCamera()
}

// ImageEnabler is implemented by backends whose Image views, which load and decode their sources, link on demand.
type ImageEnabler interface {
	EnableImages()
}

// ImageSizeEnabler is implemented by backends whose image size reads (ItemImageInfo) link on demand.
type ImageSizeEnabler interface {
	EnableImageSizes()
}

// MenuIconEnabler is implemented by backends whose menu items' icons (MenuEntry.Icon) decode through code that links on demand.
type MenuIconEnabler interface {
	EnableMenuIcons()
}

// ViewMenuIconEnabler is MenuIconEnabler for the menus views open (ItemViewMenu), which iOS alone has: any app may show one, so other backends leave it out to keep their menu icons unlinked.
type ViewMenuIconEnabler interface {
	EnableViewMenuIcons()
}

// DownloadEnabler is implemented by backends whose background download host links on demand.
type DownloadEnabler interface {
	EnableDownloads()
}

// PurchaseEnabler is implemented by backends whose in-app purchase handling (ItemPurchase) links on demand.
type PurchaseEnabler interface {
	EnablePurchases()
}

// AgeRangeEnabler is implemented by backends whose platform age-signal handling (ItemAgeRange) links on demand.
type AgeRangeEnabler interface {
	EnableAgeRange()
}

// NowPlayingEnabler is implemented by backends whose Now Playing media controls (ItemNowPlaying) link on demand.
type NowPlayingEnabler interface {
	EnableNowPlaying()
}

// NotificationEnabler is implemented by backends whose notifications, badges and task progress link on demand.
type NotificationEnabler interface {
	EnableNotifications()
}

// BiometricEnabler is implemented by backends whose biometric authentication links on demand.
type BiometricEnabler interface {
	EnableBiometric()
}

// SpeakEnabler is implemented by backends whose text-to-speech (ItemSpeak) links on demand.
type SpeakEnabler interface {
	EnableSpeak()
}

// DiscoveryEnabler is implemented by backends whose local network service discovery (ItemDiscovery) links on demand.
type DiscoveryEnabler interface {
	EnableDiscovery()
}

// AppleSignInEnabler is implemented by backends whose Sign in with Apple handling links on demand.
type AppleSignInEnabler interface {
	EnableAppleSignIn()
}

// GoogleSignInEnabler is implemented by backends whose Google ID sign-in handling (ItemSignInWithGoogle) links on demand.
type GoogleSignInEnabler interface {
	EnableGoogleSignIn()
}

// CaptureEnabler is implemented by backends whose view/window screenshot capture (ItemCapture) links on demand.
type CaptureEnabler interface {
	EnableCapture()
}

// QuickLookEnabler is implemented by backends whose QuickLook and Look Up panels link on demand.
type QuickLookEnabler interface {
	EnableQuickLook()
}

// FilePickerEnabler is implemented by backends whose file/image/directory pickers, save dialogs, file operations, sharing and screen color picker link on demand.
type FilePickerEnabler interface {
	EnableFilePickers()
}

// PointerLockEnabler is implemented by backends whose pointer lock (ItemPointerLock) links on demand.
type PointerLockEnabler interface {
	EnablePointerLock()
}

// ReviewEnabler is implemented by backends whose in-app review prompts (ItemRequestReview) link on demand.
type ReviewEnabler interface {
	EnableReview()
}

// DiskSpaceEnabler is implemented by backends whose disk space queries (ItemDiskSpace) link on demand.
type DiskSpaceEnabler interface {
	EnableDiskSpace()
}

// AwakeEnabler is implemented by backends whose power/sleep assertions (ItemKeepAwake/ItemReleaseAwake) link on demand.
type AwakeEnabler interface {
	EnableAwake()
}

// BackgroundTimeEnabler is implemented by backends whose background time holds (ItemHoldBackgroundTime/ItemReleaseBackgroundTime) link on demand.
type BackgroundTimeEnabler interface {
	EnableBackgroundTime()
}

// CustomCursorEnabler is implemented by backends whose custom image cursors (Style.CursorImage) link on demand.
type CustomCursorEnabler interface {
	EnableCustomCursors()
}

// TrayEnabler is implemented by backends whose system tray icons (ItemTray, ItemTrayMenu) link on demand.
type TrayEnabler interface {
	EnableTrays()
}

// AlertEnabler is implemented by backends whose native alert dialog links on demand.
type AlertEnabler interface {
	EnableAlerts()
}

// PopupMenuEnabler is implemented by backends that draw context menus (ItemPopupMenu) themselves, which link on demand.
type PopupMenuEnabler interface {
	EnablePopupMenus()
}

// GPUSubmitter is implemented by backends that run a GPU view's frames off the commit. Core connects it when an app mounts a GPU view, so the frame path links only then.
type GPUSubmitter interface {
	SubmitGPU(GPUFrame)
}

// AppRestarter is set by nsgo.Run (internal/backend) to a value implementing Restarter on desktops. Only core's Scope.Restart type-asserts it and takes its method, so, as with the feature enablers, an app that never restarts links none of what starting a process takes (os/exec).
var AppRestarter any

// Restarter starts the program again with args once this process has exited.
type Restarter interface {
	RestartApp(args []string) error
}
