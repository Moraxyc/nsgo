package dev.oneo.nsgo;

import android.graphics.Canvas;
import android.graphics.Paint;
import android.graphics.Rect;
import android.graphics.RectF;
import android.text.TextPaint;
import java.io.ByteArrayOutputStream;
import java.io.DataOutputStream;
import java.io.IOException;
import java.util.ArrayList;
import java.util.List;

/**
 * Vertical-rl text layout and drawing (CSS writing-mode: vertical-rl,
 * text-orientation: mixed) for Android: lines run top to bottom and columns
 * stack right to left; CJK characters and vertical punctuation (including
 * 「」, （）, ー) stand upright with OpenType {@code vert} glyph forms while
 * Latin runs rotate 90° clockwise.
 */
final class VerticalText {
    private final String text;
    private final Text.Style style;
    private final List<Text.Span> spans;
    private final int maxLines;
    private final int ellipsize;
    private final Text.Shadow shadow;
    private final float indent;
    private final float baseColWidth;
    private final TextPaint baseVertPaint;
    private final TextPaint baseRotPaint;

    VerticalText(String text, Text.Style style, int maxLines, int ellipsize,
            Text.Shadow shadow, List<Text.Span> spans, float indent) {
        this.text = text == null ? "" : text;
        this.style = style;
        this.spans = spans;
        this.maxLines = maxLines;
        this.ellipsize = ellipsize;
        this.shadow = shadow != null && (shadow.color >>> 24) != 0 ? shadow : null;
        this.indent = Math.max(indent, 0f);
        this.baseRotPaint = style.paint();
        this.baseVertPaint = withVertFeature(baseRotPaint, style.features);
        if (this.shadow != null) {
            float r = Math.max(0.01f, this.shadow.radius);
            this.baseRotPaint.setShadowLayer(r, this.shadow.dx, this.shadow.dy, this.shadow.color);
            this.baseVertPaint.setShadowLayer(r, this.shadow.dx, this.shadow.dy, this.shadow.color);
        }
        Paint.FontMetrics fm = baseRotPaint.getFontMetrics();
        float nat = Math.max(fm.descent - fm.ascent, style.size * 1.2f);
        this.baseColWidth = style.lineHeight > 0 ? style.lineHeight : nat;
    }

    /** Reports whether Unicode code point cp stands upright under UAX #50 (CSS text-orientation: mixed). */
    static boolean isUpright(int cp) {
        if (cp < 0x00A0) return false;
        if (cp >= 0x1100 && cp <= 0x11FF) return true;
        if (cp >= 0x2E80 && cp <= 0x4DBF) return true;
        if (cp >= 0x4E00 && cp <= 0x9FFF) return true;
        if ((cp >= 0xA000 && cp <= 0xA4CF)
                || (cp >= 0xA960 && cp <= 0xA97F)
                || (cp >= 0xAC00 && cp <= 0xD7FF)) {
            return true;
        }
        if (cp >= 0xF900 && cp <= 0xFAFF) return true;
        if ((cp >= 0xFE10 && cp <= 0xFE1F) || (cp >= 0xFE30 && cp <= 0xFE6F)) return true;
        if ((cp >= 0xFF01 && cp <= 0xFF60) || (cp >= 0xFFE0 && cp <= 0xFFE6)) return true;
        if ((cp >= 0x1B000 && cp <= 0x1B2FF) || (cp >= 0x20000 && cp <= 0x3FFFF)) return true;
        if ((cp >= 0x2600 && cp <= 0x27BF) || (cp >= 0x1F000 && cp <= 0x1FAFF)) return true;
        return Character.UnicodeScript.of(cp) == Character.UnicodeScript.HAN;
    }

    private static boolean isCombining(int cp) {
        int type = Character.getType(cp);
        return type == Character.NON_SPACING_MARK || type == Character.ENCLOSING_MARK
                || cp == 0xFE0F || cp == 0xFE0E || cp == 0x200D;
    }

    private static TextPaint withVertFeature(TextPaint src, String existing) {
        TextPaint p = new TextPaint(src);
        if (existing == null || existing.isEmpty()) {
            p.setFontFeatureSettings("'vert' 1");
        } else if (existing.contains("vert")) {
            p.setFontFeatureSettings(existing);
        } else {
            p.setFontFeatureSettings(existing + ", 'vert' 1");
        }
        return p;
    }

