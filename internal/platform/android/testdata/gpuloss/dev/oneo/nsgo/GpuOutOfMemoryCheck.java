package dev.oneo.nsgo;

import android.content.Context;
import android.graphics.Bitmap;
import android.graphics.SurfaceTexture;
import android.opengl.EGL14;
import android.opengl.GLES30;
import android.os.Handler;
import java.io.ByteArrayInputStream;
import java.io.ByteArrayOutputStream;
import java.io.DataInputStream;
import java.io.DataOutputStream;
import java.io.IOException;
import java.nio.ByteBuffer;
import java.util.ArrayList;
import java.util.List;

/**
 * Verifies OpenGL ES out-of-memory detection and recovery in GpuView and ShaderNode (#5506):
 * - GpuView stops drawing once any allocation or pass hits GL_OUT_OF_MEMORY, fails pending
 *   readbacks, reports ERR_OUT_OF_MEMORY once, releases retained GL objects, emits
 *   EVENT_DEVICE_LOST(LOST_OUT_OF_MEMORY) once, answers frameDone tokens immediately, and
 *   refuses subsequent frames on the same generation without drawing or repeating errors.
 * - ShaderNode checks GL_OUT_OF_MEMORY after uniform buffer and texture allocations and before
 *   drawing, leaves the surface transparent without drawing, reports OnError once per
 *   starvation episode, deletes its textures, and resumes drawing cleanly once memory returns.
 */
public final class GpuOutOfMemoryCheck {
    private static final class GpuEvent {
        final int kind;
        final int generation;
        final int codeOrReason;
        final long readbackId;
        final String message;

        GpuEvent(byte[] payload) throws IOException {
            DataInputStream in = new DataInputStream(new ByteArrayInputStream(payload));
            in.readInt(); // surfaceId
            in.readInt(); // viewId
            kind = in.readUnsignedByte();
            generation = in.readInt();
            switch (kind) {
                case GpuView.EVENT_ERROR:
                case GpuView.EVENT_DEVICE_LOST:
                    codeOrReason = in.readUnsignedByte();
                    readbackId = 0;
                    message = Protocol.readString(in);
                    break;
                case GpuView.EVENT_READBACK:
                    codeOrReason = 0;
                    readbackId = in.readLong();
                    message = Protocol.readString(in);
                    break;
                default:
                    codeOrReason = 0;
                    readbackId = 0;
                    message = "";
                    break;
            }
        }

        @Override
        public String toString() {
            return "GpuEvent{kind=" + kind + ", gen=" + generation + ", code=" + codeOrReason
                    + ", readback=" + readbackId + ", msg=" + message + "}";
        }
    }

    private static void check(boolean cond, String msg) {
        if (!cond) throw new AssertionError(msg);
    }

    private static void writeCreatePipeline(DataOutputStream out, long id) throws IOException {
        out.writeByte(GpuView.OP_CREATE_PIPELINE);
        out.writeLong(id);
        Protocol.writeString(out, "#version 300 es\nvoid main() {}");
        Protocol.writeString(out, "#version 300 es\nvoid main() {}");
        out.writeInt(0); // uniformBlocks
        out.writeInt(0); // samplerPairs
        out.writeInt(0); // vertexBuffers
        out.writeByte(GpuView.TOPO_TRIANGLE_LIST);
        out.writeByte(GpuView.FRONT_CCW);
        out.writeByte(GpuView.CULL_NONE);
        out.writeByte(0); // depth flags
        out.writeInt(1); // targetCount
        out.writeByte(GpuView.FORMAT_RGBA8_UNORM);
        out.writeByte(0xf); // writeMask
        out.writeByte(0); // no blend
        out.writeInt(1); // sampleWord
    }

    private static void writeCreateBuffer(DataOutputStream out, long id, long size) throws IOException {
        out.writeByte(GpuView.OP_CREATE_BUFFER);
        out.writeLong(id);
        out.writeLong(size);
        out.writeInt(GpuView.BUF_UNIFORM);
        out.writeInt(0); // no initial data
    }

    private static void writeCreateTexture(DataOutputStream out, long id, int samples) throws IOException {
        out.writeByte(GpuView.OP_CREATE_TEXTURE);
        out.writeLong(id);
        out.writeByte(GpuView.DIM_2D);
        out.writeInt(8); // width
        out.writeInt(8); // height
        out.writeInt(1); // layers
        out.writeInt(1); // mipLevels
        out.writeInt(samples);
        out.writeByte(GpuView.FORMAT_RGBA8_UNORM);
        out.writeInt(0); // usage
    }

