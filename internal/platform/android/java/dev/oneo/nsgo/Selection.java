package dev.oneo.nsgo;

import android.app.Activity;
import android.content.ActivityNotFoundException;
import android.content.ClipData;
import android.content.ClipboardManager;
import android.content.Context;
import android.content.ContextWrapper;
import android.content.Intent;
import android.content.pm.ActivityInfo;
import android.content.pm.PackageManager;
import android.content.pm.ResolveInfo;
import android.content.res.TypedArray;
import android.graphics.Rect;
import android.graphics.drawable.Drawable;
import android.text.Layout;
import android.view.ActionMode;
import android.view.Menu;
import android.view.MenuItem;
import android.view.MotionEvent;
import android.view.View;
import android.view.ViewGroup;
import android.widget.FrameLayout;
import android.widget.ImageView;
import java.util.ArrayList;
import java.util.Arrays;
import java.util.Collections;
import java.util.HashMap;
import java.util.List;
import java.util.Map;
import java.util.function.ToIntFunction;

/**
 * A selection across the texts of a selection area (a view with
 * SelectionArea, or a selectable text outside one), as Android's text
 * views select: a long press selects a word and shows the system's
 * handles and its floating toolbar with Copy and Select all; the handles
 * move the ends, and a tap elsewhere clears it. It follows the model of
 * internal/driver/selection.go, on the UI thread, with Android's word
 * boundaries (BreakIterator). Points are in the host view's pixels, and
 * the texts' boxes in the area's, so what is around the area may move,
 * scale and turn it.
 */
final class Selection {
    /** A place in the area's texts: a text by its index, and a UTF-16 offset. */
    static final class Position {
        final int text, offset;

        Position(int text, int offset) {
            this.text = text;
            this.offset = offset;
        }

        boolean before(Position o) {
            return text < o.text || text == o.text && offset < o.offset;
        }
    }

    /** Receives selection changes. */
    interface Listener {
        void onSelectionChange(Report report);
    }

    /** What an area has selected, in its pixels; empty text and zero size for no selection. */
    static final class Report {
        String text = "";
        /** The box of the texts the selection touches. */
        int x, y, width, height;
        /** What each text has selected, in document order. */
        final List<TextNode> texts = new ArrayList<>();
        final List<int[]> ranges = new ArrayList<>();
        /** The left, top, right and bottom of the selected characters' lines, and of the caret where the selection ends as the user moved it; null when nothing is to measure. */
        float[] lines, focus;

        /** Whether o says the same, but for what the arithmetic of a scroll moves a box by. */
        boolean same(Report o) {
            if (x != o.x || y != o.y || width != o.width || height != o.height || !text.equals(o.text)
                    || !texts.equals(o.texts) || !near(lines, o.lines) || !near(focus, o.focus)) return false;
            for (int i = 0; i < ranges.size(); i++) {
                if (!Arrays.equals(ranges.get(i), o.ranges.get(i))) return false;
            }
            return true;
        }

        private static boolean near(float[] a, float[] b) {
            if (a == null || b == null) return a == b;
            for (int i = 0; i < a.length; i++) {
                if (Math.abs(a[i] - b[i]) > 0.05f) return false;
            }
            return true;
        }

        /**
         * The lines, the focus and the ranges as Go's readSelection reads
         * them: numbers a space apart, two boxes of x, y, width and height in
         * points, then each text's ID, start and end; "" without a range. The lines
         * have no size where no selected character has a width, as a line break
         * alone: core takes the box of the texts then, as from Apple's targets.
         */
        String detail(float density, ToIntFunction<TextNode> id) {
            StringBuilder b = new StringBuilder();
            if (texts.isEmpty()) return "";
            for (float[] box : new float[][] {lines, focus}) {
                float[] r = box == null ? new float[4] : box;
                b.append(r[0] / density).append(' ').append(r[1] / density).append(' ')
                        .append((r[2] - r[0]) / density).append(' ').append((r[3] - r[1]) / density).append(' ');
            }
            for (int i = 0; i < texts.size(); i++) {
                b.append(id.applyAsInt(texts.get(i))).append(' ').append(ranges.get(i)[0]).append(' ').append(ranges.get(i)[1]).append(' ');
            }
            return b.toString();
        }
    }

