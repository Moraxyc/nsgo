//go:build windows

package windows

// A backdrop material (Style.BackdropMaterial with a backdrop blur) in an
// overlay shown past its window draws the system's blur of what is behind
// the popup window, as NSH's windows backdrop does in popups (#5559): a
// Direct2D blur there reads only the popup's own cleared pixels. The blur
// is a host backdrop brush, a Windows.UI.Composition object, which cannot
// go into a DirectComposition tree. A window has two composition slots,
// below its child windows and above them, one target each; the popup's
// DirectComposition target takes the upper one, so a
// Windows.UI.Composition target in the lower one holds a sprite of the
// brush per material view, under everything the popup draws, placed after
// each frame where the frame drew the view, clipped to its rounded box.

import (
	"math"
	"sync"
	"syscall"
	"unsafe"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/logging"
)

const (
	// hostBackdropBuild is Windows 11's first build, the first to give a
	// window's own composition a host backdrop brush.
	hostBackdropBuild = 22000

	dwmwaUseHostBackdropBrush = 17

	// Windows.UI.Composition vtable slots, after IInspectable's six.
	compositorCreateContainerVisual         = 9  // ICompositor
	compositorCreateSpriteVisual            = 22 // ICompositor
	compositor3CreateHostBackdropBrush      = 6  // ICompositor3
	compositor5CreateRoundedRectangle       = 20 // ICompositor5
	compositor6CreateGeometricClipWithGeom  = 7  // ICompositor6
	desktopInteropCreateDesktopWindowTarget = 3  // ICompositorDesktopInterop, after IUnknown's three
	compositionTargetSetRoot                = 7  // ICompositionTarget
	visualSetClipWUC                        = 15 // IVisual
	visualSetOpacityWUC                     = 23 // IVisual
	visualSetSizeWUC                        = 36 // IVisual
	containerVisualChildren                 = 6  // IContainerVisual
	visualCollectionInsertAtTop             = 9  // IVisualCollection
	visualCollectionRemove                  = 11 // IVisualCollection
	spriteVisualSetBrush                    = 7  // ISpriteVisual
	roundedRectSetCornerRadius              = 7  // ICompositionRoundedRectangleGeometry
	roundedRectSetOffset                    = 9  // ICompositionRoundedRectangleGeometry
	roundedRectSetSize                      = 11 // ICompositionRoundedRectangleGeometry

	capabilitiesInteropGetForWindow = 6 // ICompositionCapabilitiesInteropFactory
	capabilitiesAreEffectsFast      = 7 // ICompositionCapabilities

	dqTypeThreadCurrent = 2 // DQTYPE_THREAD_CURRENT
	dqtatComNone        = 0 // DQTAT_COM_NONE
)

var (
	coreMessaging                     = syscall.NewLazyDLL("CoreMessaging.dll")
	createDispatcherQueueController   = coreMessaging.NewProc("CreateDispatcherQueueController")
	iidCompositionCapabilitiesInterop = parseGUID("2c9db356-e70d-4642-8298-bc4aa5b4865c")
	iidCompositor                     = parseGUID("b403ca50-7f8c-4e83-985f-cc45060036d8")
	iidCompositor3                    = parseGUID("c9dd8ef0-6eb1-4e3c-a658-675d9c64d4ab")
	iidCompositor5                    = parseGUID("48ea31ad-7fcd-4076-a79c-90cc4b852c9b")
	iidCompositor6                    = parseGUID("7a38b2bd-cec8-4eeb-830f-d8d07aedebc3")
	iidCompositorDesktopInterop       = parseGUID("29e691fa-4567-4dca-b319-d0f207eb6807")
	iidCompositionTarget              = parseGUID("a1bea8ba-d726-4663-8129-6b5e7927ffa6")
	iidVisual                         = parseGUID("117e202d-a859-4c89-873b-c2aa566788e3")
	iidContainerVisual                = parseGUID("02f6bc74-ed20-4773-afe6-d49b4a93db32")
	iidSpriteVisual                   = parseGUID("08e05581-1ad1-4f97-9757-402d76e4233b")
	iidCompositionBrush               = parseGUID("ab0d7608-30c0-40e9-b568-b60a6bd1fb46")
	iidCompositionClip                = parseGUID("1ccd2a52-cfc7-4ace-9983-146bb8eb6a3c")
	iidCompositionGeometry            = parseGUID("e985217c-6a17-4207-abd8-5fd3dd612a9d")
	iidCompositionRoundedRectGeometry = parseGUID("8770c822-1d50-4b8b-b013-7c9a0e46935f")
)

