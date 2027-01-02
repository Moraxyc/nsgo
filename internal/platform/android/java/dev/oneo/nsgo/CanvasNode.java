package dev.oneo.nsgo;

import android.annotation.TargetApi;
import android.content.Context;
import android.graphics.Bitmap;
import android.graphics.BitmapShader;
import android.graphics.BlendMode;
import android.graphics.BlurMaskFilter;
import android.graphics.Canvas;
import android.graphics.Color;
import android.graphics.ColorMatrix;
import android.graphics.ColorMatrixColorFilter;
import android.graphics.DashPathEffect;
import android.graphics.LinearGradient;
import android.graphics.Matrix;
import android.graphics.Paint;
import android.graphics.Path;
import android.graphics.PathMeasure;
import android.graphics.PorterDuff;
import android.graphics.PorterDuffXfermode;
import android.graphics.RadialGradient;
import android.graphics.Rect;
import android.graphics.RectF;
import android.graphics.Shader;
import android.graphics.SweepGradient;
import android.graphics.Typeface;
import android.icu.lang.UCharacter;
import android.icu.lang.UProperty;
import android.os.Build;
import android.os.Bundle;
import android.view.MotionEvent;
import android.view.View;
import android.view.accessibility.AccessibilityEvent;
import android.view.accessibility.AccessibilityManager;
import android.view.accessibility.AccessibilityNodeInfo;
import android.view.accessibility.AccessibilityNodeProvider;
import java.nio.ByteBuffer;
import java.nio.charset.StandardCharsets;
import java.text.Bidi;
import java.util.ArrayDeque;
import java.util.ArrayList;
import java.util.Arrays;
import java.util.Collection;
import java.util.Collections;
import java.util.HashMap;
import java.util.Locale;
import java.util.Map;
import java.util.function.Supplier;

/**
 * A canvas node: it plays the latest drawing the engine recorded, as
 * android.go's writeDrawing writes it, in points over its background. The
 * ops play into a layer of their own, so clearing and the operators that
 * clear leave the background. Paths are built in the canvas's points, each
 * point through the transform current when it is added, as the web's
 * canvas builds them; strokes, text and images draw in the transform.
 * Arguments bound to animated nodes are patched into the ops each frame
 * they change. Named parts are virtual views for assistive technology.
 */
class CanvasNode extends View {
    /** A touch going down where the clip path cuts the view away reaches neither it nor its children. */
    @Override
    public boolean dispatchTouchEvent(android.view.MotionEvent e) {
        if (e.getActionMasked() == android.view.MotionEvent.ACTION_DOWN && Box.cutsOut(this, e.getX(), e.getY())) return false;
        return super.dispatchTouchEvent(e);
    }

    private FrameVisibility deferred;

    private void requestPatch() {
        if (deferred == null) {
            deferred = new FrameVisibility(this, visible -> {
                if (!visible) return;
                deferred.stop();
                super.invalidate();
            });
        }
        if (deferred.inWindow()) {
            deferred.stop();
            super.invalidate();
        } else {
            deferred.watch();
        }
    }
    /** An image canvases draw, decoded once as a Bitmap or uploaded as a GPU-compressed texture, with its pixels a point. */
    static final class Picture {
        final Bitmap bitmap;
        final CompressedCanvasBlitter.Texture compressed;
        final float scale;

        Picture(Bitmap bitmap, float scale) {
            this.bitmap = bitmap;
            this.compressed = null;
            this.scale = scale > 0 ? scale : 1;
        }

        Picture(CompressedCanvasBlitter.Texture compressed, float scale) {
            this.bitmap = null;
            this.compressed = compressed;
            this.scale = scale > 0 ? scale : 1;
        }

        int width() { return bitmap != null ? bitmap.getWidth() : (compressed != null ? compressed.width : 0); }
        int height() { return bitmap != null ? bitmap.getHeight() : (compressed != null ? compressed.height : 0); }

        void dispose() {
            if (bitmap != null) bitmap.recycle();
            if (compressed != null) compressed.release();
        }
    }

    CanvasImages<Picture> pictures;
    private Map<String, Picture> pixels = Collections.emptyMap();

    /** Presses at a point on the screen, on the view there that takes presses. */
    interface Presser {
        boolean pressAt(float rawX, float rawY);
    }

    /** Opens the context menu assistive technology asks for on a canvas node. */
    interface MenuListener {
        /** Whether there is a context menu to ask for. */
        boolean offers();

        /** Offers it in the info of a part, where that leaves TalkBack's stops as they are. */
        void offer(AccessibilityNodeInfo info);

        /** Opens it on the part at x and y, of width and height, in the canvas's points. */
        void open(float x, float y, float width, float height);
    }

    /** Reports an assistive-technology action performed on a canvas node. */
    interface ActionListener {
        boolean onAction(String nodeID, String action, float value, boolean hasValue);
    }

    private byte[] ops;
    private int[] offsets = new int[0];
    private CanvasSplit.Analysis analysis = CanvasSplit.Analysis.EMPTY;
    /** Persistent player keeping unchanged paths and reusable drawing buffers across replays. */
    private final Player player = new Player(CanvasShadows.UI);
    /**
     * Static operations before the first animated argument recorded once into an API 29+
     * RenderNode; kept as Object so API 28 never resolves RenderNode.
     */
    private Object prefix;
    private boolean prefixStale = true;
    private int prefixWidth, prefixHeight;
    private float prefixScale;
    /**
     * Whether the drawing has geometric-precision text, drawn as outlines,
     * which the backing bitmap rasterizes on the CPU: the GPU's path
     * renderer moves small outlines by up to a pixel as they move by a quarter.
     */
    private boolean geometricText;
    private boolean[] colors = new boolean[0];
    private CanvasPart[] parts = new CanvasPart[0];
    Presser presser;
    ActionListener actionListener;
    /** Asks for the context menu on a part, or is null when the canvas has none. */
    MenuListener menuListener;
    // The first drawing can arrive before the vocabulary, and a language change need not redraw it.
    private final Supplier<String[]> spoken;
    boolean handlesActions;
    private int hovered = -1;
    private int focusedPart = -1;
    /** The node ACTION_CLICK activated whose click is not reported yet, or -1. */
    private int clickedPart = -1;
    /** Reports a click whose node's state did not change within CLICK_SETTLE_MS, such as a plain button's. */
    private final Runnable settleClick = this::sendClick;
    private static final long CLICK_SETTLE_MS = 300;
    /** Stepped raster scale (>1 when inside a scaled view or zooming scroll). */
    private float rasterScale = 1f;
    /** Canvas.ResolutionScale, in (0, 1], which multiplies rasterScale, and whether its pixels stretch smoothly. */
    private float resolution = 1f;
    private boolean smooth = true;
    private Bitmap backing;
    private boolean backingDirty = true;
    private boolean fullRedraw = true;
    /** Snapshot of ops as currently painted into backing, for partial redraw damage scans. */
    private byte[] drawnOps;
    /** Cached pixel clip from patch() for the next onDraw() at (pendingClipW, pendingClipH), or null. */
    private CanvasDamage.PixelRect pendingClip;
    private int pendingClipW, pendingClipH;
    private final Rect backingDst = new Rect();
    private final Paint backingPaint = new Paint(Paint.ANTI_ALIAS_FLAG | Paint.FILTER_BITMAP_FLAG);

    CanvasNode(Context context, Supplier<String[]> spoken) {
        super(context);
        this.spoken = spoken;
    }

    float rasterScale() {
        return rasterScale;
    }

    private boolean usesBacking(int w, int h, float eff) {
        if (eff != 1f) return true;
        return retains()
                && w <= RasterScale.MAX_SIDE
                && h <= RasterScale.MAX_SIDE
                && (long) w * h <= RasterScale.MAX_PIXELS;
    }

    /** Reports whether the drawing keeps a backing bitmap even at the view's own pixels. */
    private boolean retains() {
        return offsets.length > 0 || geometricText;
    }

    void setRasterScale(float scale) {
        float next = scale > 1f ? scale : 1f;
        if (next == rasterScale) return;
        rasterScale = next;
        if (rasterScale <= 1f && resolution >= 1f && !retains()) releaseBacking();
        invalidate();
    }

    /** Sets Canvas.ResolutionScale, kept within (0, 1], and how its pixels stretch to the view. */
    void setResolution(float scale, boolean smooth) {
        float next = scale > 0f && scale < 1f ? scale : 1f;
        if (next == resolution && smooth == this.smooth) return;
        resolution = next;
        this.smooth = smooth;
        backingPaint.setFilterBitmap(smooth || next >= 1f);
        if (rasterScale <= 1f && resolution >= 1f && !retains()) releaseBacking();
        invalidate();
    }

    private void releaseBacking() {
        if (backing != null) {
            backing.recycle();
            backing = null;
        }
        backingDirty = true;
        fullRedraw = true;
        drawnOps = null;
        pendingClip = null;
    }

    private void snapshotDrawnOps() {
        if (ops == null) {
            drawnOps = null;
            return;
        }
        if (drawnOps == null || drawnOps.length != ops.length) {
            drawnOps = new byte[ops.length];
        }
        System.arraycopy(ops, 0, drawnOps, 0, ops.length);
    }

    private boolean canSplit(int w, int h, float eff) {
        return Build.VERSION.SDK_INT >= 29 && eff == 1f && !geometricText && analysis.allowsSplit(w, h);
    }

    private void discardPrefix() {
        if (prefix != null && Build.VERSION.SDK_INT >= 29) discardPrefixApi29();
        prefixStale = true;
    }

    @TargetApi(29)
    private void discardPrefixApi29() {
        ((android.graphics.RenderNode) prefix).discardDisplayList();
    }

    @TargetApi(29)
    private void drawSplit(Canvas canvas, int w, int h, float density) {
        if (prefix == null) prefix = new android.graphics.RenderNode("nsgo-canvas-prefix");
        android.graphics.RenderNode node = (android.graphics.RenderNode) prefix;
        if (prefixStale || w != prefixWidth || h != prefixHeight || density != prefixScale) {
            node.setPosition(0, 0, w, h);
            node.setUseCompositingLayer(analysis.prefixLayered, null);
            android.graphics.RecordingCanvas recording = node.beginRecording(w, h);
            try {
                int base = recording.save();
                recording.clipRect(0, 0, w, h);
                recording.scale(density, density);
                player.playPrefix(recording, w / density, h / density, density, density, pictures, pixels,
                        ByteBuffer.wrap(ops, 0, analysis.split));
                recording.restoreToCount(base);
            } finally {
                node.endRecording();
            }
            prefixStale = false;
            prefixWidth = w;
            prefixHeight = h;
            prefixScale = density;
        }
        canvas.drawRenderNode(node);
        int base = canvas.save();
        canvas.clipRect(0, 0, w, h);
        canvas.scale(density, density);
        ByteBuffer tail = ByteBuffer.wrap(ops);
        tail.position(analysis.split);
        player.playSuffix(canvas, w / density, h / density, density, density, pictures, pixels, tail);
        canvas.restoreToCount(base);
    }

    @Override
    public void invalidate() {
        backingDirty = true;
        fullRedraw = true;
        pendingClip = null;
        prefixStale = true;
        super.invalidate();
    }

    @Override
    protected void onSizeChanged(int w, int h, int oldw, int oldh) {
        super.onSizeChanged(w, h, oldw, oldh);
        backingDirty = true;
        fullRedraw = true;
        drawnOps = null;
        pendingClip = null;
        prefixStale = true;
    }

    @Override
    protected void onDetachedFromWindow() {
        super.onDetachedFromWindow();
        removeCallbacks(settleClick);
        clickedPart = -1;
        releaseBacking();
        discardPrefix();
    }

