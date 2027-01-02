package dev.oneo.nsgo;

import android.text.StaticLayout;
import android.util.SparseArray;
import java.io.ByteArrayInputStream;
import java.io.ByteArrayOutputStream;
import java.io.DataInputStream;
import java.io.DataOutputStream;
import java.io.EOFException;
import java.io.IOException;
import java.nio.ByteBuffer;
import java.util.ArrayList;
import java.util.Collections;
import java.util.HashMap;
import java.util.List;
import java.util.concurrent.ConcurrentHashMap;
import java.util.concurrent.ExecutionException;
import java.util.concurrent.ForkJoinPool;
import java.util.concurrent.Future;

/** The engine's text, split by surface. No entry retains a view or its context. */
final class TextCache {
    private static final int MAX_BATCH_OPS = 256;
    private static final ForkJoinPool shapers = new ForkJoinPool(Math.min(4, Runtime.getRuntime().availableProcessors()));
    private final ConcurrentHashMap<Integer, Surface> surfaces = new ConcurrentHashMap<>();
    private ByteArrayOutputStream replyBytes = new ByteArrayOutputStream(256);
    private DataOutputStream replyOut = new DataOutputStream(replyBytes);
    private ByteArrayOutputStream subReplyBytes = new ByteArrayOutputStream(128);
    private DataOutputStream subReplyOut = new DataOutputStream(subReplyBytes);
    private boolean closed;

    TextCache(float density) {
        registerSurface(0, density);
    }

    synchronized void registerSurface(int id, float density) {
        if (closed) return;
        surfaces.computeIfAbsent(id, k -> new Surface(density)).density = density;
    }

    void setDensity(int id, float density) {
        Surface surface = surfaces.get(id);
        if (surface != null) surface.density = density;
    }

    synchronized void removeSurface(int id) {
        surfaces.remove(id);
    }

    synchronized void close() {
        closed = true;
        surfaces.clear();
    }

    /** Answers numbered requests on the engine reader thread, even with no view on screen. */
    byte[] request(byte[] payload) {
        long request = 0;
        int kind = 0;
        ByteArrayOutputStream bytes = replyBytes;
        bytes.reset();
        DataOutputStream out = replyOut;
        try (DataInputStream in = input(payload)) {
            request = in.readLong();
            kind = in.readUnsignedByte();
            out.writeLong(request);
            out.writeByte(kind);
            out.writeBoolean(false);
            if (kind == Protocol.TEXT_BATCH) {
                batch(in, out);
            } else {
                operation(kind, in, out, payload);
            }
        } catch (Throwable error) {
            bytes.reset();
            try {
                out.writeLong(request);
                out.writeByte(kind);
                out.writeBoolean(true);
                Protocol.writeString(out, error.getClass().getSimpleName() + ": " + error.getMessage());
            } catch (IOException impossible) {
                throw new AssertionError(impossible);
            }
        }
        byte[] result = bytes.toByteArray();
        if (bytes.size() > 4096) {
            replyBytes = new ByteArrayOutputStream(256);
            replyOut = new DataOutputStream(replyBytes);
        }
        if (subReplyBytes.size() > 4096) {
            subReplyBytes = new ByteArrayOutputStream(128);
            subReplyOut = new DataOutputStream(subReplyBytes);
        }
        return result;
    }

