package dev.oneo.nsgo;

import android.graphics.Bitmap;
import android.graphics.ColorSpace;
import android.os.Build;

import java.io.ByteArrayInputStream;
import java.io.DataInputStream;
import java.nio.ByteBuffer;
import java.util.Arrays;

public class PixelFrameCheck {
    private static final int WIDTH = 5, HEIGHT = 3, SIZE = WIDTH * HEIGHT * 4;

    public static void main(String[] args) throws Exception {
        for (int sdk : new int[] {28, 29, 35}) {
            Build.VERSION.SDK_INT = sdk;
            for (int header : new int[] {0, 7, SIZE + 9}) {
                reads(header, false);
                reads(header, true);
                writes(header);
            }
        }
    }

    private static byte[] pixels() {
        byte[] pixels = new byte[SIZE];
        for (int i = 0; i < SIZE; i++) pixels[i] = (byte) (i + 1);
        return pixels;
    }

    /** Reads a message of header bytes, a frame's size and its pixels, with a color space after them when p3. */
    private static void reads(int header, boolean p3) throws Exception {
        ByteBuffer message = ByteBuffer.allocate(header + 8 + SIZE + (p3 ? 1 : 0));
        message.position(header);
        message.putInt(WIDTH).putInt(HEIGHT).put(pixels());
        if (p3) message.put((byte) 1);
        byte[] payload = message.array(), before = payload.clone();
        DataInputStream in = new DataInputStream(new ByteArrayInputStream(payload));
        in.skipBytes(header);
        Bitmap bitmap = PixelFrame.read(in, payload).copyInto(null);
        same("the frame", bitmap.pixels, pixels());
        if (bitmap.getColorSpace() != ColorSpace.get(p3 ? ColorSpace.Named.DISPLAY_P3 : ColorSpace.Named.SRGB)) {
            throw new AssertionError("the frame lost its color space");
        }
        if (bitmap.source != payload) throw new AssertionError("the frame was copied to another array");
        if (Build.VERSION.SDK_INT >= 29) same("the message", payload, before);
    }

    private static void writes(int header) {
        Bitmap bitmap = Bitmap.createBitmap(WIDTH, HEIGHT, Bitmap.Config.ARGB_8888);
        System.arraycopy(pixels(), 0, bitmap.pixels, 0, SIZE);
        byte[] head = new byte[header];
        Arrays.fill(head, (byte) 0xee);
        ByteBuffer out = ByteBuffer.allocate(header + SIZE + 4);
        out.put(head);
        PixelFrame.write(bitmap, out);
        out.putInt(0x01020304);
        same("the reply", out.array(), ByteBuffer.allocate(header + SIZE + 4).put(head).put(pixels()).putInt(0x01020304).array());
    }

    private static void same(String what, byte[] got, byte[] want) {
        if (!Arrays.equals(got, want)) {
            throw new AssertionError(what + " on API " + Build.VERSION.SDK_INT + ": " + Arrays.toString(got) + ", want " + Arrays.toString(want));
        }
    }
}
