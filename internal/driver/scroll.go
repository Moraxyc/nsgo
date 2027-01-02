package driver

import (
	"math"
	"slices"
)

// ScrollBehavior is how a scroll view scrolls, as NSH's Scrollable props
// (React Native's ScrollView props) say: Scroll's Behavior. Its
// zero value scrolls freely, bounces and decelerates as the platform does.
type ScrollBehavior struct {
	// Paging stops at multiples of the viewport.
	Paging bool
	// SnapToInterval stops at multiples of this length; 0 turns it off.
	SnapToInterval Points
	// SnapToOffsets stops at these offsets.
	SnapToOffsets []Points
	// SnapToAlignment is the point of a SnapToInterval item that aligns
	// with the viewport.
	SnapToAlignment SnapAlignment
	// DisableIntervalMomentum moves a fling one snap point at most.
	DisableIntervalMomentum bool
	// DecelerationRate is the velocity a fling keeps per millisecond:
	// DecelerationNormal, DecelerationFast or between; 0 is the
	// platform's.
	DecelerationRate float32
	// NoScroll keeps the user from scrolling it (React Native's
	// scrollEnabled false); the app still can.
	NoScroll bool
	// NoBounces stops drags at the edges instead of rubber banding.
	NoBounces bool
	// ContentInset is room around the content that scrolls with it.
	ContentInset Edges
	// ScrollbarInset keeps the scroll bar this far from each edge, clear
	// of bars floating over the content, which still scrolls under them
	// (UIKit's scrollIndicatorInsets). Negative values count as 0. On iOS
	// it adds to the safe area, the system header and the keyboard, which
	// the bar keeps clear of by itself: over ui.TabShell's floating bar
	// give what ui.TabBarInset reaches past core.Insets. Android's bar
	// keeps clear of the header and the keyboard, not of the safe area.
	ScrollbarInset Edges
	// FadingEdge fades the scroll view's content (never its indicator or
	// built-in scroll bar) at the start and end of its scroll axis when
	// more content lies past each edge, capped at half the viewport.
	// Negative lengths count as 0.
	FadingEdge FadingEdge
	// KeyboardDismissMode is whether dragging dismisses the software
	// keyboard.
	KeyboardDismissMode KeyboardDismissMode
	// KeyboardShouldPersistTaps is whether a tap while the software
	// keyboard shows dismisses it. In nested scroll views the innermost
	// one's says; a long press dismisses nothing.
	KeyboardShouldPersistTaps KeyboardTaps
	// RefreshIndicator is the height of the app's own pull-to-refresh
	// indicator, drawn from a pull value, which replaces the platform's
	// spinner: a pull refreshes once it reaches it, and refreshing keeps
	// it above the content. 0 shows the platform's spinner.
	RefreshIndicator Points
}

// RefreshPull is how far past its top a released pull refreshes with the
// platform's spinner, and RefreshSpace the room the spinner keeps above
// the content while refreshing.
const (
	RefreshPull  Points = 64
	RefreshSpace Points = 56
)

// Desktop keyboard scrolling constants, shared by core and desktop backends.
const (
	// KeyScrollLine is the distance an arrow key scrolls in points.
	KeyScrollLine Points = 40
	// KeyScrollPage is the share of the viewport a page key scrolls.
	KeyScrollPage float32 = 0.875
	// KeyJumpPages is how many viewports away Home and End jump rather than animate.
	KeyJumpPages float32 = 3
)

// KeyMove describes a keyboard scroll step along one axis (EventKeyScroll).
type KeyMove struct {
	Kind  int
	Delta float32
}

// Sign returns the scroll direction of m: 1 toward the end, -1 toward the start,
// or 0 for a zero delta.
func (m KeyMove) Sign() float32 {
	switch m.Kind {
	case KeyMoveStart:
		return -1
	case KeyMoveEnd:
		return 1
	default:
		switch {
		case m.Delta > 0:
			return 1
		case m.Delta < 0:
			return -1
		}
		return 0
	}
}

// RefreshThreshold is how far past the top a released pull refreshes:
// the app's indicator's height, or the spinner's distance.
func (b *ScrollBehavior) RefreshThreshold() Points {
	if b.RefreshIndicator > 0 {
		return b.RefreshIndicator
	}
	return RefreshPull
}

