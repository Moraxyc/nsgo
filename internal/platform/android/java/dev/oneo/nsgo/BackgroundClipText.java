package dev.oneo.nsgo;

import android.graphics.Canvas;

/** A background that draws its fill and gradients inside text glyphs for backgroundClip: text. */
interface BackgroundClipText {
    /** Whether it has a fill or gradients to draw inside the glyphs; a background without backgroundClip: text has none. */
    boolean clipsToText();

    void drawClippedBackground(Canvas canvas);
}
