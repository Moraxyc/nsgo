package android.opengl;

import java.nio.Buffer;

public final class GLES30 {
    public static final int GL_ZERO = 0;
    public static final int GL_ONE = 1;
    public static final int GL_POINTS = 0x0000;
    public static final int GL_LINES = 0x0001;
    public static final int GL_LINE_STRIP = 0x0003;
    public static final int GL_TRIANGLES = 0x0004;
    public static final int GL_TRIANGLE_STRIP = 0x0005;
    public static final int GL_NEVER = 0x0200;
    public static final int GL_LESS = 0x0201;
    public static final int GL_EQUAL = 0x0202;
    public static final int GL_LEQUAL = 0x0203;
    public static final int GL_GREATER = 0x0204;
    public static final int GL_NOTEQUAL = 0x0205;
    public static final int GL_GEQUAL = 0x0206;
    public static final int GL_ALWAYS = 0x0207;
    public static final int GL_SRC_COLOR = 0x0300;
    public static final int GL_ONE_MINUS_SRC_COLOR = 0x0301;
    public static final int GL_SRC_ALPHA = 0x0302;
    public static final int GL_ONE_MINUS_SRC_ALPHA = 0x0303;
    public static final int GL_DST_ALPHA = 0x0304;
    public static final int GL_ONE_MINUS_DST_ALPHA = 0x0305;
    public static final int GL_DST_COLOR = 0x0306;
    public static final int GL_ONE_MINUS_DST_COLOR = 0x0307;
    public static final int GL_FRONT = 0x0404;
    public static final int GL_BACK = 0x0405;
    public static final int GL_CW = 0x0900;
    public static final int GL_CCW = 0x0901;
    public static final int GL_CULL_FACE = 0x0B44;
    public static final int GL_DEPTH_TEST = 0x0B71;
    public static final int GL_BLEND = 0x0BE2;
    public static final int GL_SCISSOR_TEST = 0x0C11;
    public static final int GL_UNPACK_ROW_LENGTH = 0x0CF2;
    public static final int GL_UNPACK_ALIGNMENT = 0x0CF5;
    public static final int GL_PACK_ALIGNMENT = 0x0D05;
    public static final int GL_MAX_COLOR_ATTACHMENTS = 0x8CDF;
    public static final int GL_MAX_DRAW_BUFFERS = 0x8824;
    public static final int GL_MAX_TEXTURE_SIZE = 0x0D33;
    public static final int GL_TEXTURE_2D = 0x0DE1;
    public static final int GL_UNSIGNED_BYTE = 0x1401;
    public static final int GL_UNSIGNED_SHORT = 0x1403;
    public static final int GL_INT = 0x1404;
    public static final int GL_UNSIGNED_INT = 0x1405;
    public static final int GL_FLOAT = 0x1406;
    public static final int GL_HALF_FLOAT = 0x140B;
    public static final int GL_COLOR = 0x1800;
    public static final int GL_DEPTH_COMPONENT = 0x1902;
    public static final int GL_RED = 0x1903;
    public static final int GL_UNSIGNED_INT_10F_11F_11F_REV = 0x8C3B;
    public static final int GL_RGBA32F = 0x8814;
    public static final int GL_RGB = 0x1907;
    public static final int GL_R32F = 0x822E;
    public static final int GL_R16F = 0x822D;
    public static final int GL_RG16F = 0x822F;
    public static final int GL_R11F_G11F_B10F = 0x8C3A;
    public static final int GL_RGBA = 0x1908;
    public static final int GL_VENDOR = 0x1F00;
    public static final int GL_VERSION = 0x1F02;
    public static final int GL_RENDERER = 0x1F01;
    public static final int GL_EXTENSIONS = 0x1F03;
    public static final int GL_NEAREST = 0x2600;
    public static final int GL_LINEAR = 0x2601;
    public static final int GL_NEAREST_MIPMAP_NEAREST = 0x2700;
    public static final int GL_LINEAR_MIPMAP_NEAREST = 0x2701;
    public static final int GL_NEAREST_MIPMAP_LINEAR = 0x2702;
    public static final int GL_LINEAR_MIPMAP_LINEAR = 0x2703;
    public static final int GL_TEXTURE_MAG_FILTER = 0x2800;
    public static final int GL_TEXTURE_MIN_FILTER = 0x2801;
    public static final int GL_TEXTURE_WRAP_S = 0x2802;
    public static final int GL_TEXTURE_WRAP_T = 0x2803;
    public static final int GL_REPEAT = 0x2901;
    public static final int GL_POLYGON_OFFSET_FILL = 0x8037;
    public static final int GL_RGBA8 = 0x8058;
    public static final int GL_UNPACK_IMAGE_HEIGHT = 0x806E;
    public static final int GL_TEXTURE_3D = 0x806F;
    public static final int GL_TEXTURE_WRAP_R = 0x8072;
    public static final int GL_MAX_3D_TEXTURE_SIZE = 0x8073;
    public static final int GL_SAMPLE_BUFFERS = 0x80A8;
    public static final int GL_SAMPLES = 0x80A9;
    public static final int GL_CONSTANT_COLOR = 0x8001;
    public static final int GL_ONE_MINUS_CONSTANT_COLOR = 0x8002;
    public static final int GL_FUNC_ADD = 0x8006;
    public static final int GL_MIN = 0x8007;
    public static final int GL_MAX = 0x8008;
    public static final int GL_FUNC_SUBTRACT = 0x800A;
    public static final int GL_FUNC_REVERSE_SUBTRACT = 0x800B;
    public static final int GL_CLAMP_TO_EDGE = 0x812F;
    public static final int GL_DEPTH_COMPONENT24 = 0x81A6;
    public static final int GL_MAJOR_VERSION = 0x821B;
    public static final int GL_MINOR_VERSION = 0x821C;
    public static final int GL_RG = 0x8227;
    public static final int GL_R8 = 0x8229;
    public static final int GL_RG8 = 0x822B;
    public static final int GL_DEPTH_STENCIL_ATTACHMENT = 0x821A;
    public static final int GL_MIRRORED_REPEAT = 0x8370;
    public static final int GL_TEXTURE0 = 0x84C0;
    public static final int GL_DEPTH_STENCIL = 0x84F9;
    public static final int GL_UNSIGNED_INT_24_8 = 0x84FA;
    public static final int GL_TEXTURE_CUBE_MAP = 0x8513;
    public static final int GL_TEXTURE_CUBE_MAP_POSITIVE_X = 0x8515;
    public static final int GL_TEXTURE_COMPARE_MODE = 0x884C;
    public static final int GL_TEXTURE_COMPARE_FUNC = 0x884D;
    public static final int GL_COMPARE_REF_TO_TEXTURE = 0x884E;
    public static final int GL_RGBA16F = 0x881A;
    public static final int GL_MAX_VERTEX_ATTRIBS = 0x8869;
    public static final int GL_ARRAY_BUFFER = 0x8892;
    public static final int GL_ELEMENT_ARRAY_BUFFER = 0x8893;
    public static final int GL_STREAM_DRAW = 0x88E0;
    public static final int GL_STATIC_DRAW = 0x88E4;
    public static final int GL_DYNAMIC_DRAW = 0x88E8;
    public static final int GL_PIXEL_UNPACK_BUFFER = 0x88EC;
    public static final int GL_DEPTH24_STENCIL8 = 0x88F0;
    public static final int GL_SRGB8_ALPHA8 = 0x8C43;
    public static final int GL_TEXTURE_2D_ARRAY = 0x8C1A;
    public static final int GL_DEPTH_COMPONENT32F = 0x8CAC;
    public static final int GL_FRAMEBUFFER_COMPLETE = 0x8CD5;
    public static final int GL_COLOR_ATTACHMENT0 = 0x8CE0;
    public static final int GL_DEPTH_ATTACHMENT = 0x8D00;
    public static final int GL_FRAMEBUFFER = 0x8D40;
    public static final int GL_RENDERBUFFER = 0x8D41;
    public static final int GL_READ_FRAMEBUFFER = 0x8CA8;
    public static final int GL_DRAW_FRAMEBUFFER = 0x8CA9;
    public static final int GL_MAX_SAMPLES = 0x8D57;
    public static final int GL_FRAGMENT_SHADER = 0x8B30;
    public static final int GL_VERTEX_SHADER = 0x8B31;
    public static final int GL_COMPILE_STATUS = 0x8B81;
    public static final int GL_LINK_STATUS = 0x8B82;
    public static final int GL_UNIFORM_BUFFER = 0x8A11;
    public static final int GL_MAX_UNIFORM_BLOCK_SIZE = 0x8A30;
    public static final int GL_UNIFORM_BUFFER_OFFSET_ALIGNMENT = 0x8A34;
    public static final int GL_INVALID_INDEX = -1;
    public static final int GL_COPY_READ_BUFFER = 0x8F36;
    public static final int GL_COPY_WRITE_BUFFER = 0x8F37;
    public static final int GL_MAP_READ_BIT = 0x0001;
    public static final int GL_NONE = 0;
    public static final int GL_NO_ERROR = 0;
    public static final int GL_OUT_OF_MEMORY = 0x0505;
    public static final int GL_STENCIL_ATTACHMENT = 0x8D20;
    public static final int GL_DEPTH_BUFFER_BIT = 0x0100;
    public static final int GL_STENCIL_BUFFER_BIT = 0x0400;
    public static final int GL_COLOR_BUFFER_BIT = 0x4000;