// RefreshInset is the room kept above the content while it refreshes:
// the app's indicator's height, or the spinner's.
func (b *ScrollBehavior) RefreshInset() Points {
	if b.RefreshIndicator > 0 {
		return b.RefreshIndicator
	}
	return RefreshSpace
}

// BarInset is ScrollbarInset with no edge below 0.
func (b *ScrollBehavior) BarInset() Edges {
	in := b.ScrollbarInset
	return Edges{Top: max(in.Top, 0), Right: max(in.Right, 0), Bottom: max(in.Bottom, 0), Left: max(in.Left, 0)}
}

// Deceleration rates, as UIKit's.
const (
	DecelerationNormal float32 = 0.998
	DecelerationFast   float32 = 0.99
)

// SnapAlignment is where a snapped item sits in the viewport.
type SnapAlignment uint8

const (
	SnapStart SnapAlignment = iota
	SnapCenter
	SnapEnd
)

// KeyboardDismissMode is whether dragging a scroll view dismisses the
// software keyboard.
type KeyboardDismissMode uint8

// KeyboardTaps is what a tap in a scroll view does while the software
// keyboard shows.
type KeyboardTaps uint8

const (
	// KeyboardTapsNever dismisses the keyboard on any tap but one in a field. The tap still reaches what it lands on, before the page moves as the keyboard goes.
	KeyboardTapsNever KeyboardTaps = iota
	// KeyboardTapsAlways never dismisses it.
	KeyboardTapsAlways
	// KeyboardTapsHandled dismisses it unless something handles the tap.
	KeyboardTapsHandled
)

// SnapPoints returns the offsets, in order, a view snapping or paging
// along a viewport and content of those lengths stops at, or none when it
// does not snap. Backends without SnapTarget's hook, such as the web's
// CSS scroll snapping, mark them.
func (b *ScrollBehavior) SnapPoints(viewport, content Points) []Points {
	limit := max(content-viewport, 0)
	var points []Points
	switch {
	case b.SnapToInterval > 0:
		interval := b.SnapToInterval
		var shift Points // aligns the item at k * interval with the viewport
		switch b.SnapToAlignment {
		case SnapCenter:
			shift = (viewport - interval) / 2
		case SnapEnd:
			shift = viewport - interval
		}
		n := max(int(math.Ceil(float64((limit+shift)/interval))), 0)
		for i := 0; i <= n; i++ {
			points = append(points, min(max(Points(i)*interval-shift, 0), limit))
		}
	case len(b.SnapToOffsets) > 0:
		for _, o := range b.SnapToOffsets {
			points = append(points, min(max(o, 0), limit))
		}
		slices.Sort(points)
	case b.Paging:
		page := max(viewport, 1)
		n := int(math.Ceil(float64(limit / page)))
		for i := 0; i <= n; i++ {
			points = append(points, min(Points(i)*page, limit))
		}
	}
	return points
}

// Snaps reports whether flings end at snap points: snapping or paging.
func (b *ScrollBehavior) Snaps() bool {
	return b.Paging || b.SnapToInterval > 0 || len(b.SnapToOffsets) > 0
}

// Deceleration returns the velocity a fling keeps per millisecond:
// DecelerationRate, else DecelerationFast when it snaps and
// DecelerationNormal otherwise.
func (b *ScrollBehavior) Deceleration() float32 {
	switch {
	case b.DecelerationRate > 0 && b.DecelerationRate < 1:
		return b.DecelerationRate
	case b.Snaps():
		return DecelerationFast
	}
	return DecelerationNormal
}

// Projected returns where a glide from offset at velocity (points per
// millisecond) comes to rest, decelerating by rate per millisecond.
func Projected(offset Points, velocity, rate float32) Points {
	return offset - Points(velocity/float32(math.Log(float64(rate))))
}