    private static final class SpanStyle {
        final int start, end; // UTF-16 indices
        final Text.Style style;
        final TextPaint vertPaint, rotPaint;
        final boolean hidden;
        final int bgColor;
        final float bgRadius;

        SpanStyle(int start, int end, Text.Style style, TextPaint vertPaint, TextPaint rotPaint,
                boolean hidden, int bgColor, float bgRadius) {
            this.start = start;
            this.end = end;
            this.style = style;
            this.vertPaint = vertPaint;
            this.rotPaint = rotPaint;
            this.hidden = hidden;
            this.bgColor = bgColor;
            this.bgRadius = bgRadius;
        }
    }

    private List<SpanStyle> resolveSpans() {
        if (spans == null || spans.isEmpty()) return null;
        List<SpanStyle> out = new ArrayList<>(spans.size());
        int utf16 = 0, utf8 = 0;
        for (Text.Span sp : spans) {
            int s = utf8ToUtf16(text, sp.start);
            int e = utf8ToUtf16(text, sp.end);
            if (e <= s) continue;
            TextPaint rp = sp.style.paint();
            TextPaint vp = withVertFeature(rp, sp.style.features);
            if (shadow != null) {
                float r = Math.max(0.01f, shadow.radius);
                rp.setShadowLayer(r, shadow.dx, shadow.dy, shadow.color);
                vp.setShadowLayer(r, shadow.dx, shadow.dy, shadow.color);
            }
            out.add(new SpanStyle(s, e, sp.style, vp, rp, sp.hidden, sp.background, sp.radius));
            utf16 = e;
            utf8 = sp.end;
        }
        return out.isEmpty() ? null : out;
    }

    private static int utf8ToUtf16(String s, int byteOff) {
        int i = 0, bytes = 0;
        while (i < s.length() && bytes < byteOff) {
            int cp = s.codePointAt(i);
            bytes += cp < 0x80 ? 1 : cp < 0x800 ? 2 : cp < 0x10000 ? 3 : 4;
            i += Character.charCount(cp);
        }
        return i;
    }

    private SpanStyle spanAt(List<SpanStyle> list, int index) {
        if (list == null) return null;
        for (SpanStyle sp : list) {
            if (index >= sp.start && index < sp.end) return sp;
        }
        return null;
    }

    static final class Atom {
        final String text;
        final int start, end; // UTF-16 offsets in source text (-1 for synthetic ellipsis)
        final boolean upright;
        final boolean hidden;
        final float advance; // vertical advance along column (px)
        final float glyphW;  // horizontal width of upright glyph (px)
        final TextPaint paint;
        final int bgColor;
        final float bgRadius;

        Atom(String text, int start, int end, boolean upright, boolean hidden,
                float advance, float glyphW, TextPaint paint, int bgColor, float bgRadius) {
            this.text = text;
            this.start = start;
            this.end = end;
            this.upright = upright;
            this.hidden = hidden;
            this.advance = advance;
            this.glyphW = glyphW;
            this.paint = paint;
            this.bgColor = bgColor;
            this.bgRadius = bgRadius;
        }
    }

    static final class Column {
        final List<Atom> atoms = new ArrayList<>();
        final int start; // UTF-16 start
        int end;         // UTF-16 end
        float height;
        float width;
        float indent;

        Column(int start, float width, float indent) {
            this.start = start;
            this.end = start;
            this.width = width;
            this.indent = indent;
            this.height = indent;
        }
    }

    static final class Layout {
        final String source;
        final List<Column> columns;
        final float width;
        final float height;
        final float maxHeight;
        final int align;
        final int clipLines;
        final Text.Shadow shadow;
        final TextPaint basePaint;

        Layout(String source, List<Column> columns, float width, float height, float maxHeight,
                int align, int clipLines, Text.Shadow shadow, TextPaint basePaint) {
            this.source = source;
            this.columns = columns;
            this.width = width;
            this.height = height;
            this.maxHeight = maxHeight;
            this.align = align;
            this.clipLines = clipLines;
            this.shadow = shadow;
            this.basePaint = basePaint;
        }

