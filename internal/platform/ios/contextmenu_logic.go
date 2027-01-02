package ios

import "github.com/nsgo-dev/nsgo/internal/driver"

// contextMenuPreviewRect is an axis-aligned rectangle in a view's points.
type contextMenuPreviewRect struct {
	X, Y, W, H float64
}

const (
	linkPreviewPadX         = 6.0
	linkPreviewPadY         = 3.0
	linkPreviewCornerRadius = 6.0
)

// linkPreviewCornerRadiusFor returns the clamped rounded-pill corner radius for r.
func linkPreviewCornerRadiusFor(r contextMenuPreviewRect) float64 {
	return min(linkPreviewCornerRadius, r.W/2, r.H/2)
}

// linkPreviewLayout computes the padded union frame, snapshot-local pill rects,
// snapshot-local unpadded clip rects (strictly covering the link span so
// neighboring characters cannot bleed into the padding), and container-space
// center for a link span's targeted context-menu preview.
// Invalid (non-positive) rects are ignored; ok is false when none remain.
func linkPreviewLayout(rects []contextMenuPreviewRect) (union contextMenuPreviewRect, local, clip []contextMenuPreviewRect, centerX, centerY float64, ok bool) {
	raw := make([]contextMenuPreviewRect, 0, len(rects))
	padded := make([]contextMenuPreviewRect, 0, len(rects))
	var minX, minY, maxX, maxY float64
	for _, r := range rects {
		if r.W <= 0 || r.H <= 0 {
			continue
		}
		p := contextMenuPreviewRect{
			X: r.X - linkPreviewPadX,
			Y: r.Y - linkPreviewPadY,
			W: r.W + 2*linkPreviewPadX,
			H: r.H + 2*linkPreviewPadY,
		}
		if len(padded) == 0 {
			minX, minY = p.X, p.Y
			maxX, maxY = p.X+p.W, p.Y+p.H
		} else {
			minX = min(minX, p.X)
			minY = min(minY, p.Y)
			maxX = max(maxX, p.X+p.W)
			maxY = max(maxY, p.Y+p.H)
		}
		raw = append(raw, r)
		padded = append(padded, p)
	}
	if len(padded) == 0 {
		return contextMenuPreviewRect{}, nil, nil, 0, 0, false
	}
	union = contextMenuPreviewRect{
		X: minX,
		Y: minY,
		W: maxX - minX,
		H: maxY - minY,
	}
	local = make([]contextMenuPreviewRect, len(padded))
	clip = make([]contextMenuPreviewRect, len(raw))
	for i, p := range padded {
		local[i] = contextMenuPreviewRect{
			X: p.X - union.X,
			Y: p.Y - union.Y,
			W: p.W,
			H: p.H,
		}
		r := raw[i]
		clip[i] = contextMenuPreviewRect{
			X: r.X - union.X,
			Y: r.Y - union.Y,
			W: r.W,
			H: r.H,
		}
	}
	return union, local, clip, union.X + union.W/2, union.Y + union.H/2, true
}

// linkPreviewBackground resolves the opaque pill background color for a
// detached text-span context-menu preview by compositing view backgrounds from
// innermost (backgrounds[0]) outward onto the first opaque ancestor, or onto
// fallback when no ancestor has an opaque background.
//
// When the resolved surface is dark and the text view itself paints no
// background (backgrounds[0] is transparent), the pill is gently elevated so
// its rounded silhouette separates cleanly from the dimmed dark backdrop on
// iOS 26+ Liquid Glass without ghosting over unblurred text underneath.
func linkPreviewBackground(backgrounds []driver.Color, fallback driver.Color) driver.Color {
	if fallback == 0 {
		fallback = driver.RGB(0xFFFFFF)
	}
	base := fallback | 0xff
	limit := len(backgrounds)
	for i, bg := range backgrounds {
		if bg&0xff == 0xff {
			base = bg
			limit = i
			break
		}
	}
	for i := limit - 1; i >= 0; i-- {
		if bg := backgrounds[i]; bg&0xff != 0 {
			base = bg.Over(base)
		}
	}
	ownPainted := len(backgrounds) > 0 && backgrounds[0]&0xff != 0
	if !ownPainted && base.Dark() {
		base = base.Mix(driver.RGB(0xFFFFFF), 0.08) | 0xff
	}
	return base
}