// SnapTarget returns the snap point a fling ends at, as React Native's,
// and false when the view neither snaps nor pages. All values are along
// the main axis: offset is where the drag ended, projected where the
// fling would glide to (Projected), velocity its speed in points per
// millisecond (positive: the offset grows), for a viewport and content of
// those lengths. Pages, and DisableIntervalMomentum, move one snap point;
// other snapping rounds the projected offset in the fling's direction.
// Platforms call it, or Android's port, as the user lets go.
func (b *ScrollBehavior) SnapTarget(offset, projected Points, velocity float32, viewport, content Points) (Points, bool) {
	points := b.SnapPoints(viewport, content)
	if len(points) == 0 {
		return 0, false
	}
	limit := max(content-viewport, 0)
	const slow = 0.3 // slower releases settle at the nearest point
	step := b.DisableIntervalMomentum || b.Paging && b.SnapToInterval <= 0 && len(b.SnapToOffsets) == 0
	from := projected
	if step {
		from = offset
	}
	var target Points
	found := false
	switch {
	case velocity > slow:
		for _, p := range points {
			if step && p > from+0.5 || !step && p >= from-0.5 {
				target, found = p, true
				break
			}
		}
		if !found {
			target = limit
		}
	case velocity < -slow:
		for _, p := range slices.Backward(points) {
			if step && p < from-0.5 || !step && p <= from+0.5 {
				target, found = p, true
				break
			}
		}
		if !found {
			target = 0
		}
	default:
		target = points[0]
		for _, p := range points[1:] {
			if abs32(p-from) < abs32(target-from) {
				target = p
			}
		}
	}
	return target, true
}

func abs32(p Points) Points {
	if p < 0 {
		return -p
	}
	return p
}

// Equal reports whether b and o scroll the same.
func (b *ScrollBehavior) Equal(o *ScrollBehavior) bool {
	return b.Paging == o.Paging && b.SnapToInterval == o.SnapToInterval &&
		slices.Equal(b.SnapToOffsets, o.SnapToOffsets) && b.SnapToAlignment == o.SnapToAlignment &&
		b.DisableIntervalMomentum == o.DisableIntervalMomentum && b.DecelerationRate == o.DecelerationRate &&
		b.NoScroll == o.NoScroll && b.NoBounces == o.NoBounces && b.ContentInset == o.ContentInset &&
		b.ScrollbarInset == o.ScrollbarInset && b.FadingEdge == o.FadingEdge &&
		b.KeyboardDismissMode == o.KeyboardDismissMode && b.KeyboardShouldPersistTaps == o.KeyboardShouldPersistTaps &&
		b.RefreshIndicator == o.RefreshIndicator
}

// ZoomRequest is ItemZoomTo's: the scale to zoom to, and the content
// point (unzoomed) to show in the middle of the viewport, or nil to keep
// the middle where it is.
type ZoomRequest struct {
	Scale  float32
	Center *Point
}

// Zooms reports whether the content zooms: MaxZoomScale above
// MinZoomScale.
func (c *ScrollConfig) Zooms() bool { return c.MaxZoomScale > c.MinZoomScale }

// Equal reports whether c and o configure a scroll view the same.
func (c *ScrollConfig) Equal(o *ScrollConfig) bool {
	return c.Horizontal == o.Horizontal && c.HideIndicator == o.HideIndicator && c.Behavior.Equal(&o.Behavior) &&
		c.HeaderInset == o.HeaderInset &&
		c.Refreshable == o.Refreshable && c.Refreshing == o.Refreshing &&
		c.MinZoomScale == o.MinZoomScale && c.MaxZoomScale == o.MaxZoomScale && c.ZoomScale == o.ZoomScale &&
		c.NoBouncesZoom == o.NoBouncesZoom && c.NoPinchZoom == o.NoPinchZoom && c.CenterContent == o.CenterContent &&
		slices.EqualFunc(c.Edges[:], o.Edges[:], func(a, b ScrollEdge) bool { return a.Equal(&b) }) &&
		c.VirtualTotal == o.VirtualTotal && c.VirtualOrigin == o.VirtualOrigin
}

// ClampZoom returns z within c's zoom scales.
func (c *ScrollConfig) ClampZoom(z float32) float32 {
	return min(max(z, c.MinZoomScale), c.MaxZoomScale)
}

// FadingEdge sets how far a scroll view's content fades at the start
// (top, or left when horizontal) and end (bottom, or right when
// horizontal) of its scroll axis, in points. Negative values count as 0.
type FadingEdge struct {
	Start, End Points
}

