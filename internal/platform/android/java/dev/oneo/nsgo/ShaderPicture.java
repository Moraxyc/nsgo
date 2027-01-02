package dev.oneo.nsgo;

import android.annotation.TargetApi;
import android.graphics.Canvas;
import android.graphics.HardwareRenderer;
import android.graphics.RecordingCanvas;
import android.graphics.RenderNode;
import android.graphics.SurfaceTexture;
import android.opengl.GLES30;
import android.os.Handler;
import android.os.Looper;
import android.util.Log;
import android.view.Surface;
import java.util.ArrayList;
import java.util.List;
import java.util.function.Consumer;

/** A native display list rendered into a shader texture without reading pixels back to the CPU. */
@TargetApi(29)
final class ShaderPicture {
    private static final Handler ui = new Handler(Looper.getMainLooper());
    private static final String COPY = "#version 300 es\n"
            + "#extension GL_OES_EGL_image_external_essl3 : require\n"
            + "precision highp float;\n"
            + "uniform samplerExternalOES picture;\n"
            + "uniform mat4 transform;\n"
            + "uniform vec2 offset;\n"
            + "uniform vec2 size;\n"
            + "out vec4 color;\n"
            + "void main() {\n"
            + "    vec2 uv = (offset + gl_FragCoord.xy) / size;\n"
            + "    vec2 tex = (transform * vec4(uv.x, 1.0 - uv.y, 0.0, 1.0)).xy;\n"
            + "    color = texture(picture, tex);\n"
            + "}\n";

    // The shader thread owns the copy program and each picture's textures.
    private static int copyProgram = -1, transformUniform, offsetUniform, sizeUniform, vao;

    /** Resets cached static GL handles when ShaderNode recreates its shared EGL context (GL thread only). */
    static void resetGL() {
        copyProgram = -1;
        transformUniform = 0;
        offsetUniform = 0;
        sizeUniform = 0;
        vao = 0;
    }

    /** A sub-rectangle of a shared ShaderPicture blitted into target's texture on the GL thread. */
    static final class Slice {
        final ShaderPicture target;
        final int offsetX, offsetY;
        final Runnable updated;

        Slice(ShaderPicture target, int offsetX, int offsetY, Runnable updated) {
            this.target = target;
            this.offsetX = offsetX;
            this.offsetY = offsetY;
            this.updated = updated;
        }
    }

    private int framebuffer;
    private int textureGeneration;
    private boolean attached;
    private final float[] transform = new float[16];
    int texture;
    volatile boolean outOfMemory;

    final int width, height;
    private final RenderNode node;
    private final HardwareRenderer renderer;
    private final SurfaceTexture buffer;
    private final Surface surface;
    private final Runnable updated;
    private List<Slice> activeSlices;
    private ArrayList<Runnable> retryWaiters;
    private boolean pending;
    private volatile boolean closed;

    private ShaderPicture(int width, int height) {
        this.width = width;
        this.height = height;
        this.updated = null;
        this.node = null;
        this.renderer = null;
        this.buffer = null;
        this.surface = null;
    }

    /** Allocates a lightweight GL texture/FBO target populated by a shared recorder's takeShared slices. */
    static ShaderPicture target(int width, int height) {
        return new ShaderPicture(width, height);
    }

    ShaderPicture(int width, int height, Runnable updated) {
        this.width = width;
        this.height = height;
        this.updated = updated;
        node = new RenderNode("nsgo-shader-picture");
        buffer = new SurfaceTexture(false);
        buffer.setDefaultBufferSize(width, height);
        surface = new Surface(buffer);
        HardwareRenderer next = null;
        try {
            next = new HardwareRenderer();
            next.setOpaque(false);
            next.setSurface(surface);
            next.setContentRoot(node);
            node.setPosition(0, 0, width, height);
            Handler gl = ShaderNode.threadHandler();
            gl.post(this::attach);
            buffer.setOnFrameAvailableListener(this::copy, gl);
        } catch (RuntimeException e) {
            if (next != null) next.destroy();
            surface.release();
            buffer.release();
            throw e;
        }
        renderer = next;
    }

    boolean isTargetOnly() {
        return renderer == null;
    }

    boolean isPending() {
        return pending;
    }

    boolean isClosed() {
        return closed;
    }

    /** Runs r on the UI thread once the current in-flight capture finishes. */
    void whenIdle(Runnable r) {
        if (closed || r == null) return;
        if (!pending) {
            r.run();
            return;
        }
        if (retryWaiters == null) retryWaiters = new ArrayList<>();
        retryWaiters.add(r);
    }

