package dev.oneo.nsgo;

import android.graphics.Paint;
import android.text.GetChars;
import android.text.Layout;
import android.text.PrecomputedText;
import android.text.Spannable;
import android.text.SpannableString;
import android.text.Spanned;
import android.text.StaticLayout;
import android.text.TextDirectionHeuristic;
import android.text.TextPaint;
import android.text.TextUtils;
import android.text.style.MetricAffectingSpan;
import android.text.style.ReplacementSpan;
import java.util.Arrays;
import java.util.BitSet;
import java.util.List;
import java.util.function.Function;

/**
 * A text StaticLayout breaks into given lines, as it takes none and has no setting for spaces alone or for any character. While the layout is built it reads a working copy of the text, as long as it is, whose widths and characters leave it no other place to break: each line's first character is as wide as the line and the rest next to nothing, or the first after its last tab as wide as what the tabs leave, and zero width spaces stand for its last and for the last white space it hangs, which a line may always break after, and which take the direction of their neighbors. From then on it reads the text itself, so what is drawn, copied, selected and spoken is that alone, at its own widths.
 */
final class BrokenText implements Spanned, GetChars {
    private static final char ZERO_WIDTH_SPACE = '\u200b', OBJECT = '\ufffc';

    /** How much of a line its working copy leaves: next to a whole pixel, for stopsAfter, and past it by more than sums are off. */
    private static final float SLACK = 0.9f;

    private Spanned text;

    private BrokenText(Spanned text) {
        this.text = text;
    }

    /** Makes the rest of a line too narrow to break it. */
    private static class Width extends MetricAffectingSpan {
        /** Android 9 draws at no scale below this, and at a much smaller one as at 1. */
        private static final float NARROW = 1f / 64;

        @Override
        public void updateMeasureState(TextPaint paint) {
            // Fractions of a pixel count.
            paint.setFlags(paint.getFlags() | Paint.SUBPIXEL_TEXT_FLAG | Paint.LINEAR_TEXT_FLAG);
            paint.setLetterSpacing(0);
            paint.setTextScaleX(NARROW);
        }

        @Override
        public void updateDrawState(TextPaint paint) {
            updateMeasureState(paint);
        }
    }

    /** Makes the characters it is set on as wide as a line. */
    private static final class LineWidth extends Width {
        private final String chars;
        private final float width;

        LineWidth(String chars, float width) {
            this.chars = chars;
            this.width = width;
        }

        @Override
        public void updateMeasureState(TextPaint paint) {
            super.updateMeasureState(paint);
            paint.setTextScaleX(1);
            float own = paint.getRunAdvance(chars, 0, chars.length(), 0, chars.length(), false, chars.length()); // measureText rounds up
            if (own > 0) paint.setTextScaleX(width / own);
        }
    }

    /** How wide each character of text is on one line, at the first of a cluster, as StaticLayout measures it to break lines. */
    static float[] advances(CharSequence text, TextPaint paint, TextDirectionHeuristic direction) {
        PrecomputedText measured = PrecomputedText.create(text, new PrecomputedText.Params.Builder(paint)
                .setTextDirection(direction)
                .setBreakStrategy(Layout.BREAK_STRATEGY_SIMPLE)
                .setHyphenationFrequency(Layout.HYPHENATION_FREQUENCY_NONE)
                .build());
        float[] out = new float[text.length()];
        for (int i = 0; i < out.length; i++) out[i] = measured.getWidth(i, i + 1);
        LineWrap.spread(text.toString(), out);
        return out;
    }

    /** How much less a line is wide than its characters' advances: Android 15 trims letter spacing from its ends. */
    static float trimmed(CharSequence text, float[] advances, int indent, TextPaint paint) {
        float most = 0;
        // Where a tab ends is up to the line, not its advance.
        for (int start = 0; start < text.length(); start++) {
            int end = start;
            float sum = 0;
            while (end < text.length() && text.charAt(end) != '\n' && text.charAt(end) != '\t') sum += advances[end++];
            if (end > start) most = Math.max(most, sum - width(text, start, end, indent, paint));
            start = end;
        }
        return most;
    }

    /** How wide a part of a line is: getDesiredWidth takes any for a paragraph's first line, which has the indent. */
    private static float width(CharSequence text, int start, int end, int indent, TextPaint paint) {
        return Layout.getDesiredWidth(text, start, end, paint) - indent;
    }