// hostBackdrops reports whether a window's own composition can show the
// host backdrop brush: Windows 11 and later.
func hostBackdrops() bool { return windowsBuild() >= hostBackdropBuild }

// popupMaterials reports whether the host backdrop brush shows a blur in
// w's popups now. DWM draws it solid dark, whatever the appearance, where
// it does not blur: with transparency effects off, in high contrast, while
// the battery saver is on, and without a GPU fast enough, as in a virtual
// machine. Tests replace it.
var popupMaterials = func(w *window) bool {
	return hostBackdrops() &&
		blursBackdrops(regDWORD(personalizeRegPath, "EnableTransparency", 1) != 0, highContrastEnabled(), lowPowerMode()) &&
		effectsFast(w.hwnd)
}

// fastEffects caches effectsFast until the displays change.
var fastEffects struct{ known, fast bool }

// effectsFast reports whether the compositor draws effects such as blurs on
// hwnd's display at speed, as CompositionCapabilities has it: false on the
// software renderer and in remote sessions.
func effectsFast(hwnd uintptr) bool {
	c := &fastEffects
	if c.known || hwnd == 0 {
		return c.fast
	}
	c.known = true
	factory := activationFactory("Windows.UI.Composition.CompositionCapabilities", &iidCompositionCapabilitiesInterop)
	if factory == nil {
		return false
	}
	defer factory.release()
	var capabilities *comObject
	if failed(factory.call(capabilitiesInteropGetForWindow, hwnd, uintptr(unsafe.Pointer(&capabilities)))) || capabilities == nil {
		return false
	}
	defer capabilities.release()
	var fast byte
	c.fast = !failed(capabilities.call(capabilitiesAreEffectsFast, uintptr(unsafe.Pointer(&fast)))) && fast != 0
	return c.fast
}

// drawsMaterial reports whether s asks for a system material behind the
// view: a backdrop blur with a material other than BackdropUltraThin, as
// macOS draws one.
func drawsMaterial(s *driver.ViewStyle) bool {
	if s.Effects == nil || s.Glass != driver.GlassNone || s.Material == driver.BackdropUltraThin {
		return false
	}
	_, _, blur, _ := driver.SplitFilters(s.Effects.BackdropFilters)
	return blur > 0
}

// backdropPlacement is where a frame drew a material view, in the popup's
// pixels: its box, the radius of its corners, and its opacity.
type backdropPlacement struct {
	left, top, width, height float32
	radius                   float32
	alpha                    float32
}

// placeBackdrop is where world puts a view of size width by height with
// corners of radius, all in points, at alpha, in pixels at scale: around
// the box it maps to, its radius scaled by how much world scales.
func placeBackdrop(world matrix, width, height, radius, alpha, scale float32) backdropPlacement {
	x0, y0 := math.Inf(1), math.Inf(1)
	x1, y1 := math.Inf(-1), math.Inf(-1)
	for _, c := range [4][2]float64{{0, 0}, {float64(width), 0}, {0, float64(height)}, {float64(width), float64(height)}} {
		x, y := world.apply(c[0], c[1])
		x0, y0, x1, y1 = min(x0, x), min(y0, y), max(x1, x), max(y1, y)
	}
	k := float64(scale)
	r := float32(float64(radius) * world.stretch() * k)
	w, h := float32((x1-x0)*k), float32((y1-y0)*k)
	return backdropPlacement{left: float32(x0 * k), top: float32(y0 * k), width: w, height: h,
		radius: max(min(r, w/2, h/2), 0), alpha: min(max(alpha, 0), 1)}
}