    private static void writeWriteTexture(DataOutputStream out, long id) throws IOException {
        out.writeByte(GpuView.OP_WRITE_TEXTURE);
        out.writeLong(id);
        out.writeInt(0); // mipLevel
        out.writeInt(0); // arrayLayer
        out.writeInt(0); // originX
        out.writeInt(0); // originY
        out.writeLong(0); // dataOffset
        out.writeInt(32); // bytesPerRow
        out.writeInt(8); // rowsPerImage
        byte[] data = new byte[8 * 32];
        out.writeInt(data.length);
        out.write(data);
    }

    private static void writeReadSurface(DataOutputStream out, long readbackId) throws IOException {
        out.writeByte(GpuView.OP_READ_TEXTURE);
        out.writeLong(0); // texture id (surface)
        out.writeLong(readbackId);
        out.writeByte(1); // readSurface
        out.writeInt(0); // mipLevel
        out.writeInt(0); // arrayLayer
        out.writeInt(0); // rx
        out.writeInt(0); // ry
        out.writeInt(4); // rw
        out.writeInt(4); // rh
    }

    private static void writeDrawPass(DataOutputStream out, long pipeId) throws IOException {
        out.writeInt(1); // colorCount
        out.writeLong(0); // surface color
        out.writeLong(0); // resolve target
        out.writeInt(0); // mip
        out.writeInt(0); // layer
        out.writeByte(GpuView.LOAD_CLEAR);
        out.writeByte(GpuView.STORE_STORE);
        out.writeInt(0); // clearColor
        out.writeByte(0); // no depth
        out.writeInt(2); // cmdCount
        out.writeByte(GpuView.CMD_SET_PIPELINE);
        out.writeLong(pipeId);
        out.writeByte(GpuView.CMD_DRAW);
        out.writeInt(3); // vertexCount
        out.writeInt(0); // firstVertex
    }

    private static byte[] encodeGpuFrame(int viewId, int gen, long doneToken, boolean present,
            int opCount, OpWriter ops, boolean withPass) throws IOException {
        ByteArrayOutputStream bytes = new ByteArrayOutputStream(256);
        DataOutputStream out = new DataOutputStream(bytes);
        out.writeInt(1); // surfaceId
        out.writeInt(viewId);
        out.writeInt(gen);
        out.writeByte((present ? 1 : 0) | (doneToken != 0 ? 2 : 0));
        if (doneToken != 0) out.writeLong(doneToken);
        out.writeInt(opCount);
        if (ops != null) ops.write(out);
        out.writeInt(0); // copyCount
        out.writeInt(withPass ? 1 : 0);
        if (withPass) writeDrawPass(out, 1);
        return bytes.toByteArray();
    }

    private interface OpWriter {
        void write(DataOutputStream out) throws IOException;
    }

    private static void resetGlFlags() {
        GLES30.failBufferData = false;
        GLES30.failTexAlloc = false;
        GLES30.failTexUpload = false;
        GLES30.failReadPixels = false;
        GLES30.failLinkProgram = false;
        GLES30.failNextDraw = false;
        GLES30.attachedNoStorage = false;
        GLES30.glGetError();
    }

