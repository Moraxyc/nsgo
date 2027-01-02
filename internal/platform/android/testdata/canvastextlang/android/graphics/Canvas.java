package android.graphics;

import java.awt.AlphaComposite;
import java.awt.BasicStroke;
import java.awt.Graphics2D;
import java.awt.LinearGradientPaint;
import java.awt.MultipleGradientPaint;
import java.awt.RenderingHints;
import java.awt.Shape;
import java.awt.font.GlyphVector;
import java.awt.geom.AffineTransform;
import java.awt.geom.Point2D;
import java.awt.geom.Rectangle2D;
import java.util.ArrayDeque;
import java.util.ArrayList;
import java.util.List;
import java.util.Locale;

public class Canvas {
    public enum VertexMode { TRIANGLES }

    public static final class RecordedDraw {
        public final String kind;
        public final String text;
        public final String localeTag;
        public final boolean stroked;
        public final boolean gradient;
        public final boolean shadowed;
        public final boolean sheared;
        /** A path's outline; a text's left edge and direction. */
        public final Path path;
        public final float x;
        public final boolean rtl;

        RecordedDraw(String kind, String text, String localeTag, boolean stroked,
                boolean gradient, boolean shadowed, boolean sheared) {
            this(kind, text, localeTag, stroked, gradient, shadowed, sheared, null, 0f, false);
        }

        RecordedDraw(String kind, String text, String localeTag, boolean stroked,
                boolean gradient, boolean shadowed, boolean sheared, Path path, float x, boolean rtl) {
            this.path = path;
            this.x = x;
            this.rtl = rtl;
            this.kind = kind;
            this.text = text;
            this.localeTag = localeTag;
            this.stroked = stroked;
            this.gradient = gradient;
            this.shadowed = shadowed;
            this.sheared = sheared;
        }
    }

    private final Graphics2D g2;
    private final ArrayDeque<Graphics2D> stack = new ArrayDeque<>();
    private final ArrayDeque<Matrix> matrices = new ArrayDeque<>();
    private Matrix currentMatrix = new Matrix();
    public final List<RecordedDraw> draws = new ArrayList<>();

    public Canvas() {
        this.g2 = null;
    }

    public Canvas(Bitmap bitmap) {
        if (bitmap != null && bitmap.image != null) {
            Graphics2D g = bitmap.image.createGraphics();
            g.setRenderingHint(RenderingHints.KEY_ANTIALIASING, RenderingHints.VALUE_ANTIALIAS_ON);
            g.setRenderingHint(RenderingHints.KEY_TEXT_ANTIALIASING, RenderingHints.VALUE_TEXT_ANTIALIAS_ON);
            g.setRenderingHint(RenderingHints.KEY_FRACTIONALMETRICS, RenderingHints.VALUE_FRACTIONALMETRICS_ON);
            this.g2 = g;
        } else {
            this.g2 = null;
        }
    }

    private Graphics2D active() {
        return stack.isEmpty() ? g2 : stack.peek();
    }

    public boolean isHardwareAccelerated() { return false; }

    public int save() {
        matrices.push(new Matrix(currentMatrix));
        Graphics2D cur = active();
        if (cur != null) stack.push((Graphics2D) cur.create());
        return matrices.size();
    }

    public int saveLayer(RectF bounds, Paint paint) {
        return save();
    }

    public void restore() {
        if (!matrices.isEmpty()) currentMatrix = matrices.pop();
        if (!stack.isEmpty()) stack.pop().dispose();
    }

    public void restoreToCount(int count) {
        while (matrices.size() >= count && count > 0) restore();
    }

    public void scale(float sx, float sy) {
        currentMatrix.preScale(sx, sy);
        Graphics2D g = active();
        if (g != null) g.scale(sx, sy);
    }

    public void translate(float dx, float dy) {
        Graphics2D g = active();
        if (g != null) g.translate(dx, dy);
    }

    public void rotate(float degrees) {
        Graphics2D g = active();
        if (g != null) g.rotate(Math.toRadians(degrees));
    }

    public void drawRoundRect(RectF rect, float rx, float ry, Paint paint) {}

    public void concat(Matrix matrix) {
        currentMatrix.preConcat(matrix);
        Graphics2D g = active();
        if (g != null) g.transform(matrix.toAffineTransform());
    }

    public Matrix getMatrix() {
        return new Matrix(currentMatrix);
    }

    public void clipRect(int l, int t, int r, int b) { clipRect((float) l, (float) t, (float) r, (float) b); }

    public void clipRect(float l, float t, float r, float b) {
        Graphics2D g = active();
        if (g != null) g.clip(new Rectangle2D.Float(l, t, r - l, b - t));
    }

    public void clipPath(Path path) {
        Graphics2D g = active();
        if (g != null) g.clip(path.awt);
    }

    public void drawColor(int color, PorterDuff.Mode mode) {
        Graphics2D g = active();
        if (g == null) return;
        java.awt.Composite prev = g.getComposite();
        if (mode == PorterDuff.Mode.CLEAR) {
            g.setComposite(AlphaComposite.Clear);
            g.fillRect(-10000, -10000, 20000, 20000);
        } else {
            g.setColor(awtColor(color));
            g.fillRect(-10000, -10000, 20000, 20000);
        }
        g.setComposite(prev);
    }

