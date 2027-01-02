package dev.oneo.nsgo;

import android.content.Context;
import android.text.Layout;
import android.view.View;

/** A laid-out text box that records the highlight Selection applies. */
final class TextNode extends View {
    private final Layout text;
    int selectable = Protocol.SELECTABLE_ON;
    boolean continuesText;
    TextCopy copy = TextCopy.EMPTY;
    int from, to;
    int selectionColor;

    TextNode(Context context, String text, int x, int y, int width, int height) {
        super(context, x, y);
        this.text = new Layout(text, width, height);
    }

    Layout layout() { return text; }

    static int breakStart(Layout l, int line) {
        int end = l.getLineEnd(line);
        return end > 0 && l.getText().charAt(end - 1) == '\n' ? end - 1 : end;
    }

    int selectionColor() { return selectionColor; }

    int textX() { return 0; }

    int textY() { return 0; }

    void select(int from, int to) {
        this.from = from;
        this.to = to;
    }
}