    /** The actions of the app's own that the area offers for what it has selected. */
    interface Actions {
        /** Each one's name and label. */
        String[][] offered();

        void choose(String name);
    }

    /** Maps points between the host view and one in it. */
    interface Places {
        /** The point x, y of view in the host. */
        float[] toHost(View view, float x, float y);

        /** The host's point x, y in view, or null when a transform leaves view no area. */
        float[] fromHost(View view, float x, float y);
    }

    private final ViewGroup host;
    private final Places places;
    final View area;
    private final Listener listener;
    private final TextMagnifier magnifier;
    /** Null where the area can have none. */
    Actions actions;
    /** The area's texts in document order, and their content boxes in the area. */
    private final List<TextNode> texts = new ArrayList<>();
    private final List<Rect> boxes = new ArrayList<>();
    private Position start, end;
    /** The texts the ends are in, to find them again after a batch. */
    private TextNode startText, endText;
    private final ImageView[] handles = new ImageView[2];
    /** Which of the theme's handles each shows, 0 the left one and 1 the right, and the color it is tinted. */
    private final int[] shape = new int[2], tint = new int[2];
    /** Whether a drag moves the start, and whether the last one that moved an end left it at the start. */
    private boolean movesStart, focusStart;
    /** Whether a finger moves an end, and where it holds it in the host, for the magnifier. */
    private boolean fingerDown;
    private float fingerX, fingerY;
    private ActionMode toolbar;
    private final int[] hostAt = new int[2];
    private Report told = new Report();
    /** Where the characters of the texts measured are, while they keep their layouts. */
    private final Map<TextNode, LineBoxes> measured = new HashMap<>();

    Selection(ViewGroup host, View area, Listener listener, Places places, TextMagnifier magnifier) {
        this.host = host;
        this.area = area;
        this.listener = listener;
        this.places = places;
        this.magnifier = magnifier;
    }

    /** Lists the area's texts again, with their boxes in it. */
    private void list() {
        texts.clear();
        boxes.clear();
        walk(area);
    }

    /** The box in the area, or in the host with inHost, around the content of t. */
    private Rect box(TextNode t, boolean inHost) {
        float left = Float.MAX_VALUE, top = Float.MAX_VALUE, right = -Float.MAX_VALUE, bottom = -Float.MAX_VALUE;
        int w = t.layout().getWidth(), h = t.layout().getHeight();
        for (int corner = 0; corner < 4; corner++) {
            float[] p = places.toHost(t, t.textX() + (corner % 2) * w, t.textY() + (corner / 2) * h);
            if (!inHost) p = places.fromHost(area, p[0], p[1]);
            if (p == null) return new Rect(0, 0, 0, 0);
            left = Math.min(left, p[0]);
            top = Math.min(top, p[1]);
            right = Math.max(right, p[0]);
            bottom = Math.max(bottom, p[1]);
        }
        return new Rect(Math.round(left), Math.round(top), Math.round(right), Math.round(bottom));
    }

    private void walk(View v) {
        if (v.getVisibility() != View.VISIBLE) return;
        if (v instanceof TextNode) {
            TextNode t = (TextNode) v;
            if (t.selectable != Protocol.SELECTABLE_OFF && t.layout() != null) {
                texts.add(t);
                boxes.add(box(t, false));
            }
            return;
        }
        if (v instanceof ViewGroup) {
            ViewGroup g = (ViewGroup) v;
            for (int i = 0; i < g.getChildCount(); i++) walk(g.getChildAt(i));
        }
    }

    private CharSequence content(int i) {
        return texts.get(i).layout().getText();
    }

    private boolean continues(int i) {
        return i > 0 && i < texts.size() && texts.get(i).continuesText;
    }

    private boolean continuesFrom(int prev, int cur) {
        if (prev < 0 || cur <= prev) return false;
        for (int j = prev + 1; j <= cur; j++) {
            if (!continues(j)) return false;
        }
        return true;
    }

    private static boolean isTrailingLineSpace(CharSequence c, int from) {
        if (from >= c.length()) return false;
        for (int i = from; i < c.length(); i++) {
            char ch = c.charAt(i);
            if (!Character.isWhitespace(ch) || ch == '\n') return false;
        }
        return true;
    }