// FadingEdgeBoth returns a FadingEdge with length at both ends.
func FadingEdgeBoth(length Points) FadingEdge {
	return FadingEdge{Start: length, End: length}
}

// IsNone reports whether neither end fades.
func (f FadingEdge) IsNone() bool {
	return !(f.Start > 0) && !(f.End > 0)
}

// EdgeFade is the content fade at one end of a scroll view's axis
// (FadingEdges): the content's opacity ramps linearly from 1-Strength
// at the edge to opaque Length points in.
type EdgeFade struct {
	Length   Points
	Strength float32
}

// EdgeOpacity returns the content's opacity at the edge itself.
func (f EdgeFade) EdgeOpacity() float32 { return 1 - f.Strength }

// IsVisible reports whether this edge draws any fade.
func (f EdgeFade) IsVisible() bool { return f.Length > 0 && f.Strength > 0 }

// FadingEdgeStrength returns how strongly the content fades at an edge
// with a fading edge length long and beyond points of content past that
// edge: 0 with none, growing linearly to 1 once beyond reaches length.
func FadingEdgeStrength(length, beyond Points) float32 {
	if !(length > 0) || beyond != beyond {
		return 0
	}
	return float32(min(max(beyond/length, 0), 1))
}

// FadingEdges returns the start (top/left) and end (bottom/right) fades
// of a scroll view's axis, viewport long, over content total long
// scrolled to offset (overscrolls count as nothing beyond that end).
// Each length is held to half the viewport so the two fades never
// overlap.
func FadingEdges(fade FadingEdge, viewport, total, offset Points) (start, end EdgeFade) {
	if !(viewport > 0) || total != total || offset != offset {
		return EdgeFade{}, EdgeFade{}
	}
	half := viewport / 2
	limit := max(total-viewport, 0)
	before := min(max(offset, 0), limit)
	after := min(max(limit-offset, 0), limit)
	makeEdge := func(length, beyond Points) EdgeFade {
		if !(length > 0) {
			return EdgeFade{}
		}
		l := min(length, half)
		return EdgeFade{Length: l, Strength: FadingEdgeStrength(l, beyond)}
	}
	return makeEdge(fade.Start, before), makeEdge(fade.End, after)
}

// FadingEdgeStops returns linear gradient mask stops along a scroll
// view's axis (from start to end across viewport, in 0..1 offsets)
// matching FadingEdges, or nil when neither edge fades.
func FadingEdgeStops(start, end EdgeFade, viewport Points) []GradientStop {
	if !(viewport > 0) || (!start.IsVisible() && !end.IsVisible()) {
		return nil
	}
	opaque := RGBA(0xffffff, 1)
	var stops []GradientStop
	if start.IsVisible() {
		stops = append(stops,
			GradientStop{Color: RGBA(0xffffff, start.EdgeOpacity()), Offset: 0},
			GradientStop{Color: opaque, Offset: float32(min(start.Length/viewport, 1))},
		)
	} else {
		stops = append(stops, GradientStop{Color: opaque, Offset: 0})
	}
	if end.IsVisible() {
		stops = append(stops,
			GradientStop{Color: opaque, Offset: float32(max(1-end.Length/viewport, 0))},
			GradientStop{Color: RGBA(0xffffff, end.EdgeOpacity()), Offset: 1},
		)
	} else {
		stops = append(stops, GradientStop{Color: opaque, Offset: 1})
	}
	return stops
}

// CombineFadeStops multiplies the alpha channels of two 0..1 alpha-mask
// stop lists at the union of their offsets. When either list is empty,
// the other is returned unchanged.
func CombineFadeStops(a, b []GradientStop) []GradientStop {
	if len(a) == 0 {
		return b
	}
	if len(b) == 0 {
		return a
	}
	sample := func(stops []GradientStop, at float32) float32 {
		if at <= stops[0].Offset {
			return float32(stops[0].Color&0xff) / 255
		}
		last := stops[len(stops)-1]
		if at >= last.Offset {
			return float32(last.Color&0xff) / 255
		}
		for i := 1; i < len(stops); i++ {
			if at <= stops[i].Offset {
				prev, cur := stops[i-1], stops[i]
				span := cur.Offset - prev.Offset
				a0, a1 := float32(prev.Color&0xff)/255, float32(cur.Color&0xff)/255
				if span <= 0 {
					return a1
				}
				return a0 + (a1-a0)*(at-prev.Offset)/span
			}
		}
		return float32(last.Color&0xff) / 255
	}
	offsets := make([]float32, 0, len(a)+len(b))
	for _, s := range a {
		offsets = append(offsets, s.Offset)
	}
	for _, s := range b {
		offsets = append(offsets, s.Offset)
	}
	slices.Sort(offsets)
	offsets = slices.Compact(offsets)
	out := make([]GradientStop, len(offsets))
	for i, at := range offsets {
		out[i] = GradientStop{Color: RGBA(0xffffff, sample(a, at)*sample(b, at)), Offset: at}
	}
	return out
}

