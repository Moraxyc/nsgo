package dev.oneo.nsgo;

import java.text.BreakIterator;
import java.util.ArrayList;
import java.util.List;

/**
 * Breaks a text into the lines a text's line break asks for, which StaticLayout cannot: WrapText in internal/driver/linebreak.go in Java, with the lines in UTF-16 units. A paragraph ends at a newline alone, as StaticLayout's do.
 */
final class LineWrap {
    private LineWrap() {}

    /** A line of text: content is its end without the white space it hangs and the newline that ends it, end with both. */
    static final class Line {
        final int start, content, end;
        /** Whether the next line is of the same paragraph. */
        boolean soft;

        Line(int start, int content, int end) {
            this.start = start;
            this.content = content;
            this.end = end;
        }
    }

    /** Whether a line may break after c when it breaks at spaces alone, as BreakingSpace in linebreak.go. */
    static boolean breakingSpace(char c) {
        switch (c) {
            case '\u00a0':
            case '\u2007':
            case '\u202f':
                return false;
            case '\u200b':
            case '\u0085':
                return true;
            default:
                return c >= '\t' && c <= '\r' || Character.isSpaceChar(c);
        }
    }

    /** The text being wrapped, how wide its characters are and the breaks between them. */
    private static final class Text {
        final String text;
        /** The advances before each character. */
        final double[] sums;
        final float tab;
        /** Whether a grapheme cluster ends before each index, and no word joiner holds it to the next. */
        final boolean[] ends;

        Text(String text, float[] advances, float tab) {
            this.text = text;
            this.tab = text.indexOf('\t') >= 0 ? tab : 0;
            ends = clusterEnds(text);
            sums = new double[text.length() + 1];
            for (int i = 0; i < text.length(); i++) sums[i + 1] = sums[i] + advances[i];
        }

        /** Where text[from:to) ends on a line it starts at x. */
        double after(double x, int from, int to) {
            if (tab <= 0) return x + sums[to] - sums[from];
            for (int at = from; at < to; ) {
                int stop = text.indexOf('\t', at);
                if (stop < 0 || stop >= to) return x + sums[to] - sums[at];
                x = nextStop(x + sums[stop] - sums[at], tab);
                at = stop + 1;
            }
            return x;
        }

        /** The end of text[start:end) without the white space that ends it. */
        int trim(int start, int end) {
            while (end > start && breakingSpace(text.charAt(end - 1))) end--;
            return end;
        }

        /** Whether a line break falls before i, inside a paragraph that ends at end. */
        boolean stop(int i, int end, boolean anywhere) {
            if (i == end) return true;
            if (breakingSpace(text.charAt(i))) return false;
            return anywhere ? ends[i] : breakingSpace(text.charAt(i - 1));
        }
    }

    /** The first tab stop past x: they are on whole pixels, tab apart. */
    private static double nextStop(double x, float tab) {
        int n = (int) (x / tab);
        while (Math.round(n * tab) <= x) n++;
        return Math.round(n * tab);
    }

    /** Where text[start:to) ends on the line that starts with it. */
    static float reach(String text, float[] advances, float tab, int start, int to) {
        double x = 0;
        for (int i = start; i < to; i++) x = tab > 0 && text.charAt(i) == '\t' ? nextStop(x, tab) : x + advances[i];
        return (float) x;
    }

    private static boolean glue(char c) {
        return c == '\u2060' || c == '\ufeff';
    }

    /** Whether a cluster of text ends before each index of it, as ClusterEnds in linebreak.go. */
    static boolean[] clusterEnds(String text) {
        boolean[] ends = new boolean[text.length() + 1];
        BreakIterator chars = BreakIterator.getCharacterInstance();
        chars.setText(text);
        for (int i = chars.first(); i != BreakIterator.DONE; i = chars.next()) {
            ends[i] = i == 0 || i == text.length() || !glue(text.charAt(i - 1)) && !glue(text.charAt(i));
        }
        return ends;
    }

    /**
     * Shares the width of a ligature, all at its first character, between its characters: a line may break inside it.
     */
    static void spread(String text, float[] advances) {
        BreakIterator chars = BreakIterator.getCharacterInstance();
        chars.setText(text);
        int first = 0, count = 0;
        for (int i = 0; i <= text.length(); ) {
            boolean joins = i < text.length() && i > 0 && advances[i] == 0 && Character.isLetterOrDigit(text.codePointAt(i))
                    && !breakingSpace(text.charAt(i - 1));
            if (!joins) {
                if (count > 1 && advances[first] > 0) {
                    float each = advances[first] / count;
                    for (int at = first; at < i; at = chars.following(at)) advances[at] = each;
                }
                first = i;
                count = 0;
            }
            count++;
            if (i == text.length()) break;
            i = chars.following(i);
        }
    }

    /**
     * The lines of text, broken at spaces or anywhere. advances holds how wide each character is, at the first of a cluster; lines are no wider than limit, a paragraph's first than limit less indent. tab is how far apart tab stops are.
     */
    static List<Line> wrap(String text, boolean anywhere, float[] advances, float limit, float indent, float tab) {
        Text t = new Text(text, advances, tab);
        List<Line> out = new ArrayList<>();
        for (int at = 0; ; ) {
            int end = text.indexOf('\n', at);
            boolean last = end < 0;
            if (last) end = text.length();
            wrapParagraph(out, t, at, end, last ? end : end + 1, anywhere, limit, indent);
            if (last) return out;
            at = end + 1;
        }
    }

    private static void wrapParagraph(List<Line> out, Text t, int start, int end, int next, boolean anywhere, float limit,
            float indent) {
        double room = limit - indent;
        while (true) {
            // The last stop whose content fits, and how far the content measured so far reaches.
            int best = start, measured = start;
            double x = 0;
            int stop = start;
            while (stop < end) {
                do stop++; while (!t.stop(stop, end, anywhere));
                int content = Math.max(t.trim(start, stop), measured);
                x = t.after(x, measured, content);
                measured = content;
                if (x > room) break;
                best = stop;
            }
            if (best == start && stop > start) {
                best = anywhere ? stop : splitWord(t, start, t.trim(start, stop), stop, room);
            }
            if (best >= end) {
                out.add(new Line(start, t.trim(start, end), next));
                return;
            }
            Line line = new Line(start, t.trim(start, best), best);
            line.soft = true;
            out.add(line);
            start = best;
            room = limit;
        }
    }

    /** Where to break text[start:word), wider than the line: after as many of its characters as fit, one at least. stop is past the white space after it. */
    private static int splitWord(Text t, int start, int word, int stop, double room) {
        int best = start, at = start;
        double x = 0;
        while (at < word) {
            int from = at;
            do at++; while (at < word && !t.ends[at]);
            x = t.after(x, from, at);
            if (x > room && best > start) return best;
            best = at;
            if (x > room) break;
        }
        return best == word ? stop : best;
    }
}