    /** The offset nearest the host's point x, y in text i, clamped into it. */
    private int offsetAt(int i, float x, float y) {
        TextNode t = texts.get(i);
        Layout l = t.layout();
        float[] p = places.fromHost(t, x, y);
        if (p == null) return 0;
        p[0] -= t.textX();
        p[1] -= t.textY();
        float px = Math.min(Math.max(p[0], 0), l.getWidth());
        float py = Math.min(Math.max(p[1], 0), l.getHeight() - 1);
        int offset = l.getOffsetForHorizontal(l.getLineForVertical((int) py), px);
        CharSequence c = l.getText();
        if (offset > 0 && offset < c.length() && Character.isLowSurrogate(c.charAt(offset))) offset--;
        if (p[0] > l.getWidth() && continues(i + 1) && isTrailingLineSpace(c, offset)) {
            return c.length();
        }
        return offset;
    }

    /** The position under the host's point hostX, hostY, by the hit-testing rule of selection.go; null without texts. */
    private Position hit(float hostX, float hostY) {
        int count = texts.size();
        float[] at = places.fromHost(area, hostX, hostY);
        if (count == 0 || at == null) return null;
        float x = at[0], y = at[1];
        for (int i = 0; i < count; i++) {
            if (boxes.get(i).contains((int) x, (int) y)) return new Position(i, offsetAt(i, hostX, hostY));
        }
        int nearest = -1;
        float best = 0;
        for (int i = 0; i < count; i++) {
            Rect f = boxes.get(i);
            if (y < f.top || y >= f.bottom) continue;
            float d = x < f.left ? f.left - x : Math.max(x - f.right, 0);
            if (nearest < 0 || d < best) {
                nearest = i;
                best = d;
            }
        }
        if (nearest >= 0) return new Position(nearest, offsetAt(nearest, hostX, hostY));
        int above = -1, below = -1;
        for (int i = count - 1; i >= 0; i--) {
            if (boxes.get(i).bottom <= y) {
                above = i;
                break;
            }
        }
        for (int i = 0; i < count; i++) {
            if (boxes.get(i).top > y) {
                below = i;
                break;
            }
        }
        if (above >= 0 && (below < 0 || y - boxes.get(above).bottom <= boxes.get(below).top - y)) {
            return new Position(above, content(above).length());
        }
        if (below >= 0) return new Position(below, 0);
        return new Position(count - 1, content(count - 1).length());
    }

    /** The position for selecting a word at x, y: the character directly under x, y when the nearest caret stands after it. */
    private Position hitWord(float x, float y) {
        Position p = hit(x, y);
        if (p == null || p.offset <= 0) return p;
        CharSequence c = content(p.text);
        if (p.offset > c.length()) return p;
        int before = p.offset - Character.charCount(Character.codePointBefore(c, p.offset));
        TextNode t = texts.get(p.text);
        float[] at = places.fromHost(t, x, y);
        if (at == null) return p;
        float localX = at[0] - t.textX();
        float localY = at[1] - t.textY();
        Layout l = t.layout();
        int line = l.getLineForOffset(before);
        float top = l.getLineTop(line);
        float bottom = l.getLineBottom(line);
        if (localY < top || localY >= bottom) return p;
        float x0 = l.getPrimaryHorizontal(before);
        float x1;
        if (p.offset == l.getLineEnd(line) && line < l.getLineCount() - 1) {
            float startX = l.getPrimaryHorizontal(l.getLineStart(line));
            float w = l.getLineWidth(line);
            x1 = l.getParagraphDirection(line) == Layout.DIR_RIGHT_TO_LEFT ? startX - w : startX + w;
        } else {
            float primary = l.getPrimaryHorizontal(p.offset);
            float secondary = l.getSecondaryHorizontal(p.offset);
            if (primary != secondary && secondary != x0 && Math.abs(secondary - x0) < Math.abs(primary - x0)) {
                x1 = secondary;
            } else {
                x1 = primary;
            }
        }
        float left = Math.min(x0, x1);
        float right = Math.max(x0, x1);
        if (localX >= left && localX < right) {
            return new Position(p.text, before);
        }
        return p;
    }