    /** Retains exactly the frames the new drawing uses. A new version can reuse a bitmap of its size. */
    void setPixels(String[] keys, Map<String, PixelFrame> frames) {
        if (keys.length == 0) {
            pixels = Collections.emptyMap();
            return;
        }
        Map<String, Picture> next = new HashMap<>();
        for (String key : keys) next.put(key, pixels.get(key));
        Map<Long, ArrayDeque<Bitmap>> spare = new HashMap<>();
        for (Map.Entry<String, Picture> entry : pixels.entrySet()) {
            Picture picture = entry.getValue();
            if (picture == null || next.containsKey(entry.getKey())) continue;
            Bitmap bitmap = picture.bitmap;
            long size = PixelFrame.size(bitmap.getWidth(), bitmap.getHeight());
            spare.computeIfAbsent(size, ignored -> new ArrayDeque<>()).add(bitmap);
        }
        for (Map.Entry<String, PixelFrame> entry : frames.entrySet()) {
            String key = entry.getKey();
            if (!next.containsKey(key)) continue;
            PixelFrame frame = entry.getValue();
            ArrayDeque<Bitmap> candidates = spare.get(frame.size());
            Bitmap bitmap = frame.copyInto(candidates == null ? null : candidates.poll());
            if (bitmap != null) next.put(key, new Picture(bitmap, 1));
        }
        pixels = next;
    }

    void setOps(byte[] ops, int[] offsets, boolean[] colors, CanvasPart[] parts, boolean geometricText) {
        this.ops = ops;
        this.offsets = offsets;
        this.analysis = CanvasSplit.analyze(ops, offsets);
        this.player.setHasShadow(analysis.hasShadow);
        this.geometricText = geometricText;
        this.colors = colors;
        drawnOps = null;
        prefixStale = true;
        if (ops == null || ops.length == 0 || (rasterScale <= 1f && resolution >= 1f && !retains())) {
            releaseBacking();
        }
        CanvasPart[] prev = this.parts;
        boolean changed = parts.length != prev.length;
        this.parts = parts;
        int prevFocused = focusedPart;
        focusedPart = CanvasPart.reconcile(prev, parts, prevFocused);
        if (prevFocused >= 0 && focusedPart < 0) {
            sendPartEvent(prevFocused, AccessibilityEvent.TYPE_VIEW_ACCESSIBILITY_FOCUS_CLEARED);
        } else if (focusedPart >= 0 && focusedPart != prevFocused) {
            sendPartEvent(focusedPart, AccessibilityEvent.TYPE_VIEW_ACCESSIBILITY_FOCUSED);
        }
        hovered = CanvasPart.reconcile(prev, parts, hovered);
        clickedPart = CanvasPart.reconcile(prev, parts, clickedPart);
        if (clickedPart < 0) removeCallbacks(settleClick);
        if (changed && !accessibilityHidden) {
            setImportantForAccessibility(parts.length > 0 ? IMPORTANT_FOR_ACCESSIBILITY_YES
                    : IMPORTANT_FOR_ACCESSIBILITY_AUTO);
        }
        if (reported == null) reported = prev;
        invalidate();
    }

    /** The parts before the first setOps of the batch being mounted, null outside one. */
    private CanvasPart[] reported;

    /** Tells assistive technology what the batch changed in the parts, once the batch is applied and its modals cover what they do. A canvas hidden before the batch or after it, itself or in a view around it, says nothing: Android tells of a view it shows again. shown are the views the batch showed again. */
    void reportParts(Collection<View> shown) {
        CanvasPart[] prev = reported;
        reported = null;
        if (prev == null || !accessibilityOn()) return;
        for (View v = this; v != null; v = v.getParent() instanceof View ? (View) v.getParent() : null) {
            if (v.getVisibility() != VISIBLE || shown.contains(v)
                    || v.getImportantForAccessibility() == IMPORTANT_FOR_ACCESSIBILITY_NO_HIDE_DESCENDANTS) return;
        }
        if ((parts.length > 0 || prev.length > 0) && CanvasPart.structureChanged(prev, parts)) {
            AccessibilityEvent e = AccessibilityEvent.obtain(AccessibilityEvent.TYPE_WINDOW_CONTENT_CHANGED);
            e.setContentChangeTypes(AccessibilityEvent.CONTENT_CHANGE_TYPE_SUBTREE);
            sendAccessibilityEventUnchecked(e);
        }
        sendPartChanges(CanvasPart.changes(prev, parts));
    }

    /** Tells assistive technology what changed in each node, from its own virtual view, as Android's widgets do: TalkBack speaks a focused node's new state, and a live node's new text once. A node activated through ACTION_CLICK reports the click once its new state arrives, which TalkBack speaks for a plain checkable node in place of the state change. */
    private void sendPartChanges(int[] changes) {
        for (int i = 0; i < changes.length; i++) {
            int c = changes[i];
            if (i == clickedPart && (c & (CanvasPart.CHANGED_VALUE | CanvasPart.CHANGED_STATE)) != 0) {
                sendClick();
                // TalkBack speaks a click's checked state itself when no state description says more, as for a CheckBox.
                Accessibility.Description d = describe(parts[i]);
                if ((d.checkable || parts[i].checked != 0) && d.stateDescription == null) c &= ~CanvasPart.CHANGED_STATE;
            }
            int types = 0;
            if ((c & (CanvasPart.CHANGED_VALUE | CanvasPart.CHANGED_STATE)) != 0) {
                types |= AccessibilityEvent.CONTENT_CHANGE_TYPE_STATE_DESCRIPTION;
            }
            if ((c & CanvasPart.CHANGED_LABEL) != 0) types |= AccessibilityEvent.CONTENT_CHANGE_TYPE_CONTENT_DESCRIPTION;
            if ((c & CanvasPart.CHANGED_LIVE) != 0) types |= AccessibilityEvent.CONTENT_CHANGE_TYPE_TEXT;
            if (types == 0) continue;
            AccessibilityEvent e = partEvent(i, AccessibilityEvent.TYPE_WINDOW_CONTENT_CHANGED);
            e.setContentChangeTypes(types);
            e.setContentDescription(parts[i].label.isEmpty() ? null : parts[i].label);
            dispatchPartEvent(e);
        }
    }

    private Accessibility.Description describe(CanvasPart p) {
        return Accessibility.describe(p.role, false, null, p.checked == 2, p.checked == 3, false, p.busy,
                p.expanded != 0, p.expanded == 2, 0, p.valueText, spoken.get());
    }

    /** Sends TYPE_VIEW_CLICKED for the node ACTION_CLICK activated, if it is still there. */
    private void sendClick() {
        removeCallbacks(settleClick);
        int part = clickedPart;
        clickedPart = -1;
        if (part >= 0 && part < parts.length) sendPartEvent(part, AccessibilityEvent.TYPE_VIEW_CLICKED);
    }

    /** Writes the values of the bound nodes into the ops and redraws only the damaged area when safe. */
    void patch(double[] nums, int[] cols) {
        if (ops == null) return;
        ByteBuffer b = ByteBuffer.wrap(ops);
        boolean mutated = false;
        for (int i = 0; i < offsets.length && i < nums.length; i++) {
            int at = offsets[i];
            if (at < 0 || at + 4 > ops.length) continue;
            if (colors[i]) {
                int next = cols[i];
                if (b.getInt(at) != next) {
                    b.putInt(at, next);
                    mutated = true;
                }
            } else {
                float next = (float) nums[i];
                if (Float.floatToRawIntBits(b.getFloat(at)) != Float.floatToRawIntBits(next)) {
                    b.putFloat(at, next);
                    mutated = true;
                }
            }
        }
        if (!mutated && !backingDirty) return;
        if (fullRedraw || backing == null || drawnOps == null || drawnOps.length != ops.length) {
            backingDirty = true;
            pendingClip = null;
            requestPatch();
            return;
        }
        if (backingDirty) {
            // Another patch arrived before onDraw consumed the previous one:
            // let onDraw scan once from drawnOps to the latest ops.
            pendingClip = null;
            return;
        }
        int w = getWidth(), h = getHeight();
        if (w <= 0 || h <= 0) {
            backingDirty = true;
            fullRedraw = true;
            pendingClip = null;
            requestPatch();
            return;
        }
        CanvasDamage.Result dmg = CanvasDamage.scan(drawnOps, ops);
        if (!dmg.bounded) {
            backingDirty = true;
            fullRedraw = true;
            pendingClip = null;
            requestPatch();
            return;
        }
        if (dmg.empty) {
            snapshotDrawnOps();
            return;
        }
        float density = getResources().getDisplayMetrics().density;
        float eff = RasterScale.canvasScale(w, h, rasterScale, resolution);
        int bw = eff != 1f ? RasterScale.scaledPixels(w, eff) : w;
        int bh = eff != 1f ? RasterScale.scaledPixels(h, eff) : h;
        float sx = density * ((float) bw / w);
        float sy = density * ((float) bh / h);
        CanvasDamage.PixelRect clip = CanvasDamage.pixelClip(dmg, sx, sy, bw, bh);
        if (clip == null) {
            snapshotDrawnOps();
            return;
        }
        pendingClip = clip;
        pendingClipW = bw;
        pendingClipH = bh;
        backingDirty = true;
        requestPatch();
    }

    @Override
    protected void onDraw(Canvas canvas) {
        if (ops == null || ops.length == 0) return;
        int w = getWidth(), h = getHeight();
        if (w <= 0 || h <= 0) return;
        float density = getResources().getDisplayMetrics().density;
        float eff = RasterScale.canvasScale(w, h, rasterScale, resolution);
        if (canvas.isHardwareAccelerated() && canSplit(w, h, eff)) {
            releaseBacking();
            drawSplit(canvas, w, h, density);
            return;
        }
        if (usesBacking(w, h, eff)) {
            discardPrefix();
            int bw = eff != 1f ? RasterScale.scaledPixels(w, eff) : w;
            int bh = eff != 1f ? RasterScale.scaledPixels(h, eff) : h;
            if (backing == null || backing.getWidth() != bw || backing.getHeight() != bh) {
                releaseBacking();
                backing = Bitmap.createBitmap(bw, bh, Bitmap.Config.ARGB_8888);
            }
            if (backingDirty) {
                updateBacking(w, h, bw, bh, density);
            }
            backingDst.set(0, 0, w, h);
            canvas.drawBitmap(backing, null, backingDst, backingPaint);
            return;
        }
        releaseBacking();
        discardPrefix();
        int base = canvas.save();
        canvas.clipRect(0, 0, w, h);
        canvas.scale(density, density);
        if (analysis.needsLayer) canvas.saveLayer(null, null);
        player.play(canvas, w / density, h / density, density, density, pictures, pixels, ByteBuffer.wrap(ops));
        canvas.restoreToCount(base);
    }

    private void updateBacking(int w, int h, int bw, int bh, float density) {
        float sx = density * ((float) bw / w);
        float sy = density * ((float) bh / h);
        CanvasDamage.PixelRect clip = null;
        if (!fullRedraw && drawnOps != null && drawnOps.length == ops.length) {
            if (pendingClip != null && pendingClipW == bw && pendingClipH == bh) {
                clip = pendingClip;
            } else {
                CanvasDamage.Result dmg = CanvasDamage.scan(drawnOps, ops);
                if (dmg.bounded) {
                    if (dmg.empty) {
                        snapshotDrawnOps();
                        backingDirty = false;
                        pendingClip = null;
                        return;
                    }
                    clip = CanvasDamage.pixelClip(dmg, sx, sy, bw, bh);
                    if (clip == null) {
                        snapshotDrawnOps();
                        backingDirty = false;
                        pendingClip = null;
                        return;
                    }
                }
            }
        }
        Canvas bmCanvas = new Canvas(backing);
        if (clip != null) {
            int save = bmCanvas.save();
            bmCanvas.clipRect(clip.left, clip.top, clip.right, clip.bottom);
            bmCanvas.drawColor(Color.TRANSPARENT, PorterDuff.Mode.CLEAR);
            bmCanvas.scale(sx, sy);
            player.play(bmCanvas, w / density, h / density, sx, sy, pictures, pixels, ByteBuffer.wrap(ops));
            bmCanvas.restoreToCount(save);
        } else {
            backing.eraseColor(Color.TRANSPARENT);
            bmCanvas.scale(sx, sy);
            player.play(bmCanvas, w / density, h / density, sx, sy, pictures, pixels, ByteBuffer.wrap(ops));
        }
        snapshotDrawnOps();
        backingDirty = false;
        fullRedraw = false;
        pendingClip = null;
    }

    /** Replays a static drawing, also used by the tab bar's SVG icons. */
    static void play(Canvas canvas, float width, float height, byte[] ops) {
        play(canvas, width, height, ops, 0);
    }