    /** Records at most one outstanding capture. The caller can retry when updated runs. */
    boolean take(Consumer<Canvas> draw) {
        return record(draw, null);
    }

    /** Records one shared capture whose GL callback blits each slice's sub-rectangle into its target texture. */
    boolean takeShared(Consumer<Canvas> draw, List<Slice> slices) {
        if (slices == null || slices.isEmpty()) return false;
        return record(draw, new ArrayList<>(slices));
    }

    private boolean record(Consumer<Canvas> draw, List<Slice> slices) {
        if (renderer == null || pending || closed) return false;
        RecordingCanvas canvas = node.beginRecording(width, height);
        try {
            draw.accept(canvas);
        } finally {
            node.endRecording();
        }
        synchronized (this) {
            activeSlices = slices;
        }
        int result = renderer.createRenderRequest().setWaitForPresent(false).syncAndDraw();
        pending = (result & (HardwareRenderer.SYNC_LOST_SURFACE_REWARD_IF_FOUND
                | HardwareRenderer.SYNC_CONTEXT_IS_STOPPED | HardwareRenderer.SYNC_FRAME_DROPPED)) == 0;
        if (!pending) {
            synchronized (this) {
                activeSlices = null;
            }
        }
        return pending;
    }

    private void attach() {
        if (closed || !ShaderNode.pictureContext()) return;
        int[] names = new int[1];
        GLES30.glGenTextures(1, names, 0);
        try {
            buffer.attachToGLContext(names[0]);
            attached = true;
        } catch (RuntimeException e) {
            GLES30.glDeleteTextures(1, names, 0);
            Log.w("nsgo", "shader picture surface", e);
        }
    }

    private void copy(SurfaceTexture source) {
        if (closed) return;
        final List<Slice> slices;
        synchronized (this) {
            slices = activeSlices;
            activeSlices = null;
        }
        try {
            if (attached && ShaderNode.pictureContext()) {
                GLES30.glActiveTexture(GLES30.GL_TEXTURE0);
                source.updateTexImage();
                source.getTransformMatrix(transform);
                if (slices != null) {
                    boolean boundAny = false;
                    for (int i = 0; i < slices.size(); i++) {
                        Slice s = slices.get(i);
                        if (s.target.closed || !s.target.prepareCopy()) continue;
                        GLES30.glBindFramebuffer(GLES30.GL_FRAMEBUFFER, s.target.framebuffer);
                        GLES30.glViewport(0, 0, s.target.width, s.target.height);
                        GLES30.glUseProgram(copyProgram);
                        GLES30.glUniformMatrix4fv(transformUniform, 1, false, transform, 0);
                        GLES30.glUniform2f(offsetUniform, s.offsetX, s.offsetY);
                        GLES30.glUniform2f(sizeUniform, width, height);
                        GLES30.glBindVertexArray(vao);
                        GLES30.glDrawArrays(GLES30.GL_TRIANGLES, 0, 3);
                        boundAny = true;
                    }
                    if (boundAny) GLES30.glBindFramebuffer(GLES30.GL_FRAMEBUFFER, 0);
                } else if (prepareCopy()) {
                    GLES30.glBindFramebuffer(GLES30.GL_FRAMEBUFFER, framebuffer);
                    GLES30.glViewport(0, 0, width, height);
                    GLES30.glUseProgram(copyProgram);
                    GLES30.glUniformMatrix4fv(transformUniform, 1, false, transform, 0);
                    GLES30.glUniform2f(offsetUniform, 0f, 0f);
                    GLES30.glUniform2f(sizeUniform, width, height);
                    GLES30.glBindVertexArray(vao);
                    GLES30.glDrawArrays(GLES30.GL_TRIANGLES, 0, 3);
                    GLES30.glBindFramebuffer(GLES30.GL_FRAMEBUFFER, 0);
                }
            }
        } catch (RuntimeException e) {
            Log.w("nsgo", "shader picture texture", e);
        }
        ui.post(() -> {
            if (closed) return;
            pending = false;
            if (slices != null) {
                for (int i = 0; i < slices.size(); i++) {
                    Runnable cb = slices.get(i).updated;
                    if (cb != null) cb.run();
                }
            } else if (updated != null) {
                updated.run();
            }
            if (retryWaiters != null && !retryWaiters.isEmpty()) {
                ArrayList<Runnable> waiters = new ArrayList<>(retryWaiters);
                retryWaiters.clear();
                for (int i = 0; i < waiters.size(); i++) waiters.get(i).run();
            }
        });
    }