// EdgeEffect is how a scroll view's side sets the views over it, its
// bars, apart from the content scrolling under them, as iOS 26's scroll
// edge effects do.
type EdgeEffect uint8

const (
	// EdgeEffectAutomatic is soft under the bars; iOS 26 and later also
	// draw their own under their system bars.
	EdgeEffectAutomatic EdgeEffect = iota
	// EdgeEffectSoft blurs the content under the bars progressively, most
	// at the side, and fades it into the background it scrolls over.
	EdgeEffectSoft
	// EdgeEffectHard frosts the content under the bars evenly, with a
	// hairline along their far edge.
	EdgeEffectHard
	// EdgeEffectHidden draws none, under system bars too.
	EdgeEffectHidden
)

// Side is a side of a box, in the order of Edges.
type Side uint8

const (
	SideTop Side = iota
	SideRight
	SideBottom
	SideLeft
)

// ScrollEdge is a scroll view's effect at one of its sides
// (ScrollConfig.Edges).
type ScrollEdge struct {
	Effect EdgeEffect
	// Extent is how far into the scroll view the bars over this side
	// reach from it, 0 without bars; Bars are their views, which iOS 26
	// shapes its effect under (UIScrollEdgeElementContainerInteraction).
	Extent Points
	Bars   []NodeID
	// Tint is the background the content scrolls over, which the effect
	// fades it into, and Line a hard edge's hairline.
	Tint, Line Color
}

// Equal reports whether e and o draw the same.
func (e *ScrollEdge) Equal(o *ScrollEdge) bool {
	return e.Effect == o.Effect && e.Extent == o.Extent && slices.Equal(e.Bars, o.Bars) && e.Tint == o.Tint && e.Line == o.Line
}

// What a platform drawing an edge effect itself draws, alike everywhere:
// both edges lay the tint at EdgeTint under the bars; a soft edge blurs
// by SoftEdgeBlur at the side, down to nothing SoftEdgeTail past the bars,
// where its tint has eased out (SoftTint); a hard edge blurs by HardEdgeBlur
// under the bars and draws a hairline HairlineWidth wide past them. Blurs
// are a Gaussian's standard deviation, as CSS's blur() takes.
const (
	SoftEdgeBlur  Points  = 10
	SoftEdgeTail  Points  = 24
	HardEdgeBlur  Points  = 6.4
	EdgeTint      float32 = 0.8
	HairlineWidth Points  = 0.5
)

// A platform that cannot blur what is behind a view, Linux, fades the
// content into the tint alone, more opaque: at UnblurredSoftTint under a
// soft edge's bars, and at UnblurredHardTint under a hard edge's.
const (
	UnblurredSoftTint float32 = 0.85
	UnblurredHardTint float32 = 0.95
)

// Drawn returns the effect a platform drawing it itself draws: soft for
// an automatic side with bars, and none without bars.
func (e *ScrollEdge) Drawn() EdgeEffect {
	switch {
	case e.Extent <= 0 || e.Effect == EdgeEffectHidden:
		return EdgeEffectHidden
	case e.Effect == EdgeEffectAutomatic:
		return EdgeEffectSoft
	}
	return e.Effect
}

// Band returns how far from its side the drawn effect reaches: a soft
// edge's past the bars by SoftEdgeTail, 0 for none.
func (e *ScrollEdge) Band() Points {
	switch e.Drawn() {
	case EdgeEffectSoft:
		return e.Extent + SoftEdgeTail
	case EdgeEffectHard:
		return e.Extent
	}
	return 0
}