    /** Replays a static drawing whose zero colors stand for color, as a widget's symbols do. */
    static void play(Canvas canvas, float width, float height, byte[] ops, int color) {
        Player player = new Player(null);
        player.current = color;
        player.play(canvas, width, height, 1f, 1f, null, Collections.emptyMap(), ByteBuffer.wrap(ops));
    }

    // Assistive technology sees the parts as virtual views.

    /** ElementsHidden on the canvas: it and its parts are hidden from assistive technology, so the importance the props set stays and no part has a virtual view or sends an event. */
    private boolean accessibilityHidden;

    /** Hides the canvas and its parts from assistive technology, or shows them again; the caller sets the view's importance. */
    void setAccessibilityHidden(boolean hidden) {
        accessibilityHidden = hidden;
    }

    @Override
    public AccessibilityNodeProvider getAccessibilityNodeProvider() {
        if (parts.length == 0 || accessibilityHidden) return super.getAccessibilityNodeProvider();
        return provider;
    }

    @Override
    public boolean dispatchHoverEvent(MotionEvent e) {
        if (parts.length == 0 || accessibilityHidden) return super.dispatchHoverEvent(e);
        float density = getResources().getDisplayMetrics().density;
        int at = -1;
        if (e.getAction() != MotionEvent.ACTION_HOVER_EXIT) {
            float x = e.getX() / density, y = e.getY() / density;
            for (int i = parts.length - 1; i >= 0; i--) {
                CanvasPart p = parts[i];
                if (x >= p.x && y >= p.y && x < p.x + p.w && y < p.y + p.h) {
                    at = i;
                    break;
                }
            }
        }
        if (at != hovered) {
            if (at >= 0) sendPartEvent(at, AccessibilityEvent.TYPE_VIEW_HOVER_ENTER);
            if (hovered >= 0) sendPartEvent(hovered, AccessibilityEvent.TYPE_VIEW_HOVER_EXIT);
            hovered = at;
        }
        return at >= 0 || super.dispatchHoverEvent(e);
    }

    private void sendPartEvent(int part, int type) {
        dispatchPartEvent(partEvent(part, type));
    }

    private AccessibilityEvent partEvent(int part, int type) {
        AccessibilityEvent e = AccessibilityEvent.obtain(type);
        e.setPackageName(getContext().getPackageName());
        e.setSource(this, part);
        return e;
    }

    private void dispatchPartEvent(AccessibilityEvent e) {
        if (!accessibilityHidden && getParent() != null && accessibilityOn()) getParent().requestSendAccessibilityEvent(this, e);
    }

    /** Reports whether assistive technology listens: AccessibilityManager throws on the main thread when an event is sent while it is off. */
    private boolean accessibilityOn() {
        AccessibilityManager am = getContext().getSystemService(AccessibilityManager.class);
        return am != null && am.isEnabled();
    }

    /** Moves TalkBack accessibility focus to the named canvas part, if present. */
    void focusPart(String nodeID) {
        if (nodeID == null || nodeID.isEmpty()) return;
        for (int i = 0; i < parts.length; i++) {
            if (nodeID.equals(parts[i].nodeID())) {
                focusedPart = i;
                sendPartEvent(i, AccessibilityEvent.TYPE_VIEW_ACCESSIBILITY_FOCUSED);
                return;
            }
        }
    }

    private final AccessibilityNodeProvider provider = new AccessibilityNodeProvider() {
        @Override
        public AccessibilityNodeInfo createAccessibilityNodeInfo(int id) {
            float density = getResources().getDisplayMetrics().density;
            if (id == View.NO_ID) {
                AccessibilityNodeInfo info = AccessibilityNodeInfo.obtain(CanvasNode.this);
                // First, as what the canvas offers depends on whether it has any.
                for (int i = 0; i < parts.length; i++) info.addChild(CanvasNode.this, i);
                onInitializeAccessibilityNodeInfo(info);
                // A canvas is an image until it has nodes, and then a group of them, as on Apple's targets.
                if (parts.length > 0) {
                    info.setClassName("android.view.ViewGroup");
                    String group = Accessibility.spokenWord(spoken.get(), Protocol.SPOKEN_GROUP);
                    if (group != null) info.getExtras().putCharSequence("AccessibilityNodeInfo.roleDescription", group);
                }
                return info;
            }
            if (id < 0 || id >= parts.length) return null;
            CanvasPart p = parts[id];
            AccessibilityNodeInfo info = AccessibilityNodeInfo.obtain(CanvasNode.this, id);
            info.setParent(CanvasNode.this);
            info.setPackageName(getContext().getPackageName());
            info.setEnabled(!p.disabled);
            info.setVisibleToUser(true);
            info.setContentDescription(p.label.isEmpty() ? null : p.label);
            info.setSelected(p.selected);
            String resID = !p.testID.isEmpty() ? p.testID : p.id;
            if (!resID.isEmpty()) info.setViewIdResourceName(resID);
            if (!p.hint.isEmpty() && Build.VERSION.SDK_INT >= 26) info.setHintText(p.hint);
            Accessibility.Description d = describe(p);
            if (d.className != null) info.setClassName(d.className);
            if (d.heading && Build.VERSION.SDK_INT >= 28) info.setHeading(true);
            if (d.roleDescription != null) {
                info.getExtras().putCharSequence("AccessibilityNodeInfo.roleDescription", d.roleDescription);
            }
            if (d.checkable || p.checked != 0) {
                info.setCheckable(true);
                info.setChecked(p.checked == 2);
            }
            if (p.hasRange()) {
                info.setRangeInfo(AccessibilityNodeInfo.RangeInfo.obtain(
                        AccessibilityNodeInfo.RangeInfo.RANGE_TYPE_FLOAT, p.min, p.max, p.value));
            }
            if (d.stateDescription != null && Build.VERSION.SDK_INT >= 30) {
                info.setStateDescription(d.stateDescription);
            }
            if (p.live == 1) info.setLiveRegion(ACCESSIBILITY_LIVE_REGION_POLITE);
            else if (p.live == 2) info.setLiveRegion(ACCESSIBILITY_LIVE_REGION_ASSERTIVE);
            if (focusedPart == id) {
                info.setAccessibilityFocused(true);
                info.addAction(AccessibilityNodeInfo.AccessibilityAction.ACTION_CLEAR_ACCESSIBILITY_FOCUS);
            } else {
                info.setAccessibilityFocused(false);
                info.addAction(AccessibilityNodeInfo.AccessibilityAction.ACTION_ACCESSIBILITY_FOCUS);
            }
            if (!p.disabled) {
                if ((p.actions & CanvasPart.ACTION_ACTIVATE) != 0 || (!handlesActions && presser != null)) {
                    info.setClickable(true);
                    info.addAction(AccessibilityNodeInfo.AccessibilityAction.ACTION_CLICK);
                }
                if ((p.actions & (CanvasPart.ACTION_INCREMENT | CanvasPart.ACTION_SCROLL)) != 0) {
                    info.addAction(AccessibilityNodeInfo.AccessibilityAction.ACTION_SCROLL_FORWARD);
                }
                if ((p.actions & (CanvasPart.ACTION_DECREMENT | CanvasPart.ACTION_SCROLL)) != 0) {
                    info.addAction(AccessibilityNodeInfo.AccessibilityAction.ACTION_SCROLL_BACKWARD);
                }
                if (p.hasRange() && (p.actions & (CanvasPart.ACTION_INCREMENT | CanvasPart.ACTION_DECREMENT)) != 0
                        && Build.VERSION.SDK_INT >= 24) {
                    info.addAction(AccessibilityNodeInfo.AccessibilityAction.ACTION_SET_PROGRESS);
                }
                if ((p.actions & CanvasPart.ACTION_DISMISS) != 0) {
                    info.addAction(AccessibilityNodeInfo.AccessibilityAction.ACTION_DISMISS);
                }
                if (menuListener != null) menuListener.offer(info);
            }
            Rect parent = new Rect((int) (p.x * density), (int) (p.y * density), (int) ((p.x + p.w) * density),
                    (int) ((p.y + p.h) * density));
            info.setBoundsInParent(parent);
            int[] at = new int[2];
            getLocationOnScreen(at);
            parent.offset(at[0], at[1]);
            info.setBoundsInScreen(parent);
            return info;
        }

        @Override
        public boolean performAction(int id, int action, Bundle arguments) {
            if (id == View.NO_ID) return performAccessibilityAction(action, arguments);
            if (id < 0 || id >= parts.length) return false;
            if (action == AccessibilityNodeInfo.ACTION_ACCESSIBILITY_FOCUS) {
                focusedPart = id;
                sendPartEvent(id, AccessibilityEvent.TYPE_VIEW_ACCESSIBILITY_FOCUSED);
                return true;
            }
            if (action == AccessibilityNodeInfo.ACTION_CLEAR_ACCESSIBILITY_FOCUS) {
                if (focusedPart == id) {
                    focusedPart = -1;
                    sendPartEvent(id, AccessibilityEvent.TYPE_VIEW_ACCESSIBILITY_FOCUS_CLEARED);
                    return true;
                }
                return false;
            }
            CanvasPart p = parts[id];
            if (p.disabled) return false;
            if (action == AccessibilityNodeInfo.ACTION_CLICK) {
                boolean clicked;
                if (handlesActions && (p.actions & CanvasPart.ACTION_ACTIVATE) != 0 && actionListener != null) {
                    clicked = actionListener.onAction(p.nodeID(), "activate", 0f, false);
                } else if (presser != null) {
                    float density = getResources().getDisplayMetrics().density;
                    int[] at = new int[2];
                    getLocationOnScreen(at);
                    clicked = presser.pressAt(at[0] + (p.x + p.w / 2) * density, at[1] + (p.y + p.h / 2) * density);
                } else {
                    clicked = false;
                }
                if (clicked) {
                    // The app changes the node's state on its own thread: report the click with the state it ends in.
                    if (clickedPart >= 0) sendClick();
                    clickedPart = id;
                    postDelayed(settleClick, CLICK_SETTLE_MS);
                }
                return clicked;
            }
            if (action == AccessibilityNodeInfo.ACTION_LONG_CLICK
                    || action == AccessibilityNodeInfo.AccessibilityAction.ACTION_CONTEXT_CLICK.getId()) {
                if (menuListener == null || !menuListener.offers()) return false;
                menuListener.open(p.x, p.y, p.w, p.h);
                return true;
            }
            if (!handlesActions || actionListener == null) return false;
            if (action == AccessibilityNodeInfo.ACTION_SCROLL_FORWARD) {
                if ((p.actions & CanvasPart.ACTION_INCREMENT) != 0) {
                    return actionListener.onAction(p.nodeID(), "increment", 0f, false);
                }
                if ((p.actions & CanvasPart.ACTION_SCROLL) != 0) {
                    return actionListener.onAction(p.nodeID(), "scroll", 0f, false);
                }
                return false;
            }
            if (action == AccessibilityNodeInfo.ACTION_SCROLL_BACKWARD) {
                if ((p.actions & CanvasPart.ACTION_DECREMENT) != 0) {
                    return actionListener.onAction(p.nodeID(), "decrement", 0f, false);
                }
                if ((p.actions & CanvasPart.ACTION_SCROLL) != 0) {
                    return actionListener.onAction(p.nodeID(), "scroll", 0f, false);
                }
                return false;
            }
            if (action == AccessibilityNodeInfo.ACTION_DISMISS) {
                if ((p.actions & CanvasPart.ACTION_DISMISS) != 0) {
                    return actionListener.onAction(p.nodeID(), "dismiss", 0f, false);
                }
                return false;
            }
            if (Build.VERSION.SDK_INT >= 24
                    && action == AccessibilityNodeInfo.AccessibilityAction.ACTION_SET_PROGRESS.getId()
                    && arguments != null && arguments.containsKey(AccessibilityNodeInfo.ACTION_ARGUMENT_PROGRESS_VALUE)) {
                float target = arguments.getFloat(AccessibilityNodeInfo.ACTION_ARGUMENT_PROGRESS_VALUE, p.value);
                if (target > p.value && (p.actions & CanvasPart.ACTION_INCREMENT) != 0) {
                    return actionListener.onAction(p.nodeID(), "increment", target, true);
                }
                if (target < p.value && (p.actions & CanvasPart.ACTION_DECREMENT) != 0) {
                    return actionListener.onAction(p.nodeID(), "decrement", target, true);
                }
                return false;
            }
            return false;
        }
    };

