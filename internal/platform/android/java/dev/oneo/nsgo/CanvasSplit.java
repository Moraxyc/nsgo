package dev.oneo.nsgo;

import java.nio.BufferUnderflowException;
import java.nio.ByteBuffer;
import java.util.Arrays;

/**
 * Pure-Java analysis and path-key helpers for {@link CanvasNode}:
 * <ul>
 *   <li>Scans an encoded drawing's op bytes and bound animated argument offsets
 *       once on {@code setOps} to determine whether the drawing needs a
 *       compositing layer, casts shadows, can draw all shadows from masks, and
 *       where it splits into a static prefix ({@code [0, split)}) and an
 *       animated suffix ({@code [split, ops.length)}).</li>
 *   <li>Holds {@link PathKey}, the verbs and view-space points of a built path,
 *       so {@link CanvasNode} keeps unchanged {@code Path} instances across
 *       replays without triggering Skia coverage-mask re-uploads.</li>
 * </ul>
 *
 * Pure Java (no {@code android.*} imports) so host JVM tests verify parity with
 * Go's {@code writeDrawing} directly.
 */
final class CanvasSplit {
    private CanvasSplit() {}

    /** Maximum pixel area of a compositing-layer prefix RenderNode (4 MB at ARGB_8888). */
    static final long MAX_LAYERED_PREFIX = 1L << 20;

    static final class Analysis {
        static final Analysis EMPTY = new Analysis(false, false, false, true, -1);
        static final Analysis FALLBACK = new Analysis(true, true, true, false, -1);

        /** Any op in the drawing clears or uses a composite other than source-over. */
        final boolean needsLayer;
        /** Any op in the prefix [0, split) clears or uses a composite other than source-over. */
        final boolean prefixLayered;
        /** The drawing has an active or bound shadow op. */
        final boolean hasShadow;
        /** Every shadow the drawing may cast is a solid fill drawn source-over or lighter. */
        final boolean shadowsFromMasks;
        /** Byte offset of the first animated op when splittable (> 0), else -1. */
        final int split;

        Analysis(boolean needsLayer, boolean prefixLayered, boolean hasShadow, boolean shadowsFromMasks, int split) {
            this.needsLayer = needsLayer;
            this.prefixLayered = prefixLayered;
            this.hasShadow = hasShadow;
            this.shadowsFromMasks = shadowsFromMasks;
            this.split = split;
        }

        boolean splits() {
            return split > 0;
        }

        boolean allowsSplit(int width, int height) {
            return split > 0 && width > 0 && height > 0
                    && (!prefixLayered || (long) width * height <= MAX_LAYERED_PREFIX);
        }
    }

    /** A path's elements as built: each verb, then its view-space coordinates. */
    static final class PathKey {
        float[] values = new float[32];
        int length;

        void reset() {
            length = 0;
        }

        void add(float v) {
            if (length == values.length) values = Arrays.copyOf(values, length * 2);
            values[length++] = v;
        }

        void add(float[] a, int n) {
            if (length + n > values.length) values = Arrays.copyOf(values, Math.max(length + n, length * 2));
            System.arraycopy(a, 0, values, length, n);
            length += n;
        }

        void set(PathKey other) {
            length = 0;
            add(other.values, other.length);
        }

        boolean sameAs(PathKey other) {
            if (length != other.length) return false;
            for (int k = 0; k < length; k++) {
                if (Float.floatToRawIntBits(values[k]) != Float.floatToRawIntBits(other.values[k])) return false;
            }
            return true;
        }
    }

