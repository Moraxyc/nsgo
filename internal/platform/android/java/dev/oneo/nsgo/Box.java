package dev.oneo.nsgo;

import android.graphics.BlurMaskFilter;
import android.graphics.Canvas;
import android.graphics.DashPathEffect;
import android.graphics.LinearGradient;
import android.graphics.Matrix;
import android.graphics.Paint;
import android.graphics.Path;
import android.graphics.PorterDuff;
import android.graphics.PorterDuffXfermode;
import android.graphics.RadialGradient;
import android.graphics.Rect;
import android.graphics.RenderEffect;
import android.graphics.RenderNode;
import android.graphics.Shader;
import android.graphics.SweepGradient;
import android.graphics.drawable.Drawable;
import android.graphics.drawable.GradientDrawable;
import android.graphics.drawable.LayerDrawable;
import android.view.View;

/**
 * A view's background, drawn as CSS draws a box: its outer shadows, its
 * fill and gradients, its inset shadows, its border and its outline, in
 * its corners. GradientDrawable keeps the corners and the fill only to give
 * the view its outline for elevation shadows. Overflow clips only the body of the view: begin/end draw its outer decoration around that clip.
 */
final class Box extends GradientDrawable implements BackgroundClipText {
    private final Paint paint = new Paint(Paint.ANTI_ALIAS_FLAG);
    private final Path path = new Path();
    private final Path ring = new Path();
    private final Path side = new Path();
    private final Look look = new Look();
    private final float[] cornerBuf = new float[4];
    private final float[] widthBuf = new float[4];
    private final int[] colorBuf = new int[4];
    private final Path clipPath = new Path();
    private final Path childClip = new Path();
    private final Path cutPath = new Path();
    private Paint maskPaint;
    private final Rect maskBounds = new Rect();
    private boolean decorated;
    private boolean hasOuter, hasInset, hasBorder, hasBody, hasOutline;
    private Look appliedLook;
    private boolean hasApplied;
    private float appliedAlpha;
    private static final int OUTER = 1, BODY = 2, OUTLINE = 4, BORDER = 8;
    /** Whether the view draws the border over its content, in end, as CSS and other platforms do, rather than with its background. */
    private boolean borderOver;
    /** The look's shadows, then shadowColor's under them. */
    private Look.Shadow[] shadows = {};
    /** Whether the view clips its content, independently of its outer decoration. */
    boolean clip;

    private float platformDepth;

    /** The camera distance view had before a look gave it one. */
    float platformDepth(View view) {
        if (platformDepth == 0) platformDepth = view.getCameraDistance();
        return platformDepth;
    }

    boolean sameLook(Look next) {
        return decorated && look.sameBox(next);
    }

    Look applied() {
        return hasApplied ? appliedLook : null;
    }

    float appliedAlpha() {
        return appliedAlpha;
    }

    void recordApplied(Look l, float alpha) {
        if (appliedLook == null) appliedLook = new Look();
        appliedLook.copyFrom(l);
        hasApplied = true;
        appliedAlpha = alpha;
    }

    void resetApplied() {
        hasApplied = false;
    }

    /** Finds the box even when an under-content ripple shares the background. */
    private static Box background(View view) {
        Drawable background = view.getBackground();
        if (background instanceof Box) return (Box) background;
        if (background instanceof LayerDrawable) {
            LayerDrawable layers = (LayerDrawable) background;
            if (layers.getNumberOfLayers() > 0 && layers.getDrawable(0) instanceof Box)
                return (Box) layers.getDrawable(0);
        }
        return null;
    }

    /**
     * Whether view's own background hides everything behind it: an opaque,
     * square fill over the whole view, drawn as is, with no filter or blend
     * mode to let what is behind show through.
     */
    static boolean covers(View view) {
        Box box = background(view);
        return box != null && view.getAlpha() >= 1f && !box.filtered() && box.look.clipPath == null
                && box.look.mask == null
                && view.getLayerType() == View.LAYER_TYPE_NONE && !box.look.clipText
                && (box.look.background >>> 24) == 0xff && !box.look.rounded();
    }

    /** Whether Look.apply has the view fade each draw rather than through a layer, for its outer shadows or outline while its opacity moves. */
    boolean flattened;

    /** Whether the box itself draws outside the view's bounds: an outer shadow or an outline. */
    boolean drawsOutside() {
        return hasOuter || hasOutline;
    }

    /** Whether view's box draws outside the view's bounds: an outer shadow, an outline or a filter, such as a blur or a drop shadow. */
    static boolean bleeds(View view) {
        Box box = background(view);
        return box != null && (box.hasOuter || box.hasOutline || box.filtered());
    }

    /** Whether the look last applied to the view gives it a filter or a blend mode, which Look.apply draws through a RenderEffect or a layer. */
    private boolean filtered() {
        Look l = applied();
        return l != null && (l.colorMatrix != null || l.blur > 0 || l.dropShadow != null || l.blend != 0 || l.contentShadow() != null);
    }

    /** The logical clip, also used by hit testing once the render node stays unclipped. */
    static boolean clips(View view) {
        Box box = background(view);
        return box != null && box.clip || view.getClipToOutline();
    }