        void draw(Canvas canvas, float boxWidth, float boxHeight, int tint, boolean coverage) {
            float totalW = Math.max(boxWidth, width);
            float colRight = totalW;
            Paint bgPaint = null;
            RectF bgRect = null;
            int count = columns.size();
            if (clipLines > 0 && count > clipLines) count = clipLines;
            for (int i = 0; i < count; i++) {
                Column col = columns.get(i);
                float colLeft = colRight - col.width;
                float colCenterX = colLeft + col.width * 0.5f;
                float y = col.indent;
                float availH = maxHeight > 0 ? maxHeight : Math.max(boxHeight, height);
                if (align == Protocol.ALIGN_CENTER && availH > col.height) {
                    y += (availH - col.height) * 0.5f;
                } else if (align == Protocol.ALIGN_END && availH > col.height) {
                    y += availH - col.height;
                }
                for (Atom a : col.atoms) {
                    if (a.hidden) {
                        y += a.advance;
                        continue;
                    }
                    if (!coverage && (a.bgColor >>> 24) != 0) {
                        if (bgPaint == null) bgPaint = new Paint(Paint.ANTI_ALIAS_FLAG);
                        if (bgRect == null) bgRect = new RectF();
                        bgPaint.setColor(a.bgColor);
                        bgRect.set(colLeft, y, colRight, y + a.advance);
                        float rad = Math.min(a.bgRadius, Math.min(col.width, a.advance) * 0.5f);
                        canvas.drawRoundRect(bgRect, rad, rad, bgPaint);
                    }
                    TextPaint p = a.paint;
                    int origColor = p.getColor();
                    if (coverage) {
                        p.setColor(0xff000000);
                    } else if (tint != 0) {
                        p.setColor(tint);
                    }
                    Paint.FontMetrics fm = p.getFontMetrics();
                    if (a.upright) {
                        float drawX = colCenterX - a.glyphW * 0.5f;
                        float drawY = y + a.advance * 0.5f - (fm.ascent + fm.descent) * 0.5f;
                        canvas.drawText(a.text, drawX, drawY, p);
                    } else {
                        canvas.save();
                        canvas.translate(colCenterX, y);
                        canvas.rotate(90f);
                        canvas.drawText(a.text, 0f, -(fm.ascent + fm.descent) * 0.5f, p);
                        canvas.restore();
                    }
                    p.setColor(origColor);
                    y += a.advance;
                }
                colRight = colLeft;
            }
        }

        int indexAt(float px, float py, float boxWidth) {
            float totalW = Math.max(boxWidth, width);
            float colRight = totalW;
            int count = columns.size();
            if (clipLines > 0 && count > clipLines) count = clipLines;
            for (int i = 0; i < count; i++) {
                Column col = columns.get(i);
                float colLeft = colRight - col.width;
                if (px >= colLeft && px <= colRight) {
                    float y = col.indent;
                    for (Atom a : col.atoms) {
                        if (py >= y && py < y + a.advance && a.start >= 0) {
                            return TextNode.utf8Length(source, a.start);
                        }
                        y += a.advance;
                    }
                    return -1;
                }
                colRight = colLeft;
            }
            return -1;
        }

        float[][] lines() {
            int count = columns.size();
            if (clipLines > 0 && count > clipLines) count = clipLines;
            float[][] out = new float[count][];
            Rect bounds = new Rect();
            basePaint.getTextBounds("H", 0, 1, bounds);
            float cap = bounds.height();
            basePaint.getTextBounds("x", 0, 1, bounds);
            float xh = bounds.height();
            float colRight = width;
            for (int i = 0; i < count; i++) {
                Column col = columns.get(i);
                float colLeft = colRight - col.width;
                out[i] = new float[] {
                        TextNode.utf8Length(source, col.start),
                        TextNode.utf8Length(source, col.end),
                        colLeft,
                        col.indent,
                        col.width,
                        Math.max(col.height - col.indent, 0f),
                        col.width * 0.5f,
                        col.width * 0.5f,
                        cap,
                        xh
                };
                colRight = colLeft;
            }
            return out;
        }

