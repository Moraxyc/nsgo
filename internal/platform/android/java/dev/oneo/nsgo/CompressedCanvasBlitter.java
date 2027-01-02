package dev.oneo.nsgo;

import android.app.ActivityManager;
import android.content.Context;
import android.content.pm.ConfigurationInfo;
import android.content.pm.PackageManager;
import android.graphics.Bitmap;
import android.graphics.Canvas;
import android.graphics.Color;
import android.graphics.Matrix;
import android.graphics.Paint;
import android.graphics.RectF;
import android.opengl.GLES30;
import android.util.Log;
import java.nio.ByteBuffer;
import java.nio.ByteOrder;
import java.nio.FloatBuffer;
import java.util.concurrent.CountDownLatch;
import java.util.concurrent.atomic.AtomicReference;

/**
 * Uploads GPU block-compressed 2D textures (ETC2 and ASTC 4x4, linear and sRGB)
 * directly to OpenGL ES 3.0 on ShaderNode's shared GL thread and renders tight
 * canvas draw/atlas/mesh passes without allocating a full-size RGBA Bitmap.
 */
final class CompressedCanvasBlitter {
    private static final String TAG = "nsgo";
    private static final int HEADER_SIZE = 14;
    private static final int MAX_PASS_SIDE = 4096;

    /** Retained GPU-compressed texture living in ShaderNode's shared GLES 3.0 context. */
    static final class Texture {
        final int glId;
        final int width, height;
        final int format;
        final boolean srgb;
        final boolean premultiplied;
        final int compressedBytes;

        Texture(int glId, int width, int height, int format, boolean srgb, boolean premultiplied, int compressedBytes) {
            this.glId = glId;
            this.width = width;
            this.height = height;
            this.format = format;
            this.srgb = srgb;
            this.premultiplied = premultiplied;
            this.compressedBytes = compressedBytes;
        }

        void release() {
            final int id = glId;
            if (id == 0) return;
            ShaderNode.glHandler().post(() -> {
                if (ShaderNode.pictureContext()) {
                    GLES30.glDeleteTextures(1, new int[] {id}, 0);
                }
            });
        }
    }

    // GL-thread-only blitter state.
    private static int program;
    private static int vao;
    private static int vbo;
    private static int fbo;
    private static int uTexSize;
    private static int uFlags;
    private static boolean initTried;
    private static boolean initFailed;
    private static boolean starved;

    /** Clears cached GL handles when ShaderNode recreates its shared EGL context (GL thread only). */
    static void resetGL() {
        program = 0;
        vao = 0;
        vbo = 0;
        fbo = 0;
        uTexSize = 0;
        uFlags = 0;
        initTried = false;
        initFailed = false;
        starved = false;
    }

    private static final String VERT_SRC = "#version 300 es\n"
            + "layout(location=0) in vec2 aPos;\n"
            + "layout(location=1) in vec2 aUV;\n"
            + "layout(location=2) in vec4 aColor;\n"
            + "uniform vec2 uTexSize;\n"
            + "out vec2 vUV;\n"
            + "out vec4 vColor;\n"
            + "void main() {\n"
            + "    vUV = aUV / max(uTexSize, vec2(1.0));\n"
            + "    vColor = aColor;\n"
            + "    gl_Position = vec4(aPos, 0.0, 1.0);\n"
            + "}\n";

    private static final String FRAG_SRC = "#version 300 es\n"
            + "precision highp float;\n"
            + "uniform sampler2D uTex;\n"
            + "uniform int uFlags;\n" // bit 0: premultiply RGB by A; bit 1: linear->sRGB
            + "in vec2 vUV;\n"
            + "in vec4 vColor;\n"
            + "out vec4 outColor;\n"
            + "float linearToSRGB1(float c) {\n"
            + "    c = clamp(c, 0.0, 1.0);\n"
            + "    return c <= 0.0031308 ? c * 12.92 : 1.055 * pow(c, 1.0 / 2.4) - 0.055;\n"
            + "}\n"
            + "void main() {\n"
            + "    vec4 c = texture(uTex, vUV);\n"
            + "    if ((uFlags & 2) != 0) {\n"
            + "        c.rgb = vec3(linearToSRGB1(c.r), linearToSRGB1(c.g), linearToSRGB1(c.b));\n"
            + "    }\n"
            + "    if ((uFlags & 1) != 0) {\n"
            + "        c.rgb *= c.a;\n"
            + "    }\n"
            + "    outColor = c * vColor;\n"
            + "}\n";