    /** Selects the word at x, y, as a long press does; false when nothing is there. */
    boolean selectWordAt(float x, float y) {
        list();
        Position p = hitWord(x, y);
        if (p == null) return false;
        int[] range = WordBreak.wordRange(content(p.text), p.offset);
        focusStart = false;
        set(new Position(p.text, range[0]), new Position(p.text, range[1]));
        return true;
    }

    /** Selects every text of the area. */
    void selectAll() {
        list();
        if (texts.isEmpty()) {
            clear();
            return;
        }
        int last = texts.size() - 1;
        focusStart = false;
        set(new Position(0, 0), new Position(last, content(last).length()));
    }

    /** Begins moving end h, 0 the start and 1 the end, keeping the other. */
    void beginDrag(int h) {
        movesStart = h == 0;
    }

    /** Magnifies the text at the end that moves, with the finger holding it at x, y, until lift. */
    void touch(float x, float y) {
        follow(x, y);
        magnify();
    }

    /** Has the magnifier go to a finger at x, y as the drag after it moves the end. */
    void follow(float x, float y) {
        fingerDown = true;
        fingerX = x;
        fingerY = y;
    }

    /** Ends what touch began. */
    void lift() {
        fingerDown = false;
        magnifier.hide(area);
    }

    /** Follows the end that moves with the magnifier while a finger is down. */
    private void magnify() {
        if (!fingerDown) return;
        if (isEmpty()) {
            magnifier.hide(area);
            return;
        }
        float[] c = caret(movesStart ? 0 : 1);
        magnifier.show(area, fingerX, fingerY, c[5], c[1], c[0], c[2]);
    }

    /** Moves the end beginDrag took to x, y; past the other end it becomes that end, which stays where it is. */
    void drag(float x, float y) {
        if (start == null) return;
        list();
        Position p = hit(x, y);
        if (p == null) return;
        Position fixed = movesStart ? end : start;
        movesStart = focusStart = p.before(fixed);
        if (movesStart) {
            set(p, fixed);
        } else {
            set(fixed, p);
        }
    }

    private void set(Position s, Position e) {
        start = s;
        end = e;
        startText = texts.get(s.text);
        endText = texts.get(e.text);
        show();
    }

    /** Has each text draw its part, reports any change, and places the handles and the toolbar. */
    private void show() {
        for (int i = 0; i < texts.size(); i++) {
            int from = 0, to = content(i).length();
            if (start == null || i < start.text || i > end.text) {
                from = to = 0;
            } else {
                if (i == start.text) from = start.offset;
                if (i == end.text) to = end.offset;
            }
            texts.get(i).select(from, to);
        }
        tell();
        placeHandles();
        magnify();
        if (toolbar != null) toolbar.invalidateContentRect();
    }

    /** Follows the texts after a batch, or as views scroll; false once the area is gone. */
    boolean refresh() {
        if (!area.isAttachedToWindow() || start == null) return false;
        List<TextNode> before = new ArrayList<>(texts);
        list();
        int s = texts.indexOf(startText), e = texts.indexOf(endText);
        for (TextNode t : before) {
            if (!texts.contains(t)) t.select(0, 0);
        }
        measured.keySet().retainAll(texts);
        if (s < 0 || e < 0) return false;
        start = new Position(s, Math.min(start.offset, content(s).length()));
        end = new Position(e, Math.min(end.offset, content(e).length()));
        show();
        return true;
    }

    /** Clears the highlight, the handles, the magnifier and the toolbar. */
    void clear() {
        lift();
        for (TextNode t : texts) t.select(0, 0);
        for (ImageView h : handles) {
            if (h != null) host.removeView(h);
        }
        if (toolbar != null) {
            ActionMode t = toolbar;
            toolbar = null;
            t.finish();
        }
        start = end = null;
        startText = endText = null;
        measured.clear();
        tell();
    }

    /** Reports the selection when it changed. */
    private void tell() {
        Report r = new Report();
        if (start != null) {
            Rect touched = null;
            for (int i = start.text; i <= end.text; i++) {
                int from = i == start.text ? start.offset : 0;
                int to = i == end.text ? end.offset : content(i).length();
                if (from >= to) continue;
                r.texts.add(texts.get(i));
                r.ranges.add(new int[] {from, to});
                Rect f = boxes.get(i);
                touched = touched == null ? new Rect(f.left, f.top, f.right, f.bottom)
                        : new Rect(Math.min(touched.left, f.left), Math.min(touched.top, f.top),
                                Math.max(touched.right, f.right), Math.max(touched.bottom, f.bottom));
            }
            if (touched != null && touched.bottom > touched.top) {
                r.x = touched.left;
                r.y = touched.top;
                r.width = touched.right - touched.left;
                r.height = touched.bottom - touched.top;
                r.text = text();
            }
            measure(r);
        }
        if (r.same(told)) return;
        told = r;
        if (listener != null) listener.onSelectionChange(r);
    }