    /** What a view draws of itself. */
    interface Painter {
        void draw(Canvas canvas);
    }

    /** The filters of a view with a clip path or a mask, from Android 12, null for none: a RenderEffect of the view's own would also filter their edges. */
    private Filter filter;

    /** A render node of the view's drawing, filtered; apart from Box so older Android versions never load RenderEffect. */
    private static final class Filter {
        final RenderNode node = new RenderNode("nsgo-filter");
        /** Whether node is recording, so what the view draws meanwhile goes to it, uncut. */
        boolean recording;

        Filter() {
            node.setClipToBounds(false);
        }

        void set(Object effect) {
            node.setRenderEffect((RenderEffect) effect);
        }

        void draw(Canvas canvas, View view, Painter painter) {
            // View.draw starts from the scrolled canvas.
            int x = view.getScrollX(), y = view.getScrollY();
            node.setPosition(x, y, x + view.getWidth(), y + view.getHeight());
            Canvas inner = node.beginRecording();
            recording = true;
            try {
                inner.translate(-x, -y);
                painter.draw(inner);
            } finally {
                recording = false;
                node.endRecording();
            }
            canvas.drawRenderNode(node);
        }
    }

    /** Has cut draw view through effect, a RenderEffect or null, inside its clip path and mask. */
    void filterInside(View view, Object effect) {
        if (effect == null) {
            if (filter == null) return;
            filter = null;
        } else {
            if (filter == null) filter = new Filter();
            filter.set(effect);
        }
        view.invalidate();
    }

    /**
     * Draws view by painter, which calls begin and end. Filters draw first
     * and the clip path and mask cut what they drew, as CSS does: where the
     * box has both, painter draws into a filtered node that this cuts, and
     * begin and end leave the cutting out.
     */
    static void cut(Canvas canvas, View view, Painter painter) {
        Box box = background(view);
        if (box == null || box.filter == null || box.filter.recording || !canvas.isHardwareAccelerated()
                || view.getWidth() <= 0 || view.getHeight() <= 0) {
            painter.draw(canvas);
            return;
        }
        int save = canvas.save();
        box.beginCut(canvas, view);
        box.filter.draw(canvas, view, painter);
        box.endCut(canvas, view);
        canvas.restoreToCount(save);
    }

    /** Draws view, whose body painter draws, with the decoration begin and end draw around it. */
    static void decorate(Canvas canvas, View view, Painter painter) {
        cut(canvas, view, c -> {
            int save = begin(c, view);
            painter.draw(c);
            end(c, view, save);
        });
    }

    /** Clips canvas to view's clip path and opens the layer its mask cuts, each restored by its own save. */
    private void beginCut(Canvas canvas, View view) {
        if (look.clipPath != null) {
            // The clip path cuts all the view draws, its outer shadows and outline too: endCut restores it after them.
            canvas.save();
            canvas.clipPath(cutShape(view.getWidth(), view.getHeight()));
        }
        if (look.mask != null) {
            // Android translates the canvas by the view's scroll offset before draw(); getDrawingRect follows it.
            Rect b = maskBounds;
            view.getDrawingRect(b);
            if (b.isEmpty()) {
                canvas.save();
                canvas.clipRect(0, 0, 0, 0);
            } else {
                canvas.saveLayer(b.left, b.top, b.right, b.bottom, null);
                canvas.clipRect(b);
            }
        }
    }

    /** Cuts what was drawn since beginCut. */
    private void endCut(Canvas canvas, View view) {
        if (look.mask != null) {
            Rect b = maskBounds;
            view.getDrawingRect(b);
            if (!b.isEmpty()) drawMask(canvas, b);
            canvas.restore();
        }
        if (look.clipPath != null) canvas.restore();
    }

    /** Whether begin and end cut the view, not cut around them. */
    private boolean cutsHere() {
        return look.cuts() && (filter == null || !filter.recording);
    }

    /**
     * Draws the outer shadows and clips the following View.draw to the body's
     * corners, wrapping the whole view (outer shadows, body, children and
     * outline) under clipPath and maskImage when set. The border is left to end.
     */
    static int begin(Canvas canvas, View view) {
        Box box = background(view);
        if (box == null) return -1;
        box.borderOver = true;
        boolean cuts = box.cutsHere(), hasClip = box.clip;
        if (!cuts && !hasClip) return -1;
        int w = view.getWidth(), h = view.getHeight();
        if (cuts) box.beginCut(canvas, view);
        if (!hasClip) return canvas.save();
        // View.draw normally updates these bounds, after begin has run.
        box.setBounds(0, 0, w, h);
        if (box.hasOuter) box.draw(canvas, OUTER);
        int save = canvas.save();
        if (!box.look.rounded()) {
            canvas.clipRect(0, 0, w, h);
        } else {
            canvas.clipPath(box.shape(box.getBounds(), box.clipPath));
        }
        return save;
    }