    /** Reports whether this device supports ASTC LDR textures (GLES 3.2+ or Android Extension Pack). */
    static boolean supportsASTC(Context context) {
        if (context == null || !GpuView.available(context)) return false;
        ActivityManager am = context.getSystemService(ActivityManager.class);
        if (am != null) {
            ConfigurationInfo info = am.getDeviceConfigurationInfo();
            if (info != null && info.reqGlEsVersion >= 0x30002) return true;
        }
        PackageManager pm = context.getPackageManager();
        return pm != null && pm.hasSystemFeature(PackageManager.FEATURE_OPENGLES_EXTENSION_PACK);
    }

    /** Reports whether payload begins with the NSGC compressed envelope header. */
    static boolean isEnvelope(byte[] data) {
        return data != null && data.length >= HEADER_SIZE
                && data[0] == 'N' && data[1] == 'S' && data[2] == 'G' && data[3] == 'C';
    }

    private static boolean isSRGBFormat(int fmt) {
        return fmt == GpuView.FORMAT_BC1_RGBA_UNORM_SRGB
                || fmt == GpuView.FORMAT_BC3_RGBA_UNORM_SRGB
                || fmt == GpuView.FORMAT_BC7_RGBA_UNORM_SRGB
                || fmt == GpuView.FORMAT_ETC2_RGB8_UNORM_SRGB
                || fmt == GpuView.FORMAT_ETC2_RGBA8_UNORM_SRGB
                || fmt == GpuView.FORMAT_ASTC_4X4_UNORM_SRGB;
    }

    /** Uploads an NSGC envelope synchronously on ShaderNode's shared GL thread. */
    static Texture upload(byte[] data) {
        if (!isEnvelope(data)) return null;
        int fmt = data[4] & 0xFF;
        boolean premul = (data[5] & 1) != 0;
        int w = ((data[6] & 0xFF) << 24) | ((data[7] & 0xFF) << 16) | ((data[8] & 0xFF) << 8) | (data[9] & 0xFF);
        int h = ((data[10] & 0xFF) << 24) | ((data[11] & 0xFF) << 16) | ((data[12] & 0xFF) << 8) | (data[13] & 0xFF);
        int blockLen = data.length - HEADER_SIZE;
        if (w <= 0 || h <= 0 || blockLen <= 0) return null;
        int[] mapped = GpuView.mapTextureFormat(fmt);
        if (mapped[5] == 0) return null; // not compressed
        final int internalFmt = mapped[0];
        final boolean srgb = isSRGBFormat(fmt);

        AtomicReference<Texture> out = new AtomicReference<>();
        CountDownLatch latch = new CountDownLatch(1);
        ShaderNode.glHandler().post(() -> {
            try {
                if (!ShaderNode.pictureContext()) return;
                int[] ids = new int[1];
                GLES30.glGenTextures(1, ids, 0);
                int id = ids[0];
                if (id == 0) return;
                GLES30.glBindTexture(GLES30.GL_TEXTURE_2D, id);
                GLES30.glTexParameteri(GLES30.GL_TEXTURE_2D, GLES30.GL_TEXTURE_MIN_FILTER, GLES30.GL_LINEAR);
                GLES30.glTexParameteri(GLES30.GL_TEXTURE_2D, GLES30.GL_TEXTURE_MAG_FILTER, GLES30.GL_LINEAR);
                GLES30.glTexParameteri(GLES30.GL_TEXTURE_2D, GLES30.GL_TEXTURE_WRAP_S, GLES30.GL_CLAMP_TO_EDGE);
                GLES30.glTexParameteri(GLES30.GL_TEXTURE_2D, GLES30.GL_TEXTURE_WRAP_T, GLES30.GL_CLAMP_TO_EDGE);
                ByteBuffer buf = ByteBuffer.allocateDirect(blockLen);
                buf.put(data, HEADER_SIZE, blockLen);
                buf.position(0);
                ShaderNode.glRanOutOfMemory(); // clear any prior error
                GLES30.glCompressedTexImage2D(GLES30.GL_TEXTURE_2D, 0, internalFmt, w, h, 0, blockLen, buf);
                int err = GLES30.glGetError();
                GLES30.glBindTexture(GLES30.GL_TEXTURE_2D, 0);
                if (err != GLES30.GL_NO_ERROR) {
                    GLES30.glDeleteTextures(1, new int[] {id}, 0);
                    Log.w(TAG, "compressed canvas upload glError=0x" + Integer.toHexString(err) + " fmt=" + fmt);
                    return;
                }
                out.set(new Texture(id, w, h, fmt, srgb, premul, blockLen));
            } finally {
                latch.countDown();
            }
        });
        try {
            latch.await();
        } catch (InterruptedException e) {
            Thread.currentThread().interrupt();
            return null;
        }
        return out.get();
    }