    private static int nextHandle = 1;
    /** The storage of each live multisampled renderbuffer, as "4x 8058 64x64". */
    public static final java.util.TreeMap<Integer, String> renderbuffers = new java.util.TreeMap<>();
    /** Wider storage runs out of memory. */
    public static int maxRenderbufferSize = 4096;
    public static int maxSamples = 4;
    /** Whether the window's framebuffer refuses copies, as one of another format does. */
    public static boolean failWindowBlits;
    public static int storageCalls, windowBlits;
    private static int renderbuffer, readFramebuffer, drawFramebuffer, error;
    public static int createProgramCount;
    public static int linkProgramCount;
    public static int genTexturesCount;
    public static int drawArraysCount;
    public static int clearCount;
    public static float lastClearR, lastClearG, lastClearB, lastClearA;
    public static boolean failBufferData;
    public static boolean failTexAlloc;
    public static boolean failTexUpload;
    public static boolean failReadPixels;
    public static boolean failLinkProgram;
    public static boolean failNextDraw;
    public static boolean attachedNoStorage;
    public static final java.util.Set<Integer> liveBuffers = new java.util.HashSet<>();
    public static final java.util.Set<Integer> liveTextures = new java.util.HashSet<>();
    public static final java.util.Set<Integer> livePrograms = new java.util.HashSet<>();
    public static final java.util.Set<Integer> noStorageTextures = new java.util.HashSet<>();
    private static int boundTexture;