    /**
     * Clips the children drawn next to the padding box, inside the border, as CSS clips overflow; begin has clipped the
     * body, border included, to the box's outer corners. Returns the count to restore, or -1 when there is no border.
     */
    static int children(Canvas canvas, View view) {
        Box box = background(view);
        if (box == null || !box.clip || !box.hasBorder) return -1;
        float[] widths = box.widths();
        if (widths[0] <= 0 && widths[1] <= 0 && widths[2] <= 0 && widths[3] <= 0) return -1;
        float w = view.getWidth(), h = view.getHeight();
        float x = widths[3], y = widths[0], iw = Math.max(w - widths[1] - x, 0), ih = Math.max(h - widths[2] - y, 0);
        int save = canvas.save();
        if (!box.look.rounded()) {
            canvas.clipRect(x, y, x + iw, y + ih);
        } else {
            box.childClip.reset();
            Shape.ellipticRect(box.childClip, x, y, iw, ih,
                    innerRadii(Shape.fit(box.corners(), w, h), widths), box.look.continuous);
            canvas.clipPath(box.childClip);
        }
        return save;
    }

    /** Restores the ancestor's clip, draws the border and the outline over the clipped body, and applies maskImage and clipPath. */
    static void end(Canvas canvas, View view, int save) {
        if (save >= 0) canvas.restoreToCount(save);
        Box box = background(view);
        if (box == null) return;
        if (box.hasBorder) {
            box.setBounds(0, 0, view.getWidth(), view.getHeight());
            // Android scrolls the canvas by the view's offset before draw().
            float sx = view.getScrollX(), sy = view.getScrollY();
            canvas.translate(sx, sy);
            box.draw(canvas, BORDER);
            canvas.translate(-sx, -sy);
        }
        if (save < 0) return;
        if (box.clip && box.hasOutline) box.draw(canvas, OUTLINE);
        if (box.cutsHere()) box.endCut(canvas, view);
    }

    /** Composites the gradient alpha mask over the clipped offscreen layer with DST_IN. */
    private void drawMask(Canvas canvas, Rect b) {
        if (maskPaint == null) {
            maskPaint = new Paint(Paint.ANTI_ALIAS_FLAG);
            maskPaint.setXfermode(new PorterDuffXfermode(PorterDuff.Mode.DST_IN));
        }
        Shader shader = look.mask.shader(b.width(), b.height());
        maskPaint.setShader(shader);
        // Fill the whole clipped layer (not only rect b) so rotated views
        // cannot leak anti-aliased outlines or outer shadows outside b.
        if (b.left != 0 || b.top != 0) {
            int s = canvas.save();
            canvas.translate(b.left, b.top);
            canvas.drawPaint(maskPaint);
            canvas.restoreToCount(s);
        } else {
            canvas.drawPaint(maskPaint);
        }
        maskPaint.setShader(null);
    }

    /** Writes the clip path for a w by h box to cutPath and returns it. */
    private Path cutShape(float w, float h) {
        float[] c = look.clipPath;
        float top = c[0] + c[4] * h, right = c[1] + c[5] * w, bottom = c[2] + c[6] * h, left = c[3] + c[7] * w;
        float cw = Math.max(w - left - right, 0), ch = Math.max(h - top - bottom, 0);
        box(cutPath, left, top, cw, ch, Shape.fit(new float[] {c[8], c[9], c[10], c[11]}, cw, ch), false);
        return cutPath;
    }

    /** Whether view's clip path, if it has one, cuts away x, y in its pixels: no touch reaches it or its children there. */
    static boolean cutsOut(View view, float x, float y) {
        Box box = background(view);
        if (box == null || box.look.clipPath == null) return false;
        float[] c = box.look.clipPath;
        float w = view.getWidth(), h = view.getHeight();
        float top = c[0] + c[4] * h, right = c[1] + c[5] * w, bottom = c[2] + c[6] * h, left = c[3] + c[7] * w;
        float cw = Math.max(w - left - right, 0), ch = Math.max(h - top - bottom, 0);
        x -= left;
        y -= top;
        if (!(x >= 0 && y >= 0 && x < cw && y < ch)) return true;
        float[] r = Shape.fit(new float[] {c[8], c[9], c[10], c[11]}, cw, ch);
        return cutByCorner(r, cw, ch, x, y);
    }

    /** Whether a corner of radii r, top left, top right, bottom right and bottom left, cuts x, y away from a cw by ch box: every corner whose square holds the point is tested, as a radius may pass half a side when its neighbor is small. */
    static boolean cutByCorner(float[] r, float cw, float ch, float x, float y) {
        for (int i = 0; i < 4; i++) {
            if (r[i] <= 0) continue;
            float cx = i == 0 || i == 3 ? r[i] : cw - r[i], cy = i < 2 ? r[i] : ch - r[i];
            boolean outside = i == 0 || i == 3 ? x < cx : x > cx;
            boolean beyond = i < 2 ? y < cy : y > cy;
            if (!outside || !beyond) continue;
            float dx = x - cx, dy = y - cy;
            if (dx * dx + dy * dy > r[i] * r[i]) return true;
        }
        return false;
    }

