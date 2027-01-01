package ios

// contextMenuPreviewRect is an axis-aligned rectangle in a view's points.
type contextMenuPreviewRect struct {
	X, Y, W, H float64
}

// linkPreviewLayout computes the padded union frame, snapshot-local line rects,
// and container-space center for a link span's targeted context-menu preview.
// Invalid (non-positive) rects are ignored; ok is false when none remain.
func linkPreviewLayout(rects []contextMenuPreviewRect) (union contextMenuPreviewRect, local []contextMenuPreviewRect, centerX, centerY float64, ok bool) {
	const padX, padY = 2, 1
	padded := make([]contextMenuPreviewRect, 0, len(rects))
	var minX, minY, maxX, maxY float64
	for _, r := range rects {
		if r.W <= 0 || r.H <= 0 {
			continue
		}
		p := contextMenuPreviewRect{
			X: r.X - padX,
			Y: r.Y - padY,
			W: r.W + 2*padX,
			H: r.H + 2*padY,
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
		padded = append(padded, p)
	}
	if len(padded) == 0 {
		return contextMenuPreviewRect{}, nil, 0, 0, false
	}
	union = contextMenuPreviewRect{
		X: minX,
		Y: minY,
		W: maxX - minX,
		H: maxY - minY,
	}
	local = make([]contextMenuPreviewRect, len(padded))
	for i, p := range padded {
		local[i] = contextMenuPreviewRect{
			X: p.X - union.X,
			Y: p.Y - union.Y,
			W: p.W,
			H: p.H,
		}
	}
	return union, local, union.X + union.W/2, union.Y + union.H/2, true
}