    private static void testGpuViewOutOfMemory(Context ctx) throws Exception {
        String[] cases = {"buffer", "texture", "multisampled texture", "write texture", "pipeline", "pass"};
        int nextViewId = 300;
        for (String name : cases) {
            resetGlFlags();
            int viewId = nextViewId++;
            List<GpuEvent> events = new ArrayList<>();
            List<Long> doneTokens = new ArrayList<>();
            GpuView view = new GpuView(ctx, 1, viewId, payload -> {
                try { events.add(new GpuEvent(payload)); } catch (IOException e) { throw new RuntimeException(e); }
            }, done -> doneTokens.add(ByteBuffer.wrap(done).getLong()));
            SurfaceTexture st = new SurfaceTexture();
            view.onSurfaceTextureAvailable(st, 64, 64);
            Handler.drain();

            check(events.size() == 1 && events.get(0).kind == GpuView.EVENT_DEVICE_READY,
                    name + ": initial events=" + events);
            int gen = events.get(0).generation;

            // Baseline frame with memory: create pipeline + texture and draw once.
            int drawsBefore = GLES30.drawArraysCount;
            int swapsBefore = EGL14.swapSuccessCount;
            byte[] setup = encodeGpuFrame(viewId, gen, 1, true, 2, out -> {
                writeCreatePipeline(out, 1);
                writeCreateTexture(out, 10, 1);
            }, true);
            check(GpuView.dispatch(1, viewId, setup, true), name + ": dispatch baseline");
            Handler.drain();
            GLES30.signalFences(1);
            Handler.runDelayed();
            check(GLES30.drawArraysCount == drawsBefore + 1, name + ": baseline draws");
            check(EGL14.swapSuccessCount == swapsBefore + 1, name + ": baseline swap");
            check(doneTokens.equals(List.of(1L)), name + ": baseline doneTokens=" + doneTokens);

            events.clear();
            doneTokens.clear();
            drawsBefore = GLES30.drawArraysCount;
            swapsBefore = EGL14.swapSuccessCount;

            // Inject OOM for this case and submit a frame with a failing op/pass + readback + draw + present.
            byte[] failing;
            int expectedDraws;
            switch (name) {
                case "buffer":
                    GLES30.failBufferData = true;
                    expectedDraws = 0;
                    failing = encodeGpuFrame(viewId, gen, 2, true, 2, out -> {
                        writeCreateBuffer(out, 2, 64);
                        writeReadSurface(out, 7);
                    }, true);
                    break;
                case "texture":
                    GLES30.failTexAlloc = true;
                    expectedDraws = 0;
                    failing = encodeGpuFrame(viewId, gen, 2, true, 2, out -> {
                        writeCreateTexture(out, 2, 1);
                        writeReadSurface(out, 7);
                    }, true);
                    break;
                case "multisampled texture":
                    GLES30.failTexAlloc = true;
                    expectedDraws = 0;
                    failing = encodeGpuFrame(viewId, gen, 2, true, 2, out -> {
                        writeCreateTexture(out, 2, 4);
                        writeReadSurface(out, 7);
                    }, true);
                    break;
                case "write texture":
                    GLES30.failTexUpload = true;
                    expectedDraws = 0;
                    failing = encodeGpuFrame(viewId, gen, 2, true, 2, out -> {
                        writeWriteTexture(out, 10);
                        writeReadSurface(out, 7);
                    }, true);
                    break;
                case "pipeline":
                    GLES30.failLinkProgram = true;
                    expectedDraws = 0;
                    failing = encodeGpuFrame(viewId, gen, 2, true, 2, out -> {
                        writeCreatePipeline(out, 2);
                        writeReadSurface(out, 7);
                    }, true);
                    break;
                default: // "pass"
                    GLES30.failNextDraw = true;
                    expectedDraws = 1;
                    failing = encodeGpuFrame(viewId, gen, 2, true, 1, out -> writeReadSurface(out, 7), true);
                    break;
            }
            check(GpuView.dispatch(1, viewId, failing, true), name + ": dispatch failing frame");
            Handler.drain();

            check(GLES30.drawArraysCount == drawsBefore + expectedDraws,
                    name + ": draws=" + (GLES30.drawArraysCount - drawsBefore) + ", want " + expectedDraws);
            check(EGL14.swapSuccessCount == swapsBefore,
                    name + ": swapped after OOM (" + (EGL14.swapSuccessCount - swapsBefore) + ")");
            check(doneTokens.equals(List.of(2L)), name + ": OOM frame doneToken not answered immediately: " + doneTokens);
            check(GLES30.liveSyncs() == 0, name + ": OOM frame leaked fence syncs: " + GLES30.liveSyncs());
            check(GLES30.liveBuffers.isEmpty() && GLES30.liveTextures.isEmpty() && GLES30.livePrograms.isEmpty(),
                    name + ": leaked GL objects after OOM: buffers=" + GLES30.liveBuffers
                            + " textures=" + GLES30.liveTextures + " programs=" + GLES30.livePrograms);

            int oomErrors = 0, failedReadbacks = 0, oomLosses = 0;
            for (GpuEvent ev : events) {
                if (ev.kind == GpuView.EVENT_ERROR && ev.codeOrReason == GpuView.ERR_OUT_OF_MEMORY) oomErrors++;
                if (ev.kind == GpuView.EVENT_READBACK && ev.readbackId == 7 && !ev.message.isEmpty()) failedReadbacks++;
                if (ev.kind == GpuView.EVENT_DEVICE_LOST && ev.codeOrReason == GpuView.LOST_OUT_OF_MEMORY) oomLosses++;
            }
            check(oomErrors == 1 && failedReadbacks == 1 && oomLosses == 1,
                    name + ": events=" + events + ", want 1 ERR_OUT_OF_MEMORY, 1 failed readback 7, 1 LOST_OUT_OF_MEMORY");

            // Even after memory is available again, a later frame on the same generation draws nothing,
            // fails its readback, does not repeat ERR_OUT_OF_MEMORY or LOST_OUT_OF_MEMORY, and answers doneToken.
            resetGlFlags();
            events.clear();
            doneTokens.clear();
            drawsBefore = GLES30.drawArraysCount;
            swapsBefore = EGL14.swapSuccessCount;
            byte[] later = encodeGpuFrame(viewId, gen, 3, true, 1, out -> writeReadSurface(out, 8), true);
            check(GpuView.dispatch(1, viewId, later, true), name + ": dispatch later frame");
            Handler.drain();
            check(GLES30.drawArraysCount == drawsBefore, name + ": later frame drew after OOM");
            check(EGL14.swapSuccessCount == swapsBefore, name + ": later frame swapped after OOM");
            check(doneTokens.equals(List.of(3L)), name + ": later frame doneToken=" + doneTokens);
            check(events.size() == 1 && events.get(0).kind == GpuView.EVENT_READBACK
                    && events.get(0).readbackId == 8 && !events.get(0).message.isEmpty(),
                    name + ": later frame events=" + events + ", want only failed readback 8");

            view.destroy();
            Handler.drain();
        }
    }