    /** Measures the lines and the focus of what r has selected. */
    private void measure(Report r) {
        float[] lines = none();
        for (int i = 0; i < r.texts.size(); i++) {
            TextNode t = r.texts.get(i);
            float[] map = toArea(t);
            if (map == null) continue;
            int[] range = r.ranges.get(i);
            lineBoxes(t).range(range[0], range[1], (left, top, right, bottom) -> include(lines, map, left, top, right, bottom));
        }
        if (lines[2] >= lines[0]) r.lines = lines;
        if (r.texts.isEmpty()) return;
        Position at = focusStart ? start : end;
        TextNode t = texts.get(at.text);
        float[] map = toArea(t), caret = lineBoxes(t).caret(at.offset, !focusStart);
        if (map == null || caret == null) return;
        r.focus = none();
        include(r.focus, map, caret[0], caret[1], caret[0], caret[2]);
    }

    private LineBoxes lineBoxes(TextNode t) {
        LineBoxes b = measured.get(t);
        if (b == null || b.layout != t.layout()) {
            b = new LineBoxes(t.layout());
            measured.put(t, b);
        }
        return b;
    }

    private static float[] none() {
        return new float[] {Float.MAX_VALUE, Float.MAX_VALUE, -Float.MAX_VALUE, -Float.MAX_VALUE};
    }

    /** Where the layout of t is in the area: the area's point of its origin, and how far one pixel right and one down go; null where a transform leaves the area no size. */
    private float[] toArea(TextNode t) {
        float x = t.textX(), y = t.textY(), w = Math.max(t.layout().getWidth(), 1), h = Math.max(t.layout().getHeight(), 1);
        float[] o = inArea(t, x, y), a = inArea(t, x + w, y), b = inArea(t, x, y + h);
        if (o == null || a == null || b == null) return null;
        return new float[] {o[0], o[1], (a[0] - o[0]) / w, (a[1] - o[1]) / w, (b[0] - o[0]) / h, (b[1] - o[1]) / h};
    }

    private float[] inArea(TextNode t, float x, float y) {
        float[] p = places.toHost(t, x, y);
        return places.fromHost(area, p[0], p[1]);
    }

    /** Grows box around a box of a layout toArea placed. */
    private static void include(float[] box, float[] map, float left, float top, float right, float bottom) {
        for (int corner = 0; corner < 4; corner++) {
            float x = corner % 2 == 0 ? left : right, y = corner / 2 == 0 ? top : bottom;
            float ax = map[0] + x * map[2] + y * map[4], ay = map[1] + x * map[3] + y * map[5];
            box[0] = Math.min(box[0], ax);
            box[1] = Math.min(box[1], ay);
            box[2] = Math.max(box[2], ax);
            box[3] = Math.max(box[3], ay);
        }
    }

    /** The selected text: continued texts joined directly, texts on one row joined by a tab, others by a line break; attachments as their copy text. */
    String text() {
        if (start == null) return "";
        StringBuilder out = new StringBuilder();
        Rect previous = null;
        int prevIndex = -1;
        for (int i = start.text; i <= end.text; i++) {
            CharSequence c = content(i);
            int from = i == start.text ? start.offset : 0, to = i == end.text ? end.offset : c.length();
            if (from >= to) continue;
            Rect f = boxes.get(i);
            if (previous != null && !continuesFrom(prevIndex, i)) {
                out.append(previous.top < f.bottom && f.top < previous.bottom ? '\t' : '\n');
            }
            previous = f;
            prevIndex = i;
            out.append(texts.get(i).copy.text(c, from, to));
        }
        return out.toString();
    }

    /** The place of end h, 0 the start and 1 the end. */
    private Position end(int h) {
        return h == 0 ? start : end;
    }