        byte[] carets(float density) {
            ByteArrayOutputStream bytes = new ByteArrayOutputStream();
            DataOutputStream d = new DataOutputStream(bytes);
            try {
                int count = columns.size();
                if (clipLines > 0 && count > clipLines) count = clipLines;
                d.writeInt(count);
                float colRight = width;
                for (int i = 0; i < count; i++) {
                    Column col = columns.get(i);
                    float colLeft = colRight - col.width;
                    d.writeInt(col.start);
                    d.writeInt(col.end);
                    d.writeFloat(colLeft / density);
                    d.writeFloat(col.indent / density);
                    d.writeFloat(col.width / density);
                    d.writeFloat(Math.max(col.height - col.indent, 0f) / density);
                    d.writeByte(0);
                    int valid = 0;
                    for (Atom a : col.atoms) {
                        if (a.start >= 0 && a.end > a.start) valid++;
                    }
                    d.writeInt(valid);
                    float y = col.indent;
                    for (Atom a : col.atoms) {
                        if (a.start >= 0 && a.end > a.start) {
                            d.writeInt(a.start);
                            d.writeInt(a.end);
                            d.writeFloat(y / density);
                            d.writeFloat((y + a.advance) / density);
                            d.writeByte(0);
                        }
                        y += a.advance;
                    }
                    colRight = colLeft;
                }
            } catch (IOException impossible) {
                throw new AssertionError(impossible);
            }
            return bytes.toByteArray();
        }
    }

    float[] measure(float maxHeightPx) {
        Layout l = layout(maxHeightPx);
        return new float[] {(float) Math.ceil(l.width), (float) Math.ceil(l.height)};
    }

    Layout layout(float maxHeightPx) {
        boolean bounded = !Float.isNaN(maxHeightPx) && maxHeightPx > 0f;
        float limit = bounded ? maxHeightPx : Float.MAX_VALUE;
        List<SpanStyle> spanStyles = resolveSpans();
        List<Column> columns = new ArrayList<>();

        if (text.isEmpty()) {
            columns.add(new Column(0, baseColWidth, 0f));
            return new Layout(text, columns, baseColWidth, 0f, bounded ? maxHeightPx : 0f,
                    style.align, ellipsize == Protocol.ELLIPSIZE_CLIP ? maxLines : 0, shadow, baseRotPaint);
        }

        int n = text.length();
        int paraStart = 0;
        while (paraStart <= n) {
            int nl = text.indexOf('\n', paraStart);
            int paraEnd = nl < 0 ? n : nl;
            int contentEnd = paraEnd;
            if (contentEnd > paraStart && text.charAt(contentEnd - 1) == '\r') {
                contentEnd--;
            }
            List<Atom> atoms = buildAtoms(paraStart, contentEnd, spanStyles, limit);
            Column col = new Column(paraStart, baseColWidth, indent);
            for (Atom a : atoms) {
                if (bounded && !col.atoms.isEmpty() && col.height + a.advance > limit + 0.5f) {
                    columns.add(col);
                    col = new Column(a.start, baseColWidth, 0f);
                }
                col.atoms.add(a);
                col.end = a.end;
                col.height += a.advance;
            }
            col.end = paraEnd;
            columns.add(col);
            if (nl < 0) break;
            paraStart = nl + 1;
        }

        boolean overflowed = maxLines > 0 && columns.size() > maxLines;
        if (overflowed) {
            if (ellipsize != Protocol.ELLIPSIZE_CLIP) {
                Column last = columns.get(maxLines - 1);
                truncateColumn(last, limit);
            }
            while (columns.size() > maxLines) {
                columns.remove(columns.size() - 1);
            }
        }

        float totalW = 0f, maxH = 0f;
        for (Column c : columns) {
            totalW += c.width;
            if (c.height > maxH) maxH = c.height;
        }
        if (bounded && maxH > maxHeightPx) {
            maxH = maxHeightPx;
        }
        return new Layout(text, columns, totalW, maxH, bounded ? maxHeightPx : 0f,
                style.align, ellipsize == Protocol.ELLIPSIZE_CLIP ? maxLines : 0, shadow, baseRotPaint);
    }