    private static byte[] encodeShaderSet(int progId, int role, int imageCount, int imageKind,
            String key, int pxW, int pxH) throws IOException {
        ByteArrayOutputStream bytes = new ByteArrayOutputStream(128);
        DataOutputStream out = new DataOutputStream(bytes);
        out.writeInt(progId);
        out.writeByte(role);
        out.writeByte(role == ShaderNode.EFFECT ? 1 : 0); // reads
        out.writeByte(0); // flags
        out.writeDouble(0.0); // margin
        out.writeDouble(1.0); // renderScale
        out.writeByte(1); // hasProgram
        Protocol.writeString(out, "void main() {}");
        out.writeInt(0); // offset count
        out.writeInt(16); // uniform block size
        out.writeInt(imageCount);
        out.writeInt(0); // lanes count
        out.writeInt(0); // bound nodes count
        if (imageKind == 0) { // key
            out.writeInt(1);
            out.writeByte(0); // IMAGE_KEY
            Protocol.writeString(out, key);
        } else if (imageKind == 1) { // pixels
            out.writeInt(1);
            out.writeByte(1); // IMAGE_PIXELS
            out.writeInt(pxW);
            out.writeInt(pxH);
            out.writeByte(1); // fresh bytes
            out.write(new byte[pxW * pxH * 4]);
        } else {
            out.writeInt(0);
        }
        return bytes.toByteArray();
    }