    /**
     * Builds a layout, width pixels wide, of the text builderOf is given, breaking the first forced of lines where they
     * end. advances and tab are what LineWrap found them by, indent a paragraph's first line's.
     */
    static StaticLayout layout(Spanned text, List<LineWrap.Line> lines, int forced, float[] advances, float tab, int width,
            int indent, TextPaint paint, Function<CharSequence, StaticLayout.Builder> builderOf) {
        char[] chars = new char[text.length()];
        TextUtils.getChars(text, 0, chars.length, chars, 0);
        String shown = new String(chars);
        boolean[] ends = LineWrap.clusterEnds(shown);
        // The cluster that takes the width the line has left, empty for none.
        int[] from = new int[forced], first = new int[forced];
        // How far each line goes in the working copy.
        float[] reach = new float[forced];
        for (int i = 0; i < lines.size(); i++) {
            LineWrap.Line line = lines.get(i);
            if (i >= forced && i < lines.size() - 1) break; // an ellipsis cuts it
            if (!line.soft) {
                // StaticLayout counts the tabs that end a line, not the spaces.
                for (int at = line.content; at < line.end; at++) if (chars[at] == '\t') chars[at] = ' ';
                continue;
            }
            from[i] = first[i] = line.start;
            float column = width - (i == 0 || !lines.get(i - 1).soft ? indent : 0);
            if (line.content == line.start) {
                // White space alone fills the line from its last, or the first that does not fit: a tab past the column finds no stop.
                int at = line.start;
                while (at < line.end - 2 && LineWrap.reach(shown, advances, tab, line.start, at + 1) <= column - 2) at++;
                from[i] = at;
                first[i] = at + 1;
                chars[at] = OBJECT;
                hang(chars, at + 1, line.end);
                if (at + 1 == line.end) breakBefore(chars, shown, line.end);
                reach[i] = column - 1;
                continue;
            }
            hang(chars, line.content, line.end);
            int last = Character.offsetByCodePoints(shown, line.content, -1);
            if (!replaced(text, last)) {
                // What is up to the last tab, or an attachment, keeps its own width: stops are where they are. So does a
                // bracket, as it may show the other way around, at another width.
                int at = Math.max(line.start, shown.lastIndexOf('\t', line.content - 1) + 1);
                while (at < last && (replaced(text, at) || LineWrap.breakingSpace(shown.charAt(at)) || Character.isMirrored(chars[at]))) at = nextEnd(ends, at);
                int end = Math.min(nextEnd(ends, at), line.content);
                from[i] = at;
                first[i] = end;
                if (end < line.content) {
                    Arrays.fill(chars, last, line.content, ZERO_WIDTH_SPACE);
                } else if (at > line.start && (line.content == line.end || Character.isMirrored(shown.charAt(at)))) {
                    // It ends the line and must have a width: a line may break after an attachment too.
                    Arrays.fill(chars, at, end, OBJECT);
                    breakBefore(chars, shown, line.end);
                }
                reach[i] = column - 1;
            } else {
                reach[i] = LineWrap.reach(shown, advances, tab, line.start, line.content);
                breakBefore(chars, shown, line.end);
            }
        }
        String working = new String(chars);
        SpannableString copy = new SpannableString(working);
        TextUtils.copySpansFrom(text, 0, text.length(), Object.class, copy, 0);
        Stops tabs = tab > 0 ? new Stops(copy, shown, lines, forced, reach, tab, width) : null;
        BitSet stops = null;
        for (int i = 0; i <= forced; i++) {
            LineWrap.Line line = lines.get(i);
            boolean opens = i == 0 || !lines.get(i - 1).soft;
            if (opens && tab > 0) stops = tabs.open(i);
            if (i == forced) break;
            int end = first[i];
            if (end == from[i]) continue;
            float before = opens ? 0 : reach[i - 1];
            float room = width - (opens ? indent : 0) - SLACK
                    - (tab > 0 ? reach(shown, advances, stops, before, line.start, from[i])
                            : LineWrap.reach(shown, advances, 0, line.start, from[i]));
            Width rest = new Width();
            if (end < line.end) copy.setSpan(rest, end, line.end, SPAN_EXCLUSIVE_EXCLUSIVE);
            if (end < line.content) room -= width(copy, end, line.content, indent, paint);
            if (room < 1) {
                copy.removeSpan(rest);
                continue;
            }
            copy.setSpan(new LineWidth(working.substring(from[i], end), room), from[i], end, SPAN_EXCLUSIVE_EXCLUSIVE);
        }
        BrokenText broken = new BrokenText(copy);
        StaticLayout layout = builderOf.apply(broken).build();
        broken.text = text;
        return layout;
    }

    /** Lets a line that ends with an attachment break: it may between that and another, not between it and a full stop. */
    private static void breakBefore(char[] chars, String shown, int at) {
        if (at < shown.length() && !Character.isLetterOrDigit(shown.codePointAt(at)) && !Character.isSurrogate(chars[at])
                && !LineWrap.breakingSpace(chars[at]) && Character.getType(chars[at]) != Character.START_PUNCTUATION) {
            chars[at] = OBJECT;
        }
    }

    /** Has the white space a line hangs leave it a place to break: Android 9 breaks before no closing punctuation after a space. */
    private static void hang(char[] chars, int from, int to) {
        for (int at = from; at < to; at++) chars[at] = at == to - 1 ? ZERO_WIDTH_SPACE : ' ';
    }