    private static boolean ensurePipelineOnGL() {
        if (initTried) return !initFailed;
        initTried = true;
        int vs = compile(GLES30.GL_VERTEX_SHADER, VERT_SRC);
        int fs = vs != 0 ? compile(GLES30.GL_FRAGMENT_SHADER, FRAG_SRC) : 0;
        if (vs == 0 || fs == 0) {
            if (vs != 0) GLES30.glDeleteShader(vs);
            if (fs != 0) GLES30.glDeleteShader(fs);
            if (ShaderNode.glRanOutOfMemory()) {
                logOutOfMemory();
                initTried = false;
            } else {
                initFailed = true;
            }
            return false;
        }
        program = GLES30.glCreateProgram();
        GLES30.glAttachShader(program, vs);
        GLES30.glAttachShader(program, fs);
        GLES30.glLinkProgram(program);
        GLES30.glDeleteShader(vs);
        GLES30.glDeleteShader(fs);
        int[] ok = new int[1];
        GLES30.glGetProgramiv(program, GLES30.GL_LINK_STATUS, ok, 0);
        if (ok[0] == 0) {
            Log.w(TAG, "compressed canvas link: " + GLES30.glGetProgramInfoLog(program));
            GLES30.glDeleteProgram(program);
            program = 0;
            if (ShaderNode.glRanOutOfMemory()) {
                logOutOfMemory();
                initTried = false;
            } else {
                initFailed = true;
            }
            return false;
        }
        uTexSize = GLES30.glGetUniformLocation(program, "uTexSize");
        uFlags = GLES30.glGetUniformLocation(program, "uFlags");
        int uTex = GLES30.glGetUniformLocation(program, "uTex");
        GLES30.glUseProgram(program);
        if (uTex >= 0) GLES30.glUniform1i(uTex, 0);
        GLES30.glUseProgram(0);

        int[] ids = new int[1];
        GLES30.glGenVertexArrays(1, ids, 0);
        vao = ids[0];
        GLES30.glGenBuffers(1, ids, 0);
        vbo = ids[0];
        GLES30.glGenFramebuffers(1, ids, 0);
        fbo = ids[0];
        if (ShaderNode.glRanOutOfMemory()) {
            logOutOfMemory();
            if (program != 0) GLES30.glDeleteProgram(program);
            if (vao != 0) GLES30.glDeleteVertexArrays(1, new int[] {vao}, 0);
            if (vbo != 0) GLES30.glDeleteBuffers(1, new int[] {vbo}, 0);
            if (fbo != 0) GLES30.glDeleteFramebuffers(1, new int[] {fbo}, 0);
            program = vao = vbo = fbo = uTexSize = uFlags = 0;
            initTried = false;
            return false;
        }
        return true;
    }

    private static void logOutOfMemory() {
        if (!starved) {
            starved = true;
            Log.w(TAG, "compressed canvas blitter: " + ShaderNode.OOM_MESSAGE);
        }
    }

    private static int compile(int type, String src) {
        int s = GLES30.glCreateShader(type);
        GLES30.glShaderSource(s, src);
        GLES30.glCompileShader(s);
        int[] ok = new int[1];
        GLES30.glGetShaderiv(s, GLES30.GL_COMPILE_STATUS, ok, 0);
        if (ok[0] == 0) {
            Log.w(TAG, "compressed canvas shader: " + GLES30.glGetShaderInfoLog(s));
            GLES30.glDeleteShader(s);
            return 0;
        }
        return s;
    }