    /** Executes a sequence of text sub-operations in one pipe round-trip, isolating per-op failures. */
    private void batch(DataInputStream in, DataOutputStream out) throws IOException {
        int count = in.readInt();
        if (count < 0 || count > MAX_BATCH_OPS) {
            throw new IOException("invalid text batch count " + count);
        }
        out.writeInt(count);
        // A page starts with independent prepares. Publish their results in wire order on the reader, including repeated IDs, before any dependent operation runs.
        List<Future<Runnable>> pending = new ArrayList<>();
        if (count >= 4) {
            while (pending.size() < count) {
                in.mark(1);
                if (in.readUnsignedByte() != Protocol.TEXT_PREPARE) {
                    in.reset();
                    break;
                }
                byte[] data = readOp(in);
                pending.add(shapers.submit(() -> {
                    DataInputStream body = input(data);
                    return prepare(body.readInt(), body, data);
                }));
            }
        }
        for (Future<Runnable> task : pending) {
            out.writeByte(Protocol.TEXT_PREPARE);
            try {
                task.get().run();
                out.writeBoolean(false);
                out.writeInt(0);
            } catch (InterruptedException e) {
                Thread.currentThread().interrupt();
                throw new IOException(e);
            } catch (ExecutionException e) {
                Throwable cause = e.getCause();
                subReplyBytes.reset();
                Protocol.writeString(subReplyOut, cause.getClass().getSimpleName() + ": " + cause.getMessage());
                out.writeBoolean(true);
                out.writeInt(subReplyBytes.size());
                subReplyBytes.writeTo(out);
            }
        }
        for (int i = pending.size(); i < count; i++) {
            int opKind = in.readUnsignedByte();
            byte[] opPayload = readOp(in);
            ByteArrayOutputStream subBytes = subReplyBytes;
            subBytes.reset();
            DataOutputStream subOut = subReplyOut;
            boolean opFailed = false;
            try (DataInputStream subIn = input(opPayload)) {
                operation(opKind, subIn, subOut, opPayload);
            } catch (Throwable error) {
                opFailed = true;
                subBytes.reset();
                Protocol.writeString(subOut, error.getClass().getSimpleName() + ": " + error.getMessage());
            }
            out.writeByte(opKind);
            out.writeBoolean(opFailed);
            out.writeInt(subBytes.size());
            subBytes.writeTo(out);
        }
        if (in.available() != 0) {
            throw new IOException("trailing bytes in text batch");
        }
    }

    private static byte[] readOp(DataInputStream in) throws IOException {
        int len = in.readInt();
        if (len < 0 || len > in.available()) throw new IOException("invalid text batch op length " + len);
        byte[] data = new byte[len];
        in.readFully(data);
        return data;
    }

    void release(byte[] payload) throws IOException {
        try (DataInputStream in = input(payload)) {
            int id = in.readInt();
            Surface surface = surfaces.get(trailingSurface(in, 0));
            if (surface != null) {
                surface.prepared.remove(id);
                surface.release(id);
            }
        }
    }

    /** Hands the pending layout to its view without making it unavailable to hit testing. */
    Layout show(int owner, int id) {
        Surface surface = surfaces.get(owner);
        Layout layout = surface == null ? null : surface.show(id, false);
        if (layout == null && owner != 0) {
            // Old Go apps prepared all their text on the first surface.
            Surface first = surfaces.get(0);
            if (first != null) layout = first.show(id, true);
        }
        return layout;
    }

    void hide(int owner, int id) {
        if (id == 0) return;
        Surface surface = surfaces.get(owner);
        if (surface != null && surface.hide(id, false)) return;
        if (owner != 0) {
            Surface first = surfaces.get(0);
            if (first != null) first.hide(id, true);
        }
    }