// wucCompositor is the UI thread's Windows.UI.Composition compositor and
// its dispatcher queue, made with the first host backdrop.
var wucCompositor struct {
	once                   sync.Once
	compositor, controller *comObject
}

// compositorWUC returns the thread's compositor, nil where Windows has none.
func compositorWUC() *comObject {
	c := &wucCompositor
	c.once.Do(func() {
		if createDispatcherQueueController.Find() == nil {
			// The compositor needs a dispatcher queue on its thread; a thread
			// that has one keeps it, and this call then fails.
			opts := [3]uint32{12, dqTypeThreadCurrent, dqtatComNone}
			createDispatcherQueueController.Call(uintptr(unsafe.Pointer(&opts)), uintptr(unsafe.Pointer(&c.controller)))
		}
		c.compositor = activate("Windows.UI.Composition.Compositor", &iidCompositor)
	})
	return c.compositor
}

// hostBackdrop is the blur under one popup window's material views: a
// target in the window's lower slot, and a sprite of the brush per view.
type hostBackdrop struct {
	target, root, children, brush *comObject
	sprites                       []*backdropSprite
	// width and height are the window's client size, in pixels, which
	// each sprite covers.
	width, height float32
}

// backdropSprite is one view's blur: a sprite of the brush covering the
// window, clipped to the view's rounded box.
type backdropSprite struct {
	sprite, visual, geometry *comObject
	applied                  backdropPlacement
	placed                   bool
}

// newHostBackdrop makes the blur for hwnd, whose lower slot must be free,
// nil where it cannot.
func newHostBackdrop(hwnd uintptr) *hostBackdrop {
	if !hostBackdrops() {
		return nil
	}
	c := compositorWUC()
	if c == nil {
		return nil
	}
	b := &hostBackdrop{}
	fail := func(what string) *hostBackdrop {
		logging.Warnf("nsgo: a popup's backdrop material shows no blur: %s", what)
		b.release()
		return nil
	}
	var container *comObject
	if failed(c.call(compositorCreateContainerVisual, uintptr(unsafe.Pointer(&container)))) || container == nil {
		return fail("no container visual")
	}
	b.root = container.query(&iidVisual)
	cv := container.query(&iidContainerVisual)
	container.release()
	if b.root == nil || cv == nil {
		releaseAll(&cv)
		return fail("no container visual")
	}
	cv.call(containerVisualChildren, uintptr(unsafe.Pointer(&b.children)))
	cv.release()
	if b.children == nil {
		return fail("no visual collection")
	}
	c3 := c.query(&iidCompositor3)
	if c3 == nil {
		return fail("no host backdrop brush")
	}
	var brush *comObject
	c3.call(compositor3CreateHostBackdropBrush, uintptr(unsafe.Pointer(&brush)))
	c3.release()
	if brush == nil {
		return fail("no host backdrop brush")
	}
	b.brush = brush.query(&iidCompositionBrush)
	brush.release()
	interop := c.query(&iidCompositorDesktopInterop)
	if b.brush == nil || interop == nil {
		releaseAll(&interop)
		return fail("no desktop composition target")
	}
	var target *comObject
	interop.call(desktopInteropCreateDesktopWindowTarget, hwnd, 0, uintptr(unsafe.Pointer(&target)))
	interop.release()
	if target == nil {
		return fail("no desktop composition target")
	}
	b.target = target.query(&iidCompositionTarget)
	target.release()
	if b.target == nil {
		return fail("no desktop composition target")
	}
	enable := int32(1)
	if hr, _, _ := dwmSetWindowAttribute.Call(hwnd, dwmwaUseHostBackdropBrush, uintptr(unsafe.Pointer(&enable)), 4); failed(hr) {
		return fail("DWM refused the host backdrop brush")
	}
	if failed(b.target.call(compositionTargetSetRoot, b.root.ptr())) {
		return fail("the composition target took no root")
	}
	return b
}