    /** A gradient as android.go's writeGradient writes it, made a shader in the space it paints in. */
    private static final class Gradient {
        int kind; // 0 linear, 1 radial, 2 conic
        float x1, y1, r1, x2, y2, r2, angle;
        final float[] m = new float[6];
        int spread;
        float[] offsets;
        int[] colors;

        static Gradient read(ByteBuffer b) {
            Gradient g = new Gradient();
            g.kind = b.get();
            g.x1 = b.getFloat();
            g.y1 = b.getFloat();
            g.r1 = b.getFloat();
            g.x2 = b.getFloat();
            g.y2 = b.getFloat();
            g.r2 = b.getFloat();
            g.angle = b.getFloat();
            for (int i = 0; i < 6; i++) g.m[i] = b.getFloat();
            g.spread = b.get();
            int n = b.getInt();
            g.offsets = new float[Math.max(n, 2)];
            g.colors = new int[Math.max(n, 2)];
            for (int i = 0; i < n; i++) {
                g.offsets[i] = b.getFloat();
                g.colors[i] = Text.argb(b.getInt());
            }
            if (n == 0) return null;
            if (n == 1) {
                g.offsets[1] = 1;
                g.colors[1] = g.colors[0];
            }
            return g;
        }

        /**
         * The shader, its gradient space mapped through the gradient's own
         * transform, then to; null for one Android cannot paint. Before API
         * 31 a radial gradient's focal circle is its center.
         */
        Shader shader(Matrix to) {
            Shader.TileMode tile = spread == Protocol.SPREAD_REFLECT ? Shader.TileMode.MIRROR
                    : spread == Protocol.SPREAD_REPEAT ? Shader.TileMode.REPEAT : Shader.TileMode.CLAMP;
            Shader shader;
            try {
                if (kind == 2) {
                    shader = new SweepGradient(x1, y1, colors, offsets);
                } else if (kind == 0) {
                    shader = new LinearGradient(x1, y1, x2, y2, colors, offsets, tile);
                } else if (Build.VERSION.SDK_INT >= 31) {
                    long[] packed = new long[colors.length];
                    for (int i = 0; i < colors.length; i++) packed[i] = Color.pack(colors[i]);
                    shader = new RadialGradient(x1, y1, Math.max(r1, 0), x2, y2, r2, packed, offsets, tile);
                } else {
                    if (r2 <= 0) return null;
                    // The focal circle's radius moves the stops outward.
                    float inner = Math.max(0, Math.min(r1 / r2, 1));
                    float[] stops = new float[offsets.length];
                    for (int i = 0; i < stops.length; i++) stops[i] = inner + offsets[i] * (1 - inner);
                    shader = new RadialGradient(x2, y2, r2, colors, stops, tile);
                }
            } catch (IllegalArgumentException e) {
                return null;
            }
            Matrix local = new Matrix(to);
            boolean identity = true;
            for (float v : m) identity &= v == 0;
            if (!identity) {
                Matrix own = new Matrix();
                own.setValues(new float[] {m[0], m[2], m[4], m[1], m[3], m[5], 0, 0, 1});
                local.preConcat(own);
            }
            // A sweep starts along the x axis: turn it to its angle.
            if (kind == 2) local.preRotate((float) Math.toDegrees(angle), x1, y1);
            shader.setLocalMatrix(local);
            return shader;
        }
    }

    /** The settings Save keeps and Restore brings back, besides the canvas's clip. */
    private static final class State {
        final Matrix ctm = new Matrix();
        int fill = Color.BLACK, stroke = Color.BLACK;
        float lineWidth = 1, alpha = 1, miter = 10, dashOffset;
        float[] dash;
        Paint.Cap cap = Paint.Cap.BUTT;
        Paint.Join join = Paint.Join.MITER;
        /** The gradients filling and stroking in place of the colors, or null. */
        Gradient fillGradient, strokeGradient;
        int composite;
        int shadowColor;
        float shadowX, shadowY, shadowBlur;

        State copy() {
            State s = new State();
            s.ctm.set(ctm);
            s.fill = fill;
            s.stroke = stroke;
            s.lineWidth = lineWidth;
            s.alpha = alpha;
            s.miter = miter;
            s.dash = dash;
            s.dashOffset = dashOffset;
            s.cap = cap;
            s.join = join;
            s.fillGradient = fillGradient;
            s.strokeGradient = strokeGradient;
            s.composite = composite;
            s.shadowColor = shadowColor;
            s.shadowX = shadowX;
            s.shadowY = shadowY;
            s.shadowBlur = shadowBlur;
            return s;
        }
    }

    // core.CompositeOp values.
    private static final int SOURCE_OVER = 0, SOURCE_IN = 1, SOURCE_OUT = 2, SOURCE_ATOP = 3, DESTINATION_OVER = 4,
            DESTINATION_IN = 5, DESTINATION_OUT = 6, DESTINATION_ATOP = 7, LIGHTER = 8, COPY = 9, XOR = 10,
            MULTIPLY = 11;

    private static final PorterDuff.Mode[] PORTER_DUFF = {PorterDuff.Mode.SRC_OVER, PorterDuff.Mode.SRC_IN,
            PorterDuff.Mode.SRC_OUT, PorterDuff.Mode.SRC_ATOP, PorterDuff.Mode.DST_OVER, PorterDuff.Mode.DST_IN,
            PorterDuff.Mode.DST_OUT, PorterDuff.Mode.DST_ATOP, PorterDuff.Mode.ADD, PorterDuff.Mode.SRC,
            PorterDuff.Mode.XOR, PorterDuff.Mode.MULTIPLY, PorterDuff.Mode.SCREEN, PorterDuff.Mode.OVERLAY,
            PorterDuff.Mode.DARKEN, PorterDuff.Mode.LIGHTEN};

    static final class Player {
        /** The pixels a point of the image being drawn has across and down (scaleImage): fields, as a Picture for each op would be garbage on every replay. */
        private float imageScaleX, imageScaleY;
        /** Four times the 1/4096 under which Skia counts a transform axis-aligned (shearText). */
        private static final float TEXT_SHEAR = 1f / 1024f;
        /** Maximum fills and strokes per replay whose unchanged paths are kept for Skia mask reuse. */
        private static final int MAX_DRAWN = 64;
        private static final Matrix IDENTITY = new Matrix();
        private static final PorterDuffXfermode ADD = new PorterDuffXfermode(PorterDuff.Mode.ADD);

        /** A path a replay drew ({@link #stable}): its elements, fill rule and, for strokes, matrix. */
        private static final class Drawn {
            final CanvasSplit.PathKey key = new CanvasSplit.PathKey();
            boolean evenOdd, stroked;
            boolean kept;
            final float[] ctm = new float[9], drawnCtm = new float[9];
            Path path;
        }

        /** What a zero color stands for: none, but in a drawing played in a color. */
        int current;
        private Canvas canvas;
        private float width, height;
        private float scaleX = 1f, scaleY = 1f;
        private CanvasImages<Picture> pictures;
        private Map<String, Picture> pixels = Collections.emptyMap();

        private final CanvasShadows shadows;
        private final Paint paint = new Paint(Paint.ANTI_ALIAS_FLAG);
        private final ArrayDeque<State> saved = new ArrayDeque<>();
        private final float[] pt = new float[6];
        private final Path path = new Path();
        private final Path strokeLocal = new Path();
        private final Matrix inverse = new Matrix();
        private boolean has;
        private float curX, curY, startX, startY; // in the canvas's points
        private State state = new State();

        // Unchanged path keeping + analytical oval tracking (#6139).
        private final CanvasSplit.PathKey pathKey = new CanvasSplit.PathKey();
        private Drawn[] drawn = new Drawn[0];
        private int draws;
        private int ovalAt = -1;
        private final RectF ovalLocal = new RectF(), ovalView = new RectF();
        private final float[] ovalMatrix = new float[9];
        private boolean ovalInView, ovalCcw;

        // Prefix/suffix snapshot state (#6181).
        private State splitState;
        private final Path splitPath = new Path();
        private final CanvasSplit.PathKey splitKey = new CanvasSplit.PathKey();
        private int splitDraws, splitOvalAt = -1;
        private final RectF splitOvalLocal = new RectF(), splitOvalView = new RectF();
        private final float[] splitOvalMatrix = new float[9];
        private boolean splitOvalInView, splitOvalCcw, splitHas;
        private float splitCurX, splitCurY, splitStartX, splitStartY;

        // Shadow mask drawing state (#5644): pathShape stays null until a drawing has shadows.
        private boolean hasShadow;
        private CanvasShadows.Shape pathShape;
        private final Paint maskPaint = new Paint(), blurPaint = new Paint(Paint.ANTI_ALIAS_FLAG);
        private final Path maskPath = new Path();
        private final Rect maskSource = new Rect(), maskTarget = new Rect();
        private final int[] slicesX = new int[12], slicesY = new int[12];

        Player(CanvasShadows shadows) {
            this.shadows = shadows;
        }

        void setHasShadow(boolean hasShadow) {
            this.hasShadow = hasShadow;
            if (hasShadow && shadows != null && pathShape == null) {
                pathShape = new CanvasShadows.Shape();
            }
        }

        private void bind(Canvas canvas, float width, float height, float scaleX, float scaleY,
                CanvasImages<Picture> pictures, Map<String, Picture> pixels) {
            this.canvas = canvas;
            this.width = width;
            this.height = height;
            this.scaleX = scaleX > 0f ? scaleX : 1f;
            this.scaleY = scaleY > 0f ? scaleY : 1f;
            this.pictures = pictures;
            this.pixels = pixels != null ? pixels : Collections.emptyMap();
        }

        private void unbind() {
            this.canvas = null;
            this.pictures = null;
            this.pixels = Collections.emptyMap();
        }

        private void begin() {
            state = new State();
            saved.clear();
            path.rewind();
            path.setFillType(Path.FillType.WINDING);
            pathKey.reset();
            ovalAt = -1;
            if (pathShape != null) pathShape.reset();
            draws = 0;
            has = false;
            curX = curY = startX = startY = 0f;
        }

        void play(Canvas canvas, float width, float height, float scaleX, float scaleY,
                CanvasImages<Picture> pictures, Map<String, Picture> pixels, ByteBuffer b) {
            bind(canvas, width, height, scaleX, scaleY, pictures, pixels);
            try {
                begin();
                runOps(b);
            } finally {
                unbind();
            }
        }

        void playPrefix(Canvas canvas, float width, float height, float scaleX, float scaleY,
                CanvasImages<Picture> pictures, Map<String, Picture> pixels, ByteBuffer b) {
            bind(canvas, width, height, scaleX, scaleY, pictures, pixels);
            try {
                begin();
                runOps(b);
                splitState = state.copy();
                splitPath.set(path);
                splitPath.setFillType(path.getFillType());
                splitKey.set(pathKey);
                splitDraws = draws;
                splitOvalAt = ovalAt;
                splitOvalLocal.set(ovalLocal);
                splitOvalView.set(ovalView);
                System.arraycopy(ovalMatrix, 0, splitOvalMatrix, 0, 9);
                splitOvalInView = ovalInView;
                splitOvalCcw = ovalCcw;
                splitHas = has;
                splitCurX = curX;
                splitCurY = curY;
                splitStartX = startX;
                splitStartY = startY;
            } finally {
                unbind();
            }
        }

        void playSuffix(Canvas canvas, float width, float height, float scaleX, float scaleY,
                CanvasImages<Picture> pictures, Map<String, Picture> pixels, ByteBuffer b) {
            bind(canvas, width, height, scaleX, scaleY, pictures, pixels);
            try {
                state = splitState != null ? splitState.copy() : new State();
                saved.clear();
                path.set(splitPath);
                path.setFillType(splitPath.getFillType());
                pathKey.set(splitKey);
                draws = splitDraws;
                ovalAt = splitOvalAt;
                ovalLocal.set(splitOvalLocal);
                ovalView.set(splitOvalView);
                System.arraycopy(splitOvalMatrix, 0, ovalMatrix, 0, 9);
                ovalInView = splitOvalInView;
                ovalCcw = splitOvalCcw;
                has = splitHas;
                curX = splitCurX;
                curY = splitCurY;
                startX = splitStartX;
                startY = splitStartY;
                if (pathShape != null) pathShape.reset();
                runOps(b);
            } finally {
                unbind();
            }
        }