    /** Draws look: its background, corners, borders, shadows, gradients and outline, in pixels. */
    void decorate(Look next) {
        look.copyFrom(next);
        decorated = true;
        boolean outer = false, inset = false;
        shadows = look.shadows;
        Look.Shadow own = look.boxShadow();
        if (own != null) {
            shadows = java.util.Arrays.copyOf(look.shadows, look.shadows.length + 1);
            shadows[look.shadows.length] = own;
        }
        for (Look.Shadow s : shadows) {
            if ((s.color >>> 24) == 0) continue;
            if (s.inset) inset = true;
            else outer = true;
        }
        hasOuter = outer;
        hasInset = inset;
        boolean bordered;
        if (look.sides) {
            bordered = (look.borders[0] > 0 && (look.borderColors[0] >>> 24) != 0)
                    || (look.borders[1] > 0 && (look.borderColors[1] >>> 24) != 0)
                    || (look.borders[2] > 0 && (look.borderColors[2] >>> 24) != 0)
                    || (look.borders[3] > 0 && (look.borderColors[3] >>> 24) != 0);
        } else {
            bordered = look.border > 0 && (look.borderColor >>> 24) != 0;
        }
        hasBorder = bordered;
        boolean fillsBox = !look.clipText && ((look.background >>> 24) != 0 || look.gradients.length > 0);
        hasBody = fillsBox || hasInset;
        hasOutline = look.outline != null && look.outline.width > 0 && (look.outline.color >>> 24) != 0;
        setColor(look.background);
        float[] c = corners();
        // Equal corners give a round rect outline for native elevation shadows; other corners use a path outline where the platform supports it.
        if (c[0] == c[1] && c[1] == c[2] && c[2] == c[3]) {
            setCornerRadius(c[0]);
        } else {
            setCornerRadii(new float[] {c[0], c[0], c[1], c[1], c[2], c[2], c[3], c[3]});
        }
        invalidateSelf();
    }

    /** Writes the box's rounded shape in bounds b to path, in pixels, and returns it. */
    Path shape(Rect b, Path path) {
        path.reset();
        box(path, b.left, b.top, b.width(), b.height(), Shape.fit(corners(), b.width(), b.height()), look.continuous);
        return path;
    }

    float[] glassCorners(int width, int height) {
        return Shape.fit(corners(), width, height);
    }

    /** Each corner's radius: top left, top right, bottom right, bottom left. */
    private float[] corners() {
        if (look.corners != null) return look.corners;
        float r = look.radius;
        cornerBuf[0] = r;
        cornerBuf[1] = r;
        cornerBuf[2] = r;
        cornerBuf[3] = r;
        return cornerBuf;
    }

    @Override
    public void draw(Canvas canvas) {
        draw(canvas, (clip ? BODY : OUTER | BODY | OUTLINE) | (borderOver ? 0 : BORDER));
    }

    private void draw(Canvas canvas, int parts) {
        boolean drawOuter = (parts & OUTER) != 0 && hasOuter;
        boolean drawBody = (parts & BODY) != 0 && hasBody;
        boolean drawOutline = (parts & OUTLINE) != 0 && hasOutline;
        boolean drawBorder = (parts & BORDER) != 0 && hasBorder;
        if (!drawOuter && !drawBody && !drawOutline && !drawBorder) return;
        Rect b = getBounds();
        float w = b.width(), h = b.height();
        if (w <= 0 || h <= 0) return;
        // Fast path for square boxes with only solid fill and/or solid border (most table rows and cells).
        boolean plain = !drawOuter && !drawOutline && (!drawBody || look.gradients.length == 0 && !hasInset && !look.clipText);
        if (plain && !look.rounded() && drawSquareBody(canvas, b.left, b.top, w, h, drawBody, drawBorder)) return;
        float[] radii = Shape.fit(corners(), w, h);
        if (plain && !look.continuous && drawRoundBody(canvas, b.left, b.top, w, h, radii, drawBody, drawBorder)) {
            return;
        }
        boolean continuous = look.continuous;
        int save = canvas.save();
        canvas.translate(b.left, b.top);
        box(path, 0, 0, w, h, radii, continuous);
        // The first shadow is on top.
        if (drawOuter) for (int i = shadows.length - 1; i >= 0; i--) {
            Look.Shadow s = shadows[i];
            if (s.inset || (s.color >>> 24) == 0) continue;
            int at = canvas.save();
            canvas.clipOutPath(path);
            box(ring, s.dx - s.spread, s.dy - s.spread, w + 2 * s.spread, h + 2 * s.spread,
                    Shape.inset(radii, -s.spread), continuous);
            blurred(s);
            canvas.drawPath(ring, paint);
            paint.setMaskFilter(null);
            canvas.restoreToCount(at);
        }
        boolean rimmed = look.hasRim();
        if (drawBody) {
            paint.setStyle(Paint.Style.FILL);
            if (!look.clipText) {
                if (rimmed) {
                    // Stop the fill inset under the border so curved outer edge pixels take only the rimmed border color, matching driver.ViewStyle.Rim (and border()'s 1 px minimum stroke width).
                    float inset = Math.max(0.75f, look.rimInset());
                    if (w > 2 * inset && h > 2 * inset) {
                        box(path, inset, inset, w - 2 * inset, h - 2 * inset, Shape.inset(radii, inset), continuous);
                        paint.setColor(look.background);
                        canvas.drawPath(path, paint);
                    }
                } else if ((look.background >>> 24) != 0) {
                    paint.setColor(look.background);
                    canvas.drawPath(path, paint);
                }
                for (int i = look.gradients.length - 1; i >= 0; i--) {
                    paint.setShader(look.gradients[i].shader(w, h));
                    paint.setColor(0xff000000);
                    canvas.drawPath(path, paint);
                    paint.setShader(null);
                }
            }
            if (hasInset) insets(canvas, w, h, radii, widths());
        }
        if (drawBorder) border(canvas, w, h, radii, widths(), rimmed ? look.rimColor() : look.borderColor);
        Look.Outline o = look.outline;
        if (drawOutline && o != null && o.width > 0 && (o.color >>> 24) != 0) {
            float out = o.offset + o.width / 2;
            stroke(canvas, -out, -out, w + 2 * out, h + 2 * out, Shape.inset(radii, -out), o.width, o.color, o.style);
        }
        canvas.restoreToCount(save);
    }

