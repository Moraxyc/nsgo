package dev.oneo.nsgo;

import android.text.Layout;
import java.text.BreakIterator;
import java.util.ArrayList;
import java.util.List;

/**
 * Where the characters of a final layout are, in its pixels, by the rules of
 * driver.CaretLayout: a selection measures its lines and its caret with it on
 * the UI thread, and Go reads the same clusters through Text.carets. It keeps
 * what it measured, as a drag asks again at each move.
 */
final class LineBoxes {
    /** Takes the box of what a line has selected. */
    interface Sink {
        void box(float left, float top, float right, float bottom);
    }

    final Layout layout;
    private final BreakIterator characters;
    private final float[][][] clusters;
    /** The left and right edges of whole lines. */
    private final float[][] extents;

    LineBoxes(Layout layout) {
        this.layout = layout;
        characters = characters(layout);
        clusters = new float[layout.getLineCount()][][];
        extents = new float[clusters.length][];
    }

    static BreakIterator characters(Layout l) {
        BreakIterator characters = BreakIterator.getCharacterInstance();
        characters.setText(l.getText().toString());
        return characters;
    }

    /**
     * The grapheme clusters of a line in logical order, without its break or
     * what an ellipsis replaced: UTF-16 start and end, left and right edge,
     * and 1 for right-to-left.
     */
    static float[][] clusters(Layout l, int line, BreakIterator characters) {
        int start = l.getLineStart(line), stop = TextNode.breakStart(l, line);
        int ellipsis = l.getEllipsisCount(line) > 0 ? start + l.getEllipsisStart(line) : -1;
        int resume = ellipsis >= 0 ? ellipsis + l.getEllipsisCount(line) : -1;
        List<float[]> out = new ArrayList<>();
        for (int i = start; i < stop; ) {
            int j = characters.following(i);
            if (j == BreakIterator.DONE || j > stop) j = stop;
            if (ellipsis < 0 || i < ellipsis || i >= resume) {
                boolean rtl = l.isRtlCharAt(i);
                float[] before = edges(l, line, i), after = edges(l, line, j);
                float[] box = narrowest(rtl ? after : before, rtl ? before : after);
                if (box == null) box = narrowest(concat(before, after), concat(before, after));
                if (box != null) out.add(new float[] {i, j, box[0], box[1], rtl ? 1 : 0});
            }
            i = j;
        }
        return out.toArray(new float[0][]);
    }

    /** Gives sink a box for each line the UTF-16 range from start to end has characters of, as high as the line. */
    void range(int start, int end, Sink sink) {
        if (start >= end) return;
        for (int line = layout.getLineForOffset(start); line < clusters.length && layout.getLineStart(line) < end; line++) {
            float[] x = start <= layout.getLineStart(line) && end >= TextNode.breakStart(layout, line)
                    ? extent(line) : part(line, start, end);
            if (x != null) sink.box(x[0], layout.getLineTop(line), x[1], layout.getLineBottom(line));
        }
    }

    /** The edges of a whole line, null when it has no characters. */
    private float[] extent(int line) {
        if (extents[line] == null) {
            float[] x = straight(line);
            if (x == null) x = part(line, layout.getLineStart(line), layout.getLineEnd(line));
            extents[line] = x == null ? new float[0] : x;
        }
        return extents[line].length == 0 ? null : extents[line];
    }

    /** The edges of a line whose characters all run its paragraph's way, from its two ends alone; null for another line. */
    private float[] straight(int line) {
        int start = layout.getLineStart(line), stop = TextNode.breakStart(layout, line);
        if (start >= stop || layout.getEllipsisCount(line) > 0) return null;
        boolean rtl = layout.getParagraphDirection(line) == Layout.DIR_RIGHT_TO_LEFT;
        for (int i = start; i < stop; i++) {
            if (layout.isRtlCharAt(i) != rtl) return null;
        }
        float[] from = edges(layout, line, start), to = edges(layout, line, stop);
        return from.length == 1 && to.length == 1 ? narrowest(rtl ? to : from, rtl ? from : to) : null;
    }

    private float[] part(int line, int start, int end) {
        float left = Float.MAX_VALUE, right = -Float.MAX_VALUE;
        for (float[] c : line(line)) {
            if (c[0] >= end || start >= c[1]) continue;
            left = Math.min(left, c[2]);
            right = Math.max(right, c[3]);
        }
        return right > left ? new float[] {left, right} : null;
    }

    private float[][] line(int line) {
        if (clusters[line] == null) clusters[line] = clusters(layout, line, characters);
        return clusters[line];
    }

    /**
     * The caret at offset: its x, top and bottom. With upstream it stands
     * after the character before it, on the earlier line where one wraps, else
     * before the character after it. Null without lines.
     */
    float[] caret(int offset, boolean upstream) {
        if (clusters.length == 0) return null;
        int line = layout.getLineForOffset(offset);
        if (upstream && line > 0 && layout.getLineStart(line) == offset) line--;
        boolean rtl = layout.getParagraphDirection(line) == Layout.DIR_RIGHT_TO_LEFT;
        float x = layout.getLineLeft(line) + (rtl ? layout.getLineWidth(line) : 0);
        boolean found = false;
        float[][] all = line(line);
        for (float[] c : all) {
            float leading = c[4] == 1 ? c[3] : c[2], trailing = c[4] == 1 ? c[2] : c[3];
            if (c[0] == offset && (!upstream || !found)) {
                x = leading;
                found = true;
            } else if (c[1] == offset && (upstream || !found)) {
                x = trailing;
                found = true;
            } else if (!found && c[0] < offset && offset < c[1]) {
                x = leading;
            }
        }
        if (!found && all.length > 0) {
            float[] last = all[all.length - 1];
            if (offset >= last[1]) x = last[4] == 1 ? last[2] : last[3];
        }
        return new float[] {x, layout.getLineTop(line), layout.getLineBottom(line)};
    }

    /**
     * The x of the end of a line that wrapped: the far edge of the line in
     * its paragraph's direction, as far from where it starts as it is wide.
     */
    private static float wrappedEndX(Layout l, int line) {
        float width = l.getLineWidth(line);
        float start = l.getPrimaryHorizontal(l.getLineStart(line));
        return l.getParagraphDirection(line) == Layout.DIR_RIGHT_TO_LEFT ? start - width : start + width;
    }

    /**
     * The carets of offset on a line: Android's primary and secondary ones,
     * which differ where the direction changes. A wrapped line's end is one
     * of its own: getOffsetForHorizontal and the carets stop before it.
     */
    private static float[] edges(Layout l, int line, int offset) {
        if (offset == l.getLineEnd(line) && line < l.getLineCount() - 1) return new float[] {wrappedEndX(l, line)};
        float primary = l.getPrimaryHorizontal(offset), secondary = l.getSecondaryHorizontal(offset);
        return primary == secondary ? new float[] {primary} : new float[] {primary, secondary};
    }

    /** The narrowest box from one of lefts to one of rights, or null when none has width. */
    private static float[] narrowest(float[] lefts, float[] rights) {
        float[] best = null;
        for (float lo : lefts) {
            for (float hi : rights) {
                if (hi > lo && (best == null || hi - lo < best[1] - best[0])) best = new float[] {lo, hi};
            }
        }
        return best;
    }

    private static float[] concat(float[] a, float[] b) {
        float[] out = new float[a.length + b.length];
        System.arraycopy(a, 0, out, 0, a.length);
        System.arraycopy(b, 0, out, a.length, b.length);
        return out;
    }
}
