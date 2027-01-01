package dev.oneo.nsgo;

import android.graphics.Bitmap;
import android.graphics.ColorSpace;
import android.os.Build;
import android.util.Log;

import java.io.DataInputStream;
import java.io.IOException;
import java.nio.ByteBuffer;
import java.util.Arrays;

/** A raw frame from the pipe, held until its mount item on the UI thread. */
final class PixelFrame {
    private static final int COLOR_SPACE_DISPLAY_P3 = 1;
    private static final int COLOR_SPACE_EXTENDED_LINEAR_SRGB = 2;

    private final int width, height, colorSpace;
    private final ByteBuffer rgba;

    private PixelFrame(int width, int height, int colorSpace, ByteBuffer rgba) {
        this.width = width;
        this.height = height;
        this.colorSpace = colorSpace;
        this.rgba = rgba;
    }

    static PixelFrame read(DataInputStream in, byte[] payload) throws IOException {
        int width = in.readInt(), height = in.readInt(), bytes = in.available();
        long pixelBytes = (long) width * height * 4L;
        if (width <= 0 || height <= 0 || (bytes != pixelBytes && bytes != pixelBytes + 1)) {
            throw new IOException("wrong dimensions for a pixel frame");
        }
        int colorSpace = bytes == pixelBytes + 1 ? (payload[payload.length - 1] & 0xff) : 0;
        int start = payload.length - bytes;
        if (Build.VERSION.SDK_INT < 29) {
            // Only a buffer from its array's first byte is safe there (see write). The frame is the message's last use, so it moves over the header, which costs less than another array.
            System.arraycopy(payload, start, payload, 0, (int) pixelBytes);
            start = 0;
        }
        return new PixelFrame(width, height, colorSpace, ByteBuffer.wrap(payload, start, (int) pixelBytes));
    }

    long size() { return size(width, height); }

    static long size(int width, int height) {
        return ((long) width << 32) | Integer.toUnsignedLong(height);
    }

    /** ARGB_8888 stores premultiplied RGBA bytes in Android's little-endian memory. */
    Bitmap copyInto(Bitmap bitmap) {
        try {
            if (Build.VERSION.SDK_INT >= 26) {
                ColorSpace target = colorSpaceFor(colorSpace);
                if (bitmap == null || bitmap.getWidth() != width || bitmap.getHeight() != height
                        || !target.equals(bitmap.getColorSpace())) {
                    bitmap = Bitmap.createBitmap(width, height, Bitmap.Config.ARGB_8888, true, target);
                    bitmap.setDensity(Bitmap.DENSITY_NONE);
                }
            } else if (bitmap == null || bitmap.getWidth() != width || bitmap.getHeight() != height) {
                bitmap = Bitmap.createBitmap(width, height, Bitmap.Config.ARGB_8888);
                bitmap.setDensity(Bitmap.DENSITY_NONE);
            }
            bitmap.copyPixelsFromBuffer(rgba.duplicate());
            return bitmap;
        } catch (RuntimeException | OutOfMemoryError e) {
            Log.w("nsgo", "pixel frame " + width + "x" + height + ": " + e);
            return null;
        }
    }

    /**
     * Puts bitmap's pixels at out's position and moves it past them. Android 9 gives an array back by the address of
     * the buffer's position in it, not of the array, which ends the app unless they are the same (#7054).
     */
    static void write(Bitmap bitmap, ByteBuffer out) {
        int at = out.position();
        if (Build.VERSION.SDK_INT >= 29 || at == 0) {
            bitmap.copyPixelsToBuffer(out);
            return;
        }
        byte[] bytes = out.array(), before = Arrays.copyOf(bytes, at);
        out.position(0);
        bitmap.copyPixelsToBuffer(out);
        int size = out.position();
        System.arraycopy(bytes, 0, bytes, at, size);
        System.arraycopy(before, 0, bytes, 0, at);
        out.position(at + size);
    }

    private static ColorSpace colorSpaceFor(int cs) {
        if (cs == COLOR_SPACE_DISPLAY_P3) {
            return ColorSpace.get(ColorSpace.Named.DISPLAY_P3);
        }
        if (cs == COLOR_SPACE_EXTENDED_LINEAR_SRGB) {
            return ColorSpace.get(ColorSpace.Named.LINEAR_EXTENDED_SRGB);
        }
        return ColorSpace.get(ColorSpace.Named.SRGB);
    }
}