    /**
     * Draws the fill, the border or both of a square box with a solid background and an optional solid uniform or single-side border directly via drawRect,
     * avoiding Path construction, canvas.save, and Shape.roundedRect allocations. Returns false for complex borders.
     */
    private boolean drawSquareBody(Canvas canvas, float left, float top, float w, float h, boolean fill, boolean edge) {
        boolean dashed = look.borderStyle == Protocol.BORDER_DASHED || look.borderStyle == Protocol.BORDER_DOTTED;
        if (edge) {
            if (dashed) return false;
            if (look.sides) {
                int active = 0;
                for (int i = 0; i < 4; i++) {
                    if (look.borders[i] > 0) active++;
                }
                boolean same = look.borders[0] == look.borders[1] && look.borders[1] == look.borders[2]
                        && look.borders[2] == look.borders[3]
                        && look.borderColors[0] == look.borderColors[1]
                        && look.borderColors[1] == look.borderColors[2]
                        && look.borderColors[2] == look.borderColors[3];
                if (!same && active > 1) return false;
            }
        }
        if (fill && (look.background >>> 24) != 0) {
            paint.setStyle(Paint.Style.FILL);
            paint.setColor(look.background);
            canvas.drawRect(left, top, left + w, top + h, paint);
        }
        if (!edge) return true;
        if (!look.sides) {
            if ((look.borderColor >>> 24) == 0 || look.border <= 0) return true;
            float wd = Math.max(1, look.border);
            float half = wd / 2;
            paint.setStyle(Paint.Style.STROKE);
            paint.setStrokeWidth(wd);
            paint.setColor(look.borderColor);
            paint.setStrokeCap(Paint.Cap.BUTT);
            canvas.drawRect(left + half, top + half, left + w - half, top + h - half, paint);
            paint.setStyle(Paint.Style.FILL);
            return true;
        }
        float[] bw = look.borders;
        int[] bc = look.borderColors;
        if (bw[0] == bw[1] && bw[1] == bw[2] && bw[2] == bw[3]
                && bc[0] == bc[1] && bc[1] == bc[2] && bc[2] == bc[3]) {
            if ((bc[0] >>> 24) == 0 || bw[0] <= 0) return true;
            float wd = Math.max(1, bw[0]);
            float half = wd / 2;
            paint.setStyle(Paint.Style.STROKE);
            paint.setStrokeWidth(wd);
            paint.setColor(bc[0]);
            paint.setStrokeCap(Paint.Cap.BUTT);
            canvas.drawRect(left + half, top + half, left + w - half, top + h - half, paint);
            paint.setStyle(Paint.Style.FILL);
            return true;
        }
        paint.setStyle(Paint.Style.FILL);
        if (bw[0] > 0 && (bc[0] >>> 24) != 0) {
            paint.setColor(bc[0]);
            canvas.drawRect(left, top, left + w, top + Math.min(bw[0], h), paint);
        } else if (bw[1] > 0 && (bc[1] >>> 24) != 0) {
            paint.setColor(bc[1]);
            canvas.drawRect(left + w - Math.min(bw[1], w), top, left + w, top + h, paint);
        } else if (bw[2] > 0 && (bc[2] >>> 24) != 0) {
            paint.setColor(bc[2]);
            canvas.drawRect(left, top + h - Math.min(bw[2], h), left + w, top + h, paint);
        } else if (bw[3] > 0 && (bc[3] >>> 24) != 0) {
            paint.setColor(bc[3]);
            canvas.drawRect(left, top, left + Math.min(bw[3], w), top + h, paint);
        }
        return true;
    }