    /**
     * The tab stops of a working copy. StaticLayout sees that a word does not fit at its end, and the tabs after it are
     * part of it: they end where they do past the line before, less that line's reach. So the text's stops come again
     * from the end of each line before such a word. Lines end alike but for an indent or an attachment, so the whole copy
     * shares its stops: were they set on each paragraph, StaticLayout would look through all of them for every paragraph.
     */
    private static final class Stops {
        private final Spannable copy;
        private final String shown;
        private final List<LineWrap.Line> lines;
        private final int forced;
        private final float[] reach;
        private final float tab;
        /** How many stops the text has, as many as its longest line reaches. */
        private final int count;
        /** The stops of the whole copy, and whether no paragraph needs others. */
        private final BitSet shared = new BitSet();
        private final boolean alike;

        Stops(Spannable copy, String shown, List<LineWrap.Line> lines, int forced, float[] reach, float tab, int width) {
            this.copy = copy;
            this.shown = shown;
            this.lines = lines;
            this.forced = forced;
            this.reach = reach;
            this.tab = tab;
            Text.TabStop[] own = copy.getSpans(0, copy.length(), Text.TabStop.class);
            count = own.length;
            for (Text.TabStop stop : own) shared.set(stop.getTabStop());
            boolean any = false, alike = true;
            for (int i = 0; i < forced; i++) {
                if (!carries(i)) continue;
                any = true;
                alike &= Math.round(reach[i]) == width - 1;
            }
            this.alike = alike;
            if (!any) return;
            // Those past the width would come between the ones past a line's end.
            for (Text.TabStop stop : own) if (stop.getTabStop() > width) copy.removeSpan(stop);
            shared.clear(width + 1, Math.max(width + 1, shared.length()));
            if (!alike) return;
            BitSet past = new BitSet();
            past(past, width - 1);
            set(past, 0, copy.length());
            shared.or(past);
        }

        /** The stops of the paragraph that opens with line i, set on it when others share too few. */
        BitSet open(int i) {
            if (alike) return shared;
            int start = lines.get(i).start;
            BitSet own = new BitSet();
            for (; i < forced && lines.get(i).soft; i++) if (carries(i)) past(own, Math.round(reach[i]));
            if (own.isEmpty()) {
                if (i < forced) return shared;
                past(own, 0); // the line that is not forced sees by the text's own whether it fits
            }
            own.andNot(shared);
            set(own, start, lines.get(i).end);
            own.or(shared);
            return own;
        }

        /** Whether the word that opens the line after line i, of its paragraph, has a tab after it. */
        private boolean carries(int i) {
            if (!lines.get(i).soft) return false;
            LineWrap.Line next = lines.get(i + 1);
            int at = wordEnd(shown, next.start, next.end);
            return at < next.end && shown.charAt(at) == '\t';
        }

        /** Adds the text's stops, from end on. */
        private void past(BitSet stops, int end) {
            for (int n = 1; n <= count; n++) stops.set(end + Math.round(n * tab));
        }

        private void set(BitSet stops, int start, int end) {
            for (int at = stops.nextSetBit(0); at >= 0; at = stops.nextSetBit(at + 1)) {
                copy.setSpan(new Text.TabStop(at), start, end, SPAN_INCLUSIVE_INCLUSIVE);
            }
        }
    }

    /** Where text[start:to) ends on its line, start its line's first character, with StaticLayout's stops, the line before ending at before. */
    private static float reach(String shown, float[] advances, BitSet stops, float before, int start, int to) {
        double x = before;
        int word = wordEnd(shown, start, to);
        while (word < to && shown.charAt(word) == '\t') word++;
        for (int i = start; i < to; i++) {
            if (i == word) x -= before;
            int stop = shown.charAt(i) == '\t' ? stops.nextSetBit((int) x + 1) : -1;
            x = stop < 0 ? x + advances[i] : stop;
        }
        return (float) (word < to ? x : x - before);
    }

    private static int wordEnd(String shown, int at, int end) {
        while (at < end && !LineWrap.breakingSpace(shown.charAt(at))) at++;
        return at;
    }

    private static int nextEnd(boolean[] ends, int at) {
        do at++; while (!ends[at]);
        return at;
    }

    private static boolean replaced(Spanned text, int at) {
        return text.getSpans(at, at + 1, ReplacementSpan.class).length > 0;
    }

    @Override
    public int length() {
        return text.length();
    }

    @Override
    public char charAt(int i) {
        return text.charAt(i);
    }

    @Override
    public CharSequence subSequence(int start, int end) {
        return text.subSequence(start, end);
    }

    @Override
    public String toString() {
        return text.toString();
    }

    @Override
    public void getChars(int start, int end, char[] dest, int at) {
        TextUtils.getChars(text, start, end, dest, at);
    }

    @Override
    public <T> T[] getSpans(int start, int end, Class<T> type) {
        return text.getSpans(start, end, type);
    }

    @Override
    public int getSpanStart(Object span) {
        return text.getSpanStart(span);
    }

    @Override
    public int getSpanEnd(Object span) {
        return text.getSpanEnd(span);
    }

    @Override
    public int getSpanFlags(Object span) {
        return text.getSpanFlags(span);
    }

    @Override
    public int nextSpanTransition(int start, int limit, Class type) {
        return text.nextSpanTransition(start, limit, type);
    }
}