    /**
     * Renders a vertex buffer of triangles (8 floats per vertex: dstX, dstY in drawing points,
     * uvX, uvY in source pixels, premultiplied r, g, b, a) into a tight-bounds Bitmap and draws it
     * onto canvas in drawing-point space without touching deprecated Canvas matrix APIs.
     */
    static void drawTriangles(Canvas canvas, float scaleX, float scaleY, float viewW, float viewH,
            Matrix ctm, Texture tex, float[] verts, int vertexCount, boolean nearest, Paint paint) {
        if (tex == null || tex.glId == 0 || vertexCount < 3 || scaleX <= 0f || scaleY <= 0f) return;
        Matrix total = new Matrix();
        total.setScale(scaleX, scaleY);
        total.preConcat(ctm);
        float[] mat = new float[9];
        total.getValues(mat);
        float a = mat[Matrix.MSCALE_X], c = mat[Matrix.MSKEW_X], e = mat[Matrix.MTRANS_X];
        float b = mat[Matrix.MSKEW_Y], d = mat[Matrix.MSCALE_Y], f = mat[Matrix.MTRANS_Y];

        float minX = Float.POSITIVE_INFINITY, minY = Float.POSITIVE_INFINITY;
        float maxX = Float.NEGATIVE_INFINITY, maxY = Float.NEGATIVE_INFINITY;
        for (int i = 0; i < vertexCount; i++) {
            int off = i * 8;
            float x = verts[off], y = verts[off + 1];
            float dx = a * x + c * y + e;
            float dy = b * x + d * y + f;
            verts[off] = dx;
            verts[off + 1] = dy;
            if (dx < minX) minX = dx;
            if (dy < minY) minY = dy;
            if (dx > maxX) maxX = dx;
            if (dy > maxY) maxY = dy;
        }
        if (!Float.isFinite(minX + minY + maxX + maxY)) return;
        int maxW = (int) Math.ceil(viewW * scaleX);
        int maxH = (int) Math.ceil(viewH * scaleY);
        if (maxW <= 0 || maxH <= 0) return;
        int x0 = Math.max((int) Math.floor(minX), 0);
        int y0 = Math.max((int) Math.floor(minY), 0);
        int x1 = Math.min((int) Math.ceil(maxX), maxW);
        int y1 = Math.min((int) Math.ceil(maxY), maxH);
        int bw = Math.min(x1 - x0, MAX_PASS_SIDE);
        int bh = Math.min(y1 - y0, MAX_PASS_SIDE);
        if (bw <= 0 || bh <= 0) return;

        // Convert vertices to NDC for the tight [x0, x0+bw) x [y0, y0+bh) FBO.
        // Note: glReadPixels reads row 0 = bottom of FBO; mapping y0 to -1 puts top row at row 0 of Bitmap!
        for (int i = 0; i < vertexCount; i++) {
            int off = i * 8;
            verts[off] = ((verts[off] - x0) / bw) * 2f - 1f;
            verts[off + 1] = ((verts[off + 1] - y0) / bh) * 2f - 1f;
        }

        Bitmap rendered = renderPass(tex, verts, vertexCount, bw, bh, nearest);
        if (rendered == null) return;
        try {
            Paint drawPaint = new Paint(paint);
            drawPaint.setAlpha(255);
            drawPaint.setColorFilter(null);
            drawPaint.setFilterBitmap(false);
            RectF dst = new RectF(x0 / scaleX, y0 / scaleY, (x0 + bw) / scaleX, (y0 + bh) / scaleY);
            canvas.drawBitmap(rendered, null, dst, drawPaint);
        } finally {
            if (!canvas.isHardwareAccelerated()) {
                rendered.recycle();
            }
        }
    }