    /**
     * Draws the fill, the edge or both of a box whose four corners share one circular radius, with a solid fill and optional solid uniform border, as round rects, which the GPU renderer draws analytically: the same shape as a path costs a tessellation or a coverage mask in every frame that shows it, which made rounded list rows the largest part of a scrolling frame's GPU work (#3822). Returns false for any other box.
     */
    private boolean drawRoundBody(Canvas canvas, float left, float top, float w, float h, float[] radii, boolean fill, boolean edge) {
        float r = radii[0];
        if (radii[1] != r || radii[2] != r || radii[3] != r) return false;
        float wd = 0;
        int borderColor = 0;
        if (edge) {
            if (look.borderStyle == Protocol.BORDER_DASHED || look.borderStyle == Protocol.BORDER_DOTTED) return false;
            float[] bw = widths();
            int c = look.sides ? look.borderColors[0] : look.borderColor;
            if (look.sides && (bw[0] != bw[1] || bw[1] != bw[2] || bw[2] != bw[3]
                    || look.borderColors[0] != look.borderColors[1] || look.borderColors[1] != look.borderColors[2]
                    || look.borderColors[2] != look.borderColors[3])) {
                return false;
            }
            if (bw[0] > 0 && (c >>> 24) != 0) {
                wd = Math.max(1, bw[0]);
                borderColor = c;
            }
        }
        paint.setStyle(Paint.Style.FILL);
        if (look.hasRim()) {
            // As draw: the fill stops inset under the border, which takes the rimmed color.
            float inset = Math.max(0.75f, look.rimInset());
            if (fill && w > 2 * inset && h > 2 * inset) {
                float ri = r > 0 ? Math.max(r - inset, 0) : 0;
                paint.setColor(look.background);
                canvas.drawRoundRect(left + inset, top + inset, left + w - inset, top + h - inset, ri, ri, paint);
            }
            borderColor = look.rimColor();
        } else if (fill && (look.background >>> 24) != 0) {
            paint.setColor(look.background);
            canvas.drawRoundRect(left, top, left + w, top + h, r, r, paint);
        }
        if (wd > 0) {
            float half = wd / 2, rs = r > 0 ? Math.max(r - half, 0) : 0;
            paint.setStyle(Paint.Style.STROKE);
            paint.setStrokeWidth(wd);
            paint.setStrokeCap(Paint.Cap.BUTT);
            paint.setColor(borderColor);
            canvas.drawRoundRect(left + half, top + half, left + w - half, top + h - half, rs, rs, paint);
            paint.setStyle(Paint.Style.FILL);
        }
        return true;
    }

    /** Sets path to a box. */
    private static void box(Path path, float x, float y, float w, float h, float[] radii, boolean continuous) {
        path.reset();
        Shape.roundedRect(path, x, y, w, h, radii, continuous);
    }

    /** Readies the paint for a shadow: its color, blurred by CSS's blur radius, twice its deviation. */
    private void blurred(Look.Shadow s) {
        paint.setStyle(Paint.Style.FILL);
        paint.setColor(s.color);
        float radius = Look.blurRadius(s.blur / 2);
        paint.setMaskFilter(radius > 0 ? new BlurMaskFilter(radius, BlurMaskFilter.Blur.NORMAL) : null);
    }

    /** Each side's border width: top, right, bottom, left. */
    private float[] widths() {
        if (look.sides) return look.borders;
        float b = look.border;
        widthBuf[0] = b;
        widthBuf[1] = b;
        widthBuf[2] = b;
        widthBuf[3] = b;
        return widthBuf;
    }

    /** Draws the inset shadows inside the padding box. */
    private void insets(Canvas canvas, float w, float h, float[] radii, float[] widths) {
        boolean any = false;
        for (Look.Shadow s : look.shadows) any |= s.inset;
        if (!any) return;
        float x = widths[3], y = widths[0], iw = w - widths[1] - x, ih = h - widths[2] - y;
        float[][] inner = innerRadii(radii, widths);
        side.reset();
        Shape.ellipticRect(side, x, y, iw, ih, inner, look.continuous);
        int at = canvas.save();
        canvas.clipPath(side);
        for (int i = look.shadows.length - 1; i >= 0; i--) {
            Look.Shadow s = look.shadows[i];
            if (!s.inset || (s.color >>> 24) == 0) continue;
            // A ring around the padding box shrunk by the spread casts the
            // shadow inwards.
            float far = s.blur * 2 + Math.abs(s.dx) + Math.abs(s.dy) + Math.abs(s.spread) + 1;
            ring.reset();
            ring.setFillType(Path.FillType.EVEN_ODD);
            ring.addRect(x - far + s.dx, y - far + s.dy, x + iw + far + s.dx, y + ih + far + s.dy, Path.Direction.CW);
            float[][] hole = new float[4][2];
            for (int k = 0; k < 4; k++) {
                hole[k][0] = inner[k][0] > 0 ? Math.max(inner[k][0] - s.spread, 0) : 0;
                hole[k][1] = inner[k][1] > 0 ? Math.max(inner[k][1] - s.spread, 0) : 0;
            }
            Shape.ellipticRect(ring, x + s.spread + s.dx, y + s.spread + s.dy, Math.max(iw - 2 * s.spread, 0),
                    Math.max(ih - 2 * s.spread, 0), hole, look.continuous);
            blurred(s);
            canvas.drawPath(ring, paint);
            paint.setMaskFilter(null);
        }
        canvas.restoreToCount(at);
    }

