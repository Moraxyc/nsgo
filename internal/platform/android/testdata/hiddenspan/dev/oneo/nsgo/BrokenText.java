package dev.oneo.nsgo;

import android.text.Spanned;
import android.text.StaticLayout;
import android.text.TextDirectionHeuristic;
import android.text.TextPaint;
import java.util.List;
import java.util.function.Function;

/** Stand-in for the lines a line break sets, which no text here asks for. */
final class BrokenText {
    static float[] advances(CharSequence text, TextPaint paint, TextDirectionHeuristic direction) {
        throw new UnsupportedOperationException();
    }

    static float trimmed(CharSequence text, float[] advances, int indent, TextPaint paint) {
        throw new UnsupportedOperationException();
    }

    static StaticLayout layout(Spanned text, List<LineWrap.Line> lines, int forced, float[] advances, float tab, int width, int indent, TextPaint paint,
            Function<CharSequence, StaticLayout.Builder> builderOf) {
        throw new UnsupportedOperationException();
    }
}