    /** Whether the character end h selects up to is right-to-left, so the selection lies on the caret's other side. */
    private boolean rtlAt(int h) {
        Position p = end(h);
        Layout l = texts.get(p.text).layout();
        return l.getText().length() > 0 && l.isRtlCharAt(h == 0 ? Math.min(p.offset, l.getText().length() - 1) : Math.max(p.offset - 1, 0));
    }

    /** The caret of end h in the host: x at the edge of what it selects at its line's bottom, the line's top and bottom there, the caret's middle, and x at the line's top, which a turned text has elsewhere. */
    private float[] caret(int h) {
        Position p = end(h);
        TextNode t = texts.get(p.text);
        Layout l = t.layout();
        int line = l.getLineForOffset(p.offset);
        boolean rtlLine = l.getParagraphDirection(line) == Layout.DIR_RIGHT_TO_LEFT;
        float x = t.textX() + (rtlAt(h) == rtlLine ? l.getPrimaryHorizontal(p.offset) : l.getSecondaryHorizontal(p.offset));
        float[] top = places.toHost(t, x, t.textY() + l.getLineTop(line));
        float[] bottom = places.toHost(t, x, t.textY() + l.getLineBottom(line));
        return new float[] {bottom[0], top[1], bottom[1], (top[0] + bottom[0]) / 2, (top[1] + bottom[1]) / 2, top[0]};
    }

    /**
     * Puts the system's handles under the ends, their points at the carets,
     * in the start text's highlight made opaque (SelectionColors.handle), or
     * the theme's.
     */
    private void placeHandles() {
        if (start == null) return;
        int color = startText != null ? startText.selectionColor() : 0;
        if (color != 0) color = SelectionColors.handle(color);
        for (int h = 0; h < 2; h++) {
            // Each handle stands outside the selection, so a right-to-left end takes the other one.
            int side = rtlAt(h) ? 1 - h : h;
            boolean added = handles[h] == null;
            if (added) handles[h] = handle(h);
            if (added || shape[h] != side || tint[h] != color) {
                shape[h] = side;
                tint[h] = color;
                Drawable d = drawable(side);
                if (color != 0) d.setTint(color);
                handles[h].setImageDrawable(d);
            }
            if (added) host.addView(handles[h]);
            Drawable d = handles[h].getDrawable();
            float[] c = caret(h);
            // As TextView places them: the left one's point three quarters
            // across, the right one's a quarter.
            int w = d.getIntrinsicWidth(), x = Math.round(c[0] - (side == 0 ? w * 3 / 4f : w / 4f));
            FrameLayout.LayoutParams lp = new FrameLayout.LayoutParams(w, d.getIntrinsicHeight());
            lp.leftMargin = x;
            lp.topMargin = Math.round(c[2]);
            handles[h].setLayoutParams(lp);
            handles[h].bringToFront();
        }
    }

    /** The theme's handle that stands left of a selection (0) or right of it (1). */
    private Drawable drawable(int side) {
        TypedArray a = host.getContext().obtainStyledAttributes(new int[] {
            side == 0 ? android.R.attr.textSelectHandleLeft : android.R.attr.textSelectHandleRight});
        Drawable d = a.getDrawable(0).mutate();
        a.recycle();
        return d;
    }

    private ImageView handle(int h) {
        ImageView v = new ImageView(host.getContext());
        float[] grab = new float[2];
        v.setOnTouchListener((view, e) -> {
            float x = e.getRawX(), y = e.getRawY();
            host.getLocationOnScreen(hostAt);
            x -= hostAt[0];
            y -= hostAt[1];
            switch (e.getActionMasked()) {
                case MotionEvent.ACTION_DOWN: {
                    // Where the finger is from the caret's middle, kept as it moves.
                    float[] c = caret(h);
                    beginDrag(h);
                    grab[0] = x - c[3];
                    grab[1] = y - c[4];
                    hideToolbar();
                    touch(c[3], c[4]);
                    break;
                }
                case MotionEvent.ACTION_MOVE:
                    follow(x - grab[0], y - grab[1]);
                    drag(x - grab[0], y - grab[1]);
                    break;
                case MotionEvent.ACTION_UP:
                case MotionEvent.ACTION_CANCEL:
                    lift();
                    showToolbar();
                    break;
            }
            return true;
        });
        return v;
    }

