package dev.oneo.nsgo;

import android.os.Build;
import android.text.Spanned;
import android.text.style.BackgroundColorSpan;
import android.text.style.CharacterStyle;
import android.text.style.ForegroundColorSpan;
import android.text.style.SuggestionSpan;
import android.text.style.UnderlineSpan;
import java.util.TreeSet;

/** What an input method says of the text it composes besides the text: the caret in it, and the parts its spans style. */
final class ComposingSpans {
    private ComposingSpans() {}

    /**
     * The selection and the clauses of the composing text from from to to, as Go's readComposition reads them: numbers
     * a space apart, the selection's start and end in the text, or -1 twice when it is not all inside, then for each
     * clause its start, end, whether it is underlined, and its text, background and line colors in ARGB, 0 for none.
     * There are no clauses when nothing styles the text but one plain line under all of it, which BaseInputConnection
     * adds itself under the text of an input method that says nothing.
     */
    static String describe(Spanned text, int from, int to, int selectionStart, int selectionEnd) {
        int start = Math.min(selectionStart, selectionEnd), end = Math.max(selectionStart, selectionEnd);
        boolean inside = start >= from && end <= to;
        StringBuilder out = new StringBuilder();
        out.append(inside ? start - from : -1).append(' ').append(inside ? end - from : -1);
        // Later spans draw over earlier ones.
        CharacterStyle[] spans = text.getSpans(from, to, CharacterStyle.class);
        TreeSet<Integer> cuts = new TreeSet<>();
        for (CharacterStyle span : spans) {
            if (!styles(span)) continue;
            cuts.add(Math.max(text.getSpanStart(span), from));
            cuts.add(Math.min(text.getSpanEnd(span), to));
        }
        if (cuts.isEmpty()) return out.toString();
        cuts.add(from);
        cuts.add(to);
        StringBuilder clauses = new StringBuilder();
        String last = "";
        int lastStart = from, at = -1, count = 0;
        for (int cut : cuts) {
            if (at >= 0 && at < cut) {
                String look = look(text, spans, at, cut);
                if (!look.equals(last)) {
                    if (count++ > 0) clause(clauses, lastStart - from, at - from, last);
                    last = look;
                    lastStart = at;
                }
            }
            at = cut;
        }
        if (count == 1 && last.equals("1 0 0 0")) return out.toString();
        clause(clauses, lastStart - from, to - from, last);
        return out.append(clauses).toString();
    }

    private static void clause(StringBuilder out, int start, int end, String look) {
        out.append(' ').append(start).append(' ').append(end).append(' ').append(look);
    }

    private static boolean styles(CharacterStyle span) {
        return span instanceof UnderlineSpan || span instanceof ForegroundColorSpan || span instanceof BackgroundColorSpan
                || span instanceof SuggestionSpan && underlines((SuggestionSpan) span);
    }

    /** Whether a suggestion span draws a line: one that only offers suggestions does not. */
    private static boolean underlines(SuggestionSpan span) {
        return Build.VERSION.SDK_INT >= 29 ? span.getUnderlineColor() != 0 : span.getFlags() != 0;
    }

    private static String look(Spanned text, CharacterStyle[] spans, int start, int end) {
        int underline = 0, color = 0, background = 0, line = 0;
        for (CharacterStyle span : spans) {
            if (text.getSpanStart(span) > start || text.getSpanEnd(span) < end) continue;
            if (span instanceof UnderlineSpan) {
                underline = 1;
            } else if (span instanceof ForegroundColorSpan) {
                color = ((ForegroundColorSpan) span).getForegroundColor();
            } else if (span instanceof BackgroundColorSpan) {
                background = ((BackgroundColorSpan) span).getBackgroundColor();
            } else if (span instanceof SuggestionSpan && underlines((SuggestionSpan) span)) {
                underline = 1;
                if (Build.VERSION.SDK_INT >= 29) line = ((SuggestionSpan) span).getUnderlineColor();
            }
        }
        return underline + " " + color + " " + background + " " + line;
    }
}