// SoftTint returns the stops of a soft edge's tint across its band, from
// its side: most of the background SoftEdgeTail short of the bars' end,
// easing out from there to nothing at the band's end. Its ends ease as
// smoothstep's do, so no line shows where the tint begins to fade.
func (e *ScrollEdge) SoftTint(most float32) []GradientStop {
	return e.softStops(most, e.Band(), e.Tint.Faded)
}

// softStops returns a soft edge's stops across its band, from its side, of
// color of how much it covers there: most SoftEdgeTail short of the bars'
// end, easing out as smoothstep does to nothing reach from the side.
func (e *ScrollEdge) softStops(most float32, reach Points, color func(cover float32) Color) []GradientStop {
	band := e.Band()
	if band <= 0 {
		return nil
	}
	from := float32(max(e.Extent-SoftEdgeTail, 0) / band)
	to := float32(min(reach/band, 1))
	const steps = 8
	stops := make([]GradientStop, steps+1)
	for i := range stops {
		// The float32 conversions round each product, and the division by a power of two that compiles to one, before what is added to it, so arm64 fuses none and the stops match amd64's (#6079).
		t := float32(float32(i) / steps)
		stops[i] = GradientStop{Color: color(float32(most * (1 - float32(t*t*(3-float32(2*t)))))), Offset: from + float32((to-from)*t)}
	}
	return stops
}

// SoftFadeTail is how far past the bars a soft edge fades the content
// (Fade), short of its blur's SoftEdgeTail: content leaving the bars is
// soon wholly clear, only a little blurred, as under AppKit's.
const SoftFadeTail = SoftEdgeTail / 3

// EdgeStrength returns how much of an edge effect shows over content
// scrolled under points past where it rests at the effect's side: none at
// rest and all of it from SoftEdgeTail on, as AppKit shows its own only
// over content beneath the bars.
func EdgeStrength(under Points) float32 {
	return float32(min(max(under/SoftEdgeTail, 0), 1))
}

// FadesContent reports whether the effect fades the content into what
// shows behind the scroll view rather than laying its tint over it: when
// the background the content scrolls over is not opaque, as over a
// window's material, which no tint can match.
func (e *ScrollEdge) FadesContent() bool {
	return e.Drawn() != EdgeEffectHidden && e.Tint&0xff != 0xff
}

// Fade returns the content's opacity across the effect's band, from its
// side, when it FadesContent: most of it left out under the bars, whole
// past a hard edge's and eased back in to whole SoftFadeTail past a soft
// edge's.
func (e *ScrollEdge) Fade(most float32) []GradientStop {
	opacity := func(cover float32) Color { return RGBA(0xffffff, 1-cover) }
	if e.Drawn() == EdgeEffectSoft {
		return e.softStops(most, e.Extent+SoftFadeTail, opacity)
	}
	return []GradientStop{{Color: opacity(most)}, {Color: opacity(most), Offset: 1}, {Color: opacity(0), Offset: 1}}
}

// FadeStops returns the content's opacity along a scroll view's axis,
// length long, from its leading side, as its edges along the axis fade it
// at strengths k (EdgeStrength, by side): each edge's Fade at EdgeTint,
// held out to its side, and opaque between them. It returns nil when
// nothing fades.
func FadeStops(edges *[4]ScrollEdge, k [4]float32, length Points, horizontal bool) []GradientStop {
	if length <= 0 {
		return nil
	}
	lead, trail := SideTop, SideBottom
	if horizontal {
		lead, trail = SideLeft, SideRight
	}
	var stops []GradientStop
	if e := &edges[lead]; e.FadesContent() && k[lead] > 0 {
		f := float32(min(e.Band()/length, 1))
		fade := e.Fade(float32(EdgeTint * k[lead]))
		stops = append(stops, GradientStop{Color: fade[0].Color})
		for _, st := range fade {
			stops = append(stops, GradientStop{Color: st.Color, Offset: st.Offset * f})
		}
	}
	if e := &edges[trail]; e.FadesContent() && k[trail] > 0 {
		f := float32(min(e.Band()/length, 1))
		fade := e.Fade(float32(EdgeTint * k[trail]))
		var from float32
		if len(stops) > 0 {
			from = stops[len(stops)-1].Offset
		}
		for _, st := range slices.Backward(fade) {
			stops = append(stops, GradientStop{Color: st.Color, Offset: max(1-float32(st.Offset*f), from)})
		}
		stops = append(stops, GradientStop{Color: fade[0].Color, Offset: 1})
	}
	if len(stops) == 0 {
		return nil
	}
	opaque := RGBA(0xffffff, 1)
	if stops[0].Offset > 0 {
		stops = append([]GradientStop{{Color: opaque}}, stops...)
	}
	if stops[len(stops)-1].Offset < 1 {
		stops = append(stops, GradientStop{Color: opaque, Offset: 1})
	}
	return stops
}