    /**
     * Analyzes {@code ops} and its bound argument byte {@code offsets}.
     *
     * <p>A drawing splits at the start of the first operation containing a
     * bound offset when operations precede it ({@code split > 0}), no
     * {@code Save} or unsaved {@code Clip} is open at that point, the composite
     * operator there is {@code source-over}, the drawing has no shadows, and
     * every operation from there onward is {@code source-over} (no
     * {@code Clear} or non-zero {@code Composite}).
     */
    static Analysis analyze(byte[] ops, int[] offsets) {
        if (ops == null || ops.length == 0) return Analysis.EMPTY;
        int minOffset = Integer.MAX_VALUE;
        if (offsets != null) {
            for (int off : offsets) {
                if (off >= 0 && off < ops.length && off < minOffset) minOffset = off;
            }
        }
        ByteBuffer b = ByteBuffer.wrap(ops);
        boolean needsLayer = false;
        boolean prefixLayered = false;
        boolean hasShadow = false;
        boolean layeredShadow = false;
        boolean clippedOutsideSave = false;
        boolean splittableAtFirst = false;
        boolean suffixSourceOverOnly = true;
        int firstAnimated = -1;
        int saveDepth = 0;
        int composite = 0;
        int[] compStack = new int[16];
        try {
            while (b.hasRemaining()) {
                int opStart = b.position();
                int op = b.get() & 0xff;
                boolean inSuffix = firstAnimated >= 0;
                int opComposite = 0;
                boolean setsComposite = false;
                boolean opClears = false;
                boolean opShadowActive = false;

                switch (op) {
                    case Protocol.DRAW_SAVE:
                        if (saveDepth == compStack.length) compStack = Arrays.copyOf(compStack, compStack.length * 2);
                        compStack[saveDepth++] = composite;
                        break;
                    case Protocol.DRAW_RESTORE:
                        if (saveDepth > 0) composite = compStack[--saveDepth];
                        break;
                    case Protocol.DRAW_TRANSLATE:
                    case Protocol.DRAW_SCALE:
                    case Protocol.DRAW_MOVE_TO:
                    case Protocol.DRAW_LINE_TO:
                        skip(b, 8);
                        break;
                    case Protocol.DRAW_ROTATE:
                    case Protocol.DRAW_LINE_WIDTH:
                    case Protocol.DRAW_LINE_DASH_OFFSET:
                    case Protocol.DRAW_MITER_LIMIT:
                    case Protocol.DRAW_ALPHA:
                    case Protocol.DRAW_FILL_COLOR:
                    case Protocol.DRAW_STROKE_COLOR:
                        skip(b, 4);
                        break;
                    case Protocol.DRAW_TRANSFORM:
                    case Protocol.DRAW_SET_TRANSFORM:
                    case Protocol.DRAW_CUBIC_TO:
                        skip(b, 24);
                        break;
                    case Protocol.DRAW_BEGIN_PATH:
                    case Protocol.DRAW_CLOSE_PATH:
                        break;
                    case Protocol.DRAW_QUAD_TO:
                    case Protocol.DRAW_RECT:
                    case Protocol.DRAW_ELLIPSE:
                        skip(b, 16);
                        break;
                    case Protocol.DRAW_ROUND_RECT:
                        skip(b, 20);
                        break;
                    case Protocol.DRAW_ARC:
                        skip(b, 21);
                        break;
                    case Protocol.DRAW_FILL:
                        skip(b, 1);
                        break;
                    case Protocol.DRAW_STROKE:
                        layeredShadow = true;
                        break;
                    case Protocol.DRAW_CLIP:
                        skip(b, 1);
                        if (saveDepth == 0) clippedOutsideSave = true;
                        break;
                    case Protocol.DRAW_FILL_GRADIENT:
                        layeredShadow = true;
                        skipGradient(b);
                        break;
                    case Protocol.DRAW_STROKE_GRADIENT:
                        skipGradient(b);
                        break;
                    case Protocol.DRAW_LINE_CAP:
                    case Protocol.DRAW_LINE_JOIN:
                        skip(b, 1);
                        break;
                    case Protocol.DRAW_LINE_DASH: {
                        int n = b.getInt();
                        if (n < 0 || n > b.remaining() / 4) return Analysis.FALLBACK;
                        skip(b, n * 4);
                        break;
                    }
                    case Protocol.DRAW_COMPOSITE:
                        opComposite = b.get() & 0xff;
                        setsComposite = true;
                        break;
                    case Protocol.DRAW_SHADOW: {
                        int color = b.getInt();
                        float dx = b.getFloat(), dy = b.getFloat(), blur = b.getFloat();
                        opShadowActive = (color & 0xff) != 0 && (dx != 0f || dy != 0f || blur > 0f);
                        break;
                    }
                    case Protocol.DRAW_FILL_TEXT:
                    case Protocol.DRAW_STROKE_TEXT:
                        layeredShadow = true;
                        skipText(b);
                        break;
                    case Protocol.DRAW_IMAGE:
                        layeredShadow = true;
                        skipImage(b);
                        break;
                    case Protocol.DRAW_VERTICES:
                        layeredShadow = true;
                        skipVertices(b);
                        break;
                    case Protocol.DRAW_ATLAS:
                        layeredShadow = true;
                        skipAtlas(b);
                        break;
                    case Protocol.DRAW_CLEAR:
                        skip(b, 16);
                        opClears = true;
                        break;
                    default:
                        return Analysis.FALLBACK;
                }

                int opEnd = b.position();
                boolean opBound = hasOffsetIn(offsets, opStart, opEnd);
                if (!inSuffix && minOffset >= opStart && minOffset < opEnd) {
                    firstAnimated = opStart;
                    inSuffix = true;
                    // State BEFORE this op executes: saveDepth/composite/clippedOutsideSave
                    // already reflect prior ops except when this op itself is SAVE/RESTORE/CLIP,
                    // none of which can hold a bound offset.
                    splittableAtFirst = opStart > 0 && saveDepth == 0 && !clippedOutsideSave && composite == 0;
                    prefixLayered = needsLayer;
                }

                if (op == Protocol.DRAW_SHADOW && (opShadowActive || opBound)) {
                    hasShadow = true;
                }
                if (opClears) {
                    needsLayer = true;
                    if (inSuffix) suffixSourceOverOnly = false;
                }
                if (setsComposite) {
                    composite = opComposite;
                    if (opComposite != 0 || opBound) {
                        needsLayer = true;
                        if (inSuffix) suffixSourceOverOnly = false;
                    }
                    if ((opComposite != 0 && opComposite != 8) || opBound) {
                        layeredShadow = true;
                    }
                }
            }
        } catch (BufferUnderflowException | IllegalArgumentException | IndexOutOfBoundsException e) {
            return Analysis.FALLBACK;
        }

        int split = (firstAnimated > 0 && splittableAtFirst && !hasShadow && suffixSourceOverOnly)
                ? firstAnimated : -1;
        return new Analysis(needsLayer, split > 0 && prefixLayered, hasShadow, !layeredShadow, split);
    }