    /** The radii of the padding box: each corner less the widths of the sides it joins. */
    private static float[][] innerRadii(float[] r, float[] widths) {
        float t = widths[0], ri = widths[1], b = widths[2], l = widths[3];
        return new float[][] {
            {Math.max(r[0] - l, 0), Math.max(r[0] - t, 0)}, {Math.max(r[1] - ri, 0), Math.max(r[1] - t, 0)},
            {Math.max(r[2] - ri, 0), Math.max(r[2] - b, 0)}, {Math.max(r[3] - l, 0), Math.max(r[3] - b, 0)},
        };
    }

    private static Paint srcIn;

    @Override
    public boolean clipsToText() {
        return look.clipText && ((look.background >>> 24) != 0 || look.gradients.length > 0);
    }

    /**
     * Draws the box's background and gradients inside the glyphs already in canvas, in view
     * coordinates: the layer composites over the glyphs with SRC_IN, so only their coverage keeps.
     */
    @Override
    public void drawClippedBackground(Canvas canvas) {
        if (!clipsToText()) return;
        Rect b = getBounds();
        float w = b.width(), h = b.height();
        if (w <= 0 || h <= 0) return;
        if (srcIn == null) {
            srcIn = new Paint();
            srcIn.setXfermode(new PorterDuffXfermode(PorterDuff.Mode.SRC_IN));
        }
        int save = canvas.saveLayer(null, srcIn);
        canvas.save();
        canvas.translate(b.left, b.top);
        boolean rounded = look.rounded();
        if (rounded) box(path, 0, 0, w, h, Shape.fit(corners(), w, h), look.continuous);
        paint.setStyle(Paint.Style.FILL);
        paint.setShader(null);
        if ((look.background >>> 24) != 0) {
            paint.setColor(look.background);
            if (rounded) canvas.drawPath(path, paint);
            else canvas.drawRect(0, 0, w, h, paint);
        }
        for (int i = look.gradients.length - 1; i >= 0; i--) {
            paint.setShader(look.gradients[i].shader(w, h));
            paint.setColor(0xff000000);
            if (rounded) canvas.drawPath(path, paint);
            else canvas.drawRect(0, 0, w, h, paint);
            paint.setShader(null);
        }
        canvas.restore();
        canvas.restoreToCount(save);
    }

    /**
     * Draws the border: a stroke along its middle when it is the same all
     * round, else each side in its part of the box, as CSS joins sides that
     * differ: a line of its own dashes or dots, or its share of the ring
     * between the box and the padding box.
     */
    private void border(Canvas canvas, float w, float h, float[] radii, float[] widths, int borderColor) {
        int[] colors;
        if (look.sides) {
            colors = look.borderColors;
        } else {
            colorBuf[0] = borderColor;
            colorBuf[1] = borderColor;
            colorBuf[2] = borderColor;
            colorBuf[3] = borderColor;
            colors = colorBuf;
        }
        float widest = Math.max(Math.max(widths[0], widths[1]), Math.max(widths[2], widths[3]));
        if (widest <= 0) return;
        boolean same = widths[0] == widths[1] && widths[1] == widths[2] && widths[2] == widths[3]
                && colors[0] == colors[1] && colors[1] == colors[2] && colors[2] == colors[3];
        boolean dashed = look.borderStyle == Protocol.BORDER_DASHED || look.borderStyle == Protocol.BORDER_DOTTED;
        if (same) {
            float wd = Math.max(1, widest);
            stroke(canvas, wd / 2, wd / 2, w - wd, h - wd, Shape.inset(radii, wd / 2), wd, colors[0], look.borderStyle);
            return;
        }
        float top = Math.min(widths[0], h), right = Math.min(widths[1], w);
        float bottom = Math.min(widths[2], h), left = Math.min(widths[3], w);
        if (dashed) {
            float[] parts = {
                0, 0, w, 0, w - right, top, left, top,
                w, 0, w, h, w - right, h - bottom, w - right, top,
                w, h, 0, h, left, h - bottom, w - right, h - bottom,
                0, h, 0, 0, left, top, left, h - bottom,
            };
            for (int i = 0; i < 4; i++) dashes(canvas, i, w, h, radii, widths, colors[i], parts);
            return;
        }
        ring.reset();
        ring.setFillType(Path.FillType.EVEN_ODD);
        Shape.roundedRect(ring, 0, 0, w, h, radii, look.continuous);
        if (w - left - right > 0 && h - top - bottom > 0) {
            Shape.ellipticRect(ring, left, top, w - left - right, h - top - bottom, innerRadii(radii, widths), look.continuous);
        }
        // Each side fills its part of the ring: the fan from its outer
        // corners through the inner ones to the center.
        float cx = w / 2, cy = h / 2;
        int save = canvas.save();
        canvas.clipPath(ring);
        paint.setStyle(Paint.Style.FILL);
        fill(canvas, widths[0], colors[0], 0, 0, w, 0, w - right, top, left, top, cx, cy);
        fill(canvas, widths[1], colors[1], w, 0, w, h, w - right, h - bottom, w - right, top, cx, cy);
        fill(canvas, widths[2], colors[2], w, h, 0, h, left, h - bottom, w - right, h - bottom, cx, cy);
        fill(canvas, widths[3], colors[3], 0, h, 0, 0, left, top, left, h - bottom, cx, cy);
        canvas.restoreToCount(save);
    }