    /** Whether x, y is on a handle. */
    boolean onHandle(float x, float y) {
        for (ImageView h : handles) {
            if (h != null && h.getParent() != null && x >= h.getLeft() && x < h.getRight() && y >= h.getTop() && y < h.getBottom()) {
                return true;
            }
        }
        return false;
    }

    /** Menu group and order of the area's own actions, which follow Copy and Select all in the order given. */
    static final int ACTIONS_GROUP = 2;
    static final int ACTIONS_ORDER = 2;

    /** Menu group and starting order for ACTION_PROCESS_TEXT items, after Copy and Select all. */
    static final int PROCESS_TEXT_GROUP = 1;
    static final int PROCESS_TEXT_ORDER_START = 100;

    /** Query intent for apps offering read-only text actions (Translate, web search, etc.). */
    static Intent processTextQueryIntent() {
        return new Intent(Intent.ACTION_PROCESS_TEXT).setType("text/plain");
    }

    /** Launch intent for a resolved ACTION_PROCESS_TEXT activity over a read-only selection. */
    static Intent processTextIntent(ActivityInfo info, String selected, boolean newTask) {
        Intent intent = new Intent(Intent.ACTION_PROCESS_TEXT)
                .setType("text/plain")
                .putExtra(Intent.EXTRA_PROCESS_TEXT, selected)
                .putExtra(Intent.EXTRA_PROCESS_TEXT_READONLY, true)
                .setClassName(info.packageName, info.name);
        if (newTask) intent.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK);
        return intent;
    }

    /** Supported ACTION_PROCESS_TEXT activities in PackageManager's order, filtered as Android's TextView filters them. */
    static List<ResolveInfo> processTextActivities(Context context) {
        PackageManager pm = context.getPackageManager();
        if (pm == null) return Collections.emptyList();
        List<ResolveInfo> resolved = pm.queryIntentActivities(processTextQueryIntent(), 0);
        if (resolved == null || resolved.isEmpty()) return Collections.emptyList();
        List<ResolveInfo> supported = new ArrayList<>(resolved.size());
        String ownPackage = context.getPackageName();
        for (ResolveInfo info : resolved) {
            if (!isSupportedProcessTextActivity(context, ownPackage, info)) continue;
            CharSequence label = info.loadLabel(pm);
            if (label == null || label.length() == 0) continue;
            supported.add(info);
        }
        return supported;
    }

    private static boolean isSupportedProcessTextActivity(Context context, String ownPackage, ResolveInfo info) {
        if (info == null || info.activityInfo == null) return false;
        ActivityInfo ai = info.activityInfo;
        if (ai.packageName == null || ai.name == null) return false;
        if (ownPackage != null && ownPackage.equals(ai.packageName)) return true;
        if (!ai.exported) return false;
        return ai.permission == null || context.checkSelfPermission(ai.permission) == PackageManager.PERMISSION_GRANTED;
    }

    private static boolean isActivityContext(Context context) {
        Context c = context;
        while (c instanceof ContextWrapper) {
            if (c instanceof Activity) return true;
            c = ((ContextWrapper) c).getBaseContext();
        }
        return c instanceof Activity;
    }

    static boolean launchProcessText(Context context, ActivityInfo info, String selected) {
        if (info == null || selected == null || selected.isEmpty()) return false;
        Intent intent = processTextIntent(info, selected, !isActivityContext(context));
        try {
            context.startActivity(intent);
            return true;
        } catch (ActivityNotFoundException | SecurityException e) {
            return false;
        }
    }

    /** Copies the current selection through the same path as the floating toolbar. */
    void copy() {
        ClipboardManager clipboard = host.getContext().getSystemService(ClipboardManager.class);
        clipboard.setPrimaryClip(ClipData.newPlainText(null, text()));
        hideToolbar();
    }

    private void populateProcessTextMenu(Menu menu, List<ResolveInfo> out) {
        out.clear();
        if (isEmpty()) return;
        Context context = host.getContext();
        PackageManager pm = context.getPackageManager();
        if (pm == null) return;
        List<ResolveInfo> activities = processTextActivities(context);
        for (int i = 0; i < activities.size(); i++) {
            ResolveInfo info = activities.get(i);
            MenuItem item = menu.add(PROCESS_TEXT_GROUP, Menu.NONE, PROCESS_TEXT_ORDER_START + i, info.loadLabel(pm));
            item.setShowAsAction(MenuItem.SHOW_AS_ACTION_IF_ROOM);
            out.add(info);
        }
    }

    /**
     * Adds the area's own actions. An item's ID is its action's place in names from 1, which only grows while the toolbar
     * lives: a button it still shows after the actions changed keeps its action, and the toolbar, which tells items apart
     * by ID and title, never takes one action's for another's.
     */
    private void populateActions(Menu menu, List<String> names) {
        if (actions == null || isEmpty()) return;
        for (String[] action : actions.offered()) {
            if (!names.contains(action[0])) names.add(action[0]);
            menu.add(ACTIONS_GROUP, names.indexOf(action[0]) + 1, ACTIONS_ORDER, action[1]).setShowAsAction(MenuItem.SHOW_AS_ACTION_IF_ROOM);
        }
    }

    /** Whether the area still offers an action, which the toolbar may show a moment longer. */
    private boolean offers(String name) {
        for (String[] action : actions.offered()) {
            if (action[0].equals(name)) return true;
        }
        return false;
    }

    /** Has the toolbar show the actions the area offers now. */
    void actionsChanged() {
        if (toolbar != null) toolbar.invalidate();
    }

    /** Shows the floating toolbar over the selection: Copy, Select all, the area's own actions and ACTION_PROCESS_TEXT apps. */
    void showToolbar() {
        if (start == null || toolbar != null) return;
        final List<ResolveInfo> processText = new ArrayList<>();
        final List<String> own = new ArrayList<>();
        toolbar = host.startActionMode(new ActionMode.Callback2() {
            @Override
            public boolean onCreateActionMode(ActionMode mode, Menu menu) {
                menu.add(Menu.NONE, android.R.id.copy, 0, android.R.string.copy);
                menu.add(Menu.NONE, android.R.id.selectAll, 1, android.R.string.selectAll);
                populateActions(menu, own);
                populateProcessTextMenu(menu, processText);
                return true;
            }

            @Override
            public boolean onPrepareActionMode(ActionMode mode, Menu menu) {
                menu.removeGroup(ACTIONS_GROUP);
                populateActions(menu, own);
                menu.removeGroup(PROCESS_TEXT_GROUP);
                populateProcessTextMenu(menu, processText);
                return true;
            }

            @Override
            public boolean onActionItemClicked(ActionMode mode, MenuItem item) {
                if (item.getGroupId() == ACTIONS_GROUP) {
                    String name = own.get(item.getItemId() - 1);
                    if (isEmpty() || !offers(name)) return true;
                    mode.finish();
                    actions.choose(name);
                    return true;
                }
                if (item.getItemId() == android.R.id.copy) {
                    copy();
                    return true;
                }
                if (item.getItemId() == android.R.id.selectAll) {
                    selectAll();
                    mode.invalidate();
                    return true;
                }
                if (item.getGroupId() == PROCESS_TEXT_GROUP) {
                    int index = item.getOrder() - PROCESS_TEXT_ORDER_START;
                    if (index >= 0 && index < processText.size()) {
                        launchProcessText(host.getContext(), processText.get(index).activityInfo, text());
                        mode.finish();
                        return true;
                    }
                }
                return false;
            }

            @Override
            public void onDestroyActionMode(ActionMode mode) {
                if (toolbar == mode) toolbar = null;
            }

            @Override
            public void onGetContentRect(ActionMode mode, View view, Rect out) {
                if (start == null) return;
                float[] a = caret(0), b = caret(1);
                out.set((int) Math.min(a[0], b[0]), (int) Math.min(a[1], a[2]), (int) Math.max(a[0], b[0]) + 1, (int) Math.max(b[1], b[2]));
                if (start.text != end.text || a[1] != b[1]) {
                    out.left = Math.min(out.left, box(startText, true).left);
                    out.right = Math.max(out.right, box(endText, true).right);
                }
            }
        }, ActionMode.TYPE_FLOATING);
    }

    private void hideToolbar() {
        if (toolbar != null) {
            ActionMode t = toolbar;
            toolbar = null;
            t.finish();
        }
    }

    boolean isEmpty() {
        return start == null || start.text == end.text && start.offset == end.offset;
    }
}