    public static void setOutOfMemory() { error = GL_OUT_OF_MEMORY; }
    static void recordTexAlloc() {
        if (failTexAlloc) {
            error = GL_OUT_OF_MEMORY;
            if (boundTexture != 0) noStorageTextures.add(boundTexture);
        } else {
            noStorageTextures.remove(boundTexture);
        }
    }
    static void recordTexUpload() {
        if (failTexUpload) error = GL_OUT_OF_MEMORY;
    }

    // Fence syncs: each stays unsignaled until signalFences, as a GPU still running the frame before it would.
    public static final int GL_SYNC_GPU_COMMANDS_COMPLETE = 0x9117;
    public static final int GL_ALREADY_SIGNALED = 0x911A;
    public static final int GL_TIMEOUT_EXPIRED = 0x911B;
    public static final int GL_CONDITION_SATISFIED = 0x911C;
    public static final int GL_WAIT_FAILED = 0x911D;
    private static final java.util.TreeMap<Long, Boolean> syncs = new java.util.TreeMap<>();
    private static long nextSync = 1;
    public static int flushCount;

    public static long glFenceSync(int condition, int flags) {
        long sync = nextSync++;
        syncs.put(sync, false);
        return sync;
    }
    public static int glClientWaitSync(long sync, int flags, long timeout) {
        Boolean signaled = syncs.get(sync);
        if (signaled == null) return GL_WAIT_FAILED;
        return signaled ? GL_ALREADY_SIGNALED : GL_TIMEOUT_EXPIRED;
    }
    public static void glDeleteSync(long sync) { syncs.remove(sync); }
    public static void glFlush() { flushCount++; }
    /** Signals the oldest n live fences, as the GPU finishing that many frames. */
    public static void signalFences(int n) {
        for (java.util.Map.Entry<Long, Boolean> e : syncs.entrySet()) {
            if (n == 0) break;
            if (!e.getValue()) {
                e.setValue(true);
                n--;
            }
        }
    }
    public static int liveSyncs() { return syncs.size(); }