    /** Strokes side i's dashes or dots, in the i-th of parts, each a fan as fill takes. */
    private void dashes(Canvas canvas, int i, float w, float h, float[] radii, float[] widths, int color, float[] parts) {
        float width = widths[i];
        if (width <= 0 || (color >>> 24) == 0) return;
        int save = canvas.save();
        int p = i * 8;
        fan(parts[p], parts[p + 1], parts[p + 2], parts[p + 3], parts[p + 4], parts[p + 5], parts[p + 6], parts[p + 7], w / 2, h / 2);
        canvas.clipPath(side);
        side.reset();
        if (look.rounded()) {
            // The middle line of the border, around the box.
            float[] half = {widths[0] / 2, widths[1] / 2, widths[2] / 2, widths[3] / 2};
            Shape.ellipticRect(side, half[3], half[0], Math.max(w - half[1] - half[3], 0), Math.max(h - half[0] - half[2], 0),
                    innerRadii(radii, half), look.continuous);
        } else {
            float in = width / 2, end = look.borderStyle == Protocol.BORDER_DOTTED ? in : 0;
            switch (i) {
                case 0: side.moveTo(end, in); side.lineTo(w - end, in); break;
                case 1: side.moveTo(w - in, end); side.lineTo(w - in, h - end); break;
                case 2: side.moveTo(w - end, h - in); side.lineTo(end, h - in); break;
                default: side.moveTo(in, h - end); side.lineTo(in, end);
            }
        }
        strokeSide(canvas, width, color, look.borderStyle);
        canvas.restoreToCount(save);
    }

    /** Strokes a box in color, width wide, dashed or dotted as style says. */
    private void stroke(Canvas canvas, float x, float y, float w, float h, float[] radii, float width, int color, int style) {
        if ((color >>> 24) == 0 || width <= 0) return;
        side.reset();
        Shape.roundedRect(side, x, y, w, h, radii, look.continuous);
        strokeSide(canvas, width, color, style);
    }

    /** Strokes the path in side. */
    private void strokeSide(Canvas canvas, float width, int color, int style) {
        paint.setStyle(Paint.Style.STROKE);
        paint.setStrokeWidth(width);
        paint.setColor(color);
        paint.setStrokeCap(Paint.Cap.BUTT);
        if (style == Protocol.BORDER_DASHED) {
            paint.setPathEffect(new DashPathEffect(new float[] {width * 3, width * 3}, 0));
        } else if (style == Protocol.BORDER_DOTTED) {
            // Zero-length dashes with round caps draw dots.
            paint.setPathEffect(new DashPathEffect(new float[] {0, width * 2}, 0));
            paint.setStrokeCap(Paint.Cap.ROUND);
        }
        canvas.drawPath(side, paint);
        paint.setPathEffect(null);
        paint.setStyle(Paint.Style.FILL);
    }

    /** Fills a side's fan: outer corners a and b, then b's inner corner, the center and a's inner corner. */
    private void fill(Canvas canvas, float width, int color, float ax, float ay, float bx, float by,
            float bix, float biy, float aix, float aiy, float cx, float cy) {
        if (width <= 0 || (color >>> 24) == 0) return;
        fan(ax, ay, bx, by, bix, biy, aix, aiy, cx, cy);
        paint.setColor(color);
        canvas.drawPath(side, paint);
    }

    private void fan(float ax, float ay, float bx, float by, float bix, float biy, float aix, float aiy, float cx, float cy) {
        side.reset();
        side.moveTo(ax, ay);
        side.lineTo(bx, by);
        side.lineTo(bix, biy);
        side.lineTo(cx, cy);
        side.lineTo(aix, aiy);
        side.close();
    }

    /** A gradient resolved against its box in fractions, as driver.GradientPaint. */
    static final class Gradient {
        int kind;
        float x0, y0, x1, y1, cx, cy, rx, ry, angle;
        float[] offsets;
        int[] colors;

        Shader shader(float w, float h) {
            switch (kind) {
                case Protocol.GRADIENT_RADIAL: {
                    float r = Math.max(rx * w, 0.001f);
                    RadialGradient g = new RadialGradient(cx * w, cy * h, r, colors, offsets, Shader.TileMode.CLAMP);
                    Matrix m = new Matrix();
                    m.setScale(1, Math.max(ry * h, 0.001f) / r, cx * w, cy * h);
                    g.setLocalMatrix(m);
                    return g;
                }
                case Protocol.GRADIENT_CONIC: {
                    SweepGradient g = new SweepGradient(cx * w, cy * h, colors, offsets);
                    // A sweep starts at three o'clock, CSS's at twelve.
                    Matrix m = new Matrix();
                    m.setRotate(angle - 90, cx * w, cy * h);
                    g.setLocalMatrix(m);
                    return g;
                }
                default:
                    return new LinearGradient(x0 * w, y0 * h, x1 * w, y1 * h, colors, offsets, Shader.TileMode.CLAMP);
            }
        }
    }
}