// place shows the blur at each of at, where a frame drew the material
// views in paint order, over a window width by height pixels, making or
// dropping sprites as needed.
func (b *hostBackdrop) place(at []backdropPlacement, width, height float32) {
	for len(b.sprites) > len(at) {
		s := b.sprites[len(b.sprites)-1]
		b.sprites = b.sprites[:len(b.sprites)-1]
		b.children.call(visualCollectionRemove, s.visual.ptr())
		s.release()
	}
	resized := width != b.width || height != b.height
	b.width, b.height = width, height
	for len(b.sprites) < len(at) {
		s := b.newSprite()
		if s == nil {
			return
		}
		b.children.call(visualCollectionInsertAtTop, s.visual.ptr())
		b.sprites = append(b.sprites, s)
	}
	for i, s := range b.sprites {
		p := at[i]
		if resized || !s.placed {
			s.visual.callPoint(visualSetSizeWUC, width, height)
		}
		if s.placed && s.applied == p {
			continue
		}
		s.geometry.callPoint(roundedRectSetOffset, p.left, p.top)
		s.geometry.callPoint(roundedRectSetSize, p.width, p.height)
		s.geometry.callPoint(roundedRectSetCornerRadius, p.radius, p.radius)
		s.visual.callF(visualSetOpacityWUC, 1, f32(p.alpha))
		s.applied, s.placed = p, true
	}
}

// newSprite makes a sprite of the brush clipped to a rounded rectangle.
func (b *hostBackdrop) newSprite() *backdropSprite {
	c := compositorWUC()
	c5, c6 := c.query(&iidCompositor5), c.query(&iidCompositor6)
	defer releaseAll(&c5, &c6)
	if c5 == nil || c6 == nil {
		return nil
	}
	s := &backdropSprite{}
	var sprite, rounded, clip *comObject
	if failed(c.call(compositorCreateSpriteVisual, uintptr(unsafe.Pointer(&sprite)))) || sprite == nil {
		return nil
	}
	s.sprite = sprite.query(&iidSpriteVisual)
	s.visual = sprite.query(&iidVisual)
	sprite.release()
	c5.call(compositor5CreateRoundedRectangle, uintptr(unsafe.Pointer(&rounded)))
	if s.sprite == nil || s.visual == nil || rounded == nil {
		releaseAll(&rounded)
		s.release()
		return nil
	}
	s.geometry = rounded.query(&iidCompositionRoundedRectGeometry)
	geometry := rounded.query(&iidCompositionGeometry)
	rounded.release()
	if s.geometry == nil || geometry == nil {
		releaseAll(&geometry)
		s.release()
		return nil
	}
	c6.call(compositor6CreateGeometricClipWithGeom, geometry.ptr(), uintptr(unsafe.Pointer(&clip)))
	geometry.release()
	var asClip *comObject
	if clip != nil {
		asClip = clip.query(&iidCompositionClip)
		clip.release()
	}
	if asClip == nil {
		s.release()
		return nil
	}
	s.visual.call(visualSetClipWUC, asClip.ptr())
	asClip.release()
	s.sprite.call(spriteVisualSetBrush, b.brush.ptr())
	return s
}

func (s *backdropSprite) release() { releaseAll(&s.geometry, &s.visual, &s.sprite) }

// release takes the blur away.
func (b *hostBackdrop) release() {
	for _, s := range b.sprites {
		s.release()
	}
	b.sprites = nil
	if b.target != nil {
		b.target.call(compositionTargetSetRoot, 0)
	}
	releaseAll(&b.children, &b.root, &b.brush, &b.target)
}