// BandRect returns the band of side s of a view of size size, in its own
// points.
func BandRect(s Side, size Size, band Points) Bounds {
	switch s {
	case SideRight:
		band = min(band, size.Width)
		return Bounds{Origin: Point{X: size.Width - band}, Size: Size{Width: band, Height: size.Height}}
	case SideBottom:
		band = min(band, size.Height)
		return Bounds{Origin: Point{Y: size.Height - band}, Size: Size{Width: size.Width, Height: band}}
	case SideLeft:
		return Bounds{Size: Size{Width: min(band, size.Width), Height: size.Height}}
	}
	return Bounds{Size: Size{Width: size.Width, Height: min(band, size.Height)}}
}

// EdgeLine returns the line of a gradient across a band from side s, from
// the side to the band's other end, in fractions of the band.
func EdgeLine(s Side) (x0, y0, x1, y1 float32) {
	switch s {
	case SideRight:
		return 1, 0.5, 0, 0.5
	case SideBottom:
		return 0.5, 1, 0.5, 0
	case SideLeft:
		return 0, 0.5, 1, 0.5
	}
	return 0.5, 0, 0.5, 1
}

// HairlineRect returns where a hard edge's hairline is in its band of
// size band: along the band's other end, outside it.
func HairlineRect(s Side, band Size) Bounds {
	w := HairlineWidth
	switch s {
	case SideRight:
		return Bounds{Origin: Point{X: -w}, Size: Size{Width: w, Height: band.Height}}
	case SideBottom:
		return Bounds{Origin: Point{Y: -w}, Size: Size{Width: band.Width, Height: w}}
	case SideLeft:
		return Bounds{Origin: Point{X: band.Width}, Size: Size{Width: w, Height: band.Height}}
	}
	return Bounds{Origin: Point{Y: band.Height}, Size: Size{Width: band.Width, Height: w}}
}

// BlurLevel is a step of a soft edge's blur, which grows toward the side:
// what is under it blurred, shown wholly from the side to Full of the way
// across the band, and fading out from there to nothing at Gone. Blur
// adds to the levels drawn before it, whose blurs it reads, as variances
// add up; Total is the whole blur where it shows wholly, for a platform
// whose levels each read the content alone.
type BlurLevel struct {
	Blur, Total Points
	Full, Gone  float32
}

// finestLevel is the least blur a level shows wholly: below it, what is
// mixed with the sharp content looks as a blur between them.
const finestLevel Points = 1.5

// SoftEdgeLevels returns the levels of a soft edge's blur, from the
// finest, as MyGo's progressive blurs: their blurs double from one level
// to the next up to SoftEdgeBlur, and between two a pixel shows both
// mixed, which the eye takes for a blur between them.
func SoftEdgeLevels() []BlurLevel {
	most := SoftEdgeBlur
	his := []Points{most}
	for h := most; h > finestLevel; {
		h /= 2
		his = append(his, h)
	}
	var levels []BlurLevel
	var lo Points
	for _, hi := range slices.Backward(his) {
		// The blur wanted falls from most at the side to 0 at the band's
		// end: it is hi at 1-hi/most of the way, and lo at 1-lo/most.
		levels = append(levels, BlurLevel{
			Blur:  Points(math.Sqrt(float64(hi*hi - lo*lo))),
			Total: hi,
			Full:  float32(1 - hi/most),
			Gone:  float32(1 - lo/most),
		})
		lo = hi
	}
	return levels
}