        private void runOps(ByteBuffer b) {
            while (b.hasRemaining()) {
                switch (b.get()) {
                    case Protocol.DRAW_SAVE:
                        canvas.save();
                        saved.push(state.copy());
                        break;
                    case Protocol.DRAW_RESTORE:
                        if (saved.isEmpty()) break;
                        canvas.restore();
                        state = saved.pop();
                        break;
                    case Protocol.DRAW_TRANSLATE:
                        state.ctm.preTranslate(b.getFloat(), b.getFloat());
                        break;
                    case Protocol.DRAW_SCALE:
                        state.ctm.preScale(b.getFloat(), b.getFloat());
                        break;
                    case Protocol.DRAW_ROTATE:
                        state.ctm.preRotate((float) Math.toDegrees(b.getFloat()));
                        break;
                    case Protocol.DRAW_TRANSFORM:
                        state.ctm.preConcat(matrix(b));
                        break;
                    case Protocol.DRAW_SET_TRANSFORM:
                        state.ctm.set(matrix(b));
                        break;
                    case Protocol.DRAW_BEGIN_PATH:
                        path.rewind();
                        pathKey.reset();
                        ovalAt = -1;
                        if (pathShape != null) pathShape.reset();
                        has = false;
                        break;
                    case Protocol.DRAW_MOVE_TO:
                        moveTo(b.getFloat(), b.getFloat());
                        break;
                    case Protocol.DRAW_LINE_TO:
                        lineTo(b.getFloat(), b.getFloat());
                        break;
                    case Protocol.DRAW_QUAD_TO: {
                        float cx = b.getFloat(), cy = b.getFloat(), x = b.getFloat(), y = b.getFloat();
                        if (!has) moveTo(cx, cy);
                        map(cx, cy, x, y);
                        path.quadTo(pt[0], pt[1], pt[2], pt[3]);
                        keep(CanvasShadows.QUAD, 2);
                        curX = pt[2];
                        curY = pt[3];
                        break;
                    }
                    case Protocol.DRAW_CUBIC_TO: {
                        float x1 = b.getFloat(), y1 = b.getFloat(), x2 = b.getFloat(), y2 = b.getFloat();
                        float x = b.getFloat(), y = b.getFloat();
                        if (!has) moveTo(x1, y1);
                        cubic(x1, y1, x2, y2, x, y);
                        break;
                    }
                    case Protocol.DRAW_ARC:
                        arc(b.getFloat(), b.getFloat(), b.getFloat(), b.getFloat(), b.getFloat(), b.get() != 0);
                        break;
                    case Protocol.DRAW_RECT: {
                        float x = b.getFloat(), y = b.getFloat(), w = b.getFloat(), h = b.getFloat();
                        moveTo(x, y);
                        lineTo(x + w, y);
                        lineTo(x + w, y + h);
                        lineTo(x, y + h);
                        close();
                        moveTo(x, y);
                        break;
                    }
                    case Protocol.DRAW_ROUND_RECT: {
                        float x = b.getFloat(), y = b.getFloat(), w = b.getFloat(), h = b.getFloat(), r = b.getFloat();
                        r = Math.max(0, Math.min(r, Math.min(Math.abs(w), Math.abs(h)) / 2));
                        moveTo(x + r, y);
                        lineTo(x + w - r, y);
                        ellipseArc(x + w - r, y + r, r, r, -Math.PI / 2, Math.PI / 2);
                        lineTo(x + w, y + h - r);
                        ellipseArc(x + w - r, y + h - r, r, r, 0, Math.PI / 2);
                        lineTo(x + r, y + h);
                        ellipseArc(x + r, y + h - r, r, r, Math.PI / 2, Math.PI / 2);
                        lineTo(x, y + r);
                        ellipseArc(x + r, y + r, r, r, Math.PI, Math.PI / 2);
                        close();
                        break;
                    }
                    case Protocol.DRAW_ELLIPSE: {
                        float x = b.getFloat(), y = b.getFloat(), rx = b.getFloat(), ry = b.getFloat();
                        boolean alone = isAlone();
                        moveTo(x + rx, y);
                        ellipseArc(x, y, rx, ry, 0, 2 * Math.PI);
                        if (alone) oval(state.ctm, x, y, rx, ry, 0f, 0f, 2 * Math.PI);
                        close();
                        break;
                    }
                    case Protocol.DRAW_CLOSE_PATH:
                        close();
                        break;
                    case Protocol.DRAW_FILL:
                        path.setFillType(b.get() != 0 ? Path.FillType.EVEN_ODD : Path.FillType.WINDING);
                        fill();
                        break;
                    case Protocol.DRAW_STROKE:
                        stroke();
                        break;
                    case Protocol.DRAW_CLIP:
                        path.setFillType(b.get() != 0 ? Path.FillType.EVEN_ODD : Path.FillType.WINDING);
                        canvas.clipPath(path);
                        break;
                    case Protocol.DRAW_FILL_COLOR:
                        state.fill = color(b.getInt());
                        state.fillGradient = null;
                        break;
                    case Protocol.DRAW_STROKE_COLOR:
                        state.stroke = color(b.getInt());
                        state.strokeGradient = null;
                        break;
                    case Protocol.DRAW_FILL_GRADIENT: {
                        // An invalid gradient keeps the color before it.
                        Gradient g = Gradient.read(b);
                        if (g != null) state.fillGradient = g;
                        break;
                    }
                    case Protocol.DRAW_STROKE_GRADIENT: {
                        Gradient g = Gradient.read(b);
                        if (g != null) state.strokeGradient = g;
                        break;
                    }
                    case Protocol.DRAW_LINE_WIDTH:
                        state.lineWidth = b.getFloat();
                        break;
                    case Protocol.DRAW_LINE_CAP: {
                        int cap = b.get();
                        state.cap = cap == Protocol.CAP_ROUND ? Paint.Cap.ROUND
                                : cap == Protocol.CAP_SQUARE ? Paint.Cap.SQUARE : Paint.Cap.BUTT;
                        break;
                    }
                    case Protocol.DRAW_LINE_JOIN: {
                        int join = b.get();
                        state.join = join == Protocol.JOIN_ROUND ? Paint.Join.ROUND
                                : join == Protocol.JOIN_BEVEL ? Paint.Join.BEVEL : Paint.Join.MITER;
                        break;
                    }
                    case Protocol.DRAW_MITER_LIMIT:
                        state.miter = b.getFloat();
                        break;
                    case Protocol.DRAW_LINE_DASH: {
                        int n = b.getInt();
                        float[] dash = new float[n];
                        for (int i = 0; i < n; i++) dash[i] = b.getFloat();
                        boolean any = false;
                        for (float d : dash) any |= d > 0;
                        state.dash = n >= 2 && any ? dash : null;
                        break;
                    }
                    case Protocol.DRAW_LINE_DASH_OFFSET:
                        state.dashOffset = b.getFloat();
                        break;
                    case Protocol.DRAW_ALPHA:
                        state.alpha = Math.max(0, Math.min(1, b.getFloat()));
                        break;
                    case Protocol.DRAW_COMPOSITE:
                        state.composite = b.get();
                        break;
                    case Protocol.DRAW_SHADOW:
                        state.shadowColor = Text.argb(b.getInt());
                        state.shadowX = b.getFloat();
                        state.shadowY = b.getFloat();
                        state.shadowBlur = Math.max(0, b.getFloat());
                        break;
                    case Protocol.DRAW_FILL_TEXT:
                        text(b, false);
                        break;
                    case Protocol.DRAW_STROKE_TEXT:
                        text(b, true);
                        break;
                    case Protocol.DRAW_IMAGE:
                        image(b);
                        break;
                    case Protocol.DRAW_VERTICES:
                        vertices(b);
                        break;
                    case Protocol.DRAW_ATLAS:
                        atlas(b);
                        break;
                    case Protocol.DRAW_CLEAR: {
                        float x = b.getFloat(), y = b.getFloat(), w = b.getFloat(), h = b.getFloat();
                        canvas.save();
                        canvas.concat(state.ctm);
                        canvas.clipRect(x, y, x + w, y + h);
                        canvas.drawColor(Color.TRANSPARENT, PorterDuff.Mode.CLEAR);
                        canvas.restore();
                        break;
                    }
                    default:
                        return; // an op this runtime does not know: its fields are unknown too
                }
            }
        }

        private int color(int rgba) { return rgba == 0 ? current : Text.argb(rgba); }

        private static Matrix matrix(ByteBuffer b) {
            float a = b.getFloat(), bb = b.getFloat(), c = b.getFloat(), d = b.getFloat();
            float e = b.getFloat(), f = b.getFloat();
            Matrix m = new Matrix();
            m.setValues(new float[] {a, c, e, bb, d, f, 0, 0, 1});
            return m;
        }

        /** Maps up to three points through the transform into pt. */
        private void map(float... xy) {
            System.arraycopy(xy, 0, pt, 0, xy.length);
            state.ctm.mapPoints(pt, 0, pt, 0, xy.length / 2);
        }

        /** Records an added path element into pathKey (for unchanged path reuse) and pathShape (for shadow masks). */
        private void keep(int verb, int n) {
            pathKey.add(verb);
            if (n > 0) pathKey.add(pt, 2 * n);
            if (hasShadow && pathShape != null) pathShape.add(verb, pt, n);
        }

        private boolean isAlone() {
            return pathKey.length == 0;
        }

        /**
         * Notes the arc just added to an empty path as an analytical oval when it is a
         * single whole, unrotated circle or ellipse starting at angle 0.
         */
        private void oval(Matrix m, float cx, float cy, float rx, float ry, float rotation, float start, double sweep) {
            if (!(rx > 0f && ry > 0f) || rotation != 0f || start != 0f || Math.abs(sweep) != 2 * Math.PI) return;
            ovalAt = pathKey.length;
            ovalCcw = sweep < 0;
            ovalLocal.set(cx - rx, cy - ry, cx + rx, cy + ry);
            m.getValues(ovalMatrix);
            ovalInView = m.rectStaysRect();
            if (ovalInView) m.mapRect(ovalView, ovalLocal);
        }

        /**
         * Returns the Path to draw for this replay's next fill (ctm == null) or stroke (under ctm):
         * the Path kept from the previous replay when elements match (preserving Skia's path
         * generation for coverage-mask caching), an analytical oval for one whole circle/ellipse,
         * or p itself when changed.
         */
        private Path stable(Path p, Matrix ctm) {
            if (draws >= MAX_DRAWN) return p;
            int at = draws++;
            if (at >= drawn.length) drawn = Arrays.copyOf(drawn, Math.min(MAX_DRAWN, Math.max(8, at * 2)));
            Drawn d = drawn[at];
            if (d == null) drawn[at] = d = new Drawn();
            boolean evenOdd = p.getFillType() == Path.FillType.EVEN_ODD;
            boolean stroked = ctm != null;
            if (stroked) ctm.getValues(d.ctm);
            boolean same = d.evenOdd == evenOdd && d.stroked == stroked && pathKey.sameAs(d.key)
                    && (!stroked || Arrays.equals(d.ctm, d.drawnCtm));
            if (same && d.kept) return d.path;
            if (!same) {
                d.key.set(pathKey);
                d.evenOdd = evenOdd;
                d.stroked = stroked;
                if (stroked) System.arraycopy(d.ctm, 0, d.drawnCtm, 0, 9);
            }
            int n = pathKey.length;
            boolean oval = ovalAt > 0
                    && (ovalAt == n || (ovalAt == n - 1 && pathKey.values[ovalAt] == CanvasShadows.CLOSE))
                    && (stroked ? Arrays.equals(d.ctm, ovalMatrix) : ovalInView);
            d.kept = same || oval;
            if (!d.kept) return p;
            if (d.path == null) d.path = new Path();
            else d.path.rewind();
            if (oval) {
                d.path.addOval(stroked ? ovalLocal : ovalView, ovalCcw ? Path.Direction.CCW : Path.Direction.CW);
            } else if (stroked) {
                p.transform(inverse, d.path);
            } else {
                d.path.set(p);
            }
            d.path.setFillType(p.getFillType());
            return d.path;
        }

