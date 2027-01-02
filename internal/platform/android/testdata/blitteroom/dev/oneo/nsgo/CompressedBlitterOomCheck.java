package dev.oneo.nsgo;

import android.graphics.Bitmap;
import android.opengl.GLES30;
import android.os.Handler;

/**
 * Verifies CompressedCanvasBlitter checks GL_OUT_OF_MEMORY after allocating its framebuffer
 * texture and vertex buffer (before attaching or drawing) and after reading back, leaks no
 * texture on OOM, and recovers once memory returns (#5506).
 */
public final class CompressedBlitterOomCheck {
    private static void check(boolean cond, String msg) {
        if (!cond) throw new AssertionError(msg);
    }

    private static void resetFlags() {
        GLES30.failBufferData = false;
        GLES30.failTexAlloc = false;
        GLES30.failReadPixels = false;
        GLES30.failLinkProgram = false;
        GLES30.attachedNoStorage = false;
        GLES30.glGetError();
    }

    public static void main(String[] args) {
        Handler.runImmediately = true;
        CompressedCanvasBlitter.Texture tex = new CompressedCanvasBlitter.Texture(
                77, 16, 16, GpuView.FORMAT_ETC2_RGBA8_UNORM, false, true, 128);
        float[] verts = new float[3 * 8];

        // 1. Pipeline init OOM must not permanently latch initFailed; retries once memory returns.
        resetFlags();
        GLES30.failLinkProgram = true;
        int drawsBefore = GLES30.drawArraysCount;
        check(CompressedCanvasBlitter.renderPass(tex, verts, 3, 16, 16, false) == null,
                "pipeline OOM returned a bitmap");
        check(GLES30.drawArraysCount == drawsBefore, "pipeline OOM drew");
        check(GLES30.livePrograms.isEmpty(), "pipeline OOM leaked program: " + GLES30.livePrograms);

        resetFlags();
        Bitmap ok = CompressedCanvasBlitter.renderPass(tex, verts, 3, 16, 16, false);
        check(ok != null, "blitter did not recover after pipeline init OOM");
        check(GLES30.drawArraysCount == drawsBefore + 1, "blitter recovery did not draw");
        check(GLES30.liveTextures.isEmpty(), "blitter leaked colorTex: " + GLES30.liveTextures);

        // 2. Framebuffer texture OOM: no attach, no draw, no bitmap, no leak.
        resetFlags();
        GLES30.failTexAlloc = true;
        drawsBefore = GLES30.drawArraysCount;
        check(CompressedCanvasBlitter.renderPass(tex, verts, 3, 16, 16, false) == null,
                "framebuffer texture OOM returned a bitmap");
        check(GLES30.drawArraysCount == drawsBefore, "framebuffer texture OOM drew");
        check(!GLES30.attachedNoStorage, "framebuffer texture without storage was attached to FBO");
        check(GLES30.liveTextures.isEmpty(), "framebuffer texture OOM leaked colorTex: " + GLES30.liveTextures);

        // 3. Vertex buffer OOM: no attach, no draw, no bitmap, no leak.
        resetFlags();
        GLES30.failBufferData = true;
        drawsBefore = GLES30.drawArraysCount;
        check(CompressedCanvasBlitter.renderPass(tex, verts, 3, 16, 16, false) == null,
                "vertex buffer OOM returned a bitmap");
        check(GLES30.drawArraysCount == drawsBefore, "vertex buffer OOM drew");
        check(!GLES30.attachedNoStorage, "vertex buffer OOM attached unallocated texture");
        check(GLES30.liveTextures.isEmpty(), "vertex buffer OOM leaked colorTex: " + GLES30.liveTextures);

        // 4. Draw/readback OOM: draws once, returns null, deletes colorTex.
        resetFlags();
        GLES30.failReadPixels = true;
        drawsBefore = GLES30.drawArraysCount;
        check(CompressedCanvasBlitter.renderPass(tex, verts, 3, 16, 16, false) == null,
                "readback OOM returned a bitmap");
        check(GLES30.drawArraysCount == drawsBefore + 1, "readback OOM expected 1 draw");
        check(GLES30.liveTextures.isEmpty(), "readback OOM leaked colorTex: " + GLES30.liveTextures);

        // 5. Recovery once memory returns.
        resetFlags();
        drawsBefore = GLES30.drawArraysCount;
        check(CompressedCanvasBlitter.renderPass(tex, verts, 3, 16, 16, false) != null,
                "blitter did not recover after OOM");
        check(GLES30.drawArraysCount == drawsBefore + 1, "blitter did not draw after recovery");
        check(GLES30.liveTextures.isEmpty(), "blitter leaked colorTex after recovery");

        // 6. Compressed upload OOM: deletes texture, returns null, and succeeds once memory returns.
        byte[] env = new byte[14 + 16];
        env[0] = 'N'; env[1] = 'S'; env[2] = 'G'; env[3] = 'C';
        env[4] = (byte) GpuView.FORMAT_ETC2_RGBA8_UNORM;
        env[5] = 1; // premultiplied
        env[9] = 4; // width = 4
        env[13] = 4; // height = 4
        resetFlags();
        GLES30.failTexAlloc = true;
        check(CompressedCanvasBlitter.upload(env) == null, "upload OOM returned a texture");
        check(GLES30.liveTextures.isEmpty(), "upload OOM leaked texture: " + GLES30.liveTextures);

        resetFlags();
        CompressedCanvasBlitter.Texture uploaded = CompressedCanvasBlitter.upload(env);
        check(uploaded != null && uploaded.glId != 0, "upload did not recover after OOM");
        uploaded.release();
        check(GLES30.liveTextures.isEmpty(), "uploaded texture not released: " + GLES30.liveTextures);

        System.out.println("CompressedBlitterOomCheck OK");
    }
}