    private void operation(int kind, DataInputStream in, DataOutputStream out, byte[] payload) throws IOException {
        if (kind == Protocol.TEXT_WORD_BREAK) {
            int[] bounds = WordBreak.boundaries(Protocol.readString(in));
            out.writeInt(bounds.length);
            for (int b : bounds) out.writeInt(b);
            return;
        }
        int id = in.readInt();
        switch (kind) {
            case Protocol.TEXT_PREPARE:
                prepare(id, in, payload).run();
                break;
            case Protocol.TEXT_MEASURE: {
                Prepared text = surface(trailingSurface(in, Float.BYTES)).text(id);
                float[] size = text.value.measure(in.readFloat() * text.density); // NaN does not wrap
                out.writeFloat(size[0] / text.density);
                out.writeFloat(size[1] / text.density);
                break;
            }
            case Protocol.TEXT_LAYOUT: {
                int layout = in.readInt();
                Surface owner = surface(trailingSurface(in, Float.BYTES));
                Prepared text = owner.text(id);
                float extent = in.readFloat() * text.density;
                if (text.value.isVertical()) {
                    VerticalText.Layout vlayout = text.value.layoutVertical(extent);
                    out.writeInt(0);
                    owner.addLayout(layout, new Layout(vlayout, text));
                } else {
                    StaticLayout value = text.value.layout(extent);
                    if (text.value.hasAttachments()) {
                        float[] places = Text.attachments(value);
                        out.writeInt(places.length / 2);
                        for (float p : places) out.writeFloat(p / text.density);
                    } else {
                        out.writeInt(0);
                    }
                    owner.addLayout(layout, new Layout(value, text));
                }
                break;
            }
            case Protocol.TEXT_LAYOUT_LINES: {
                Layout layout = surface(trailingSurface(in, 0)).layout(id);
                float[][] lines = layout.vertical != null ? layout.vertical.lines() : Text.lines(layout.value);
                out.writeInt(lines.length);
                for (float[] line : lines) {
                    out.writeInt((int) line[0]);
                    out.writeInt((int) line[1]);
                    for (int i = 2; i < line.length; i++) out.writeFloat(line[i] / layout.density);
                }
                break;
            }
            case Protocol.TEXT_CARETS: {
                Layout layout = surface(trailingSurface(in, 0)).layout(id);
                out.write(layout.vertical != null ? layout.vertical.carets(layout.density) : Text.carets(layout.value, layout.density));
                break;
            }
            default:
                throw new IOException("unknown text operation " + kind);
        }
    }

    private Runnable prepare(int id, DataInputStream in, byte[] payload) throws IOException {
        boolean scoped = hasPrepareSurface(in);
        int surface = 0;
        if (scoped) {
            int off = payload.length - Integer.BYTES;
            surface = ((payload[off] & 0xff) << 24)
                    | ((payload[off + 1] & 0xff) << 16)
                    | ((payload[off + 2] & 0xff) << 8)
                    | (payload[off + 3] & 0xff);
        }
        Surface owner = surface(surface);
        float density = owner.density;
        String text = Protocol.readString(in);
        Text.Style style = new Text.Style(in, density);
        int maxLines = in.readInt();
        int spanCount = in.readInt();
        List<Text.Span> spans = spanCount == 0 ? Collections.emptyList() : new ArrayList<>(spanCount);
        for (int i = 0; i < spanCount; i++) spans.add(new Text.Span(in, density));
        int attachCount = in.readInt();
        List<Text.Attachment> attachments = attachCount == 0 ? Collections.emptyList() : new ArrayList<>(attachCount);
        for (int i = 0; i < attachCount; i++) attachments.add(new Text.Attachment(in, density));
        int ellipsize = in.readUnsignedByte();
        Text.Shadow shadow = new Text.Shadow(in, density);
        style.readDecoration(in, density);
        for (int i = 0; i < spanCount; i++) spans.get(i).style.readDecoration(in, density);
        int suffix = scoped ? Integer.BYTES : 0;
        // Each span's hidden/link flags follow the decorations, so a runtime that predates them reads the rest unchanged.
        for (int i = 0; i < spanCount; i++) {
            if (in.available() > suffix) {
                int flags = in.readUnsignedByte();
                spans.get(i).hidden = Protocol.flag(flags, 0);
                spans.get(i).link = Protocol.flag(flags, 1);
            }
        }
        // A first-line indent in points, where lines break, and writing mode come last, only when set.
        float indent = in.available() >= suffix + Float.BYTES ? in.readFloat() * density : 0;
        int lineBreak = in.available() > suffix ? in.readUnsignedByte() : 0;
        int writingMode = in.available() > suffix ? in.readUnsignedByte() : Protocol.WRITING_MODE_HORIZONTAL;
        if (in.available() != suffix) throw new IOException("invalid text prepare surface");
        Prepared prepared = new Prepared(new Text.Prepared(text, style, maxLines, ellipsize, shadow, spans, attachments, indent, lineBreak, writingMode), density, !scoped);
        return () -> owner.prepared.put(id, prepared);
    }