        private void moveTo(float x, float y) {
            map(x, y);
            path.moveTo(pt[0], pt[1]);
            keep(CanvasShadows.MOVE, 1);
            curX = startX = pt[0];
            curY = startY = pt[1];
            has = true;
        }

        private void lineTo(float x, float y) {
            if (!has) {
                moveTo(x, y);
                return;
            }
            map(x, y);
            path.lineTo(pt[0], pt[1]);
            keep(CanvasShadows.LINE, 1);
            curX = pt[0];
            curY = pt[1];
        }

        private void cubic(float x1, float y1, float x2, float y2, float x, float y) {
            map(x1, y1, x2, y2, x, y);
            path.cubicTo(pt[0], pt[1], pt[2], pt[3], pt[4], pt[5]);
            keep(CanvasShadows.CUBIC, 3);
            curX = pt[4];
            curY = pt[5];
        }

        private void close() {
            if (!has) return;
            path.close();
            keep(CanvasShadows.CLOSE, 0);
            curX = startX;
            curY = startY;
        }

        /** Adds cubic curves along an ellipse around (cx, cy) from angle a0 by sweep, from where the path is. */
        private void ellipseArc(double cx, double cy, double rx, double ry, double a0, double sweep) {
            int n = Math.max((int) Math.ceil(Math.abs(sweep) / (Math.PI / 2) - 1e-6), 1);
            double step = sweep / n, k = 4.0 / 3 * Math.tan(step / 4), a = a0;
            for (int i = 0; i < n; i++) {
                double s0 = Math.sin(a), c0 = Math.cos(a), s1 = Math.sin(a + step), c1 = Math.cos(a + step);
                cubic((float) (cx + rx * (c0 - k * s0)), (float) (cy + ry * (s0 + k * c0)),
                        (float) (cx + rx * (c1 + k * s1)), (float) (cy + ry * (s1 - k * c1)),
                        (float) (cx + rx * c1), (float) (cy + ry * s1));
                a += step;
            }
        }

        /**
         * Adds an arc as the web's canvas does: a line to its start, then
         * clockwise from a0 to a1 unless ccw, a full circle at most.
         */
        private void arc(float x, float y, float r, float a0, float a1, boolean ccw) {
            r = Math.max(r, 0);
            double tau = 2 * Math.PI;
            double d = ccw ? a0 - a1 : a1 - a0;
            double sweep = d >= tau ? tau : ((d % tau) + tau) % tau;
            if (ccw) sweep = -sweep;
            boolean alone = isAlone();
            float sx = (float) (x + r * Math.cos(a0)), sy = (float) (y + r * Math.sin(a0));
            if (has) {
                lineTo(sx, sy);
            } else {
                moveTo(sx, sy);
            }
            if (sweep != 0) {
                ellipseArc(x, y, r, r, a0, sweep);
                if (alone) oval(state.ctm, x, y, r, r, 0f, a0, sweep);
            }
        }

        /** Sets the paint to the color, or the gradient over it in to's space, under the global alpha. */
        private boolean paintWith(int color, Gradient g, Matrix to) {
            paint.reset();
            paint.setAntiAlias(true);
            if (g != null) {
                Shader s = g.shader(to);
                if (s == null) return false;
                // A shader takes only the paint's alpha.
                paint.setColor(fade(Color.BLACK));
                paint.setShader(s);
            } else {
                paint.setColor(fade(color));
            }
            return true;
        }

        /**
         * Draws with the paint as draw does, in the shadow when there is
         * one: its offset and blur in the canvas's points, whatever the
         * transform inTransform says the drawing is under. An operator
         * that clears outside the shape draws into a layer of the whole
         * canvas, which it mixes by.
         */
        private void draw(Runnable draw, boolean inTransform) {
            if (Color.alpha(state.shadowColor) != 0 && (state.shadowX != 0 || state.shadowY != 0 || state.shadowBlur != 0)) {
                float dx = state.shadowX, dy = state.shadowY, blur = state.shadowBlur;
                if (inTransform) {
                    Matrix inv = new Matrix();
                    if (state.ctm.invert(inv)) {
                        float[] v = {dx, dy};
                        inv.mapVectors(v);
                        dx = v[0];
                        dy = v[1];
                        blur = inv.mapRadius(blur);
                    }
                }
                // Skia's sigma is radius * 0.57735 + 0.5; the canvas's is
                // half the blur. A radius of 0 removes the shadow.
                float radius = Math.max((blur / 2 - 0.5f) / 0.57735f, 0.01f);
                paint.setShadowLayer(radius, dx, dy, state.shadowColor);
            }
            int c = state.composite;
            if (c == SOURCE_OVER) {
                draw.run();
                return;
            }
            if (unbounded(c)) {
                int layer = canvas.saveLayer(null, mix(c));
                draw.run();
                canvas.restoreToCount(layer);
                return;
            }
            if (Build.VERSION.SDK_INT >= 29) {
                paint.setBlendMode(blendMode(c));
            } else if (c < PORTER_DUFF.length) {
                paint.setXfermode(new PorterDuffXfermode(PORTER_DUFF[c]));
            }
            draw.run();
        }

        /** Whether operator c clears the canvas around what is drawn. */
        private static boolean unbounded(int c) {
            return c == SOURCE_IN || c == SOURCE_OUT || c == DESTINATION_IN || c == DESTINATION_ATOP || c == COPY;
        }

        /** The paint of a layer that operator c mixes. */
        private static Paint mix(int c) {
            Paint mix = new Paint();
            if (Build.VERSION.SDK_INT >= 29) {
                mix.setBlendMode(blendMode(c));
            } else if (c < PORTER_DUFF.length) {
                mix.setXfermode(new PorterDuffXfermode(PORTER_DUFF[c]));
            }
            return mix;
        }

        private static BlendMode blendMode(int c) {
            switch (c) {
                case SOURCE_IN: return BlendMode.SRC_IN;
                case SOURCE_OUT: return BlendMode.SRC_OUT;
                case SOURCE_ATOP: return BlendMode.SRC_ATOP;
                case DESTINATION_OVER: return BlendMode.DST_OVER;
                case DESTINATION_IN: return BlendMode.DST_IN;
                case DESTINATION_OUT: return BlendMode.DST_OUT;
                case DESTINATION_ATOP: return BlendMode.DST_ATOP;
                case LIGHTER: return BlendMode.PLUS;
                case COPY: return BlendMode.SRC;
                case XOR: return BlendMode.XOR;
                case MULTIPLY: return BlendMode.MULTIPLY;
                case MULTIPLY + 1: return BlendMode.SCREEN;
                case MULTIPLY + 2: return BlendMode.OVERLAY;
                case MULTIPLY + 3: return BlendMode.DARKEN;
                case MULTIPLY + 4: return BlendMode.LIGHTEN;
                case MULTIPLY + 5: return BlendMode.COLOR_DODGE;
                case MULTIPLY + 6: return BlendMode.COLOR_BURN;
                case MULTIPLY + 7: return BlendMode.HARD_LIGHT;
                case MULTIPLY + 8: return BlendMode.SOFT_LIGHT;
                case MULTIPLY + 9: return BlendMode.DIFFERENCE;
                case MULTIPLY + 10: return BlendMode.EXCLUSION;
                case MULTIPLY + 11: return BlendMode.HUE;
                case MULTIPLY + 12: return BlendMode.SATURATION;
                case MULTIPLY + 13: return BlendMode.COLOR;
                case MULTIPLY + 14: return BlendMode.LUMINOSITY;
                default: return BlendMode.SRC_OVER;
            }
        }

        /** Whether source-over painting at zero alpha cannot change any pixel (its shadow included). */
        private boolean transparent() {
            return state.composite == SOURCE_OVER && state.alpha <= 0f;
        }

        /** Whether painting with color or gradient cannot change any pixel. */
        private boolean unseen(int color, Gradient g) {
            if (transparent()) return true;
            if (state.composite != SOURCE_OVER) return false;
            if (Color.alpha(state.shadowColor) != 0
                    && (state.shadowX != 0 || state.shadowY != 0 || state.shadowBlur != 0)) {
                return false;
            }
            if (g == null) return Color.alpha(color) == 0;
            for (int c : g.colors) {
                if (Color.alpha(c) != 0) return false;
            }
            return true;
        }

        private boolean shadowed() {
            return Color.alpha(state.shadowColor) != 0
                    && (state.shadowX != 0 || state.shadowY != 0 || state.shadowBlur > 0);
        }

        /** Fills the path, built in the canvas's points, in which the gradient is mapped by the transform. */
        private void fill() {
            if (unseen(state.fill, state.fillGradient)) return;
            if (!paintWith(state.fill, state.fillGradient, state.ctm)) return;
            paint.setStyle(Paint.Style.FILL);
            Path p = stable(path, null);
            if (shadowed() && maskShadow(p, pathShape)) {
                if (state.composite == LIGHTER) {
                    if (Build.VERSION.SDK_INT >= 29) paint.setBlendMode(BlendMode.PLUS);
                    else paint.setXfermode(ADD);
                }
                canvas.drawPath(p, paint);
                return;
            }
            draw(() -> canvas.drawPath(p, paint), false);
        }

        /**
         * Draws the shadow of a solid fill from a cached blurred ALPHA_8 mask
         * ({@link CanvasShadows}) for source-over and lighter composites.
         * Returns false to fall back to {@code Paint.setShadowLayer}.
         */
        private boolean maskShadow(Path p, CanvasShadows.Shape shape) {
            if (state.fillGradient != null) return false;
            if (state.composite != SOURCE_OVER && state.composite != LIGHTER) return false;
            if (shadows == null || shape == null || Math.abs(scaleX - scaleY) > 1e-4f) return false;
            float radiusPt = Math.max((state.shadowBlur / 2f - 0.5f) / 0.57735f, 0.01f);
            float sigma = scaleX * (0.57735f * radiusPt + 0.5f);
            float maskRadius = Math.max(0.01f, (sigma - 0.5f) / 0.57735f);
            float dx = state.shadowX * scaleX, dy = state.shadowY * scaleY;
            boolean evenOdd = p.getFillType() == Path.FillType.EVEN_ODD;
            if (!shadows.prepare(shape, scaleX, sigma, evenOdd, dx, dy)) return false;
            long now = System.nanoTime();
            CanvasShadows.Entry entry = shadows.find(now);
            if (entry == null && shadows.admits(shadows.maskWidth * shadows.maskHeight, now)) {
                Bitmap mask = blurredMask(keyPath(shadows), shadows.maskWidth, shadows.maskHeight, maskRadius);
                if (mask != null) entry = shadows.insert(mask, shadows.maskWidth * shadows.maskHeight, now);
            }
            if (entry == null) return false;
            drawMask((Bitmap) entry.mask, shadows.originX - entry.margin, shadows.originY - entry.margin,
                    shadows.bandColumn, shadows.extraX, shadows.bandRow, shadows.extraY);
            return true;
        }

        /** Rebuilds the prepared key path in mask pixel coordinates. */
        private Path keyPath(CanvasShadows cache) {
            Path p = maskPath;
            p.rewind();
            int[] key = cache.key;
            float x0 = cache.margin + cache.quarterX / 4f, y0 = cache.margin + cache.quarterY / 4f;
            int k = 0, end = cache.keyLength - CanvasShadows.TRAILER;
            while (k < end) {
                int verb = key[k++];
                switch (verb) {
                    case CanvasShadows.MOVE:
                        p.moveTo(x0 + key[k] / 64f, y0 + key[k + 1] / 64f);
                        k += 2;
                        break;
                    case CanvasShadows.LINE:
                        p.lineTo(x0 + key[k] / 64f, y0 + key[k + 1] / 64f);
                        k += 2;
                        break;
                    case CanvasShadows.QUAD:
                        p.quadTo(x0 + key[k] / 64f, y0 + key[k + 1] / 64f,
                                x0 + key[k + 2] / 64f, y0 + key[k + 3] / 64f);
                        k += 4;
                        break;
                    case CanvasShadows.CUBIC:
                        p.cubicTo(x0 + key[k] / 64f, y0 + key[k + 1] / 64f,
                                x0 + key[k + 2] / 64f, y0 + key[k + 3] / 64f,
                                x0 + key[k + 4] / 64f, y0 + key[k + 5] / 64f);
                        k += 6;
                        break;
                    default:
                        p.close();
                }
            }
            p.setFillType(key[end] == 1 ? Path.FillType.EVEN_ODD : Path.FillType.WINDING);
            return p;
        }

