package dev.oneo.nsgo;

import java.io.Closeable;
import java.io.IOException;
import java.io.InputStream;
import java.nio.ByteBuffer;
import java.nio.ByteOrder;
import java.util.Arrays;

/** Reads the EXIF orientation of a JPEG, a PNG or a WebP by the same rules as Go's internal/exif. */
final class Exif {
    private Exif() {}

    /** Opens an image's bytes at their start. */
    interface Opener {
        InputStream open() throws IOException;
    }

    /** An image's bytes: its head in memory, and what follows it read from a stream only when asked for. */
    static final class Source implements Closeable {
        /** The most leading bytes read at once: a camera's orientation is within them. */
        static final int HEAD = 4096;

        final byte[] head;
        private final Opener rest;
        private InputStream stream;
        private long position;

        Source(byte[] data) {
            head = data;
            rest = null;
        }

        Source(Opener opener) throws IOException {
            byte[] first = new byte[HEAD];
            int n = 0;
            try (InputStream in = opener.open()) {
                for (int k; n < HEAD && (k = in.read(first, n, HEAD - n)) >= 0; ) n += k;
            }
            head = Arrays.copyOf(first, n);
            rest = n < HEAD ? null : opener;
        }

        /** Fills into from the bytes at at, or reports false where they end first. */
        private boolean read(long at, byte[] into) throws IOException {
            if (at >= 0 && at + into.length <= head.length) {
                System.arraycopy(head, (int) at, into, 0, into.length);
                return true;
            }
            if (rest == null || at < 0) return false;
            if (stream == null || at < position) {
                close();
                stream = rest.open();
                position = 0;
            }
            while (position < at) {
                long n = stream.skip(at - position);
                if (n <= 0) {
                    if (stream.read() < 0) return false;
                    n = 1;
                }
                position += n;
            }
            for (int n = 0, k; n < into.length; n += k) {
                k = stream.read(into, n, into.length - n);
                if (k < 0) return false;
                position += k;
            }
            return true;
        }

        @Override
        public void close() throws IOException {
            if (stream != null) stream.close();
            stream = null;
        }
    }

    private static boolean has(byte[] b, int at, String s) {
        if (b.length < at + s.length()) return false;
        for (int i = 0; i < s.length(); i++) if ((b[at + i] & 0xff) != s.charAt(i)) return false;
        return true;
    }

    static boolean isPNG(byte[] head) {
        return has(head, 0, "\u0089PNG\r\n\u001a\n");
    }

    /** The orientation of data, 1 to 8: 1 for none. */
    static int orientation(byte[] data) {
        try {
            return orientation(new Source(data));
        } catch (IOException impossible) {
            return 1;
        }
    }

    /** The orientation of an image, 1 to 8: 1 for none and for damaged metadata. */
    static int orientation(Source src) throws IOException {
        byte[] h = src.head;
        if (h.length >= 4 && (h[0] & 0xff) == 0xff && (h[1] & 0xff) == 0xd8) return jpeg(src);
        if (isPNG(h)) return png(src);
        if (isWebP(h)) return webp(src);
        return 1;
    }

    private static int jpeg(Source src) throws IOException {
        byte[] h = new byte[4];
        for (long at = 2; src.read(at, h) && (h[0] & 0xff) == 0xff && (h[1] & 0xff) != 0xda; ) {
            int n = (h[2] & 0xff) << 8 | h[3] & 0xff;
            if (n < 2) return 1;
            if ((h[1] & 0xff) == 0xe1 && prefixed(src, at + 4, n - 2)) return tiff(src, at + 4 + 6, n - 2 - 6);
            at += 2 + n;
        }
        return 1;
    }

    private static int png(Source src) throws IOException {
        byte[] h = new byte[8];
        for (long at = 8; src.read(at, h) && !has(h, 4, "IDAT") && !has(h, 4, "IEND"); ) {
            long n = ByteBuffer.wrap(h).getInt() & 0xffffffffL;
            if (has(h, 4, "eXIf")) return tiff(src, at + 8, n);
            at += 12 + n;
        }
        return 1;
    }

