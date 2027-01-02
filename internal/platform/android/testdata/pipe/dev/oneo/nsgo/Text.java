package dev.oneo.nsgo;

import android.text.StaticLayout;
import java.io.DataInputStream;
import java.io.IOException;
import java.util.List;

/** Stand-in for Android's typesetting. Pixel sizes expose the cache's chosen density. */
final class Text {
    static final class Style {
        final float size;

        Style(DataInputStream in, float density) throws IOException {
            Protocol.readString(in); // family
            Protocol.readString(in); // language
            size = in.readFloat() * density;
            in.skipNBytes(15); // weight, color, height, spacing, align
            int flags = in.readUnsignedByte();
            in.readUnsignedByte(); // variant
            if (Protocol.flag(flags, 5)) Protocol.readString(in); // variations
            if (Protocol.flag(flags, 6)) Protocol.readString(in); // features
        }

        void readDecoration(DataInputStream in, float density) throws IOException {
            in.skipNBytes(13);
        }
    }

    static final class Span {
        final int start, end;
        final Style style;
        boolean hidden;
        boolean link;

        Span(DataInputStream in, float density) throws IOException {
            start = in.readInt();
            end = in.readInt();
            style = new Style(in, density);
            in.skipNBytes(18); // background
        }
    }

    static final class Attachment {
        Attachment(DataInputStream in, float density) throws IOException {
            in.skipNBytes(17);
        }
    }

    static final class Shadow {
        final int color;
        final float x;

        Shadow(DataInputStream in, float density) throws IOException {
            color = in.readInt();
            x = in.readFloat() * density;
            in.skipNBytes(8);
        }
    }

    static final class Prepared {
        final String text;
        final Style style;
        final int maxLines;
        final Shadow shadow;
        final int[] linkRanges;
        final int writingMode;

        Prepared(String text, Style style, int maxLines, int ellipsize, Shadow shadow,
                List<Span> spans, List<Attachment> attachments, float indent, int lineBreak) {
            this(text, style, maxLines, ellipsize, shadow, spans, attachments, indent, lineBreak,
                    Protocol.WRITING_MODE_HORIZONTAL);
        }

        Prepared(String text, Style style, int maxLines, int ellipsize, Shadow shadow,
                List<Span> spans, List<Attachment> attachments, float indent, int lineBreak, int writingMode) {
            this.text = text;
            this.style = style;
            this.maxLines = maxLines;
            this.shadow = shadow.color == 0 ? null : shadow;
            this.writingMode = writingMode;
            int linkCount = 0;
            for (Span span : spans) {
                if (span.link && span.end > span.start) linkCount++;
            }
            if (linkCount > 0) {
                int[] ranges = new int[linkCount * 2];
                int k = 0;
                for (Span span : spans) {
                    if (span.link && span.end > span.start) {
                        ranges[k++] = span.start;
                        ranges[k++] = span.end;
                    }
                }
                this.linkRanges = ranges;
            } else {
                this.linkRanges = null;
            }
        }

        float[] measure(float width) {
            if (isVertical()) return new float[]{style.size, Math.min(width, text.length() * style.size)};
            return new float[]{Math.min(width, text.length() * style.size), style.size};
        }
        StaticLayout layout(float width) { return new StaticLayout(text, width, style.size); }
        boolean isVertical() { return writingMode == Protocol.WRITING_MODE_VERTICAL_RL; }
        VerticalText.Layout layoutVertical(float height) { return new VerticalText.Layout(style.size, Math.min(height, text.length() * style.size)); }
        boolean hasAttachments() { return false; }
        int clipLines() { return maxLines; }
        Shadow shadow() { return shadow; }
        int[] linkRanges() { return linkRanges; }
    }

    static float[] attachments(StaticLayout layout) { return new float[0]; }

    static float[][] lines(StaticLayout layout) {
        return new float[][]{{0, layout.text.length(), layout.width}};
    }

    static byte[] carets(StaticLayout layout, float density) {
        return new byte[]{(byte) (layout.width / density)};
    }
}