        private Bitmap blurredMask(Path p, int w, int h, float radius) {
            if (w <= 0 || h <= 0) return null;
            Bitmap mask;
            try {
                mask = Bitmap.createBitmap(w, h, Bitmap.Config.ALPHA_8);
            } catch (OutOfMemoryError | IllegalArgumentException e) {
                return null;
            }
            blurPaint.reset();
            blurPaint.setAntiAlias(true);
            blurPaint.setStyle(Paint.Style.FILL);
            blurPaint.setMaskFilter(new BlurMaskFilter(radius, BlurMaskFilter.Blur.NORMAL));
            new Canvas(mask).drawPath(p, blurPaint);
            return mask;
        }

        private void drawMask(Bitmap mask, int x, int y, int column, int extraX, int row, int extraY) {
            Paint p = maskPaint;
            p.reset();
            p.setFilterBitmap(true);
            p.setColor(fade(state.shadowColor));
            if (state.composite == LIGHTER) {
                if (Build.VERSION.SDK_INT >= 29) p.setBlendMode(BlendMode.PLUS);
                else p.setXfermode(ADD);
            }
            canvas.save();
            canvas.scale(1f / scaleX, 1f / scaleY);
            if (column < 0 && row < 0) {
                canvas.drawBitmap(mask, x, y, p);
            } else {
                int nx = CanvasShadows.slices(slicesX, mask.getWidth(), x, column, extraX);
                int ny = CanvasShadows.slices(slicesY, mask.getHeight(), y, row, extraY);
                for (int j = 0; j < ny; j += 4) {
                    for (int i = 0; i < nx; i += 4) {
                        maskSource.set(slicesX[i], slicesY[j], slicesX[i + 1], slicesY[j + 1]);
                        maskTarget.set(slicesX[i + 2], slicesY[j + 2], slicesX[i + 3], slicesY[j + 3]);
                        p.setFilterBitmap(slicesX[i + 3] - slicesX[i + 2] == slicesX[i + 1] - slicesX[i]
                                && slicesY[j + 3] - slicesY[j + 2] == slicesY[j + 1] - slicesY[j]);
                        canvas.drawBitmap(mask, maskSource, maskTarget, p);
                    }
                }
            }
            canvas.restore();
        }

        /** Strokes the path in the transform, as the web's canvas does: its width in the drawing's units. */
        private void stroke() {
            if (unseen(state.stroke, state.strokeGradient)) return;
            if (!state.ctm.invert(inverse)) return;
            if (!paintWith(state.stroke, state.strokeGradient, IDENTITY)) return;
            strokeStyle();
            Path local = stable(path, state.ctm);
            if (local == path) {
                local = strokeLocal;
                path.transform(inverse, local);
            }
            canvas.save();
            canvas.concat(state.ctm);
            final Path drawnPath = local;
            draw(() -> canvas.drawPath(drawnPath, paint), true);
            canvas.restore();
        }

        private void strokeStyle() {
            paint.setStyle(Paint.Style.STROKE);
            paint.setStrokeWidth(state.lineWidth);
            paint.setStrokeCap(state.cap);
            paint.setStrokeJoin(state.join);
            paint.setStrokeMiter(state.miter);
            if (state.dash != null) paint.setPathEffect(new DashPathEffect(state.dash, state.dashOffset));
        }

        private void text(ByteBuffer b, boolean stroke) {
            String text = string(b);
            float x = b.getFloat(), y = b.getFloat();
            String family = string(b);
            float size = b.getFloat();
            int weight = b.getShort() & 0xffff;
            int flags = b.get() & 0xff;
            boolean italic = (flags & 1) != 0;
            boolean hasAxes = (flags & 2) != 0;
            boolean hasFeatures = (flags & 4) != 0;
            boolean geometric = (flags & 8) != 0;
            boolean hasLanguage = (flags & 16) != 0;
            int variant = b.get() & 0xff;
            String variations = hasAxes ? string(b) : null;
            if (variations != null && variations.isEmpty()) variations = null;
            String features = hasFeatures ? string(b) : Text.features(variant);
            if (features != null && features.isEmpty()) features = null;
            String language = hasLanguage ? string(b) : null;
            if (unseen(stroke ? state.stroke : state.fill, stroke ? state.strokeGradient : state.fillGradient)) {
                return;
            }
            if (stroke) {
                if (!paintWith(state.stroke, state.strokeGradient, new Matrix())) return;
                strokeStyle();
            } else {
                if (!paintWith(state.fill, state.fillGradient, new Matrix())) return;
                paint.setStyle(Paint.Style.FILL);
            }
            Locale locale = Text.textLocale(language);
            // Without one, paintWith's reset left the user's whole locale list, which Text measures with too.
            if (locale != null) paint.setTextLocale(locale);
            paint.setTypeface(Text.typeface(family, weight, italic, variations));
            paint.setTextSize(size);
            paint.setFlags(paint.getFlags() | Paint.LINEAR_TEXT_FLAG | Paint.SUBPIXEL_TEXT_FLAG);
            paint.setFontFeatureSettings(features);
            if (Build.VERSION.SDK_INT >= 26) paint.setFontVariationSettings(variations);
            canvas.save();
            canvas.concat(state.ctm);
            if (geometric) {
                // Skia places glyphs at quarter pixels across, while their
                // unhinted outlines, filled or stroked, go where they are
                // on the backing bitmap (geometricText).
                paint.setHinting(Paint.HINTING_OFF);
                Path outline = new Path();
                paint.getTextPath(text, 0, text.length(), x, y, outline);
                int[] emoji = emojiRuns(text);
                ArrayList<GlyphRun> glyphs = emoji.length > 0 ? glyphRuns(text, emoji, x) : new ArrayList<>();
                for (GlyphRun run : glyphs) dropOutline(outline, text, run, y);
                draw(() -> {
                    canvas.drawPath(outline, paint);
                    for (GlyphRun run : glyphs) {
                        canvas.save();
                        shearText(run.x + run.advance / 2f);
                        canvas.drawTextRun(text, run.start, run.end, 0, text.length(), run.x, y, run.rtl, paint);
                        canvas.restore();
                    }
                }, true);
            } else {
                draw(() -> canvas.drawText(text, x, y, paint), true);
            }
            canvas.restore();
        }

        /** Part of a text, in one direction, that draws as glyphs beside the others' outlines. */
        private static final class GlyphRun {
            final int start, end;
            final boolean rtl;
            /** Its left edge where the whole text places it, and its width. */
            final float x, advance;

            GlyphRun(int start, int end, boolean rtl, float x, float advance) {
                this.start = start;
                this.end = end;
                this.rtl = rtl;
                this.x = x;
                this.advance = advance;
            }
        }

        private static boolean emojiPart(int cp) {
            return cp > 0x7F && (UCharacter.hasBinaryProperty(cp, UProperty.EMOJI)
                    || UCharacter.hasBinaryProperty(cp, UProperty.EMOJI_COMPONENT));
        }

        /**
         * Returns the starts and ends of text's emoji, which have no
         * outlines to fill, each run as long as they follow one another
         * and whole sequences: joined ones, skin tones, flags and keycaps.
         * A joiner or selector without an emoji before it shapes letters,
         * such as Persian's and Hindi's, and stays with them.
         */
        private static int[] emojiRuns(String text) {
            int[] runs = new int[0];
            int n = text.length();
            for (int i = 0; i < n; ) {
                int cp = text.codePointAt(i);
                int end = i + Character.charCount(cp);
                char next = end < n ? text.charAt(end) : 0;
                // ASCII's digits, # and * draw as emoji only before U+FE0F or a keycap,
                // whose glyph is a color font's after a letter too.
                if (cp != 0x20E3 && !UCharacter.hasBinaryProperty(cp, UProperty.EMOJI)
                        || cp <= 0x7F && next != 0xFE0F && next != 0x20E3) {
                    i = end;
                    continue;
                }
                while (end < n) {
                    cp = text.codePointAt(end);
                    if (!emojiPart(cp) && cp != 0xFE0E) break;
                    end += Character.charCount(cp);
                }
                int k = runs.length;
                if (k > 0 && runs[k - 1] == i) {
                    runs[k - 1] = end;
                } else {
                    runs = Arrays.copyOf(runs, k + 2);
                    runs[k] = i;
                    runs[k + 1] = end;
                }
                i = end;
            }
            return runs;
        }

        /**
         * Places the emoji runs of text drawn at x, in the paint's font,
         * where drawText does: it orders the directions as ICU does and
         * advances over the whole of each, so kerning beside an emoji stays.
         */
        private ArrayList<GlyphRun> glyphRuns(String text, int[] emoji, float x) {
            ArrayList<GlyphRun> out = new ArrayList<>();
            // android.icu's Bidi is public only from Android 10: an app that uses it crashes on 9.
            Bidi bidi = new Bidi(text, Bidi.DIRECTION_DEFAULT_LEFT_TO_RIGHT);
            byte[] levels = new byte[bidi.getRunCount()];
            Integer[] order = new Integer[levels.length];
            for (int i = 0; i < levels.length; i++) {
                levels[i] = (byte) bidi.getRunLevel(i);
                order[i] = i;
            }
            Bidi.reorderVisually(levels, 0, order, 0, order.length);
            float left = x;
            for (int i : order) {
                int start = bidi.getRunStart(i), limit = bidi.getRunLimit(i);
                boolean rtl = (levels[i] & 1) != 0;
                float width = advance(text, start, limit, rtl, limit);
                for (int e = 0; e < emoji.length; e += 2) {
                    int from = Math.max(emoji[e], start), to = Math.min(emoji[e + 1], limit);
                    if (from >= to) continue;
                    // From the side the direction starts at.
                    float before = advance(text, start, limit, rtl, from);
                    float after = advance(text, start, limit, rtl, to);
                    float slip = 0;
                    if (Build.VERSION.SDK_INT < 29) {
                        // Android 9 draws each word from the whole unit below where it starts.
                        int word = rtl ? to : from;
                        while (word > start && word < limit && !startsWord(text, word)) word += rtl ? 1 : -1;
                        float at = advance(text, start, limit, rtl, word);
                        slip = (x - left + (rtl ? width - at : at)) % 1;
                    }
                    out.add(new GlyphRun(from, to, rtl, x + (rtl ? width - after : before) - slip, after - before));
                }
                x += width;
            }
            return out;
        }

        /** Whether Android 9 lays text out in a word of its own from i, as it does around spaces and before Han. */
        private static boolean startsWord(String text, int i) {
            char c = text.charAt(i);
            return spaces(c) || spaces(text.charAt(i - 1)) || c >= 0x3400 && c <= 0x9FFF;
        }

        private static boolean spaces(char c) {
            return c == ' ' || c >= 0x2000 && c <= 0x200A || c == 0x3000;
        }

        private float advance(String text, int start, int end, boolean rtl, int to) {
            return paint.getRunAdvance(text, start, end, 0, text.length(), rtl, to);
        }

        /**
         * Takes run's glyphs out of its text's outline, so none draws twice.
         * Color glyphs have no outline there on API 35, but those a text font
         * draws, such as Roboto's ©, do.
         */
        private void dropOutline(Path outline, String text, GlyphRun run, float y) {
            Path own = new Path();
            paint.getTextPath(text, run.start, run.end, run.x, y, own);
            if (own.isEmpty()) return;
            RectF box = new RectF(), bounds = new RectF();
            own.computeBounds(box, true);
            float slack = paint.getTextSize() / 256f; // for rounding
            box.inset(-slack, -slack);
            Path kept = new Path();
            PathMeasure contours = new PathMeasure(outline, false);
            do {
                Path contour = new Path();
                if (!contours.getSegment(0f, contours.getLength(), contour, true)) continue;
                if (contours.isClosed()) contour.close();
                contour.computeBounds(bounds, true);
                if (!box.contains(bounds)) kept.addPath(contour);
            } while (contours.nextContour());
            outline.set(kept);
        }