    private static void testShaderNodeOutOfMemory(Context ctx) throws Exception {
        // 1. Uniform buffer allocation fails in link(p).
        resetGlFlags();
        CanvasImages<CanvasNode.Picture> images = new CanvasImages<>();
        ShaderNode node = new ShaderNode(ctx, images);
        List<String> errors = new ArrayList<>();
        node.errorReporter = errors::add;
        SurfaceTexture st = new SurfaceTexture();
        GLES30.failBufferData = true;
        int drawsBefore = GLES30.drawArraysCount;
        int swapsBefore = EGL14.swapSuccessCount;
        int clearsBefore = GLES30.clearCount;
        node.set(new DataInputStream(new ByteArrayInputStream(encodeShaderSet(100, ShaderNode.FILL, 0, -1, null, 0, 0))));
        node.onSurfaceTextureAvailable(st, 32, 32);
        Handler.drain();

        check(GLES30.drawArraysCount == drawsBefore, "shader UBO OOM drew");
        check(GLES30.clearCount > clearsBefore && GLES30.lastClearA == 0f, "shader UBO OOM did not clear transparent");
        check(EGL14.swapSuccessCount == swapsBefore + 1, "shader UBO OOM did not swap transparent frame");
        check(errors.size() == 1 && errors.get(0).contains("out of memory"), "shader UBO OOM errors=" + errors);

        // Second draw while still OOM must not duplicate OnError.
        node.draw();
        Handler.drain();
        check(GLES30.drawArraysCount == drawsBefore, "second shader UBO OOM drew");
        check(errors.size() == 1, "shader UBO OOM duplicated OnError: " + errors);

        // Once memory returns, linking retries and drawing succeeds.
        GLES30.failBufferData = false;
        node.draw();
        Handler.drain();
        check(GLES30.drawArraysCount == drawsBefore + 1, "shader did not recover after UBO OOM");
        node.onSurfaceTextureDestroyed(st);
        Handler.drain();

        // 2. Pixel texture allocation fails in pixelTexture().
        resetGlFlags();
        errors.clear();
        ShaderNode pxNode = new ShaderNode(ctx, images);
        pxNode.errorReporter = errors::add;
        SurfaceTexture pxSt = new SurfaceTexture();
        pxNode.set(new DataInputStream(new ByteArrayInputStream(encodeShaderSet(101, ShaderNode.FILL, 1, 1, null, 4, 4))));
        GLES30.failTexAlloc = true;
        drawsBefore = GLES30.drawArraysCount;
        swapsBefore = EGL14.swapSuccessCount;
        pxNode.onSurfaceTextureAvailable(pxSt, 32, 32);
        Handler.drain();

        check(GLES30.drawArraysCount == drawsBefore, "shader pixel texture OOM drew");
        check(EGL14.swapSuccessCount == swapsBefore + 1, "shader pixel texture OOM did not swap");
        check(errors.size() == 1, "shader pixel texture OOM errors=" + errors);
        check(GLES30.liveTextures.isEmpty(), "shader pixel texture OOM leaked textures: " + GLES30.liveTextures);

        GLES30.failTexAlloc = false;
        pxNode.draw();
        Handler.drain();
        check(GLES30.drawArraysCount == drawsBefore + 1, "shader pixel texture did not recover");
        pxNode.onSurfaceTextureDestroyed(pxSt);
        Handler.drain();

        // 3. Bitmap image texture allocation fails in texture().
        resetGlFlags();
        errors.clear();
        CanvasNode.Picture pic = new CanvasNode.Picture();
        pic.bitmap = Bitmap.createBitmap(4, 4, Bitmap.Config.ARGB_8888);
        images.put("hero", pic);
        ShaderNode imgNode = new ShaderNode(ctx, images);
        imgNode.errorReporter = errors::add;
        SurfaceTexture imgSt = new SurfaceTexture();
        imgNode.set(new DataInputStream(new ByteArrayInputStream(encodeShaderSet(102, ShaderNode.FILL, 1, 0, "hero", 0, 0))));
        GLES30.failTexAlloc = true;
        drawsBefore = GLES30.drawArraysCount;
        imgNode.onSurfaceTextureAvailable(imgSt, 32, 32);
        Handler.drain();

        check(GLES30.drawArraysCount == drawsBefore, "shader bitmap texture OOM drew");
        check(errors.size() == 1, "shader bitmap texture OOM errors=" + errors);
        check(GLES30.liveTextures.isEmpty(), "shader bitmap texture OOM leaked textures: " + GLES30.liveTextures);

        GLES30.failTexAlloc = false;
        imgNode.draw();
        Handler.drain();
        check(GLES30.drawArraysCount == drawsBefore + 1, "shader bitmap texture did not recover");
        imgNode.onSurfaceTextureDestroyed(imgSt);
        Handler.drain();

        // 4. Captured picture OOM in ShaderEffect role.
        resetGlFlags();
        errors.clear();
        ShaderNode fxNode = new ShaderNode(ctx, images);
        fxNode.errorReporter = errors::add;
        int[] shownCount = {0};
        fxNode.pictureShown = () -> shownCount[0]++;
        SurfaceTexture fxSt = new SurfaceTexture();
        fxNode.set(new DataInputStream(new ByteArrayInputStream(encodeShaderSet(103, ShaderNode.EFFECT, 1, -1, null, 0, 0))));
        ShaderPicture sp = new ShaderPicture();
        sp.width = 16;
        sp.height = 16;
        sp.texture = 0;
        sp.outOfMemory = true;
        fxNode.inputs(new ShaderPicture[] {sp, null, null, null}, 1);
        drawsBefore = GLES30.drawArraysCount;
        fxNode.onSurfaceTextureAvailable(fxSt, 16, 16);
        Handler.drain();

        check(GLES30.drawArraysCount == drawsBefore, "shader effect picture OOM drew");
        check(errors.size() == 1, "shader effect picture OOM errors=" + errors);
        check(shownCount[0] == 0 && !fxNode.effectReady(), "shader effect picture OOM marked effectReady");

        sp.outOfMemory = false;
        sp.texture = 99;
        fxNode.draw();
        Handler.drain();
        check(GLES30.drawArraysCount == drawsBefore + 1, "shader effect did not recover after picture OOM");
        check(shownCount[0] == 1 && fxNode.effectReady(), "shader effect did not call pictureShown after recovery");
        fxNode.onSurfaceTextureDestroyed(fxSt);
        Handler.drain();
    }

    public static void main(String[] args) throws Exception {
        Context ctx = new Context();
        testGpuViewOutOfMemory(ctx);
        testShaderNodeOutOfMemory(ctx);
        System.out.println("GpuOutOfMemoryCheck OK");
    }
}