    private static boolean hasOffsetIn(int[] offsets, int start, int end) {
        if (offsets == null || offsets.length == 0) return false;
        for (int off : offsets) {
            if (off >= start && off < end) return true;
        }
        return false;
    }

    private static void skip(ByteBuffer b, int n) {
        if (n < 0 || n > b.remaining()) throw new BufferUnderflowException();
        b.position(b.position() + n);
    }

    private static void skipString(ByteBuffer b) {
        int len = b.getInt();
        skip(b, len);
    }

    private static void skipGradient(ByteBuffer b) {
        // kind(1) + 7 floats(28) + 6 matrix floats(24) + spread(1) = 54 bytes before stop count
        skip(b, 54);
        int n = b.getInt();
        if (n < 0 || n > b.remaining() / 8) throw new IllegalArgumentException("negative gradient stops");
        skip(b, n * 8);
    }

    private static void skipText(ByteBuffer b) {
        skipString(b); // text
        skip(b, 8); // x, y
        skipString(b); // family
        skip(b, 6); // size(4) + weight(2)
        int flags = b.get() & 0xff;
        skip(b, 1); // variant
        if ((flags & 2) != 0) skipString(b); // variations
        if ((flags & 4) != 0) skipString(b); // features
        if ((flags & 16) != 0) skipString(b); // language
    }

    private static void skipImage(ByteBuffer b) {
        skipString(b); // key
        skip(b, 36); // density + x,y,w,h + sx,sy,sw,sh
        int flags = skipImageFlags(b);
        if ((flags & Protocol.DRAW_IMAGE_TINTED) != 0) skip(b, 4); // tint
    }

    /** Skips an image op's flags, which it returns, and the size that may follow them. */
    private static int skipImageFlags(ByteBuffer b) {
        int flags = b.get() & 0xff;
        if ((flags & Protocol.DRAW_IMAGE_SIZED) != 0) skip(b, 8);
        return flags;
    }

    private static void skipVertices(ByteBuffer b) {
        skipString(b); // key
        skipImageFlags(b);
        int count = b.getInt();
        if (count < 0 || count > b.remaining() / 20) throw new IllegalArgumentException("negative vertex count");
        skip(b, count * 20);
    }

    private static void skipAtlas(ByteBuffer b) {
        skipString(b); // key
        skipImageFlags(b);
        int count = b.getInt();
        if (count < 0 || count > b.remaining() / 44) throw new IllegalArgumentException("negative atlas count");
        skip(b, count * 44);
    }
}
