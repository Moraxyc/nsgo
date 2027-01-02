package android

import (
	"context"
	"image"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/imageload"
	"github.com/nsgo-dev/nsgo/internal/platform/svgdecode"
)

// maxNotificationImageBytes caps an encoded notification image sent across the
// Android pipe so Binder and pipe buffers stay bounded.
const maxNotificationImageBytes = 8 << 20

// encodeNotificationImage loads src into PNG, JPEG, GIF or WebP bytes for
// Android's BitmapFactory without linking Go's JPEG/GIF/WebP decoders (Android
// decodes those natively; only Pixels, Compressed, KTX2 and SVG are PNG-encoded).
func encodeNotificationImage(ctx context.Context, src driver.ImageSource) []byte {
	if src.Empty() {
		return nil
	}
	var data []byte
	switch {
	case src.Pixels != nil:
		if src.Pixels.Rect.Empty() {
			return nil
		}
		data, _ = encodeArtworkPixels(src.Pixels)
	case src.Compressed != nil:
		rgba, err := driver.DecodeCompressedImageToRGBA(src.Compressed)
		if err != nil {
			return nil
		}
		data, _ = encodeArtworkPixels(rgba)
	default:
		raw, err := imageload.Load(ctx, src, nil)
		if err != nil || len(raw) == 0 {
			return nil
		}
		mime := driver.SniffImage(raw)
		switch {
		case mime == "image/png",
			mime == "image/jpeg",
			mime == "image/gif",
			mime == "image/webp":
			data = raw
		case driver.IsKTX2(raw):
			comp, err := driver.ParseKTX2(raw)
			if err != nil {
				return nil
			}
			rgba, err := driver.DecodeCompressedImageToRGBA(comp)
			if err != nil {
				return nil
			}
			data, _ = encodeArtworkPixels(rgba)
		case svgdecode.Sniff(raw):
			done, err := svgdecode.Wait(ctx)
			if err != nil {
				return nil
			}
			pix, w, h, _, err := svgdecode.Decode(raw, 256, 0)
			done()
			if err != nil || w <= 0 || h <= 0 {
				return nil
			}
			m := &image.RGBA{Pix: pix, Stride: 4 * w, Rect: image.Rect(0, 0, w, h)}
			data, _ = encodeArtworkPixels(m)
		}
	}
	if len(data) == 0 || len(data) > maxNotificationImageBytes {
		return nil
	}
	return data
}

// extNotificationCommand's operations, kept in sync with Protocol.java's NOTIFICATION_* constants.
const (
	// notificationPermission asks what the app may do, answered in an EventNotification; notificationAsk asks the user first where they were never asked.
	notificationPermission byte = 0
	notificationAsk        byte = 1
	// notificationClose removes the notification of an ID, or every one shown for none.
	notificationClose byte = 2
	notificationBadge byte = 3
)

// writeNotificationCommand encodes an extNotificationCommand payload (after the extended kind byte) for ProcessServices.java.
func writeNotificationCommand(w *writer, surfaceID uint32, it *driver.MountItem) {
	switch it.Kind {
	case driver.ItemNotificationPermission:
		op := notificationPermission
		if it.On {
			op = notificationAsk
		}
		w.byte(op)
		w.u32(surfaceID)
		w.u32(it.Count)
	case driver.ItemCloseNotification:
		w.byte(notificationClose)
		w.str(it.Value)
	case driver.ItemBadge:
		w.byte(notificationBadge)
		w.u32(it.Count)
	}
}

// writeNotificationExtended encodes an extNotification payload (after the
// extended kind byte) for ProcessServices.java.
func writeNotificationExtended(w *writer, surfaceID, count uint32, n driver.Notification, icon, image []byte) {
	w.u32(surfaceID)
	w.u32(count)
	w.str(n.ID)
	w.str(n.Title)
	w.str(n.Body)
	w.flags(n.Silent)
	var at int64
	if !n.At.IsZero() {
		at = n.At.UnixMilli()
	}
	w.u64(uint64(at))
	w.byte(byte(n.Repeat))
	w.str(notificationOptionsJSON(&n))
	w.str(n.Sound.File)
	for _, data := range [][]byte{icon, image} {
		if len(data) > maxNotificationImageBytes {
			data = nil
		}
		w.u32(uint32(len(data)))
		w.buf = append(w.buf, data...)
	}
}

// hasNotificationImages reports whether n carries an icon or an image, which go to the runtime as extNotification.
func hasNotificationImages(n *driver.Notification) bool {
	return !n.Icon.Empty() || !n.Image.Empty()
}
