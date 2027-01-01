package screencapture

import (
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"strings"
)

// rgbaToBGRA swaps the red and blue channels of tightly packed 32-bit RGBA
// pixels in place to produce BGRA bytes.
func rgbaToBGRA(pixels []byte) {
	i := 0
	for ; i+15 < len(pixels); i += 16 {
		s := pixels[i : i+16 : i+16]
		s[0], s[2] = s[2], s[0]
		s[4], s[6] = s[6], s[4]
		s[8], s[10] = s[10], s[8]
		s[12], s[14] = s[14], s[12]
	}
	for ; i+3 < len(pixels); i += 4 {
		pixels[i], pixels[i+2] = pixels[i+2], pixels[i]
	}
}

// copyAndScaleBGRA extracts crop (or the full srcW x srcH image when crop is
// empty) from a BGRA buffer with row pitch srcStride and writes a tightly
// packed BGRA buffer of size dstW x dstH. When dstW <= 0 or dstH <= 0, the
// cropped source dimensions are used without scaling.
func copyAndScaleBGRA(src []byte, srcStride, srcW, srcH int, crop image.Rectangle, dstW, dstH int) ([]byte, int, int, int) {
	if srcW <= 0 || srcH <= 0 || srcStride < srcW*4 || len(src) < srcStride*(srcH-1)+srcW*4 {
		return nil, 0, 0, 0
	}
	bounds := image.Rect(0, 0, srcW, srcH)
	if crop == (image.Rectangle{}) {
		crop = bounds
	} else {
		crop = crop.Intersect(bounds)
		if crop.Empty() {
			return nil, 0, 0, 0
		}
	}
	cw, ch := crop.Dx(), crop.Dy()
	if dstW <= 0 || dstH <= 0 {
		dstW, dstH = cw, ch
	}
	dstStride := dstW * 4
	dst := make([]byte, dstStride*dstH)

	if dstW == cw && dstH == ch {
		srcX := crop.Min.X * 4
		if crop.Min.X == 0 && crop.Min.Y == 0 && srcStride == dstStride {
			copy(dst, src[:len(dst)])
			return dst, dstStride, dstW, dstH
		}
		for y := range ch {
			sOff := (crop.Min.Y+y)*srcStride + srcX
			dOff := y * dstStride
			copy(dst[dOff:dOff+dstStride], src[sOff:sOff+dstStride])
		}
		return dst, dstStride, dstW, dstH
	}

	// Nearest-neighbor scaling for fast real-time screen frame resizing.
	// Precompute source X byte offsets once to avoid per-pixel divisions.
	var stackXMap [2048]uint32
	var xMap []uint32
	if dstW <= len(stackXMap) {
		xMap = stackXMap[:dstW]
	} else {
		xMap = make([]uint32, dstW)
	}
	for dx := range dstW {
		xMap[dx] = uint32((crop.Min.X + (dx*cw)/dstW) * 4)
	}
	srcRowLen := srcW * 4
	prevSY := -1
	for dy := range dstH {
		sy := crop.Min.Y + (dy*ch)/dstH
		dOff := dy * dstStride
		dRow := dst[dOff : dOff+dstStride : dOff+dstStride]
		if sy == prevSY {
			prevOff := (dy - 1) * dstStride
			copy(dRow, dst[prevOff:prevOff+dstStride])
			continue
		}
		prevSY = sy
		sOff := sy * srcStride
		sRow := src[sOff : sOff+srcRowLen : sOff+srcRowLen]
		dx := 0
		for ; dx+3 < dstW; dx += 4 {
			xm := xMap[dx : dx+4 : dx+4]
			d := dRow[dx*4 : dx*4+16 : dx*4+16]
			binary.LittleEndian.PutUint32(d[0:4], binary.LittleEndian.Uint32(sRow[xm[0]:]))
			binary.LittleEndian.PutUint32(d[4:8], binary.LittleEndian.Uint32(sRow[xm[1]:]))
			binary.LittleEndian.PutUint32(d[8:12], binary.LittleEndian.Uint32(sRow[xm[2]:]))
			binary.LittleEndian.PutUint32(d[12:16], binary.LittleEndian.Uint32(sRow[xm[3]:]))
		}
		for ; dx < dstW; dx++ {
			do := dx * 4
			binary.LittleEndian.PutUint32(dRow[do:do+4], binary.LittleEndian.Uint32(sRow[xMap[dx]:]))
		}
	}
	return dst, dstStride, dstW, dstH
}

// portalRequestPath computes the predicted XDG desktop portal Request object
// path for D-Bus unique sender name and handle_token.
func portalRequestPath(sender, token string) string {
	sender = strings.TrimPrefix(sender, ":")
	sender = strings.ReplaceAll(sender, ".", "_")
	if sender == "" || token == "" {
		return ""
	}
	return "/org/freedesktop/portal/desktop/request/" + sender + "/" + token
}

// portalSessionPath computes the predicted XDG desktop portal Session object
// path for D-Bus unique sender name and session_handle_token.
func portalSessionPath(sender, token string) string {
	sender = strings.TrimPrefix(sender, ":")
	sender = strings.ReplaceAll(sender, ".", "_")
	if sender == "" || token == "" {
		return ""
	}
	return "/org/freedesktop/portal/desktop/session/" + sender + "/" + token
}

// mapWebCaptureError maps a browser getDisplayMedia DOMException name and
// message to a screencapture error.
func mapWebCaptureError(name, message string) error {
	switch name {
	case "AbortError":
		if message != "" {
			return fmt.Errorf("%w: %s", ErrCancelled, message)
		}
		return ErrCancelled
	case "NotAllowedError":
		lower := strings.ToLower(message)
		if strings.Contains(lower, "cancel") || strings.Contains(lower, "dismiss") {
			return fmt.Errorf("%w: %s", ErrCancelled, message)
		}
		if message != "" {
			return fmt.Errorf("%w: %s", ErrDenied, message)
		}
		return ErrDenied
	case "NotFoundError":
		if message != "" {
			return fmt.Errorf("%w: %s", ErrNotFound, message)
		}
		return ErrNotFound
	case "OverconstrainedError", "TypeError", "InvalidStateError":
		if message != "" {
			return fmt.Errorf("%w: %s", ErrInvalidOptions, message)
		}
		return ErrInvalidOptions
	default:
		if name != "" && message != "" {
			return fmt.Errorf("screencapture: %s: %s", name, message)
		}
		if name != "" {
			return errors.New("screencapture: " + name)
		}
		if message != "" {
			return errors.New("screencapture: " + message)
		}
		return errors.New("screencapture: display capture failed")
	}
}
