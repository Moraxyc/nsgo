package dev.oneo.nsgo;

import android.graphics.Bitmap;
import android.graphics.ColorSpace;
import android.graphics.ImageDecoder;
import java.io.ByteArrayInputStream;
import java.io.File;
import java.io.FileInputStream;
import java.io.IOException;
import java.nio.ByteBuffer;
import java.nio.charset.StandardCharsets;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;

/**
 * Decodes and probes images for core.DecodeImage and core.ProbeImage with ImageDecoder, which turns every format but
 * PNG upright, off the pipe's thread (EXT_IMAGE_DECODE, IMAGE_DECODE_REPLY).
 */
final class ImageDecode {
    private ImageDecode() {}

    interface Reporter {
        void report(byte[] reply);
    }

    /** The error a picture over the request's pixel limit gets (imageTooLarge in imagedecode.go). */
    static final String TOO_LARGE = "too large";

    // Go starts at most one decode per processor (svgdecode.Wait).
    private static final ExecutorService DECODERS = Executors.newFixedThreadPool(
            Math.max(1, Runtime.getRuntime().availableProcessors()), r -> {
                Thread t = new Thread(r, "nsgo-image-decode");
                t.setDaemon(true);
                return t;
            });

    /** Ends a decode at its header: with "" for a probe, or with the error its reply carries. */
    private static final class Stop extends RuntimeException {
        Stop(String reason) {
            super(reason, null, false, false);
        }
    }

    /**
     * Reads the request in payload from offset, its ID, flags (probe, from a file), maximum edge, maximum source
     * pixels and then the file's path or the image's bytes, and answers it on a decoder's thread.
     */
    static void handle(byte[] payload, int offset, Reporter reporter) {
        DECODERS.execute(() -> {
            int id = 0;
            try {
                ByteBuffer in = ByteBuffer.wrap(payload, offset, payload.length - offset);
                id = in.getInt();
                int flags = in.get() & 0xff;
                int maxEdge = Math.max(0, in.getInt());
                long maxPixels = in.getLong();
                ImageDecoder.Source source;
                Exif.Source header;
                if (Protocol.flag(flags, 1)) {
                    byte[] path = new byte[in.getInt()];
                    in.get(path);
                    File file = new File(new String(path, StandardCharsets.UTF_8));
                    source = ImageDecoder.createSource(file);
                    header = new Exif.Source(() -> new FileInputStream(file));
                } else {
                    source = ImageDecoder.createSource(in.slice());
                    int at = in.position();
                    header = new Exif.Source(() -> new ByteArrayInputStream(payload, at, payload.length - at));
                }
                int left;
                try (Exif.Source h = header) {
                    left = Upright.leftByImageDecoder(h, Exif.orientation(h));
                }
                reporter.report(decode(id, source, left, Protocol.flag(flags, 0), maxEdge, maxPixels));
            } catch (IOException | RuntimeException | OutOfMemoryError failure) {
                String message = failure.getMessage();
                reporter.report(reply(id, message == null || message.isEmpty() ? failure.toString() : message, 0, 0, null));
            }
        });
    }

    /** left is the orientation the decoder leaves the picture in. */
    private static byte[] decode(int id, ImageDecoder.Source source, int left, boolean probe, int maxEdge, long maxPixels)
            throws IOException {
        int[] size = new int[2];
        Bitmap bitmap;
        try {
            bitmap = ImageDecoder.decodeBitmap(source, (decoder, info, src) -> {
                int width = info.getSize().getWidth(), height = info.getSize().getHeight();
                size[0] = Exif.quarter(left) ? height : width;
                size[1] = Exif.quarter(left) ? width : height;
                if (maxPixels > 0 && (long) width * height > maxPixels) throw new Stop(TOO_LARGE);
                if (probe) throw new Stop("");
                decoder.setAllocator(ImageDecoder.ALLOCATOR_SOFTWARE);
                decoder.setTargetColorSpace(ColorSpace.get(ColorSpace.Named.SRGB));
                int longer = Math.max(width, height);
                if (maxEdge > 0 && longer > maxEdge) {
                    // The size core.DecodeImage fits the image to (fitRGBA), so Go does not scale it again.
                    double scale = (double) maxEdge / longer;
                    decoder.setTargetSize(Math.max(1, (int) Math.round(width * scale)),
                            Math.max(1, (int) Math.round(height * scale)));
                }
            });
        } catch (Stop stop) {
            return reply(id, stop.getMessage(), size[0], size[1], null);
        }
        bitmap = Upright.turn(bitmap, left);
        try {
            if (bitmap.getConfig() != Bitmap.Config.ARGB_8888) {
                // Wide-gamut and 10-bit images decode to RGBA_F16 or RGBA_1010102.
                Bitmap rgba = bitmap.copy(Bitmap.Config.ARGB_8888, false);
                if (rgba == null) return reply(id, "cannot convert " + bitmap.getConfig() + " pixels", 0, 0, null);
                bitmap.recycle();
                bitmap = rgba;
            }
            return reply(id, "", size[0], size[1], bitmap);
        } finally {
            bitmap.recycle();
        }
    }

    /**
     * IMAGE_DECODE_REPLY's payload: ID, error ("" for none), upright width and height, then the pixels' width, height
     * and row stride and their premultiplied RGBA rows, if any.
     */
    private static byte[] reply(int id, String error, int width, int height, Bitmap pixels) {
        byte[] message = error.getBytes(StandardCharsets.UTF_8);
        int head = 4 + 4 + message.length + 4 * 5;
        int body = pixels == null ? 0 : pixels.getRowBytes() * pixels.getHeight();
        ByteBuffer out = ByteBuffer.allocate(head + body);
        out.putInt(id).putInt(message.length).put(message).putInt(width).putInt(height);
        if (pixels == null) {
            out.putInt(0).putInt(0).putInt(0);
        } else {
            out.putInt(pixels.getWidth()).putInt(pixels.getHeight()).putInt(pixels.getRowBytes());
            PixelFrame.write(pixels, out);
        }
        return out.array();
    }
}
