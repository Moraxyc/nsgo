package dev.oneo.nsgo;

import android.graphics.Canvas;

final class VerticalText {
    static final class Layout {
        float width, height;
        void draw(Canvas canvas, float boxWidth, float boxHeight, int tint, boolean skipShadows) {}
        int indexAt(float x, float y, float boxWidth) { return -1; }
    }
}