        /**
         * Shears a geometric-precision text's y by its x around mid, its
         * middle, TEXT_SHEAR in device space: Skia rounds the baseline of
         * glyphs under a transform it counts axis-aligned, skewed under
         * 1/4096, even with subpixel text, as the web backend's shearText says.
         */
        private void shearText(float mid) {
            float[] v = new float[9];
            canvas.getMatrix().getValues(v);
            float scale = (float) Math.sqrt(Math.abs(v[Matrix.MSCALE_X] * v[Matrix.MSCALE_Y] - v[Matrix.MSKEW_X] * v[Matrix.MSKEW_Y]));
            if (!(scale > 0f)) return;
            float e = TEXT_SHEAR / scale;
            Matrix shear = new Matrix();
            shear.setValues(new float[] {1f, 0f, 0f, e, 1f, -e * mid, 0f, 0f, 1f});
            canvas.concat(shear);
        }

        private void image(ByteBuffer b) {
            String key = string(b);
            b.getFloat(); // the density its name gives, which the picture carries
            float x = b.getFloat(), y = b.getFloat(), w = b.getFloat(), h = b.getFloat();
            float sx = b.getFloat(), sy = b.getFloat(), sw = b.getFloat(), sh = b.getFloat();
            byte flags = b.get();
            boolean nearest = (flags & Protocol.DRAW_IMAGE_NEAREST) != 0, tinted = (flags & Protocol.DRAW_IMAGE_TINTED) != 0;
            boolean sized = (flags & Protocol.DRAW_IMAGE_SIZED) != 0;
            float pw = sized ? b.getFloat() : 0, ph = sized ? b.getFloat() : 0;
            int tint = tinted ? Text.argb(b.getInt()) : 0;
            if (transparent()) return;
            if (pixels.containsKey(key)) {
                Picture picture = pixels.get(key);
                if (picture != null) image(picture, pw, ph, x, y, w, h, sx, sy, sw, sh, nearest, tinted, tint);
            } else if (pictures != null && !key.isEmpty()) {
                try (CanvasImages<Picture>.Lease lease = pictures.acquire(key)) {
                    if (lease != null) image(lease.value, pw, ph, x, y, w, h, sx, sy, sw, sh, nearest, tinted, tint);
                }
            }
        }

        /** Sets the scales of the image op being drawn, whose source declares its picture w by h points large, or no size with 0 by 0. */
        private void scaleImage(Picture p, float w, float h) {
            boolean sized = w > 0 && h > 0;
            imageScaleX = sized ? p.width() / w : p.scale;
            imageScaleY = sized ? p.height() / h : p.scale;
        }

        private void image(Picture p, float pw, float ph, float x, float y, float w, float h,
                float sx, float sy, float sw, float sh, boolean nearest, boolean tinted, int tint) {
            scaleImage(p, pw, ph);
            if (p.compressed != null) {
                final float fw = w, fh = h;
                paint.reset();
                paint.setAntiAlias(true);
                paint.setFilterBitmap(!nearest);
                draw(() -> CompressedCanvasBlitter.drawImage(canvas, scaleX, scaleY, width, height, state.ctm, p, imageScaleX, imageScaleY,
                        x, y, fw, fh, sx, sy, sw, sh, state.alpha, nearest, tinted, tint, paint), false);
                return;
            }
            if (w == 0 && h == 0) {
                w = p.bitmap.getWidth() / imageScaleX;
                h = p.bitmap.getHeight() / imageScaleY;
            }
            Rect from = sw == 0 && sh == 0 ? null : new Rect(Math.round(sx * imageScaleX), Math.round(sy * imageScaleY),
                    Math.round((sx + sw) * imageScaleX), Math.round((sy + sh) * imageScaleY));
            paint.reset();
            paint.setAntiAlias(true);
            paint.setFilterBitmap(!nearest);
            paint.setAlpha(Math.round(255 * state.alpha));
            if (tinted) {
                ColorMatrix matrix = new ColorMatrix();
                matrix.setScale(Color.red(tint) / 255f, Color.green(tint) / 255f, Color.blue(tint) / 255f,
                        Color.alpha(tint) / 255f);
                paint.setColorFilter(new ColorMatrixColorFilter(matrix));
            }
            RectF dst = new RectF(x, y, x + w, y + h);
            canvas.save();
            canvas.concat(state.ctm);
            draw(() -> canvas.drawBitmap(p.bitmap, from, dst, paint), true);
            canvas.restore();
        }

        private void vertices(ByteBuffer b) {
            String key = string(b);
            byte flags = b.get();
            boolean nearest = (flags & Protocol.DRAW_IMAGE_NEAREST) != 0, sized = (flags & Protocol.DRAW_IMAGE_SIZED) != 0;
            float pw = sized ? b.getFloat() : 0, ph = sized ? b.getFloat() : 0;
            int count = b.getInt();
            int end = b.position() + count * 20;
            if (transparent()) {
                b.position(end);
                return;
            }
            if (pixels.containsKey(key)) {
                Picture picture = pixels.get(key);
                if (picture != null) vertices(b, count, picture, pw, ph, nearest);
            } else if (pictures != null && !key.isEmpty()) {
                try (CanvasImages<Picture>.Lease lease = pictures.acquire(key)) {
                    if (lease != null) vertices(b, count, lease.value, pw, ph, nearest);
                }
            }
            b.position(end);
        }

        private void vertices(ByteBuffer b, int count, Picture picture, float pw, float ph, boolean nearest) {
            scaleImage(picture, pw, ph);
            if (picture.compressed != null) {
                paint.reset();
                paint.setFilterBitmap(!nearest);
                draw(() -> CompressedCanvasBlitter.drawVertices(canvas, scaleX, scaleY, width, height, state.ctm,
                        picture, imageScaleX, imageScaleY, b, count, state.alpha, nearest, paint), false);
                return;
            }
            float[] verts = new float[count * 2], tex = new float[count * 2];
            int[] colors = new int[count];
            for (int i = 0; i < count; i++) {
                verts[i * 2] = b.getFloat();
                verts[i * 2 + 1] = b.getFloat();
                tex[i * 2] = b.getFloat() * imageScaleX;
                tex[i * 2 + 1] = b.getFloat() * imageScaleY;
                int color = b.getInt();
                colors[i] = color == 0 ? Color.WHITE : Text.argb(color);
            }
            paint.reset();
            paint.setFilterBitmap(!nearest);
            paint.setAlpha(Math.round(255 * state.alpha));
            paint.setShader(new BitmapShader(picture.bitmap, Shader.TileMode.CLAMP, Shader.TileMode.CLAMP));
            canvas.save();
            canvas.concat(state.ctm);
            draw(() -> canvas.drawVertices(Canvas.VertexMode.TRIANGLES, verts.length, verts, 0,
                    tex, 0, colors, 0, null, 0, 0, paint), true);
            canvas.restore();
        }

        private void atlas(ByteBuffer ops) {
            String key = string(ops);
            byte flags = ops.get();
            boolean nearest = (flags & Protocol.DRAW_IMAGE_NEAREST) != 0, sized = (flags & Protocol.DRAW_IMAGE_SIZED) != 0;
            float pw = sized ? ops.getFloat() : 0, ph = sized ? ops.getFloat() : 0;
            int count = ops.getInt();
            ByteBuffer sprites = ops.slice();
            ops.position(ops.position() + count * AtlasMesh.SPRITE_BYTES);
            if (count == 0 || transparent()) return;
            if (pixels.containsKey(key)) {
                Picture picture = pixels.get(key);
                if (picture != null) atlas(picture, pw, ph, sprites, count, nearest);
            } else if (pictures != null && !key.isEmpty()) {
                try (CanvasImages<Picture>.Lease lease = pictures.acquire(key)) {
                    if (lease != null) atlas(lease.value, pw, ph, sprites, count, nearest);
                }
            }
        }

        /**
         * Draws sprites of p. Under an operator that clears around what is
         * drawn they draw over each other in a layer, which meets the canvas
         * once; under a shadow each sprite meets the canvas by itself.
         */
        private void atlas(Picture p, float pw, float ph, ByteBuffer sprites, int count, boolean nearest) {
            int composite = state.composite;
            if (p.compressed == null && unbounded(composite) && !shadowed()) {
                int layer = canvas.saveLayer(null, mix(composite));
                state.composite = SOURCE_OVER;
                atlas(p, pw, ph, sprites, count, nearest);
                state.composite = composite;
                canvas.restoreToCount(layer);
                return;
            }
            scaleImage(p, pw, ph);
            if (p.compressed != null) {
                paint.reset();
                paint.setAntiAlias(true);
                paint.setFilterBitmap(!nearest);
                draw(() -> CompressedCanvasBlitter.drawAtlas(canvas, scaleX, scaleY, width, height, state.ctm, p, imageScaleX, imageScaleY,
                        sprites, count, state.alpha, nearest, paint), false);
                return;
            }
            canvas.save();
            canvas.concat(state.ctm);
            boolean simple = state.composite == SOURCE_OVER && Color.alpha(state.shadowColor) == 0;
            if (simple && AtlasMesh.draw(canvas, p, imageScaleX, imageScaleY, sprites, count, state.alpha, nearest)) {
                canvas.restore();
                return;
            }
            Rect from = new Rect();
            RectF to = new RectF();
            paint.reset();
            paint.setAntiAlias(true);
            paint.setFilterBitmap(!nearest);
            int lastTintRGB = 0x00ffffff;
            ColorMatrixColorFilter lastFilter = null;
            for (int i = 0; i < count; i++) {
                float x = sprites.getFloat(), y = sprites.getFloat(), w = sprites.getFloat(), h = sprites.getFloat();
                float a = sprites.getFloat(), b = sprites.getFloat(), c = sprites.getFloat(), d = sprites.getFloat();
                float tx = sprites.getFloat(), ty = sprites.getFloat();
                int rawColor = sprites.getInt();
                int argb = rawColor == 0 ? Color.WHITE : Text.argb(rawColor);
                int alpha255 = Math.round(Color.alpha(argb) * state.alpha);
                if (alpha255 == 0) continue;
                from.set(Math.round(x * imageScaleX), Math.round(y * imageScaleY),
                        Math.round((x + w) * imageScaleX), Math.round((y + h) * imageScaleY));
                paint.setAlpha(alpha255);
                int rgb = argb & 0x00ffffff;
                if (rgb != lastTintRGB) {
                    lastTintRGB = rgb;
                    if (rgb == 0x00ffffff) {
                        lastFilter = null;
                    } else {
                        ColorMatrix matrix = new ColorMatrix();
                        matrix.setScale(Color.red(argb) / 255f, Color.green(argb) / 255f, Color.blue(argb) / 255f, 1f);
                        lastFilter = new ColorMatrixColorFilter(matrix);
                    }
                    paint.setColorFilter(lastFilter);
                }
                if (b == 0 && c == 0 && a > 0 && d > 0) {
                    to.set(tx, ty, tx + w * a, ty + h * d);
                    if (simple) {
                        canvas.drawBitmap(p.bitmap, from, to, paint);
                    } else {
                        draw(() -> canvas.drawBitmap(p.bitmap, from, to, paint), true);
                    }
                    continue;
                }
                to.set(0, 0, w, h);
                Matrix local = new Matrix();
                local.setValues(new float[]{a, c, tx, b, d, ty, 0, 0, 1});
                canvas.save();
                canvas.concat(local);
                Matrix original = new Matrix(state.ctm);
                state.ctm.preConcat(local);
                draw(() -> canvas.drawBitmap(p.bitmap, from, to, paint), true);
                state.ctm.set(original);
                canvas.restore();
            }
            paint.setColorFilter(null);
            canvas.restore();
        }

        /** The color with the global alpha applied. */
        private int fade(int color) {
            int alpha = Math.round(Color.alpha(color) * state.alpha);
            return (color & 0x00ffffff) | (alpha << 24);
        }

        private static String string(ByteBuffer b) {
            byte[] bytes = new byte[b.getInt()];
            b.get(bytes);
            return new String(bytes, StandardCharsets.UTF_8);
        }
    }
}