    static Bitmap renderPass(Texture tex, float[] verts, int vertexCount, int bw, int bh, boolean nearest) {
        AtomicReference<Bitmap> out = new AtomicReference<>();
        CountDownLatch latch = new CountDownLatch(1);
        ShaderNode.glHandler().post(() -> {
            try {
                if (!ShaderNode.pictureContext() || !ensurePipelineOnGL()) return;
                // Allocate the framebuffer texture and vertex buffer first, ask OpenGL ES once
                // before attaching or drawing, and leave the pass out when memory ran out (#5506).
                int[] colorTex = new int[1];
                GLES30.glGenTextures(1, colorTex, 0);
                GLES30.glBindTexture(GLES30.GL_TEXTURE_2D, colorTex[0]);
                GLES30.glTexImage2D(GLES30.GL_TEXTURE_2D, 0, GLES30.GL_RGBA8, bw, bh, 0,
                        GLES30.GL_RGBA, GLES30.GL_UNSIGNED_BYTE, null);
                GLES30.glTexParameteri(GLES30.GL_TEXTURE_2D, GLES30.GL_TEXTURE_MIN_FILTER, GLES30.GL_NEAREST);
                GLES30.glTexParameteri(GLES30.GL_TEXTURE_2D, GLES30.GL_TEXTURE_MAG_FILTER, GLES30.GL_NEAREST);
                GLES30.glBindTexture(GLES30.GL_TEXTURE_2D, 0);

                ByteBuffer vbuf = ByteBuffer.allocateDirect(vertexCount * 8 * 4).order(ByteOrder.nativeOrder());
                FloatBuffer fb = vbuf.asFloatBuffer();
                fb.put(verts, 0, vertexCount * 8);
                vbuf.position(0);

                GLES30.glBindVertexArray(vao);
                GLES30.glBindBuffer(GLES30.GL_ARRAY_BUFFER, vbo);
                GLES30.glBufferData(GLES30.GL_ARRAY_BUFFER, vertexCount * 8 * 4, vbuf, GLES30.GL_STREAM_DRAW);
                if (ShaderNode.glRanOutOfMemory()) {
                    logOutOfMemory();
                    GLES30.glBindVertexArray(0);
                    GLES30.glBindBuffer(GLES30.GL_ARRAY_BUFFER, 0);
                    GLES30.glDeleteTextures(1, colorTex, 0);
                    return;
                }

                GLES30.glBindFramebuffer(GLES30.GL_FRAMEBUFFER, fbo);
                GLES30.glFramebufferTexture2D(GLES30.GL_FRAMEBUFFER, GLES30.GL_COLOR_ATTACHMENT0,
                        GLES30.GL_TEXTURE_2D, colorTex[0], 0);
                if (GLES30.glCheckFramebufferStatus(GLES30.GL_FRAMEBUFFER) == GLES30.GL_FRAMEBUFFER_COMPLETE) {
                    GLES30.glViewport(0, 0, bw, bh);
                    GLES30.glDisable(GLES30.GL_DEPTH_TEST);
                    GLES30.glDisable(GLES30.GL_CULL_FACE);
                    GLES30.glDisable(GLES30.GL_SCISSOR_TEST);
                    GLES30.glClearColor(0f, 0f, 0f, 0f);
                    GLES30.glClear(GLES30.GL_COLOR_BUFFER_BIT);
                    GLES30.glEnable(GLES30.GL_BLEND);
                    GLES30.glBlendFunc(GLES30.GL_ONE, GLES30.GL_ONE_MINUS_SRC_ALPHA);

                    GLES30.glUseProgram(program);
                    GLES30.glUniform2f(uTexSize, tex.width, tex.height);
                    int flags = (tex.premultiplied ? 0 : 1) | (tex.srgb ? 2 : 0);
                    GLES30.glUniform1i(uFlags, flags);

                    GLES30.glActiveTexture(GLES30.GL_TEXTURE0);
                    GLES30.glBindTexture(GLES30.GL_TEXTURE_2D, tex.glId);
                    int filter = nearest ? GLES30.GL_NEAREST : GLES30.GL_LINEAR;
                    GLES30.glTexParameteri(GLES30.GL_TEXTURE_2D, GLES30.GL_TEXTURE_MIN_FILTER, filter);
                    GLES30.glTexParameteri(GLES30.GL_TEXTURE_2D, GLES30.GL_TEXTURE_MAG_FILTER, filter);

                    int stride = 8 * 4;
                    GLES30.glEnableVertexAttribArray(0);
                    GLES30.glVertexAttribPointer(0, 2, GLES30.GL_FLOAT, false, stride, 0);
                    GLES30.glEnableVertexAttribArray(1);
                    GLES30.glVertexAttribPointer(1, 2, GLES30.GL_FLOAT, false, stride, 2 * 4);
                    GLES30.glEnableVertexAttribArray(2);
                    GLES30.glVertexAttribPointer(2, 4, GLES30.GL_FLOAT, false, stride, 4 * 4);

                    GLES30.glDrawArrays(GLES30.GL_TRIANGLES, 0, vertexCount);

                    GLES30.glBindVertexArray(0);
                    GLES30.glBindBuffer(GLES30.GL_ARRAY_BUFFER, 0);
                    GLES30.glBindTexture(GLES30.GL_TEXTURE_2D, 0);
                    GLES30.glUseProgram(0);
                    GLES30.glDisable(GLES30.GL_BLEND);

                    ByteBuffer pixels = ByteBuffer.allocateDirect(bw * bh * 4);
                    GLES30.glPixelStorei(GLES30.GL_PACK_ALIGNMENT, 1);
                    GLES30.glReadPixels(0, 0, bw, bh, GLES30.GL_RGBA, GLES30.GL_UNSIGNED_BYTE, pixels);
                    // A driver may take memory only as it draws.
                    if (ShaderNode.glRanOutOfMemory()) {
                        logOutOfMemory();
                    } else {
                        starved = false;
                        pixels.position(0);
                        Bitmap bmp = Bitmap.createBitmap(bw, bh, Bitmap.Config.ARGB_8888);
                        bmp.copyPixelsFromBuffer(pixels);
                        out.set(bmp);
                    }
                } else {
                    GLES30.glBindVertexArray(0);
                    GLES30.glBindBuffer(GLES30.GL_ARRAY_BUFFER, 0);
                }
                GLES30.glFramebufferTexture2D(GLES30.GL_FRAMEBUFFER, GLES30.GL_COLOR_ATTACHMENT0,
                        GLES30.GL_TEXTURE_2D, 0, 0);
                GLES30.glBindFramebuffer(GLES30.GL_FRAMEBUFFER, 0);
                GLES30.glDeleteTextures(1, colorTex, 0);
            } finally {
                latch.countDown();
            }
        });
        try {
            latch.await();
        } catch (InterruptedException e) {
            Thread.currentThread().interrupt();
            return null;
        }
        return out.get();
    }