    private static int webp(Source src) throws IOException {
        long[] exif = webpEXIF(src);
        if (exif == null) return 1;
        return prefixed(src, exif[0], exif[1]) ? tiff(src, exif[0] + 6, exif[1] - 6) : tiff(src, exif[0], exif[1]);
    }

    /** Where a WebP's EXIF is and its size, or null. */
    private static long[] webpEXIF(Source src) throws IOException {
        byte[] h = new byte[8];
        for (long at = 12; src.read(at, h); ) {
            long n = ByteBuffer.wrap(h).order(ByteOrder.LITTLE_ENDIAN).getInt(4) & 0xffffffffL;
            if (has(h, 0, "EXIF")) return new long[] {at + 8, n};
            at += 8 + n + (n & 1);
        }
        return null;
    }

    private static boolean isWebP(byte[] h) {
        return h.length >= 30 && has(h, 0, "RIFF") && has(h, 8, "WEBPVP8X") && (h[20] & 0x08) != 0;
    }

    /** Whether src is a WebP whose EXIF keeps the prefix a JPEG's has, which ImageDecoder does not read. */
    static boolean prefixedWebP(Source src) throws IOException {
        if (!isWebP(src.head)) return false;
        long[] exif = webpEXIF(src);
        return exif != null && prefixed(src, exif[0], exif[1]);
    }

    /** A copy of a prefixedWebP without the prefix, which ImageDecoder turns: its EXIF moves over the prefix. */
    static byte[] withoutPrefix(byte[] webp) throws IOException {
        long[] exif = webpEXIF(new Source(webp));
        byte[] bare = webp.clone();
        int at = (int) exif[0], end = (int) Math.min(exif[0] + exif[1], webp.length);
        System.arraycopy(webp, at + 6, bare, at, end - at - 6);
        return bare;
    }

    private static boolean prefixed(Source src, long at, long n) throws IOException {
        byte[] p = new byte[6];
        return n >= p.length && src.read(at, p) && has(p, 0, "Exif\0\0");
    }

    /** The orientation in the n bytes of EXIF data whose TIFF header is at at. */
    private static int tiff(Source src, long at, long n) throws IOException {
        byte[] b = new byte[8];
        if (n < 8 || !src.read(at, b)) return 1;
        ByteOrder order;
        if (has(b, 0, "II")) order = ByteOrder.LITTLE_ENDIAN;
        else if (has(b, 0, "MM")) order = ByteOrder.BIG_ENDIAN;
        else return 1;
        long ifd = ByteBuffer.wrap(b).order(order).getInt(4) & 0xffffffffL;
        byte[] c = new byte[2], e = new byte[12];
        if (ifd + 2 > n || !src.read(at + ifd, c)) return 1;
        int count = ByteBuffer.wrap(c).order(order).getShort() & 0xffff;
        for (int i = 0; i < count; i++) {
            long entry = ifd + 2 + 12L * i;
            if (entry + 12 > n || !src.read(at + entry, e)) return 1;
            ByteBuffer field = ByteBuffer.wrap(e).order(order);
            if (field.getShort(0) != 0x0112) continue;
            int turn = field.getShort(8) & 0xffff;
            return turn >= 1 && turn <= 8 ? turn : 1;
        }
        return 1;
    }

    /** Whether orientation swaps a picture's width and height. */
    static boolean quarter(int orientation) {
        return orientation >= 5;
    }

    /** from, w by h pixels, turned upright from orientation, 2 to 8. */
    static int[] turn(int[] from, int w, int h, int orientation) {
        int[] to = new int[from.length];
        for (int y = 0, i = 0; y < h; y++) {
            for (int x = 0; x < w; x++, i++) {
                int at;
                switch (orientation) {
                    case 2: at = y * w + w - 1 - x; break;
                    case 3: at = (h - 1 - y) * w + w - 1 - x; break;
                    case 4: at = (h - 1 - y) * w + x; break;
                    case 5: at = x * h + y; break;
                    case 6: at = x * h + h - 1 - y; break;
                    case 7: at = (w - 1 - x) * h + h - 1 - y; break;
                    default: at = (w - 1 - x) * h + y;
                }
                to[at] = from[i];
            }
        }
        return to;
    }
}
