package dev.oneo.nsgo;

import android.graphics.Bitmap;
import android.graphics.Canvas;
import android.graphics.Paint;
import android.graphics.Rect;
import android.graphics.RectF;
import java.io.DataInputStream;
import java.nio.ByteBuffer;
import java.util.Collections;

/** Prints, a line for each drawing of an 8 by 8 pixel image, the pixels each op takes and where its picture lands. */
public final class CanvasImageSizeCheck {
    public static void main(String[] args) throws Exception {
        DataInputStream in = new DataInputStream(System.in);
        byte[] key = new byte[in.readInt()];
        in.readFully(key);
        CanvasNode.Picture picture = new CanvasNode.Picture(Bitmap.createBitmap(8, 8, Bitmap.Config.ARGB_8888), 1);
        for (int n = in.readInt(); n > 0; n--) {
            byte[] ops = new byte[in.readInt()];
            in.readFully(ops);
            StringBuilder line = new StringBuilder();
            Canvas canvas = new Canvas(Bitmap.createBitmap(200, 200, Bitmap.Config.ARGB_8888)) {
                @Override public void drawBitmap(Bitmap bitmap, Rect src, RectF dst, Paint paint) {
                    line.append(src == null ? "whole" : src.left + "," + src.top + "," + src.right + "," + src.bottom)
                            .append(String.format(">%.0fx%.0f;", dst.right - dst.left, dst.bottom - dst.top));
                }

                @Override public void drawVertices(VertexMode mode, int count, float[] verts, int vertOffset,
                        float[] texs, int texOffset, int[] colors, int colorOffset,
                        short[] indices, int indexOffset, int indexCount, Paint paint) {
                    for (float t : texs) line.append(String.format("%.0f ", t));
                    line.append(';');
                }
            };
            new CanvasNode.Player(null).play(canvas, 200, 200, 1, 1, null,
                    Collections.singletonMap(new String(key, "UTF-8"), picture), ByteBuffer.wrap(ops));
            line.append(canvas.draws.size()); // the op after the images
            System.out.println(line);
        }
    }
}