    /** Draws a single DrawImage / DrawImageFrom op from a compressed texture. */
    static void drawImage(Canvas canvas, float scaleX, float scaleY, float viewW, float viewH,
            Matrix ctm, CanvasNode.Picture p, float kx, float ky, float x, float y, float w, float h,
            float sx, float sy, float sw, float sh, float stateAlpha, boolean nearest, boolean tinted, int tint, Paint paint) {
        Texture tex = p.compressed;
        if (w == 0 && h == 0) {
            w = tex.width / kx;
            h = tex.height / ky;
        }
        if (sw == 0 && sh == 0) {
            sx = 0; sy = 0;
            sw = tex.width / kx;
            sh = tex.height / ky;
        }
        float u0 = sx * kx, v0 = sy * ky;
        float u1 = (sx + sw) * kx, v1 = (sy + sh) * ky;
        float r = stateAlpha, g = stateAlpha, b = stateAlpha, a = stateAlpha;
        if (tinted) {
            float ta = Color.alpha(tint) / 255f;
            float tr = (Color.red(tint) / 255f) * ta;
            float tg = (Color.green(tint) / 255f) * ta;
            float tb = (Color.blue(tint) / 255f) * ta;
            r = tr * stateAlpha; g = tg * stateAlpha; b = tb * stateAlpha; a = ta * stateAlpha;
        }
        float[] verts = new float[6 * 8];
        putQuad(verts, 0, x, y, x + w, y, x, y + h, x + w, y + h, u0, v0, u1, v1, r, g, b, a);
        drawTriangles(canvas, scaleX, scaleY, viewW, viewH, ctm, tex, verts, 6, nearest, paint);
    }

