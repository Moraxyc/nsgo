package harmonyos

import (
	"github.com/nsgo-dev/nsgo/internal/driver"
	batch "github.com/nsgo-dev/nsgo/internal/platform/ops"
	"github.com/nsgo-dev/nsgo/internal/platform/webstyle"
)

// styleCorners returns s's non-negative corner radii, using Corners when set
// and CornerRadius otherwise.
func styleCorners(s *driver.ViewStyle) driver.Corners {
	c := s.Corners
	if c == (driver.Corners{}) {
		c = driver.AllCorners(s.CornerRadius)
	}
	return driver.Corners{
		TopLeft:     max(c.TopLeft, 0),
		TopRight:    max(c.TopRight, 0),
		BottomRight: max(c.BottomRight, 0),
		BottomLeft:  max(c.BottomLeft, 0),
	}
}

// styleBorders returns s's non-negative per-side border widths, using Borders
// when set and BorderWidth otherwise.
func styleBorders(s *driver.ViewStyle) driver.Edges {
	w := s.BorderWidths()
	return driver.Edges{
		Top:    max(w.Top, 0),
		Right:  max(w.Right, 0),
		Bottom: max(w.Bottom, 0),
		Left:   max(w.Left, 0),
	}
}

// styleBorderColors returns s's per-side border colors, falling back to
// BorderColor for sides left unset in BorderColors.
func styleBorderColors(s *driver.ViewStyle) driver.EdgeColors {
	if s.BorderColors != (driver.EdgeColors{}) {
		return s.BorderColors.Or(s.BorderColor)
	}
	return driver.AllColors(s.BorderColor)
}

// appendPointsQuad appends a single JSON number when all four values match, or
// a four-element JSON array otherwise.
func appendPointsQuad(dst []byte, a, b, c, d driver.Points) []byte {
	if a == b && a == c && a == d {
		return batch.AppendNum(dst, float64(a))
	}
	dst = append(dst, '[')
	dst = batch.AppendNum(dst, float64(a))
	dst = append(dst, ',')
	dst = batch.AppendNum(dst, float64(b))
	dst = append(dst, ',')
	dst = batch.AppendNum(dst, float64(c))
	dst = append(dst, ',')
	dst = batch.AppendNum(dst, float64(d))
	return append(dst, ']')
}

// appendColorQuad appends a single JSON string when all four sides match, or a
// four-element JSON string array [top, right, bottom, left] otherwise.
func appendColorQuad(dst []byte, c driver.EdgeColors) []byte {
	if c == driver.AllColors(c.Top) {
		return batch.AppendString(dst, webstyle.Color(c.Top))
	}
	dst = append(dst, '[')
	dst = batch.AppendString(dst, webstyle.Color(c.Top))
	dst = append(dst, ',')
	dst = batch.AppendString(dst, webstyle.Color(c.Right))
	dst = append(dst, ',')
	dst = batch.AppendString(dst, webstyle.Color(c.Bottom))
	dst = append(dst, ',')
	dst = batch.AppendString(dst, webstyle.Color(c.Left))
	return append(dst, ']')
}

// encodeStyleCorners encodes s's corner radii as a JSON scalar when uniform or
// [topLeft, topRight, bottomRight, bottomLeft] otherwise.
func encodeStyleCorners(s *driver.ViewStyle) []byte {
	c := styleCorners(s)
	return appendPointsQuad(nil, c.TopLeft, c.TopRight, c.BottomRight, c.BottomLeft)
}

// encodeStyleBorders encodes s's border widths as a JSON scalar when uniform or
// [top, right, bottom, left] otherwise.
func encodeStyleBorders(s *driver.ViewStyle) []byte {
	w := styleBorders(s)
	return appendPointsQuad(nil, w.Top, w.Right, w.Bottom, w.Left)
}

// encodeStyleBorderColors encodes s's border colors as a JSON string when
// uniform or [top, right, bottom, left] otherwise.
func encodeStyleBorderColors(s *driver.ViewStyle) []byte {
	return appendColorQuad(nil, styleBorderColors(s))
}