    public static void glActiveTexture(int tex) {}
    public static void glAttachShader(int prog, int sh) {}
    public static void glBindBuffer(int target, int id) {}
    public static void glBindBufferBase(int target, int idx, int id) {}
    public static void glBindBufferRange(int target, int idx, int id, int off, int size) {}
    public static void glBindFramebuffer(int target, int id) {
        if (target != GL_DRAW_FRAMEBUFFER) readFramebuffer = id;
        if (target != GL_READ_FRAMEBUFFER) drawFramebuffer = id;
    }
    public static void glBindRenderbuffer(int target, int id) { renderbuffer = id; }
    public static void glBindSampler(int unit, int id) {}
    public static void glBindTexture(int target, int id) { boundTexture = id; }
    public static void glBindVertexArray(int id) {}
    public static void glBlendColor(float r, float g, float b, float a) {}
    public static void glBlendEquationSeparate(int a, int b) {}
    public static void glBlendFunc(int sfactor, int dfactor) {}
    public static void glBlendFuncSeparate(int a, int b, int c, int d) {}
    public static void glBlitFramebuffer(int a, int b, int c, int d, int e, int f, int g, int h, int mask, int filter) {
        if (drawFramebuffer == 0) {
            windowBlits++;
            if (failWindowBlits) error = 0x0502; // GL_INVALID_OPERATION
        }
    }
    public static void glBufferData(int target, int size, Buffer data, int usage) {
        if (failBufferData) error = GL_OUT_OF_MEMORY;
    }
    public static void glBufferSubData(int target, int off, int size, Buffer data) {}
    public static int glCheckFramebufferStatus(int target) { return GL_FRAMEBUFFER_COMPLETE; }
    public static void glClear(int mask) { clearCount++; }
    public static void glClearBufferfv(int buf, int drawbuffer, float[] val, int off) {}
    public static void glClearColor(float r, float g, float b, float a) {
        lastClearR = r; lastClearG = g; lastClearB = b; lastClearA = a;
    }
    public static void glClearDepthf(float d) {}
    public static void glClearStencil(int s) {}
    public static void glColorMask(boolean r, boolean g, boolean b, boolean a) {}
    public static void glCompileShader(int sh) {}
    public static void glCompressedTexImage2D(int a, int b, int c, int d, int e, int f, int g, Buffer data) {
        recordTexAlloc();
    }
    public static void glCompressedTexSubImage2D(int a, int b, int c, int d, int e, int f, int g, int h, Buffer data) {
        recordTexUpload();
    }
    public static void glCompressedTexSubImage3D(int a, int b, int c, int d, int e, int f, int g, int h, int i, int j, Buffer data) {
        recordTexUpload();
    }
    public static void glCopyBufferSubData(int a, int b, int c, int d, int e) {}
    public static int glCreateProgram() { createProgramCount++; int id = nextHandle++; livePrograms.add(id); return id; }
    public static int glCreateShader(int kind) { return nextHandle++; }
    public static void glCullFace(int mode) {}
    public static void glDeleteBuffers(int n, int[] ids, int off) { for (int i = 0; i < n; i++) liveBuffers.remove(ids[off + i]); }
    public static void glDeleteFramebuffers(int n, int[] ids, int off) {}
    public static void glDeleteProgram(int id) { livePrograms.remove(id); }
    public static void glDeleteRenderbuffers(int n, int[] ids, int off) { for (int i = 0; i < n; i++) renderbuffers.remove(ids[off + i]); }
    public static void glDeleteSamplers(int n, int[] ids, int off) {}
    public static void glDeleteShader(int id) {}
    public static void glDeleteTextures(int n, int[] ids, int off) {
        for (int i = 0; i < n; i++) {
            liveTextures.remove(ids[off + i]);
            noStorageTextures.remove(ids[off + i]);
        }
    }
    public static void glDeleteVertexArrays(int n, int[] ids, int off) {}
    public static void glDepthFunc(int fn) {}
    public static void glDepthMask(boolean flag) {}
    public static void glDepthRangef(float n, float f) {}
    public static void glDisable(int cap) {}
    public static void glDrawArrays(int mode, int first, int count) {
        drawArraysCount++;
        if (failNextDraw) {
            failNextDraw = false;
            error = GL_OUT_OF_MEMORY;
        }
    }
    public static void glDrawArraysInstanced(int mode, int first, int count, int inst) {}
    public static void glDrawBuffers(int n, int[] bufs, int off) {}
    public static void glDrawElements(int mode, int count, int type, int off) {}
    public static void glDrawElementsInstanced(int mode, int count, int type, int off, int inst) {}
    public static void glEnable(int cap) {}
    public static void glEnableVertexAttribArray(int i) {}
    public static void glFramebufferRenderbuffer(int a, int b, int c, int d) {}
    /** The color of each texture level a dispatch wrote, by levelKey. */
    static final java.util.Map<Long, byte[]> levels = new java.util.HashMap<>();
    static float uniform;
    private static long attached;
    static long levelKey(int texture, int level) { return (long) texture << 8 | level; }
    public static void glFramebufferTexture2D(int a, int b, int c, int d, int e) {
        if (d != 0 && noStorageTextures.contains(d)) attachedNoStorage = true;
        attached = levelKey(d, e);
    }
    public static void glFramebufferTextureLayer(int a, int b, int c, int d, int e) {
        if (c != 0 && noStorageTextures.contains(c)) attachedNoStorage = true;
    }
    public static void glFrontFace(int mode) {}
    public static void glGenBuffers(int n, int[] out, int off) {
        for (int i = 0; i < n; i++) {
            int id = nextHandle++;
            out[off + i] = id;
            liveBuffers.add(id);
        }
    }
    public static void glGenerateMipmap(int target) {}
    public static void glGenFramebuffers(int n, int[] out, int off) { for (int i = 0; i < n; i++) out[off + i] = nextHandle++; }
    public static void glGenRenderbuffers(int n, int[] out, int off) { for (int i = 0; i < n; i++) out[off + i] = nextHandle++; }
    public static void glGenSamplers(int n, int[] out, int off) { for (int i = 0; i < n; i++) out[off + i] = nextHandle++; }
    public static void glGenTextures(int n, int[] out, int off) {
        genTexturesCount += n;
        for (int i = 0; i < n; i++) {
            int id = nextHandle++;
            out[off + i] = id;
            liveTextures.add(id);
        }
    }
    public static void glGenVertexArrays(int n, int[] out, int off) { for (int i = 0; i < n; i++) out[off + i] = nextHandle++; }
    public static void glGetFloatv(int pname, float[] out, int off) { out[off] = 4f; }
    public static void glGetIntegerv(int pname, int[] out, int off) {
        switch (pname) {
            case GL_MAJOR_VERSION: out[off] = 3; break;
            case GL_MINOR_VERSION: out[off] = 1; break;
            case GL_MAX_TEXTURE_SIZE: out[off] = 4096; break;
            case GL_MAX_3D_TEXTURE_SIZE: out[off] = 256; break;
            case GL_MAX_UNIFORM_BLOCK_SIZE: out[off] = 16384; break;
            case GL_MAX_VERTEX_ATTRIBS: out[off] = 16; break;
            case GL_UNIFORM_BUFFER_OFFSET_ALIGNMENT: out[off] = 256; break;
            case GL_MAX_SAMPLES: out[off] = maxSamples; break;
            default: out[off] = 1; break;
        }
    }
    public static void glGetIntegeri_v(int target, int index, int[] out, int off) { out[off] = 256; }
    public static void glGetInteger64v(int pname, long[] out, int off) { out[off] = 128L << 20; }
    public static String glGetProgramInfoLog(int p) { return ""; }
    public static void glGetProgramiv(int p, int pname, int[] out, int off) {
        if (pname == GL_LINK_STATUS && failLinkProgram) {
            error = GL_OUT_OF_MEMORY;
            out[off] = 0;
            return;
        }
        out[off] = 1;
    }
    public static String glGetShaderInfoLog(int s) { return ""; }
    public static void glGetShaderiv(int s, int pname, int[] out, int off) { out[off] = 1; }
    public static String version = "OpenGL ES 3.2 stub";
    public static String glGetString(int name) { return name == GL_VERSION ? version : "stub"; }
    public static int glGetUniformBlockIndex(int p, String name) { return 0; }
    public static int glGetUniformLocation(int p, String name) { return 0; }
    public static void glLinkProgram(int p) { linkProgramCount++; }
    public static Buffer glMapBufferRange(int target, int off, int len, int access) { return null; }
    public static void glPixelStorei(int pname, int param) {}
    public static void glPolygonOffset(float f, float u) {}
    public static void glReadBuffer(int mode) {}
    public static void glReadPixels(int x, int y, int w, int h, int fmt, int typ, Buffer dst) {
        if (failReadPixels) {
            error = GL_OUT_OF_MEMORY;
            return;
        }
        byte[] px = levels.get(attached);
        if (px != null) ((java.nio.ByteBuffer) dst).put(px);
    }
    public static void glRenderbufferStorageMultisample(int t, int s, int f, int w, int h) {
        storageCalls++;
        if (failTexAlloc || w > maxRenderbufferSize) {
            error = GL_OUT_OF_MEMORY;
            return;
        }
        renderbuffers.put(renderbuffer, s + "x " + Integer.toHexString(f) + " " + w + "x" + h);
    }
    public static void glInvalidateFramebuffer(int target, int n, int[] attachments, int off) {}
    public static int glGetError() {
        int e = error;
        error = GL_NO_ERROR;
        return e;
    }
    public static void glSamplerParameterf(int s, int p, float v) {}
    public static void glSamplerParameteri(int s, int p, int v) {}
    public static void glScissor(int x, int y, int w, int h) {}
    public static void glShaderSource(int s, String src) {}
    public static void glTexImage2D(int a, int b, int c, int d, int e, int f, int g, int h, Buffer data) {
        recordTexAlloc();
    }
    public static void glTexParameteri(int a, int b, int c) {}
    public static void glTexStorage2D(int a, int b, int c, int d, int e) {
        recordTexAlloc();
    }
    public static void glTexStorage3D(int a, int b, int c, int d, int e, int f) {
        recordTexAlloc();
    }
    public static void glTexSubImage2D(int a, int b, int c, int d, int e, int f, int g, int h, Buffer data) {
        recordTexUpload();
    }
    public static void glTexSubImage2D(int a, int b, int c, int d, int e, int f, int g, int h, int off) {
        recordTexUpload();
    }
    public static void glTexSubImage3D(int a, int b, int c, int d, int e, int f, int g, int h, int i, int j, Buffer data) {
        recordTexUpload();
    }
    public static void glTexSubImage3D(int a, int b, int c, int d, int e, int f, int g, int h, int i, int j, int off) {
        recordTexUpload();
    }
    public static void glUniform1f(int loc, float v) { uniform = v; }
    public static void glUniform1i(int loc, int v) {}
    public static void glUniform2f(int loc, float x, float y) {}
    public static void glUniformBlockBinding(int p, int idx, int binding) {}
    public static boolean glUnmapBuffer(int target) { return true; }
    public static void glUseProgram(int p) {}
    public static void glVertexAttribDivisor(int i, int d) {}
    public static void glVertexAttribIPointer(int i, int s, int t, int st, int off) {}
    public static void glVertexAttribPointer(int i, int s, int t, boolean n, int st, int off) {}
    public static void glViewport(int x, int y, int w, int h) {}
}