    /** PREPARE has a variable body. The base style's spare flag identifies its optional suffix. */
    private static boolean hasPrepareSurface(DataInputStream in) throws IOException {
        in.mark(in.available());
        skip(in, in.readInt()); // text
        skip(in, in.readInt()); // font family
        skip(in, in.readInt()); // language
        skip(in, Float.BYTES * 3 + Short.BYTES + Integer.BYTES + 1); // size, weight, color, height, spacing, align
        boolean scoped = (in.readUnsignedByte() & Protocol.TEXT_PREPARE_SURFACE) != 0;
        in.reset();
        return scoped;
    }

    /** The fixed-size operations have either their legacy body or that body followed by a surface ID. */
    private static int trailingSurface(DataInputStream in, int bodySize) throws IOException {
        int length = in.available();
        if (length <= bodySize) return 0;
        if (length != bodySize + Integer.BYTES) throw new IOException("invalid text request surface");
        in.mark(length);
        skip(in, bodySize);
        int surface = in.readInt();
        in.reset();
        return surface;
    }

    private static DataInputStream input(byte[] payload) {
        return new DataInputStream(new ByteArrayInputStream(payload));
    }

    private static void skip(DataInputStream in, int count) throws IOException {
        if (count < 0 || in.skipBytes(count) != count) throw new EOFException();
    }

    private Surface surface(int id) throws IOException {
        Surface owner = surfaces.get(id);
        if (owner == null) throw new IOException("unknown text surface " + Integer.toUnsignedString(id));
        return owner;
    }

    private static final class Prepared {
        final Text.Prepared value;
        final float density;
        final boolean legacy;

        Prepared(Text.Prepared value, float density, boolean legacy) {
            this.value = value;
            this.density = density;
            this.legacy = legacy;
        }
    }

    static final class Layout {
        final StaticLayout value;
        final VerticalText.Layout vertical;
        final float density;
        final int clip;
        final Text.Shadow shadow;
        final int[] linkRanges;
        final boolean legacy;
        boolean shown; // under its Surface's lock

        Layout(StaticLayout value, Prepared text) {
            this.value = value;
            this.vertical = null;
            density = text.density;
            clip = text.value.clipLines();
            shadow = text.value.shadow();
            linkRanges = text.value.linkRanges();
            legacy = text.legacy;
        }

        Layout(VerticalText.Layout vertical, Prepared text) {
            this.value = null;
            this.vertical = vertical;
            density = text.density;
            clip = text.value.clipLines();
            shadow = text.value.shadow();
            linkRanges = text.value.linkRanges();
            legacy = text.legacy;
        }
    }

    private static final class Surface {
        volatile float density;
        final SparseArray<Prepared> prepared = new SparseArray<>(); // reader thread
        private final HashMap<Integer, Layout> layouts = new HashMap<>();

        Surface(float density) {
            this.density = density;
        }

        Prepared text(int id) throws IOException {
            Prepared text = prepared.get(id);
            if (text == null) throw new IOException("unknown prepared text " + id);
            return text;
        }

        synchronized void addLayout(int id, Layout layout) {
            layouts.put(id, layout);
        }

        synchronized Layout layout(int id) throws IOException {
            Layout layout = layouts.get(id);
            if (layout == null) throw new IOException("unknown text layout " + id);
            return layout;
        }

        synchronized Layout show(int id, boolean legacyOnly) {
            Layout layout = layouts.get(id);
            if (layout == null || legacyOnly && !layout.legacy) return null;
            layout.shown = true;
            return layout;
        }

        synchronized boolean hide(int id, boolean legacyOnly) {
            Layout layout = layouts.get(id);
            if (layout == null || !layout.shown || legacyOnly && !layout.legacy) return false;
            layouts.remove(id);
            return true;
        }

        synchronized void release(int id) {
            Layout layout = layouts.get(id);
            if (layout != null && !layout.shown) layouts.remove(id);
        }
    }
}
