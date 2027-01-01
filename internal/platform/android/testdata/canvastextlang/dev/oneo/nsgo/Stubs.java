package dev.oneo.nsgo;

import android.graphics.Bitmap;
import android.graphics.Canvas;
import android.graphics.Matrix;
import android.graphics.Paint;
import android.view.View;
import java.nio.ByteBuffer;
import java.util.function.Consumer;

final class Box {
    static boolean cutsOut(View view, float x, float y) { return false; }
}

final class FrameVisibility {
    FrameVisibility(View view, Consumer<Boolean> listener) {}
    boolean inWindow() { return true; }
    void watch() {}
    void stop() {}
}

final class CompressedCanvasBlitter {
    static final class Texture {
        final int width = 0, height = 0;
        void release() {}
    }

    static void drawImage(Canvas canvas, float sx, float sy, float w, float h, Matrix ctm,
            CanvasNode.Picture p, float kx, float ky, float x, float y, float dw, float dh,
            float srcX, float srcY, float srcW, float srcH, float alpha,
            boolean nearest, boolean tinted, int tint, Paint paint) {}

    static void drawVertices(Canvas canvas, float sx, float sy, float w, float h, Matrix ctm,
            CanvasNode.Picture p, float kx, float ky, ByteBuffer b, int count, float alpha, boolean nearest, Paint paint) {}

    static void drawAtlas(Canvas canvas, float sx, float sy, float w, float h, Matrix ctm,
            CanvasNode.Picture p, float kx, float ky, ByteBuffer sprites, int count, float alpha, boolean nearest, Paint paint) {}
}

final class PixelFrame {
    static long size(int w, int h) { return ((long) w << 32) | (h & 0xffffffffL); }
    long size() { return 0; }
    Bitmap copyInto(Bitmap spare) { return spare; }
}

final class AtlasMesh {
    static final int SPRITE_BYTES = 11 * 4;

    static boolean draw(Canvas canvas, CanvasNode.Picture p, float kx, float ky, ByteBuffer sprites, int count, float alpha, boolean nearest) {
        return false;
    }
}

final class TextNode {
    static int breakStart(android.text.Layout layout, int line) {
        return layout.getLineVisibleEnd(line);
    }

    static int utf8Length(CharSequence s, int utf16End) {
        return s.subSequence(0, utf16End).toString().getBytes(java.nio.charset.StandardCharsets.UTF_8).length;
    }
}