    public void drawPath(Path path, Paint paint) {
        record("path", "", paint, path, 0f, false);
        Graphics2D g = active();
        if (g != null) renderShape(g, path.awt, paint);
    }

    public void drawText(String text, float x, float y, Paint paint) {
        drawText(text, x, y, false, paint);
    }

    public void drawTextRun(CharSequence text, int start, int end, int contextStart, int contextEnd,
            float x, float y, boolean isRtl, Paint paint) {
        drawText(text.subSequence(start, end).toString(), x, y, isRtl, paint);
    }

    private void drawText(String text, float x, float y, boolean rtl, Paint paint) {
        record("text", text, paint, null, x, rtl);
        Graphics2D g = active();
        if (g == null || text.isEmpty()) return;
        GlyphVector gv = paint.awtFont().createGlyphVector(Paint.FRC, text);
        Shape shape = gv.getOutline(x, y);
        renderShape(g, shape, paint);
    }

    private void record(String kind, String text, Paint paint, Path path, float x, boolean rtl) {
        Locale loc = paint.getTextLocale();
        String tag = loc == null ? "default" : loc.toLanguageTag();
        float[] v = new float[9];
        currentMatrix.getValues(v);
        boolean sheared = Math.abs(v[Matrix.MSKEW_Y]) > 1e-5f || Math.abs(v[Matrix.MSKEW_X]) > 1e-5f;
        draws.add(new RecordedDraw(
                kind,
                text,
                tag,
                paint.getStyle() == Paint.Style.STROKE,
                paint.getShader() != null,
                paint.hasShadow(),
                sheared,
                path,
                x,
                rtl));
    }

    private static java.awt.Color awtColor(int argb) {
        return new java.awt.Color((argb >> 16) & 0xff, (argb >> 8) & 0xff, argb & 0xff, (argb >>> 24) & 0xff);
    }

    private static void applyPaint(Graphics2D g, Paint paint) {
        if (paint.getShader() instanceof LinearGradient) {
            LinearGradient lg = (LinearGradient) paint.getShader();
            Point2D p0 = new Point2D.Float(lg.x0, lg.y0);
            Point2D p1 = new Point2D.Float(lg.x1 == lg.x0 && lg.y1 == lg.y0 ? lg.x0 + 1f : lg.x1, lg.y1);
            java.awt.Color[] cols = new java.awt.Color[lg.colors.length];
            for (int i = 0; i < lg.colors.length; i++) cols[i] = awtColor(lg.colors[i]);
            float[] fracs = lg.positions;
            if (fracs == null || fracs.length != cols.length) {
                fracs = new float[cols.length];
                for (int i = 0; i < cols.length; i++) fracs[i] = (float) i / Math.max(1, cols.length - 1);
            }
            for (int i = 1; i < fracs.length; i++) {
                if (fracs[i] <= fracs[i - 1]) fracs[i] = Math.min(1f, fracs[i - 1] + 1e-4f);
            }
            AffineTransform tx = lg.localMatrix != null ? lg.localMatrix.toAffineTransform() : new AffineTransform();
            g.setPaint(new LinearGradientPaint(p0, p1, fracs, cols,
                    MultipleGradientPaint.CycleMethod.NO_CYCLE, MultipleGradientPaint.ColorSpaceType.SRGB, tx));
        } else {
            g.setPaint(awtColor(paint.getColor()));
        }
        g.setStroke(new BasicStroke(Math.max(0.5f, paint.getStrokeWidth())));
    }

    private static void renderShape(Graphics2D g, Shape shape, Paint paint) {
        if (paint.hasShadow()) {
            Graphics2D sg = (Graphics2D) g.create();
            sg.translate(paint.getShadowDx(), paint.getShadowDy());
            sg.setPaint(awtColor(paint.getShadowColor()));
            sg.setStroke(new BasicStroke(Math.max(0.5f, paint.getStrokeWidth())));
            if (paint.getStyle() == Paint.Style.STROKE) sg.draw(shape);
            else sg.fill(shape);
            sg.dispose();
        }
        applyPaint(g, paint);
        if (paint.getStyle() == Paint.Style.STROKE) g.draw(shape);
        else g.fill(shape);
    }

    public void drawBitmap(Bitmap bitmap, float left, float top, Paint paint) {}
    public void drawBitmap(Bitmap bitmap, Rect src, Rect dst, Paint paint) {}
    public void drawBitmap(Bitmap bitmap, Rect src, RectF dst, Paint paint) {}
    public void drawVertices(VertexMode mode, int vertexCount, float[] verts, int vertOffset,
            float[] texs, int texOffset, int[] colors, int colorOffset,
            short[] indices, int indexOffset, int indexCount, Paint paint) {}
    public void drawRenderNode(RenderNode renderNode) {}
    public void recordGlyphs(String text, float x, float baselineY, boolean shadowed) {}
}