    private void truncateColumn(Column col, float limit) {
        Atom ell = new Atom("\u2026", -1, -1, true, false,
                baseVertPaint.getTextSize(), baseVertPaint.measureText("\u2026"), baseVertPaint, 0, 0f);
        if (ellipsize == Protocol.ELLIPSIZE_HEAD) {
            float used = col.indent + ell.advance;
            List<Atom> kept = new ArrayList<>();
            for (int i = col.atoms.size() - 1; i >= 0; i--) {
                Atom a = col.atoms.get(i);
                if (used + a.advance <= limit + 0.5f) {
                    kept.add(0, a);
                    used += a.advance;
                } else {
                    break;
                }
            }
            col.atoms.clear();
            col.atoms.add(ell);
            col.atoms.addAll(kept);
            col.height = used;
            return;
        }
        if (ellipsize == Protocol.ELLIPSIZE_MIDDLE) {
            float budget = limit - col.indent - ell.advance;
            float headUsed = 0f, tailUsed = 0f;
            List<Atom> head = new ArrayList<>();
            List<Atom> tail = new ArrayList<>();
            int lo = 0, hi = col.atoms.size() - 1;
            while (lo <= hi) {
                if (headUsed <= tailUsed) {
                    Atom a = col.atoms.get(lo);
                    if (headUsed + tailUsed + a.advance <= budget + 0.5f) {
                        head.add(a);
                        headUsed += a.advance;
                        lo++;
                        continue;
                    }
                    break;
                } else {
                    Atom a = col.atoms.get(hi);
                    if (headUsed + tailUsed + a.advance <= budget + 0.5f) {
                        tail.add(0, a);
                        tailUsed += a.advance;
                        hi--;
                        continue;
                    }
                    break;
                }
            }
            col.atoms.clear();
            col.atoms.addAll(head);
            col.atoms.add(ell);
            col.atoms.addAll(tail);
            col.height = col.indent + headUsed + ell.advance + tailUsed;
            return;
        }
        // Default: ELLIPSIZE_TAIL.
        while (!col.atoms.isEmpty() && col.height + ell.advance > limit + 0.5f) {
            Atom removed = col.atoms.remove(col.atoms.size() - 1);
            col.height -= removed.advance;
        }
        col.atoms.add(ell);
        col.height += ell.advance;
    }

    private List<Atom> buildAtoms(int start, int end, List<SpanStyle> spanStyles, float limit) {
        List<Atom> atoms = new ArrayList<>();
        int i = start;
        while (i < end) {
            SpanStyle sp = spanAt(spanStyles, i);
            int runEnd = sp != null ? Math.min(sp.end, end) : end;
            if (sp == null && spanStyles != null) {
                for (SpanStyle next : spanStyles) {
                    if (next.start > i && next.start < runEnd) {
                        runEnd = next.start;
                    }
                }
            }
            Text.Style st = sp != null ? sp.style : style;
            TextPaint vp = sp != null ? sp.vertPaint : baseVertPaint;
            TextPaint rp = sp != null ? sp.rotPaint : baseRotPaint;
            boolean hidden = sp != null && sp.hidden;
            int bgColor = sp != null ? sp.bgColor : 0;
            float bgRadius = sp != null ? sp.bgRadius : 0f;

            while (i < runEnd) {
                int cp = text.codePointAt(i);
                int cpLen = Character.charCount(cp);
                if (isUpright(cp)) {
                    int gEnd = i + cpLen;
                    while (gEnd < runEnd) {
                        int ncp = text.codePointAt(gEnd);
                        if (!isCombining(ncp)) break;
                        gEnd += Character.charCount(ncp);
                    }
                    String ch = text.substring(i, gEnd);
                    float gw = vp.measureText(ch);
                    float adv = Math.max(vp.getTextSize(), 1f) + st.letterSpacing;
                    atoms.add(new Atom(ch, i, gEnd, true, hidden, Math.max(adv, 0f), gw, vp, bgColor, bgRadius));
                    i = gEnd;
                } else {
                    // Collect a rotated word/space run until the next upright char or word boundary.
                    int rStart = i;
                    int rEnd = i + cpLen;
                    boolean isSpace = Character.isWhitespace(cp);
                    while (rEnd < runEnd) {
                        int ncp = text.codePointAt(rEnd);
                        if (isUpright(ncp)) break;
                        boolean nextSpace = Character.isWhitespace(ncp);
                        if (isSpace != nextSpace) break;
                        rEnd += Character.charCount(ncp);
                    }
                    String word = text.substring(rStart, rEnd);
                    float adv = rp.measureText(word);
                    if (adv > limit && word.length() > 1) {
                        // Break oversized rotated word across columns by code point.
                        int j = rStart;
                        while (j < rEnd) {
                            int c = text.codePointAt(j);
                            int cl = Character.charCount(c);
                            String s = text.substring(j, j + cl);
                            atoms.add(new Atom(s, j, j + cl, false, hidden, rp.measureText(s), 0f, rp, bgColor, bgRadius));
                            j += cl;
                        }
                    } else {
                        atoms.add(new Atom(word, rStart, rEnd, false, hidden, adv, 0f, rp, bgColor, bgRadius));
                    }
                    i = rEnd;
                }
            }
        }
        return atoms;
    }
}
