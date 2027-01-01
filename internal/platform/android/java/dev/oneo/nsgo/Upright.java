package dev.oneo.nsgo;

import android.graphics.Bitmap;
import android.graphics.ImageDecoder;
import android.graphics.Matrix;
import java.io.File;
import java.io.FileInputStream;
import java.io.IOException;
import java.nio.ByteBuffer;
import java.nio.IntBuffer;

/**
 * Turns bitmaps upright by the orientation Exif reads: BitmapFactory gives an image's pixels as they are stored.
 */
final class Upright {
    private Upright() {}

    /** Turns bitmap, decoded from data as it is stored, upright, recycling it when that makes another. */
    static Bitmap turn(Bitmap bitmap, byte[] data) {
        return turn(bitmap, Exif.orientation(data));
    }

    /** Turns bitmap, decoded from file as it is stored, upright, recycling it when that makes another. */
    static Bitmap turn(Bitmap bitmap, File file) {
        if (bitmap == null) return null;
        try (Exif.Source src = new Exif.Source(() -> new FileInputStream(file))) {
            return turn(bitmap, Exif.orientation(src));
        } catch (IOException e) {
            return bitmap;
        }
    }

    /** Turns bitmap upright from orientation, recycling it when that makes another. */
    static Bitmap turn(Bitmap bitmap, int orientation) {
        if (bitmap == null || orientation <= 1 || orientation > 8) return bitmap;
        int w = bitmap.getWidth(), h = bitmap.getHeight();
        Bitmap upright;
        // An opaque bitmap is not premultiplied either, but draws.
        if (!bitmap.hasAlpha() || bitmap.isPremultiplied() || bitmap.getConfig() != Bitmap.Config.ARGB_8888) {
            upright = Bitmap.createBitmap(bitmap, 0, 0, w, h, matrix(orientation), false);
        } else {
            // A canvas draws no straight alpha.
            int[] from = new int[w * h];
            bitmap.copyPixelsToBuffer(IntBuffer.wrap(from));
            upright = Bitmap.createBitmap(Exif.quarter(orientation) ? h : w, Exif.quarter(orientation) ? w : h, Bitmap.Config.ARGB_8888);
            upright.setPremultiplied(false);
            upright.copyPixelsFromBuffer(IntBuffer.wrap(Exif.turn(from, w, h, orientation)));
        }
        if (upright != bitmap) bitmap.recycle();
        return upright;
    }

    private static Matrix matrix(int orientation) {
        Matrix m = new Matrix();
        switch (orientation) {
            case 2: m.setScale(-1, 1); break;
            case 3: m.setRotate(180); break;
            case 4: m.setScale(1, -1); break;
            case 5: m.setRotate(90); m.postScale(-1, 1); break;
            case 6: m.setRotate(90); break;
            case 7: m.setRotate(-90); m.postScale(-1, 1); break;
            default: m.setRotate(-90);
        }
        return m;
    }

    /**
     * The turn ImageDecoder leaves to the app of an image's orientation: none for a JPEG or a WebP whose EXIF it reads,
     * and all of a PNG's, unless this Android's decoder has learnt to read it.
     */
    static int leftByImageDecoder(Exif.Source src, int orientation) throws IOException {
        if (orientation <= 1) return 1;
        return Exif.prefixedWebP(src) || Exif.isPNG(src.head) && !DecoderTurnsPNG.VALUE ? orientation : 1;
    }

    /** Asked only once a PNG has an orientation. */
    private static final class DecoderTurnsPNG {
        /** A PNG of 2 by 1 pixels with orientation 6. */
        private static final int[] PNG = {
                0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x00, 0x00, 0x0d, 0x49, 0x48, 0x44, 0x52,
                0x00, 0x00, 0x00, 0x02, 0x00, 0x00, 0x00, 0x01, 0x08, 0x00, 0x00, 0x00, 0x00, 0xd1, 0x49, 0x20,
                0x56, 0x00, 0x00, 0x00, 0x1a, 0x65, 0x58, 0x49, 0x66, 0x4d, 0x4d, 0x00, 0x2a, 0x00, 0x00, 0x00,
                0x08, 0x00, 0x01, 0x01, 0x12, 0x00, 0x03, 0x00, 0x00, 0x00, 0x01, 0x00, 0x06, 0x00, 0x00, 0x00,
                0x00, 0x00, 0x00, 0xd6, 0x67, 0x4b, 0x69, 0x00, 0x00, 0x00, 0x0b, 0x49, 0x44, 0x41, 0x54, 0x78,
                0x9c, 0x63, 0x60, 0xf8, 0x0f, 0x00, 0x01, 0x02, 0x01, 0x00, 0x42, 0xbe, 0xbc, 0x68, 0x00, 0x00,
                0x00, 0x00, 0x49, 0x45, 0x4e, 0x44, 0xae, 0x42, 0x60, 0x82,
        };
        static final boolean VALUE = turnsPNG();

        private static boolean turnsPNG() {
            byte[] data = new byte[PNG.length];
            for (int i = 0; i < data.length; i++) data[i] = (byte) PNG[i];
            try {
                Bitmap b = ImageDecoder.decodeBitmap(ImageDecoder.createSource(ByteBuffer.wrap(data)),
                        (decoder, info, src) -> decoder.setAllocator(ImageDecoder.ALLOCATOR_SOFTWARE));
                return b.getWidth() == 1;
            } catch (IOException e) {
                return false;
            }
        }
    }
}
