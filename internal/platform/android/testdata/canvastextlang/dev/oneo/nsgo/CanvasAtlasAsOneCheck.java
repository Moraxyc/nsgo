package dev.oneo.nsgo;

import android.graphics.Bitmap;
import android.graphics.Canvas;
import android.graphics.Paint;
import android.graphics.Rect;
import android.graphics.RectF;
import java.io.DataInputStream;
import java.nio.ByteBuffer;
import java.util.Collections;

/** Prints, a line for each drawing, the layers it opens and closes and the images it draws in between. */
public final class CanvasAtlasAsOneCheck {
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
                @Override public int saveLayer(RectF bounds, Paint paint) {
                    line.append('(');
                    return super.saveLayer(bounds, paint);
                }

                @Override public void restoreToCount(int count) {
                    line.append(')');
                    super.restoreToCount(count);
                }

                @Override public void drawBitmap(Bitmap bitmap, Rect src, RectF dst, Paint paint) {
                    line.append('i');
                }

                @Override public void drawVertices(VertexMode mode, int count, float[] verts, int vertOffset,
                        float[] texs, int texOffset, int[] colors, int colorOffset,
                        short[] indices, int indexOffset, int indexCount, Paint paint) {
                    line.append('m');
                }
            };
            new CanvasNode.Player(null).play(canvas, 200, 200, 1, 1, null,
                    Collections.singletonMap(new String(key, "UTF-8"), picture), ByteBuffer.wrap(ops));
            System.out.println(line);
        }
    }
}