    private boolean prepareCopy() {
        if (copyProgram == -1) linkCopy();
        if (copyProgram == 0) return false;
        int gen = ShaderNode.eglGeneration();
        if (texture != 0 && textureGeneration != gen) {
            texture = 0;
            framebuffer = 0;
        }
        if (texture != 0) {
            outOfMemory = false;
            return true;
        }
        int[] names = new int[2];
        GLES30.glGenTextures(1, names, 0);
        GLES30.glBindTexture(GLES30.GL_TEXTURE_2D, names[0]);
        GLES30.glTexStorage2D(GLES30.GL_TEXTURE_2D, 1, GLES30.GL_RGBA8, width, height);
        GLES30.glTexParameteri(GLES30.GL_TEXTURE_2D, GLES30.GL_TEXTURE_MIN_FILTER, GLES30.GL_NEAREST);
        GLES30.glTexParameteri(GLES30.GL_TEXTURE_2D, GLES30.GL_TEXTURE_MAG_FILTER, GLES30.GL_NEAREST);
        GLES30.glBindTexture(GLES30.GL_TEXTURE_2D, 0);
        if (ShaderNode.glRanOutOfMemory()) {
            GLES30.glDeleteTextures(1, names, 0);
            outOfMemory = true;
            return false;
        }
        GLES30.glGenFramebuffers(1, names, 1);
        GLES30.glBindFramebuffer(GLES30.GL_FRAMEBUFFER, names[1]);
        GLES30.glFramebufferTexture2D(GLES30.GL_FRAMEBUFFER, GLES30.GL_COLOR_ATTACHMENT0, GLES30.GL_TEXTURE_2D, names[0], 0);
        boolean ready = GLES30.glCheckFramebufferStatus(GLES30.GL_FRAMEBUFFER) == GLES30.GL_FRAMEBUFFER_COMPLETE;
        GLES30.glBindFramebuffer(GLES30.GL_FRAMEBUFFER, 0);
        boolean oom = ShaderNode.glRanOutOfMemory();
        if (ready && !oom) {
            texture = names[0];
            framebuffer = names[1];
            textureGeneration = gen;
            outOfMemory = false;
            return true;
        }
        GLES30.glDeleteTextures(1, names, 0);
        GLES30.glDeleteFramebuffers(1, names, 1);
        outOfMemory = oom;
        return false;
    }

    private static void linkCopy() {
        int prog = ShaderNode.linkProgram(COPY);
        if (prog == 0) {
            if (!ShaderNode.glRanOutOfMemory()) copyProgram = 0;
            return;
        }
        GLES30.glUseProgram(prog);
        GLES30.glUniform1i(GLES30.glGetUniformLocation(prog, "picture"), 0);
        transformUniform = GLES30.glGetUniformLocation(prog, "transform");
        offsetUniform = GLES30.glGetUniformLocation(prog, "offset");
        sizeUniform = GLES30.glGetUniformLocation(prog, "size");
        int[] names = new int[1];
        GLES30.glGenVertexArrays(1, names, 0);
        if (ShaderNode.glRanOutOfMemory()) {
            GLES30.glUseProgram(0);
            GLES30.glDeleteProgram(prog);
            if (names[0] != 0) GLES30.glDeleteVertexArrays(1, names, 0);
            return;
        }
        copyProgram = prog;
        vao = names[0];
    }

    void close() {
        if (closed) return;
        closed = true;
        synchronized (this) {
            activeSlices = null;
        }
        if (retryWaiters != null) retryWaiters.clear();
        if (renderer != null) {
            renderer.destroy();
            node.discardDisplayList();
            surface.release();
        }
        ShaderNode.threadHandler().post(() -> {
            if (ShaderNode.pictureContext()) {
                if (attached && buffer != null) {
                    try {
                        buffer.detachFromGLContext();
                    } catch (RuntimeException e) {
                        Log.w("nsgo", "releasing shader picture surface", e);
                    }
                }
                if (texture != 0 && textureGeneration == ShaderNode.eglGeneration()) {
                    GLES30.glDeleteTextures(1, new int[] {texture}, 0);
                    GLES30.glDeleteFramebuffers(1, new int[] {framebuffer}, 0);
                    texture = 0;
                }
            }
            if (buffer != null) buffer.release();
        });
    }
}