    /** Draws a DrawAtlas op from a compressed texture. */
    static void drawAtlas(Canvas canvas, float scaleX, float scaleY, float viewW, float viewH,
            Matrix ctm, CanvasNode.Picture p, float kx, float ky, ByteBuffer sprites, int count,
            float stateAlpha, boolean nearest, Paint paint) {
        Texture tex = p.compressed;
        float[] verts = new float[count * 6 * 8];
        int out = 0;
        for (int i = 0; i < count; i++) {
            float sx = sprites.getFloat(), sy = sprites.getFloat(), sw = sprites.getFloat(), sh = sprites.getFloat();
            float a = sprites.getFloat(), b = sprites.getFloat(), c = sprites.getFloat(), d = sprites.getFloat();
            float tx = sprites.getFloat(), ty = sprites.getFloat();
            int rawColor = sprites.getInt();
            float cr, cg, cb, ca;
            if (rawColor == 0) {
                cr = stateAlpha; cg = stateAlpha; cb = stateAlpha; ca = stateAlpha;
            } else {
                int argb = Text.argb(rawColor);
                ca = (Color.alpha(argb) / 255f) * stateAlpha;
                cr = (Color.red(argb) / 255f) * ca;
                cg = (Color.green(argb) / 255f) * ca;
                cb = (Color.blue(argb) / 255f) * ca;
            }
            if (ca <= 0f || sw <= 0f || sh <= 0f) continue;
            float x0 = tx, y0 = ty;
            float x1 = a * sw + tx, y1 = b * sw + ty;
            float x2 = c * sh + tx, y2 = d * sh + ty;
            float x3 = a * sw + c * sh + tx, y3 = b * sw + d * sh + ty;
            float u0 = sx * kx, v0 = sy * ky;
            float u1 = (sx + sw) * kx, v1 = (sy + sh) * ky;
            putQuad(verts, out, x0, y0, x1, y1, x2, y2, x3, y3, u0, v0, u1, v1, cr, cg, cb, ca);
            out += 6 * 8;
        }
        if (out > 0) drawTriangles(canvas, scaleX, scaleY, viewW, viewH, ctm, tex, verts, out / 8, nearest, paint);
    }

    /** Draws a DrawVertices op from a compressed texture. */
    static void drawVertices(Canvas canvas, float scaleX, float scaleY, float viewW, float viewH,
            Matrix ctm, CanvasNode.Picture p, float kx, float ky, ByteBuffer b, int count,
            float stateAlpha, boolean nearest, Paint paint) {
        Texture tex = p.compressed;
        float[] verts = new float[count * 8];
        for (int i = 0; i < count; i++) {
            int off = i * 8;
            verts[off] = b.getFloat();
            verts[off + 1] = b.getFloat();
            verts[off + 2] = b.getFloat() * kx;
            verts[off + 3] = b.getFloat() * ky;
            int color = b.getInt();
            if (color == 0) {
                verts[off + 4] = stateAlpha;
                verts[off + 5] = stateAlpha;
                verts[off + 6] = stateAlpha;
                verts[off + 7] = stateAlpha;
            } else {
                int argb = Text.argb(color);
                float ca = (Color.alpha(argb) / 255f) * stateAlpha;
                verts[off + 4] = (Color.red(argb) / 255f) * ca;
                verts[off + 5] = (Color.green(argb) / 255f) * ca;
                verts[off + 6] = (Color.blue(argb) / 255f) * ca;
                verts[off + 7] = ca;
            }
        }
        drawTriangles(canvas, scaleX, scaleY, viewW, viewH, ctm, tex, verts, count, nearest, paint);
    }

    private static void putQuad(float[] v, int off,
            float x0, float y0, float x1, float y1, float x2, float y2, float x3, float y3,
            float u0, float v0, float u1, float v1, float r, float g, float b, float a) {
        putVert(v, off, x0, y0, u0, v0, r, g, b, a);
        putVert(v, off + 8, x1, y1, u1, v0, r, g, b, a);
        putVert(v, off + 16, x2, y2, u0, v1, r, g, b, a);
        putVert(v, off + 24, x1, y1, u1, v0, r, g, b, a);
        putVert(v, off + 32, x3, y3, u1, v1, r, g, b, a);
        putVert(v, off + 40, x2, y2, u0, v1, r, g, b, a);
    }

    private static void putVert(float[] v, int off, float x, float y, float u, float tv, float r, float g, float b, float a) {
        v[off] = x; v[off + 1] = y;
        v[off + 2] = u; v[off + 3] = tv;
        v[off + 4] = r; v[off + 5] = g; v[off + 6] = b; v[off + 7] = a;
    }
}
