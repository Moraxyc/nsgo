package dev.oneo.nsgo;

import android.app.ActivityManager;
import android.content.Context;
import android.content.pm.ConfigurationInfo;
import android.graphics.Bitmap;
import android.graphics.BitmapFactory;
import android.graphics.ColorSpace;
import android.graphics.SurfaceTexture;
import android.opengl.EGL14;
import android.opengl.EGLConfig;
import android.opengl.EGLContext;
import android.opengl.EGLDisplay;
import android.opengl.EGLSurface;
import android.opengl.GLES30;
import android.opengl.GLES31;
import android.opengl.GLES31Ext;
import android.opengl.GLES32;
import android.opengl.GLUtils;
import android.os.Build;
import android.os.Handler;
import android.util.Log;
import android.view.TextureView;
import java.io.ByteArrayInputStream;
import java.io.ByteArrayOutputStream;
import java.io.DataInputStream;
import java.io.DataOutputStream;
import java.io.IOException;
import java.io.InputStream;
import java.nio.ByteBuffer;
import java.util.ArrayDeque;
import java.util.HashMap;
import java.util.Map;
import java.util.concurrent.ConcurrentHashMap;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;

/**
 * A 3D GPU view (driver.KindGPU, docs/architecture/gpu.md): a TextureView backed
 * by OpenGL ES 3.0 on the runtime's shared GL HandlerThread (ShaderNode). Go
 * compiles shaderir programs to GLSL ES 3.00 and streams compact binary GPU
 * frames off-commit over Protocol.EXT_GPU_FRAME; this view manages retained GL
 * buffers, textures, samplers, bind groups, pipelines, VAOs, and offscreen FBOs,
 * and reports lifecycle, resize, error, and readback events over Protocol.GPU_EVENT.
 * A frame carrying a done token is answered over Protocol.GPU_FRAME_DONE once a
 * fence sync placed after its commands has signaled, or at once if it was dropped,
 * so gpu.FrameFence waits for the GPU and bounds the frames in flight.
 */
final class GpuView extends TextureView implements TextureView.SurfaceTextureListener {
    private static final String TAG = "nsgo";

    // GL_EXT_texture_filter_anisotropic constants.
    private static final int GL_TEXTURE_MAX_ANISOTROPY_EXT = 0x84FE;
    private static final int GL_MAX_TEXTURE_MAX_ANISOTROPY_EXT = 0x84FF;

    // driver.GPUTextureFormat
    static final int FORMAT_UNDEFINED = 0;
    static final int FORMAT_RGBA8_UNORM = 1;
    static final int FORMAT_RGBA8_UNORM_SRGB = 2;
    static final int FORMAT_BGRA8_UNORM = 3;
    static final int FORMAT_RG8_UNORM = 4;
    static final int FORMAT_R8_UNORM = 5;
    static final int FORMAT_RGBA16_FLOAT = 6;
    static final int FORMAT_DEPTH24_PLUS = 7;
    static final int FORMAT_DEPTH24_PLUS_STENCIL8 = 8;
    static final int FORMAT_DEPTH32_FLOAT = 9;
    static final int FORMAT_BC1_RGBA_UNORM = 10;
    static final int FORMAT_BC1_RGBA_UNORM_SRGB = 11;
    static final int FORMAT_BC3_RGBA_UNORM = 12;
    static final int FORMAT_BC3_RGBA_UNORM_SRGB = 13;
    static final int FORMAT_BC7_RGBA_UNORM = 14;
    static final int FORMAT_BC7_RGBA_UNORM_SRGB = 15;
    static final int FORMAT_ETC2_RGB8_UNORM = 16;
    static final int FORMAT_ETC2_RGBA8_UNORM = 17;
    static final int FORMAT_ASTC_4X4_UNORM = 18;
    static final int FORMAT_ASTC_4X4_UNORM_SRGB = 19;
    static final int FORMAT_BGRA8_UNORM_SRGB = 20;
    static final int FORMAT_RG11B10_FLOAT = 21;
    static final int FORMAT_R32_FLOAT = 22;
    static final int FORMAT_RGBA32_FLOAT = 23;
    static final int FORMAT_R16_UNORM = 25;
    static final int FORMAT_RG16_UNORM = 26;
    static final int FORMAT_ETC2_RGB8_UNORM_SRGB = 28;
    static final int FORMAT_ETC2_RGBA8_UNORM_SRGB = 29;
    static final int FORMAT_BC6H_RGB_UFLOAT = 30;
    static final int FORMAT_BC6H_RGB_FLOAT = 31;
    static final int FORMAT_BC4_R_UNORM = 32;
    static final int FORMAT_BC5_RG_UNORM = 33;
    static final int FORMAT_EAC_R11_UNORM = 34;
    static final int FORMAT_EAC_RG11_UNORM = 35;
    static final int FORMAT_RGBA16_UNORM = 36;
    static final int FORMAT_R16_FLOAT = 37;
    static final int FORMAT_RG16_FLOAT = 38;

    // OpenGL ES compressed texture internal formats.
    static final int GL_R16_EXT = 0x822A;
    static final int GL_RG16_EXT = 0x822C;
    static final int GL_RGBA16_EXT = 0x805B;
    static final int GL_COMPRESSED_RGBA_S3TC_DXT1_EXT = 0x83F1;
    static final int GL_COMPRESSED_SRGB_ALPHA_S3TC_DXT1_EXT = 0x8C4D;
    static final int GL_COMPRESSED_RGBA_S3TC_DXT5_EXT = 0x83F3;
    static final int GL_COMPRESSED_SRGB_ALPHA_S3TC_DXT5_EXT = 0x8C4F;
    static final int GL_COMPRESSED_RGBA_BPTC_UNORM_EXT = 0x8E8C;
    static final int GL_COMPRESSED_SRGB_ALPHA_BPTC_UNORM_EXT = 0x8E8D;
    static final int GL_COMPRESSED_RGB_BPTC_SIGNED_FLOAT_EXT = 0x8E8E;
    static final int GL_COMPRESSED_RGB_BPTC_UNSIGNED_FLOAT_EXT = 0x8E8F;
    static final int GL_COMPRESSED_RED_RGTC1_EXT = 0x8DBB;
    static final int GL_COMPRESSED_RED_GREEN_RGTC2_EXT = 0x8DBD;
    static final int GL_COMPRESSED_R11_EAC = 0x9270;
    static final int GL_COMPRESSED_RG11_EAC = 0x9272;
    static final int GL_COMPRESSED_RGB8_ETC2 = 0x9274;
    static final int GL_COMPRESSED_SRGB8_ETC2 = 0x9275;
    static final int GL_COMPRESSED_RGBA8_ETC2_EAC = 0x9278;
    static final int GL_COMPRESSED_SRGB8_ALPHA8_ETC2_EAC = 0x9279;
    static final int GL_COMPRESSED_RGBA_ASTC_4x4_KHR = 0x93B0;
    static final int GL_COMPRESSED_SRGB8_ALPHA8_ASTC_4x4_KHR = 0x93D0;

    // driver.GPUTextureDimension
    static final int DIM_2D = 0;
    static final int DIM_CUBE = 1;
    static final int DIM_2D_ARRAY = 2;
    static final int DIM_3D = 3;

    // driver.GPUBufferUsage
    static final int BUF_VERTEX = 1 << 0;
    static final int BUF_INDEX = 1 << 1;
    static final int BUF_UNIFORM = 1 << 2;
    static final int BUF_STORAGE = 1 << 3;
    static final int BUF_COPY_DST = 1 << 5;

    // driver.GPUFilterMode
    static final int FILTER_NEAREST = 0;
    static final int FILTER_LINEAR = 1;

    // driver.GPUAddressMode
    static final int ADDR_CLAMP_TO_EDGE = 0;
    static final int ADDR_REPEAT = 1;
    static final int ADDR_MIRROR_REPEAT = 2;

    // driver.GPUCompareFunc
    static final int COMPARE_UNDEFINED = 0;
    static final int COMPARE_NEVER = 1;
    static final int COMPARE_LESS = 2;
    static final int COMPARE_EQUAL = 3;
    static final int COMPARE_LESS_EQUAL = 4;
    static final int COMPARE_GREATER = 5;
    static final int COMPARE_NOT_EQUAL = 6;
    static final int COMPARE_GREATER_EQUAL = 7;
    static final int COMPARE_ALWAYS = 8;

    // driver.GPUVertexFormat
    static final int VTX_FLOAT32 = 1;
    static final int VTX_FLOAT32X2 = 2;
    static final int VTX_FLOAT32X3 = 3;
    static final int VTX_FLOAT32X4 = 4;
    static final int VTX_SINT32 = 5;
    static final int VTX_SINT32X2 = 6;
    static final int VTX_SINT32X3 = 7;
    static final int VTX_SINT32X4 = 8;
    static final int VTX_UINT32 = 9;
    static final int VTX_UINT32X2 = 10;
    static final int VTX_UINT32X3 = 11;
    static final int VTX_UINT32X4 = 12;
    static final int VTX_UNORM8X4 = 13;

    // driver.GPUVertexStepMode
    static final int STEP_VERTEX = 0;
    static final int STEP_INSTANCE = 1;
    /** Steps by instance with a rate above 1, which follows. */
    static final int STEP_INSTANCE_RATE = 2;

    // driver.GPUIndexFormat
    static final int INDEX_UINT16 = 0;
    static final int INDEX_UINT32 = 1;

    // driver.GPUPrimitiveTopology
    static final int TOPO_TRIANGLE_LIST = 0;
    static final int TOPO_TRIANGLE_STRIP = 1;
    static final int TOPO_LINE_LIST = 2;
    static final int TOPO_LINE_STRIP = 3;
    static final int TOPO_POINT_LIST = 4;

    // driver.GPUFrontFace
    static final int FRONT_CCW = 0;
    static final int FRONT_CW = 1;

    // ROWS_UNIFORM is glsl.RowsUniform, and ROWS_DOWN its value in a pass that draws into a texture: every texture holds its top row first, whether a pass drew it or an upload or a compute pass wrote it, while the window's framebuffer keeps OpenGL's order, bottom row first.
    private static final String ROWS_UNIFORM = "nsgo_rows";
    private static final int ROWS_DOWN = -1;

    // driver.GPUCullMode
    static final int CULL_NONE = 0;
    static final int CULL_FRONT = 1;
    static final int CULL_BACK = 2;

    // driver.GPUBlendFactor
    static final int BLEND_ZERO = 0;
    static final int BLEND_ONE = 1;
    static final int BLEND_SRC = 2;
    static final int BLEND_ONE_MINUS_SRC = 3;
    static final int BLEND_SRC_ALPHA = 4;
    static final int BLEND_ONE_MINUS_SRC_ALPHA = 5;
    static final int BLEND_DST = 6;
    static final int BLEND_ONE_MINUS_DST = 7;
    static final int BLEND_DST_ALPHA = 8;
    static final int BLEND_ONE_MINUS_DST_ALPHA = 9;
    static final int BLEND_CONSTANT = 10;
    static final int BLEND_ONE_MINUS_CONSTANT = 11;

    // driver.GPUBlendOperation
    static final int BLEND_ADD = 0;
    static final int BLEND_SUBTRACT = 1;
    static final int BLEND_REVERSE_SUBTRACT = 2;
    static final int BLEND_MIN = 3;
    static final int BLEND_MAX = 4;

    // driver.GPULoadOp
    static final int LOAD_CLEAR = 0;
    static final int LOAD_LOAD = 1;

    // driver.GPUStoreOp
    static final int STORE_STORE = 0;
    static final int STORE_DISCARD = 1;

    // driver.GPUResourceOpKind
    static final int OP_CREATE_BUFFER = 1;
    static final int OP_WRITE_BUFFER = 2;
    static final int OP_DESTROY_BUFFER = 3;
    static final int OP_CREATE_TEXTURE = 4;
    static final int OP_WRITE_TEXTURE = 5;
    static final int OP_DESTROY_TEXTURE = 6;
    static final int OP_CREATE_SAMPLER = 7;
    static final int OP_DESTROY_SAMPLER = 8;
    static final int OP_CREATE_BIND_GROUP_LAYOUT = 9;
    static final int OP_DESTROY_BIND_GROUP_LAYOUT = 10;
    static final int OP_CREATE_BIND_GROUP = 11;
    static final int OP_DESTROY_BIND_GROUP = 12;
    static final int OP_CREATE_PIPELINE = 13;
    static final int OP_DESTROY_PIPELINE = 14;
    static final int OP_READ_TEXTURE = 15;
    static final int OP_CREATE_COMPUTE_PIPELINE = 16;
    static final int OP_DESTROY_COMPUTE_PIPELINE = 17;
    static final int OP_READ_BUFFER = 18;
    static final int OP_CREATE_TEXTURE_FROM_SOURCE = 21;

    // shaderir.StorageAccess
    static final int STORAGE_ACCESS_READ = 0;
    static final int STORAGE_ACCESS_WRITE = 1;
    static final int STORAGE_ACCESS_READ_WRITE = 2;

    static final int COMPUTE_DISPATCH_BARRIERS = GLES31.GL_SHADER_STORAGE_BARRIER_BIT
            | GLES31.GL_SHADER_IMAGE_ACCESS_BARRIER_BIT
            | GLES31.GL_COMMAND_BARRIER_BIT
            | GLES31.GL_TEXTURE_FETCH_BARRIER_BIT
            | GLES31.GL_UNIFORM_BARRIER_BIT;

    static final int COMPUTE_ALL_BARRIERS = GLES31.GL_VERTEX_ATTRIB_ARRAY_BARRIER_BIT
            | GLES31.GL_ELEMENT_ARRAY_BARRIER_BIT
            | GLES31.GL_UNIFORM_BARRIER_BIT
            | GLES31.GL_TEXTURE_FETCH_BARRIER_BIT
            | GLES31.GL_SHADER_IMAGE_ACCESS_BARRIER_BIT
            | GLES31.GL_COMMAND_BARRIER_BIT
            | GLES31.GL_PIXEL_BUFFER_BARRIER_BIT
            | GLES31.GL_TEXTURE_UPDATE_BARRIER_BIT
            | GLES31.GL_BUFFER_UPDATE_BARRIER_BIT
            | GLES31.GL_FRAMEBUFFER_BARRIER_BIT
            | GLES31.GL_SHADER_STORAGE_BARRIER_BIT;

    // driver.GPUCopyOpKind
    static final int COPY_BUFFER_TO_BUFFER = 1;
    static final int COPY_BUFFER_TO_TEXTURE = 2;
    static final int COPY_TEXTURE_TO_TEXTURE = 3;

    // driver.GPUCommandKind
    static final int CMD_SET_VIEWPORT = 1;
    static final int CMD_SET_SCISSOR = 2;
    static final int CMD_SET_PIPELINE = 3;
    static final int CMD_SET_BIND_GROUP = 4;
    static final int CMD_SET_VERTEX_BUFFER = 5;
    static final int CMD_SET_INDEX_BUFFER = 6;
    static final int CMD_SET_STENCIL_REFERENCE = 7;
    static final int CMD_SET_BLEND_CONSTANT = 8;
    static final int CMD_DRAW = 9;
    static final int CMD_DRAW_INDEXED = 10;
    static final int CMD_DRAW_INSTANCED = 11;
    static final int CMD_DRAW_INDEXED_INSTANCED = 12;
    static final int CMD_SET_COMPUTE_PIPELINE = 16;
    static final int CMD_DISPATCH = 17;
    static final int CMD_DISPATCH_INDIRECT = 18;
    static final int CMD_DRAW_INDIRECT = 19;
    static final int CMD_DRAW_INDEXED_INDIRECT = 20;

    // driver.GPUEventKind
    static final int EVENT_DEVICE_READY = 1;
    static final int EVENT_DEVICE_LOST = 2;
    static final int EVENT_RESIZE = 3;
    static final int EVENT_ERROR = 4;
    static final int EVENT_READBACK = 5;
    static final int EVENT_TEXTURE_SOURCE = 8;

    private static final ExecutorService decodePool = Executors.newFixedThreadPool(
            Math.max(2, Math.min(4, Runtime.getRuntime().availableProcessors())));

    // driver.GPUDeviceLostReason
    static final int LOST_UNKNOWN = 0;
    static final int LOST_RESET = 1;
    static final int LOST_DESTROYED = 2;
    static final int LOST_OUT_OF_MEMORY = 3;

    // driver.GPUErrorCode
    static final int ERR_UNSUPPORTED = 1;
    static final int ERR_INVALID_DESCRIPTOR = 2;
    static final int ERR_SHADER_COMPILE = 3;
    static final int ERR_OUT_OF_MEMORY = 4;
    static final int ERR_DEVICE_LOST = 5;
    static final int ERR_FAILED = 6;

    interface Reporter {
        void send(byte[] payload);
    }

    /** Active GpuViews indexed by (surfaceId, viewId) so EXT_GPU_FRAME bypasses the UI thread. */
    private static final ConcurrentHashMap<Long, GpuView> activeViews = new ConcurrentHashMap<>();

    static java.util.List<GpuView> snapshotActiveViews() {
        return new java.util.ArrayList<>(activeViews.values());
    }

    private static long viewKey(int surfaceId, int viewId) {
        return (((long) surfaceId) << 32) | (viewId & 0xffffffffL);
    }

    /** Reports whether this Android device advertises OpenGL ES 3.0+. */
    static boolean available(Context context) {
        if (context == null) return false;
        ActivityManager am = context.getSystemService(ActivityManager.class);
        if (am == null) return false;
        ConfigurationInfo info = am.getDeviceConfigurationInfo();
        return info != null && info.reqGlEsVersion >= 0x30000;
    }

    /** Routes a binary Protocol.EXT_GPU_FRAME directly to its target view's GL thread queue. subresources is whether its bind group entries carry a mip level and an array layer (Protocol.FEAT_GPU_BIND_GROUP_SUBRESOURCE). */
    static boolean dispatch(int surfaceId, int viewId, byte[] payload, boolean subresources) {
        GpuView view = activeViews.get(viewKey(surfaceId, viewId));
        if (view == null) return false;
        view.enqueueFrame(payload, subresources);
        return true;
    }

    // Retained GPU objects, accessed exclusively on the shared GL thread.
    private static final class BufferObj {
        final int glId;
        final int target;
        final long size;
        final long allocSize;
        final int usage;

        BufferObj(int glId, int target, long size, long allocSize, int usage) {
            this.glId = glId;
            this.target = target;
            this.size = size;
            this.allocSize = allocSize;
            this.usage = usage;
        }
    }

    private static final class TextureObj {
        final int glId;
        final int target;
        final int width, height, layers, mipLevels, sampleCount;
        final int format;
        final int internalFormat, pixelFormat, pixelType, bpp;
        final boolean isDepth;
        final boolean isCompressed;
        final boolean isRenderbuffer;

        TextureObj(int glId, int target, int width, int height, int layers, int mipLevels, int sampleCount,
                int format, int internalFormat, int pixelFormat, int pixelType, int bpp,
                boolean isDepth, boolean isCompressed, boolean isRenderbuffer) {
            this.glId = glId;
            this.target = target;
            this.width = width;
            this.height = height;
            this.layers = layers;
            this.mipLevels = mipLevels;
            this.sampleCount = sampleCount;
            this.format = format;
            this.internalFormat = internalFormat;
            this.pixelFormat = pixelFormat;
            this.pixelType = pixelType;
            this.bpp = bpp;
            this.isDepth = isDepth;
            this.isCompressed = isCompressed;
            this.isRenderbuffer = isRenderbuffer;
        }
    }

    private static final class BindGroupEntryObj {
        final int binding;
        final long bufferId;
        final long offset;
        final long size;
        final long textureId;
        final int mipLevel;
        final int arrayLayer;
        final long samplerId;

        BindGroupEntryObj(int binding, long bufferId, long offset, long size, long textureId, int mipLevel, int arrayLayer, long samplerId) {
            this.binding = binding;
            this.bufferId = bufferId;
            this.offset = offset;
            this.size = size;
            this.textureId = textureId;
            this.mipLevel = mipLevel;
            this.arrayLayer = arrayLayer;
            this.samplerId = samplerId;
        }
    }

    private static final class BindGroupObj {
        final long layoutId;
        final Map<Integer, BindGroupEntryObj> entries = new HashMap<>();

        BindGroupObj(long layoutId) {
            this.layoutId = layoutId;
        }
    }

    private static final class UniformBlockSlot {
        final int group, binding, slot;
        final String blockName;

        UniformBlockSlot(int group, int binding, String blockName, int slot) {
            this.group = group;
            this.binding = binding;
            this.blockName = blockName;
            this.slot = slot;
        }
    }

    private static final class SamplerPair {
        final String name;
        final int unit;
        final int texGroup, texBinding;
        final int sampGroup, sampBinding;
        final boolean hasSampler;

        SamplerPair(String name, int unit, int texGroup, int texBinding, int sampGroup, int sampBinding, boolean hasSampler) {
            this.name = name;
            this.unit = unit;
            this.texGroup = texGroup;
            this.texBinding = texBinding;
            this.sampGroup = sampGroup;
            this.sampBinding = sampBinding;
            this.hasSampler = hasSampler;
        }
    }

    private static final class StorageBufferSlot {
        final int group, binding, slot;

        StorageBufferSlot(int group, int binding, int slot) {
            this.group = group;
            this.binding = binding;
            this.slot = slot;
        }
    }

    private static final class StorageImageSlot {
        final int group, binding, slot, access;

        StorageImageSlot(int group, int binding, int slot, int access) {
            this.group = group;
            this.binding = binding;
            this.slot = slot;
            this.access = access;
        }
    }

    private static final class ComputePipelineObj {
        final int program;
        final UniformBlockSlot[] uniformBlocks;
        final StorageBufferSlot[] storageBuffers;
        final StorageImageSlot[] storageImages;
        final SamplerPair[] samplerPairs;

        ComputePipelineObj(int program, UniformBlockSlot[] uniformBlocks, StorageBufferSlot[] storageBuffers,
                StorageImageSlot[] storageImages, SamplerPair[] samplerPairs) {
            this.program = program;
            this.uniformBlocks = uniformBlocks;
            this.storageBuffers = storageBuffers;
            this.storageImages = storageImages;
            this.samplerPairs = samplerPairs;
        }
    }

    private static final class PendingReadback {
        final boolean isBuffer;
        final long id;
        final long readbackId;
        final boolean readSurface;
        final int mipLevel, arrayLayer, rx, ry, rw, rh;
        final long offset, size;

        PendingReadback(long texId, long readbackId, boolean readSurface,
                int mipLevel, int arrayLayer, int rx, int ry, int rw, int rh) {
            this.isBuffer = false;
            this.id = texId;
            this.readbackId = readbackId;
            this.readSurface = readSurface;
            this.mipLevel = mipLevel;
            this.arrayLayer = arrayLayer;
            this.rx = rx;
            this.ry = ry;
            this.rw = rw;
            this.rh = rh;
            this.offset = 0;
            this.size = 0;
        }

        PendingReadback(long bufId, long readbackId, long offset, long size) {
            this.isBuffer = true;
            this.id = bufId;
            this.readbackId = readbackId;
            this.readSurface = false;
            this.mipLevel = 0;
            this.arrayLayer = 0;
            this.rx = 0;
            this.ry = 0;
            this.rw = 0;
            this.rh = 0;
            this.offset = offset;
            this.size = size;
        }
    }

    private static final class VertexAttr {
        final int format;
        final long offset;
        final int location;

        VertexAttr(int format, long offset, int location) {
            this.format = format;
            this.offset = offset;
            this.location = location;
        }
    }

    private static final class VertexBufferLayout {
        final long stride;
        final int stepMode;
        /** Instances that share one element, or 0 to step by vertex. */
        final int divisor;
        final VertexAttr[] attrs;

        VertexBufferLayout(long stride, int stepMode, int divisor, VertexAttr[] attrs) {
            this.stride = stride;
            this.stepMode = stepMode;
            this.divisor = divisor;
            this.attrs = attrs;
        }
    }

    /** One color target's write mask and blend state. */
    private static final class ColorTarget {
        final int writeMask;
        final boolean blendEnabled;
        final int srcColor, dstColor, opColor;
        final int srcAlpha, dstAlpha, opAlpha;

        ColorTarget(int writeMask, boolean blendEnabled, int srcColor, int dstColor, int opColor,
                int srcAlpha, int dstAlpha, int opAlpha) {
            this.writeMask = writeMask;
            this.blendEnabled = blendEnabled;
            this.srcColor = srcColor;
            this.dstColor = dstColor;
            this.opColor = opColor;
            this.srcAlpha = srcAlpha;
            this.dstAlpha = dstAlpha;
            this.opAlpha = opAlpha;
        }
    }

    private static final class PipelineObj {
        final int program;
        final int vao;
        final int rowsLoc;
        final UniformBlockSlot[] uniformBlocks;
        final StorageBufferSlot[] storageBuffers;
        final StorageImageSlot[] storageImages;
        final SamplerPair[] samplerPairs;
        final VertexBufferLayout[] vertexBuffers;
        final int glTopology;
        final int glFrontFace;
        final int cullMode;
        final boolean depthEnabled;
        final boolean depthWrite;
        final int glDepthCompare;
        final int depthBias;
        final float depthBiasSlopeScale;
        final ColorTarget[] targets;

        PipelineObj(int program, int vao, int rowsLoc, UniformBlockSlot[] uniformBlocks, StorageBufferSlot[] storageBuffers,
                StorageImageSlot[] storageImages, SamplerPair[] samplerPairs,
                VertexBufferLayout[] vertexBuffers, int glTopology, int glFrontFace, int cullMode,
                boolean depthEnabled, boolean depthWrite, int glDepthCompare, int depthBias, float depthBiasSlopeScale,
                ColorTarget[] targets) {
            this.program = program;
            this.vao = vao;
            this.rowsLoc = rowsLoc;
            this.uniformBlocks = uniformBlocks;
            this.storageBuffers = storageBuffers;
            this.storageImages = storageImages;
            this.samplerPairs = samplerPairs;
            this.vertexBuffers = vertexBuffers;
            this.glTopology = glTopology;
            this.glFrontFace = glFrontFace;
            this.cullMode = cullMode;
            this.depthEnabled = depthEnabled;
            this.depthWrite = depthWrite;
            this.glDepthCompare = glDepthCompare;
            this.depthBias = depthBias;
            this.depthBiasSlopeScale = depthBiasSlopeScale;
            this.targets = targets;
        }
    }

    private final int surfaceId;
    private final int viewId;
    private final Reporter reporter;
    private final Reporter frameDone;
    private volatile boolean destroyed;

    // View configuration from ItemGPU.
    private volatile int requestedColorFormat = FORMAT_RGBA8_UNORM;
    private volatile int requestedDepthFormat = FORMAT_UNDEFINED;
    private volatile int requestedSampleCount = 1;

    // GL-thread-only state.
    private SurfaceTexture activeSurfaceTexture;
    private EGLSurface eglSurface;
    private int eglContextGen;
    private boolean lostWasReady;
    private int lostGeneration;
    private int width, height;
    private int generation;
    private boolean ready;
    private boolean outOfMemory;
    private boolean memoryReported;
    private boolean anisotropySupported;
    private boolean drawIndirectSupported;
    private int maxColorAttachments = 1;
    private boolean es32; // which has indexed blending and image copies without an extension
    private boolean computeSupported;
    /** What bindsImageLevels found, once a view asked: one driver serves the process. */
    private static Boolean imageLevelsBind;
    private boolean computeDirty;
    private float maxAnisotropy = 1f;
    private int maxSamples = 1;
    private int offscreenFbo;
    private int readFbo;
    private int drawFbo;
    private int maxAttachedColors;
    private final int[] surfaceColorId = new int[8];
    private final boolean[] surfaceColorIsRb = new boolean[8];
    private final int[] surfaceColorW = new int[8];
    private final int[] surfaceColorH = new int[8];
    private final int[] surfaceColorSamples = new int[8];
    private int surfaceBlitTex;
    private int surfaceBlitW;
    private int surfaceBlitH;
    private int surfaceBlitProgram;
    private int surfaceBlitVao;
    private int surfaceBlitFlipLoc;
    // What passes draw into instead of the window's framebuffer when the view asked for 4 samples: renderbuffers of msaaW by msaaH pixels, and the texture they resolve into for the window and readbacks. They hold their top row first, as textures do, so that a pass can bring textures of its own beside them. msaaFbo is 0 when the view has 1 sample, or when buffers of its size could not be had.
    private int msaaFbo, msaaColorRb, msaaDepthRb, msaaResolveFbo, msaaResolveTex;
    private int msaaW, msaaH;
    private boolean msaaDirty; // drawn into since it was last resolved
    /** The samples a pixel the ready event reported, 1 or 4. */
    private int surfaceSamples = 1;
    // Frames run whose fence syncs the GPU has yet to pass, oldest first, each {sync, done token} (GL thread only).
    private final ArrayDeque<long[]> pendingFences = new ArrayDeque<>();
    private boolean fencePollPosted;
    private final Runnable fencePoll = this::pollFencesLater;

    private final Map<Long, BufferObj> buffers = new HashMap<>();
    private final Map<Long, TextureObj> textures = new HashMap<>();
    private final Map<Long, Integer> samplers = new HashMap<>();
    private final Map<Long, Map<Integer, Integer>> bindGroupLayoutDynSlots = new HashMap<>();
    private final Map<Long, BindGroupObj> bindGroups = new HashMap<>();
    private final Map<Long, PipelineObj> pipelines = new HashMap<>();
    private final Map<Long, ComputePipelineObj> computePipelines = new HashMap<>();

    GpuView(Context context, int surfaceId, int viewId, Reporter reporter, Reporter frameDone) {
        super(context);
        this.surfaceId = surfaceId;
        this.viewId = viewId;
        this.reporter = reporter;
        this.frameDone = frameDone;
        setOpaque(false);
        setSurfaceTextureListener(this);
        activeViews.put(viewKey(surfaceId, viewId), this);
    }

    /** Configures swapchain color/depth formats and sample count from ItemGPU. */
    void configure(int colorFormat, int depthFormat, int sampleCount) {
        this.requestedColorFormat = colorFormat != FORMAT_UNDEFINED ? colorFormat : FORMAT_RGBA8_UNORM;
        this.requestedDepthFormat = depthFormat;
        this.requestedSampleCount = Math.max(sampleCount, 1);
    }

    /** Releases all GL resources and stops accepting frames when unmounted. */
    void destroy() {
        destroyed = true;
        activeViews.remove(viewKey(surfaceId, viewId), this);
        Handler gl = ShaderNode.glHandler();
        gl.post(() -> {
            activeSurfaceTexture = null;
            releaseSurfaceAndResources(false);
        });
    }

    private void enqueueFrame(byte[] payload, boolean subresources) {
        if (destroyed) {
            dropped(payload, frameDone);
            return;
        }
        ShaderNode.glHandler().post(() -> executeFrame(payload, subresources));
    }

    /** Answers the done token of a frame that no view will run. */
    static void dropped(byte[] frame, Reporter frameDone) {
        long token = Protocol.gpuDoneToken(frame);
        if (token != 0) sendFrameDone(frameDone, token);
    }

    private static void sendFrameDone(Reporter frameDone, long token) {
        frameDone.send(ByteBuffer.allocate(8).putLong(token).array());
    }

    @Override
    public void onSurfaceTextureAvailable(SurfaceTexture texture, int w, int h) {
        ShaderNode.glHandler().post(() -> {
            if (destroyed) {
                texture.release();
                return;
            }
            activeSurfaceTexture = texture;
            initSurface(texture, w, h, true);
        });
    }

    private void initSurface(SurfaceTexture texture, int w, int h, boolean retryOnLost) {
        if (destroyed || texture == null) return;
        width = Math.max(w, 1);
        height = Math.max(h, 1);
        if (ShaderNode.glFailed()) {
            emitError(generation, ERR_UNSUPPORTED, "OpenGL ES 3.0 context unavailable");
            return;
        }
        EGLDisplay display = ShaderNode.eglDisplay();
        EGLConfig config = ShaderNode.eglConfig();
        EGLContext context = ShaderNode.eglContext();
        if (display == null || config == null || context == null || context == EGL14.EGL_NO_CONTEXT) {
            emitError(generation, ERR_UNSUPPORTED, "OpenGL ES 3.0 EGL display or context not initialized");
            return;
        }
        EGLSurface s = EGL14.eglCreateWindowSurface(display, config, texture, new int[] {EGL14.EGL_NONE}, 0);
        if (s == null || s == EGL14.EGL_NO_SURFACE) {
            emitError(generation, ERR_FAILED, "eglCreateWindowSurface failed: 0x" + Integer.toHexString(EGL14.eglGetError()));
            return;
        }
        if (!EGL14.eglMakeCurrent(display, s, s, context)) {
            int err = EGL14.eglGetError();
            EGL14.eglDestroySurface(display, s);
            if (err == EGL14.EGL_CONTEXT_LOST) {
                if (retryOnLost) {
                    ShaderNode.recreateContext(this);
                } else {
                    emitDeviceLost(generation, LOST_RESET, "EGL_CONTEXT_LOST");
                }
            } else {
                emitError(generation, ERR_FAILED, "eglMakeCurrent failed: 0x" + Integer.toHexString(err));
            }
            return;
        }
        eglSurface = s;
        eglContextGen = ShaderNode.eglGeneration();
        generation++;
        ready = true;
        outOfMemory = false;
        memoryReported = false;

        int maxTex = Math.max(glInt(GLES30.GL_MAX_TEXTURE_SIZE, 4096), 2048);
        int max3D = Math.max(glInt(GLES30.GL_MAX_3D_TEXTURE_SIZE, 256), 256);
        long maxUbo = Math.max(glInt(GLES30.GL_MAX_UNIFORM_BLOCK_SIZE, 16384), 16384);
        int maxAttribs = Math.max(glInt(GLES30.GL_MAX_VERTEX_ATTRIBS, 16), 16);
        int uboAlign = Math.max(glInt(GLES30.GL_UNIFORM_BUFFER_OFFSET_ALIGNMENT, 256), 1);
        maxSamples = Math.max(glInt(GLES30.GL_MAX_SAMPLES, 1), 1);
        int glMajor = glInt(GLES30.GL_MAJOR_VERSION, 3);
        int glMinor = glInt(GLES30.GL_MINOR_VERSION, 0);
        boolean es31 = glMajor > 3 || (glMajor == 3 && glMinor >= 1);
        drawIndirectSupported = es31;
        String exts = GLES30.glGetString(GLES30.GL_EXTENSIONS);
        // A device that shares one blend state between draw buffers draws to one.
        es32 = glMajor > 3 || (glMajor == 3 && glMinor >= 2);
        boolean indexedBlend = es32
                || (es31 && exts != null && exts.contains("GL_EXT_draw_buffers_indexed"));
        maxColorAttachments = indexedBlend ? Math.max(1, Math.min(8, Math.min(
                glInt(GLES30.GL_MAX_DRAW_BUFFERS, 1), glInt(GLES30.GL_MAX_COLOR_ATTACHMENTS, 1)))) : 1;
        int maxComputeSSBO = es31 ? glInt(GLES31.GL_MAX_COMPUTE_SHADER_STORAGE_BLOCKS, 0) : 0;
        int maxComputeImages = es31 ? glInt(GLES31.GL_MAX_COMPUTE_IMAGE_UNIFORMS, 0) : 0;
        int maxImageUnits = es31 ? glInt(GLES31.GL_MAX_IMAGE_UNITS, 0) : 0;
        computeSupported = es31 && maxComputeSSBO > 0;
        boolean storageTextures = computeSupported && maxComputeImages > 0 && maxImageUnits > 0;
        if (storageTextures && imageLevelsBind == null) imageLevelsBind = bindsImageLevels(GLES30.glGetString(GLES30.GL_VERSION));
        boolean storageSubresources = storageTextures && imageLevelsBind;
        long maxBuf = 256L << 20;
        long maxSSBO = 128L << 20;
        int wgSizeX = 256, wgSizeY = 256, wgSizeZ = 64, wgInvocations = 256, wgCount = 65535;
        if (computeSupported) {
            long queriedSSBO = glLong(GLES31.GL_MAX_SHADER_STORAGE_BLOCK_SIZE, maxSSBO);
            if (queriedSSBO > 0) {
                long cap = (1L << 31) - 4L;
                maxSSBO = Math.min(queriedSSBO, cap);
                if (maxSSBO > maxBuf) maxBuf = maxSSBO;
            }
            int ssboAlign = glInt(GLES31.GL_SHADER_STORAGE_BUFFER_OFFSET_ALIGNMENT, 0);
            if (ssboAlign > uboAlign) uboAlign = ssboAlign;
            wgSizeX = glIntIndexed(GLES31.GL_MAX_COMPUTE_WORK_GROUP_SIZE, 0, wgSizeX);
            wgSizeY = glIntIndexed(GLES31.GL_MAX_COMPUTE_WORK_GROUP_SIZE, 1, wgSizeY);
            wgSizeZ = glIntIndexed(GLES31.GL_MAX_COMPUTE_WORK_GROUP_SIZE, 2, wgSizeZ);
            wgInvocations = glInt(GLES31.GL_MAX_COMPUTE_WORK_GROUP_INVOCATIONS, wgInvocations);
            int cx = glIntIndexed(GLES31.GL_MAX_COMPUTE_WORK_GROUP_COUNT, 0, wgCount);
            int cy = glIntIndexed(GLES31.GL_MAX_COMPUTE_WORK_GROUP_COUNT, 1, wgCount);
            int cz = glIntIndexed(GLES31.GL_MAX_COMPUTE_WORK_GROUP_COUNT, 2, wgCount);
            wgCount = Math.min(cx, Math.min(cy, cz));
        }
        anisotropySupported = exts != null && exts.contains("GL_EXT_texture_filter_anisotropic");
        if (anisotropySupported) {
            float[] aniso = new float[1];
            GLES30.glGetFloatv(GL_MAX_TEXTURE_MAX_ANISOTROPY_EXT, aniso, 0);
            maxAnisotropy = Math.max(1f, aniso[0]);
        }
        boolean msaa4x = maxSamples >= 4;
        String glVendor = GLES30.glGetString(GLES30.GL_VENDOR);
        String glRenderer = GLES30.glGetString(GLES30.GL_RENDERER);
        boolean compETC2 = true; // Core in OpenGL ES 3.0.
        boolean compASTC = (glMajor > 3 || (glMajor == 3 && glMinor >= 2))
                || (exts != null && exts.contains("GL_KHR_texture_compression_astc_ldr"));
        boolean compBC = exts != null
                && exts.contains("GL_EXT_texture_compression_s3tc")
                && exts.contains("GL_EXT_texture_compression_s3tc_srgb")
                && exts.contains("GL_EXT_texture_compression_bptc");
        boolean compRGTC = exts != null && exts.contains("GL_EXT_texture_compression_rgtc");
        // What gpu.go's glFormatUsages reads: linear filtering of, drawing to, and blending into float textures, that this maps R16_FLOAT and RG16_FLOAT, and 16-bit normalized textures.
        int floatCaps = (exts != null && exts.contains("GL_OES_texture_float_linear") ? 1 : 0)
                | (es32 || (exts != null && exts.contains("GL_EXT_color_buffer_float")) ? 2 : 0)
                | (exts != null && exts.contains("GL_EXT_float_blend") ? 4 : 0)
                | 8
                | (exts != null && exts.contains("GL_EXT_texture_norm16") ? 16 : 0);
        surfaceSamples = msaa4x && requestedSampleCount == 4 && ensureMsaa() && presentsMsaa() ? 4 : 1;
        if (surfaceSamples == 1) releaseMsaa();
        emitDeviceReady(generation, width, height, FORMAT_RGBA8_UNORM,
                maxTex, max3D, maxBuf, maxUbo, 4, 8, maxAttribs, uboAlign,
                computeSupported, computeSupported, msaa4x, true, anisotropySupported, true,
                glVendor, glRenderer, compETC2, compASTC, compBC, compRGTC,
                storageTextures, storageSubresources, maxSSBO, wgSizeX, wgSizeY, wgSizeZ, wgInvocations, wgCount,
                maxColorAttachments, floatCaps, surfaceSamples);
    }

    @Override
    public void onSurfaceTextureSizeChanged(SurfaceTexture texture, int w, int h) {
        ShaderNode.glHandler().post(() -> {
            if (destroyed || !ready) return;
            width = Math.max(w, 1);
            height = Math.max(h, 1);
            emitResize(generation, width, height);
        });
    }

    @Override
    public boolean onSurfaceTextureDestroyed(SurfaceTexture texture) {
        ShaderNode.glHandler().post(() -> {
            if (activeSurfaceTexture == texture) activeSurfaceTexture = null;
            releaseSurfaceAndResources(!destroyed);
            texture.release();
        });
        return false;
    }

    @Override
    public void onSurfaceTextureUpdated(SurfaceTexture texture) {}

    /** Releases all GL objects and destroys the EGLSurface on the GL thread. */
    private void releaseSurfaceAndResources(boolean notifyLost) {
        EGLSurface s = eglSurface;
        boolean wasReady = ready;
        int lostGen = generation;
        eglSurface = null;
        ready = false;
        outOfMemory = false;
        memoryReported = false;

        EGLDisplay display = ShaderNode.eglDisplay();
        EGLContext context = ShaderNode.eglContext();
        if (s != null && display != null && context != null && context != EGL14.EGL_NO_CONTEXT) {
            if (EGL14.eglMakeCurrent(display, s, s, context)) {
                completeFences(true);
                deleteAllGlObjects();
                EGL14.eglMakeCurrent(display, EGL14.EGL_NO_SURFACE, EGL14.EGL_NO_SURFACE, EGL14.EGL_NO_CONTEXT);
            } else {
                clearObjectMaps();
            }
            EGL14.eglDestroySurface(display, s);
        } else {
            clearObjectMaps();
        }
        completeFences(false);
        if (notifyLost && wasReady) {
            emitDeviceLost(lostGen, LOST_DESTROYED, "surface texture destroyed");
        }
    }

    private void deleteAllGlObjects() {
        if (!buffers.isEmpty()) {
            int[] ids = new int[buffers.size()];
            int i = 0;
            for (BufferObj b : buffers.values()) ids[i++] = b.glId;
            GLES30.glDeleteBuffers(ids.length, ids, 0);
        }
        if (!textures.isEmpty()) {
            int[] texIds = new int[textures.size()];
            int[] rbIds = new int[textures.size()];
            int tc = 0, rc = 0;
            for (TextureObj t : textures.values()) {
                if (t.isRenderbuffer) rbIds[rc++] = t.glId;
                else texIds[tc++] = t.glId;
            }
            if (tc > 0) GLES30.glDeleteTextures(tc, texIds, 0);
            if (rc > 0) GLES30.glDeleteRenderbuffers(rc, rbIds, 0);
        }
        if (!samplers.isEmpty()) {
            int[] ids = new int[samplers.size()];
            int i = 0;
            for (int id : samplers.values()) ids[i++] = id;
            GLES30.glDeleteSamplers(ids.length, ids, 0);
        }
        if (!pipelines.isEmpty()) {
            int[] vaos = new int[pipelines.size()];
            int i = 0;
            for (PipelineObj p : pipelines.values()) {
                if (p.program != 0) GLES30.glDeleteProgram(p.program);
                vaos[i++] = p.vao;
            }
            GLES30.glDeleteVertexArrays(vaos.length, vaos, 0);
        }
        if (!computePipelines.isEmpty()) {
            for (ComputePipelineObj cp : computePipelines.values()) {
                if (cp.program != 0) GLES30.glDeleteProgram(cp.program);
            }
        }
        int[] fbos = new int[3];
        int fboCount = 0;
        if (offscreenFbo != 0) { fbos[fboCount++] = offscreenFbo; offscreenFbo = 0; }
        if (readFbo != 0) { fbos[fboCount++] = readFbo; readFbo = 0; }
        if (drawFbo != 0) { fbos[fboCount++] = drawFbo; drawFbo = 0; }
        if (fboCount > 0) GLES30.glDeleteFramebuffers(fboCount, fbos, 0);
        for (int i = 0; i < surfaceColorId.length; i++) {
            if (surfaceColorId[i] != 0) {
                if (surfaceColorIsRb[i]) {
                    GLES30.glDeleteRenderbuffers(1, new int[] {surfaceColorId[i]}, 0);
                } else {
                    GLES30.glDeleteTextures(1, new int[] {surfaceColorId[i]}, 0);
                }
                surfaceColorId[i] = 0;
            }
        }
        if (surfaceBlitTex != 0) {
            GLES30.glDeleteTextures(1, new int[] {surfaceBlitTex}, 0);
            surfaceBlitTex = 0;
        }
        if (surfaceBlitProgram != 0) {
            GLES30.glDeleteProgram(surfaceBlitProgram);
            surfaceBlitProgram = 0;
        }
        if (surfaceBlitVao != 0) {
            GLES30.glDeleteVertexArrays(1, new int[] {surfaceBlitVao}, 0);
            surfaceBlitVao = 0;
        }
        releaseMsaa();
        clearObjectMaps();
    }

    private void clearObjectMaps() {
        buffers.clear();
        textures.clear();
        samplers.clear();
        bindGroupLayoutDynSlots.clear();
        bindGroups.clear();
        pipelines.clear();
        computePipelines.clear();
        computeDirty = false;
        offscreenFbo = 0;
        readFbo = 0;
        drawFbo = 0;
        maxAttachedColors = 0;
        for (int i = 0; i < surfaceColorId.length; i++) {
            surfaceColorId[i] = 0;
            surfaceColorIsRb[i] = false;
            surfaceColorW[i] = 0;
            surfaceColorH[i] = 0;
            surfaceColorSamples[i] = 0;
        }
        surfaceBlitTex = 0;
        surfaceBlitW = 0;
        surfaceBlitH = 0;
        surfaceBlitProgram = 0;
        surfaceBlitVao = 0;
        forgetMsaa();
    }

    /** Makes the buffers a view of 4 samples draws into, at the view's size, and reports whether it has them. A size that failed is not tried again. */
    private boolean ensureMsaa() {
        if (msaaW == width && msaaH == height) return msaaFbo != 0;
        releaseMsaa();
        msaaW = width;
        msaaH = height;
        clearGlErrors();
        int[] ids = new int[2];
        GLES30.glGenRenderbuffers(1, ids, 0);
        msaaColorRb = ids[0];
        GLES30.glBindRenderbuffer(GLES30.GL_RENDERBUFFER, msaaColorRb);
        GLES30.glRenderbufferStorageMultisample(GLES30.GL_RENDERBUFFER, 4, GLES30.GL_RGBA8, msaaW, msaaH);
        int depthFormat = requestedDepthFormat;
        if (depthFormat != FORMAT_UNDEFINED) {
            GLES30.glGenRenderbuffers(1, ids, 0);
            msaaDepthRb = ids[0];
            GLES30.glBindRenderbuffer(GLES30.GL_RENDERBUFFER, msaaDepthRb);
            GLES30.glRenderbufferStorageMultisample(GLES30.GL_RENDERBUFFER, 4,
                    depthFormat == FORMAT_DEPTH32_FLOAT ? GLES30.GL_DEPTH_COMPONENT32F : GLES30.GL_DEPTH24_STENCIL8, msaaW, msaaH);
        }
        GLES30.glBindRenderbuffer(GLES30.GL_RENDERBUFFER, 0);
        GLES30.glGenTextures(1, ids, 0);
        msaaResolveTex = ids[0];
        GLES30.glBindTexture(GLES30.GL_TEXTURE_2D, msaaResolveTex);
        GLES30.glTexStorage2D(GLES30.GL_TEXTURE_2D, 1, GLES30.GL_RGBA8, msaaW, msaaH);
        GLES30.glBindTexture(GLES30.GL_TEXTURE_2D, 0);
        if (hasGlError()) {
            releaseMsaa();
            msaaW = width;
            msaaH = height;
            return false;
        }

        GLES30.glGenFramebuffers(2, ids, 0);
        msaaFbo = ids[0];
        msaaResolveFbo = ids[1];
        GLES30.glBindFramebuffer(GLES30.GL_FRAMEBUFFER, msaaResolveFbo);
        GLES30.glFramebufferTexture2D(GLES30.GL_FRAMEBUFFER, GLES30.GL_COLOR_ATTACHMENT0, GLES30.GL_TEXTURE_2D, msaaResolveTex, 0);
        boolean ok = GLES30.glCheckFramebufferStatus(GLES30.GL_FRAMEBUFFER) == GLES30.GL_FRAMEBUFFER_COMPLETE;
        GLES30.glBindFramebuffer(GLES30.GL_FRAMEBUFFER, msaaFbo);
        GLES30.glFramebufferRenderbuffer(GLES30.GL_FRAMEBUFFER, GLES30.GL_COLOR_ATTACHMENT0, GLES30.GL_RENDERBUFFER, msaaColorRb);
        attachMsaaDepth();
        ok &= GLES30.glCheckFramebufferStatus(GLES30.GL_FRAMEBUFFER) == GLES30.GL_FRAMEBUFFER_COMPLETE;
        if (ok) {
            // A pass may load what no pass has drawn yet.
            GLES30.glDisable(GLES30.GL_SCISSOR_TEST);
            GLES30.glColorMask(true, true, true, true);
            GLES30.glDepthMask(true);
            GLES30.glClearColor(0f, 0f, 0f, 0f);
            GLES30.glClearDepthf(1f);
            GLES30.glClearStencil(0);
            GLES30.glClear(GLES30.GL_COLOR_BUFFER_BIT | GLES30.GL_DEPTH_BUFFER_BIT | GLES30.GL_STENCIL_BUFFER_BIT);
            msaaDirty = true;
        }
        GLES30.glBindFramebuffer(GLES30.GL_FRAMEBUFFER, 0);
        if (ok && !hasGlError()) return true;
        releaseMsaa();
        msaaW = width;
        msaaH = height;
        return false;
    }

    /** Attaches the view's own 4x depth buffer, if it has one, to the framebuffer now bound. */
    private void attachMsaaDepth() {
        if (msaaDepthRb == 0) return;
        GLES30.glFramebufferRenderbuffer(GLES30.GL_FRAMEBUFFER,
                requestedDepthFormat == FORMAT_DEPTH32_FLOAT ? GLES30.GL_DEPTH_ATTACHMENT : GLES30.GL_DEPTH_STENCIL_ATTACHMENT,
                GLES30.GL_RENDERBUFFER, msaaDepthRb);
    }

    /** Whether the driver resolves the 4x buffers into the window's framebuffer, found by doing it. */
    private boolean presentsMsaa() {
        clearGlErrors();
        presentMsaa();
        return GLES30.glGetError() == GLES30.GL_NO_ERROR;
    }

    private static void clearGlErrors() {
        // Bounded, as a lost context may report its loss forever.
        for (int i = 0; i < 16 && GLES30.glGetError() != GLES30.GL_NO_ERROR; i++) {}
    }

    private static boolean hasGlError() {
        boolean failed = false;
        // Bounded, as a lost context may report its loss forever.
        for (int i = 0; i < 16; i++) {
            int err = GLES30.glGetError();
            if (err == GLES30.GL_NO_ERROR) return failed;
            failed = true;
        }
        return failed;
    }

    /**
     * Reports whether OpenGL ES ran out of memory at any time so far on this view.
     * What its objects then hold is undefined and drivers may crash drawing with them (#5506),
     * so this view draws nothing from there on and reports the device lost.
     */
    private boolean ranOutOfMemory() {
        if (ShaderNode.glRanOutOfMemory()) {
            outOfMemory = true;
        }
        return outOfMemory;
    }

    /** Whether a resource op allocates GPU memory that subsequent commands draw with. */
    private static boolean opAllocates(int kind) {
        switch (kind) {
            case OP_CREATE_BUFFER:
            case OP_CREATE_TEXTURE:
            case OP_WRITE_TEXTURE:
            case OP_CREATE_PIPELINE:
            case OP_CREATE_COMPUTE_PIPELINE:
                return true;
            default:
                return false;
        }
    }

    /**
     * Reports ERR_OUT_OF_MEMORY once, fails any pending readbacks in the refused frame, frees
     * retained GL objects (the shared EGL context stays alive), and emits
     * EVENT_DEVICE_LOST(LOST_OUT_OF_MEMORY) once (#5506).
     */
    private void loseOutOfMemory(java.util.List<PendingReadback> pendingReads) {
        int lostGen = generation;
        if (!memoryReported) {
            memoryReported = true;
            emitError(lostGen, ERR_OUT_OF_MEMORY, ShaderNode.OOM_MESSAGE);
        }
        if (pendingReads != null) {
            for (PendingReadback rb : pendingReads) {
                emitReadback(lostGen, rb.readbackId, ShaderNode.OOM_MESSAGE, new byte[0]);
            }
        }
        if (ready) {
            ready = false;
            completeFences(true);
            deleteAllGlObjects();
            emitDeviceLost(lostGen, LOST_OUT_OF_MEMORY, ShaderNode.OOM_MESSAGE);
        }
    }

    /** Brings msaaResolveTex up to what passes drew. */
    private void resolveMsaa() {
        if (!msaaDirty) return;
        msaaDirty = false;
        GLES30.glDisable(GLES30.GL_SCISSOR_TEST);
        GLES30.glBindFramebuffer(GLES30.GL_READ_FRAMEBUFFER, msaaFbo);
        GLES30.glBindFramebuffer(GLES30.GL_DRAW_FRAMEBUFFER, msaaResolveFbo);
        GLES30.glBlitFramebuffer(0, 0, msaaW, msaaH, 0, 0, msaaW, msaaH, GLES30.GL_COLOR_BUFFER_BIT, GLES30.GL_NEAREST);
    }

    /** Copies what the 4x buffers hold to the window's framebuffer, whose first row is its bottom one. */
    private void presentMsaa() {
        if (msaaDepthRb != 0 && msaaDirty) {
            // Depth does not outlive a frame, as eglSwapBuffers keeps none, so a tiled GPU need not write it to memory.
            GLES30.glBindFramebuffer(GLES30.GL_FRAMEBUFFER, msaaFbo);
            int[] depth = requestedDepthFormat == FORMAT_DEPTH32_FLOAT ? new int[] {GLES30.GL_DEPTH_ATTACHMENT}
                    : new int[] {GLES30.GL_DEPTH_ATTACHMENT, GLES30.GL_STENCIL_ATTACHMENT};
            GLES30.glInvalidateFramebuffer(GLES30.GL_FRAMEBUFFER, depth.length, depth, 0);
        }
        resolveMsaa();
        GLES30.glDisable(GLES30.GL_SCISSOR_TEST);
        GLES30.glBindFramebuffer(GLES30.GL_READ_FRAMEBUFFER, msaaResolveFbo);
        GLES30.glBindFramebuffer(GLES30.GL_DRAW_FRAMEBUFFER, 0);
        GLES30.glBlitFramebuffer(0, msaaH, msaaW, 0, 0, 0, msaaW, msaaH, GLES30.GL_COLOR_BUFFER_BIT, GLES30.GL_NEAREST);
        GLES30.glBindFramebuffer(GLES30.GL_FRAMEBUFFER, 0);
    }

    private void releaseMsaa() {
        if (msaaFbo != 0) GLES30.glDeleteFramebuffers(2, new int[] {msaaFbo, msaaResolveFbo}, 0);
        if (msaaColorRb != 0) GLES30.glDeleteRenderbuffers(1, new int[] {msaaColorRb}, 0);
        if (msaaDepthRb != 0) GLES30.glDeleteRenderbuffers(1, new int[] {msaaDepthRb}, 0);
        if (msaaResolveTex != 0) GLES30.glDeleteTextures(1, new int[] {msaaResolveTex}, 0);
        forgetMsaa();
    }

    private void forgetMsaa() {
        msaaFbo = msaaColorRb = msaaDepthRb = msaaResolveFbo = msaaResolveTex = 0;
        msaaW = msaaH = 0;
        msaaDirty = false;
    }

    private static final String SURFACE_FLIP_VS = "#version 300 es\n"
            + "precision highp float;\n"
            + "uniform bool u_flip;\n"
            + "out vec2 v_uv;\n"
            + "void main() {\n"
            + "\tvec2 c = vec2(float((gl_VertexID << 1) & 2), float(gl_VertexID & 2));\n"
            + "\tv_uv = vec2(c.x, u_flip ? 1.0 - c.y : c.y);\n"
            + "\tgl_Position = vec4(c * 2.0 - 1.0, 0.0, 1.0);\n"
            + "}\n";

    private static final String SURFACE_FLIP_FS = "#version 300 es\n"
            + "precision highp float;\n"
            + "uniform sampler2D u_tex;\n"
            + "in vec2 v_uv;\n"
            + "out vec4 o_color;\n"
            + "void main() {\n"
            + "\to_color = texture(u_tex, v_uv);\n"
            + "}\n";

    /** Returns a reusable top-row-first RGBA8 color target standing in for a surface color attachment when a pass binds offscreen attachments too. */
    private int ensureSurfaceColorTarget(int index, int w, int h, int samples) {
        if (index < 0 || index >= surfaceColorId.length || w <= 0 || h <= 0) return 0;
        samples = Math.max(samples, 1);
        boolean wantRb = samples > 1;
        if (surfaceColorId[index] != 0 && surfaceColorIsRb[index] == wantRb
                && surfaceColorW[index] == w && surfaceColorH[index] == h
                && surfaceColorSamples[index] == samples) {
            return surfaceColorId[index];
        }
        if (surfaceColorId[index] != 0) {
            if (surfaceColorIsRb[index]) {
                GLES30.glDeleteRenderbuffers(1, new int[] {surfaceColorId[index]}, 0);
            } else {
                GLES30.glDeleteTextures(1, new int[] {surfaceColorId[index]}, 0);
            }
            surfaceColorId[index] = 0;
        }
        int[] ids = new int[1];
        if (wantRb) {
            GLES30.glGenRenderbuffers(1, ids, 0);
            GLES30.glBindRenderbuffer(GLES30.GL_RENDERBUFFER, ids[0]);
            GLES30.glRenderbufferStorageMultisample(GLES30.GL_RENDERBUFFER, samples, GLES30.GL_RGBA8, w, h);
            GLES30.glBindRenderbuffer(GLES30.GL_RENDERBUFFER, 0);
            if (ranOutOfMemory()) {
                GLES30.glDeleteRenderbuffers(1, ids, 0);
                return 0;
            }
        } else {
            GLES30.glGenTextures(1, ids, 0);
            GLES30.glBindTexture(GLES30.GL_TEXTURE_2D, ids[0]);
            GLES30.glTexStorage2D(GLES30.GL_TEXTURE_2D, 1, GLES30.GL_RGBA8, w, h);
            GLES30.glTexParameteri(GLES30.GL_TEXTURE_2D, GLES30.GL_TEXTURE_MIN_FILTER, GLES30.GL_NEAREST);
            GLES30.glTexParameteri(GLES30.GL_TEXTURE_2D, GLES30.GL_TEXTURE_MAG_FILTER, GLES30.GL_NEAREST);
            GLES30.glTexParameteri(GLES30.GL_TEXTURE_2D, GLES30.GL_TEXTURE_WRAP_S, GLES30.GL_CLAMP_TO_EDGE);
            GLES30.glTexParameteri(GLES30.GL_TEXTURE_2D, GLES30.GL_TEXTURE_WRAP_T, GLES30.GL_CLAMP_TO_EDGE);
            GLES30.glBindTexture(GLES30.GL_TEXTURE_2D, 0);
            if (ranOutOfMemory()) {
                GLES30.glDeleteTextures(1, ids, 0);
                return 0;
            }
        }
        surfaceColorId[index] = ids[0];
        surfaceColorIsRb[index] = wantRb;
        surfaceColorW[index] = w;
        surfaceColorH[index] = h;
        surfaceColorSamples[index] = samples;
        return ids[0];
    }

    private int ensureSurfaceBlitTex(int w, int h) {
        if (surfaceBlitTex != 0 && surfaceBlitW == w && surfaceBlitH == h) {
            return surfaceBlitTex;
        }
        if (surfaceBlitTex != 0) {
            GLES30.glDeleteTextures(1, new int[] {surfaceBlitTex}, 0);
            surfaceBlitTex = 0;
        }
        int[] ids = new int[1];
        GLES30.glGenTextures(1, ids, 0);
        GLES30.glBindTexture(GLES30.GL_TEXTURE_2D, ids[0]);
        GLES30.glTexStorage2D(GLES30.GL_TEXTURE_2D, 1, GLES30.GL_RGBA8, w, h);
        GLES30.glTexParameteri(GLES30.GL_TEXTURE_2D, GLES30.GL_TEXTURE_MIN_FILTER, GLES30.GL_NEAREST);
        GLES30.glTexParameteri(GLES30.GL_TEXTURE_2D, GLES30.GL_TEXTURE_MAG_FILTER, GLES30.GL_NEAREST);
        GLES30.glTexParameteri(GLES30.GL_TEXTURE_2D, GLES30.GL_TEXTURE_WRAP_S, GLES30.GL_CLAMP_TO_EDGE);
        GLES30.glTexParameteri(GLES30.GL_TEXTURE_2D, GLES30.GL_TEXTURE_WRAP_T, GLES30.GL_CLAMP_TO_EDGE);
        GLES30.glBindTexture(GLES30.GL_TEXTURE_2D, 0);
        if (ranOutOfMemory()) {
            GLES30.glDeleteTextures(1, ids, 0);
            return 0;
        }
        surfaceBlitTex = ids[0];
        surfaceBlitW = w;
        surfaceBlitH = h;
        return surfaceBlitTex;
    }

    private boolean ensureSurfaceBlitProgram() {
        if (surfaceBlitProgram != 0 && surfaceBlitVao != 0) return true;
        StringBuilder errLog = new StringBuilder();
        int vs = compileShader(GLES30.GL_VERTEX_SHADER, SURFACE_FLIP_VS, errLog);
        int fs = vs != 0 ? compileShader(GLES30.GL_FRAGMENT_SHADER, SURFACE_FLIP_FS, errLog) : 0;
        if (vs == 0 || fs == 0) {
            if (vs != 0) GLES30.glDeleteShader(vs);
            if (fs != 0) GLES30.glDeleteShader(fs);
            emitError(generation, ERR_SHADER_COMPILE, errLog.toString());
            return false;
        }
        int prog = GLES30.glCreateProgram();
        GLES30.glAttachShader(prog, vs);
        GLES30.glAttachShader(prog, fs);
        GLES30.glLinkProgram(prog);
        GLES30.glDeleteShader(vs);
        GLES30.glDeleteShader(fs);
        int[] ok = new int[1];
        GLES30.glGetProgramiv(prog, GLES30.GL_LINK_STATUS, ok, 0);
        if (ok[0] == 0) {
            String info = GLES30.glGetProgramInfoLog(prog);
            GLES30.glDeleteProgram(prog);
            emitError(generation, ERR_SHADER_COMPILE, "surface blit link failed: " + info);
            return false;
        }
        GLES30.glUseProgram(prog);
        int loc = GLES30.glGetUniformLocation(prog, "u_tex");
        if (loc >= 0) GLES30.glUniform1i(loc, 0);
        GLES30.glUseProgram(0);
        int[] vaos = new int[1];
        GLES30.glGenVertexArrays(1, vaos, 0);
        if (ranOutOfMemory()) {
            GLES30.glDeleteProgram(prog);
            if (vaos[0] != 0) GLES30.glDeleteVertexArrays(1, vaos, 0);
            return false;
        }
        surfaceBlitFlipLoc = GLES30.glGetUniformLocation(prog, "u_flip");
        surfaceBlitProgram = prog;
        surfaceBlitVao = vaos[0];
        return true;
    }

    /** Draws texId over all of dstFbo, upside down when flip is set. */
    private boolean drawSurfaceBlit(int dstFbo, int texId, int dstW, int dstH, boolean flip) {
        if (!ensureSurfaceBlitProgram()) return false;
        GLES30.glBindFramebuffer(GLES30.GL_FRAMEBUFFER, dstFbo);
        GLES30.glDisable(GLES30.GL_SCISSOR_TEST);
        GLES30.glDisable(GLES30.GL_DEPTH_TEST);
        GLES30.glDisable(GLES30.GL_CULL_FACE);
        GLES30.glDisable(GLES30.GL_BLEND);
        GLES30.glDisable(GLES30.GL_POLYGON_OFFSET_FILL);
        GLES30.glDepthMask(false);
        GLES30.glColorMask(true, true, true, true);
        GLES30.glViewport(0, 0, dstW, dstH);
        GLES30.glUseProgram(surfaceBlitProgram);
        GLES30.glUniform1i(surfaceBlitFlipLoc, flip ? 1 : 0);
        GLES30.glBindVertexArray(surfaceBlitVao);
        GLES30.glActiveTexture(GLES30.GL_TEXTURE0);
        GLES30.glBindSampler(0, 0);
        GLES30.glBindTexture(GLES30.GL_TEXTURE_2D, texId);
        GLES30.glDrawArrays(GLES30.GL_TRIANGLES, 0, 3);
        GLES30.glBindTexture(GLES30.GL_TEXTURE_2D, 0);
        GLES30.glBindVertexArray(0);
        GLES30.glUseProgram(0);
        return true;
    }

    private static int[] singleAttachmentDrawBuffers(int index) {
        int[] bufs = new int[index + 1];
        bufs[index] = GLES30.GL_COLOR_ATTACHMENT0 + index;
        return bufs;
    }

    private boolean loadSurfaceScratch(int index, boolean surfaceMsaa, int passW, int passH) {
        if (msaaFbo != 0) {
            GLES30.glDisable(GLES30.GL_SCISSOR_TEST);
            GLES30.glBindFramebuffer(GLES30.GL_READ_FRAMEBUFFER, msaaFbo);
            GLES30.glBindFramebuffer(GLES30.GL_DRAW_FRAMEBUFFER, offscreenFbo);
            int[] single = singleAttachmentDrawBuffers(index);
            GLES30.glDrawBuffers(single.length, single, 0);
            GLES30.glBlitFramebuffer(0, 0, passW, passH, 0, 0, passW, passH,
                    GLES30.GL_COLOR_BUFFER_BIT, GLES30.GL_NEAREST);
            return false;
        }
        boolean isRb = surfaceColorIsRb[index];
        if (!surfaceMsaa && !isRb) {
            GLES30.glDisable(GLES30.GL_SCISSOR_TEST);
            GLES30.glBindFramebuffer(GLES30.GL_READ_FRAMEBUFFER, 0);
            GLES30.glBindFramebuffer(GLES30.GL_DRAW_FRAMEBUFFER, offscreenFbo);
            int[] single = singleAttachmentDrawBuffers(index);
            GLES30.glDrawBuffers(single.length, single, 0);
            GLES30.glBlitFramebuffer(0, height, width, 0, 0, 0, passW, passH,
                    GLES30.GL_COLOR_BUFFER_BIT, GLES30.GL_NEAREST);
            return false;
        }
        if (readFbo == 0) {
            int[] ids = new int[1];
            GLES30.glGenFramebuffers(1, ids, 0);
            readFbo = ids[0];
        }
        int blitTex = ensureSurfaceBlitTex(width, height);
        if (blitTex == 0) return false;
        GLES30.glDisable(GLES30.GL_SCISSOR_TEST);
        GLES30.glBindFramebuffer(GLES30.GL_READ_FRAMEBUFFER, 0);
        GLES30.glBindFramebuffer(GLES30.GL_DRAW_FRAMEBUFFER, readFbo);
        GLES30.glFramebufferTexture2D(GLES30.GL_DRAW_FRAMEBUFFER, GLES30.GL_DEPTH_ATTACHMENT,
                GLES30.GL_TEXTURE_2D, 0, 0);
        GLES30.glFramebufferTexture2D(GLES30.GL_DRAW_FRAMEBUFFER, GLES30.GL_COLOR_ATTACHMENT0,
                GLES30.GL_TEXTURE_2D, blitTex, 0);
        GLES30.glDrawBuffers(1, new int[] {GLES30.GL_COLOR_ATTACHMENT0}, 0);
        GLES30.glBlitFramebuffer(0, 0, width, height, 0, 0, width, height,
                GLES30.GL_COLOR_BUFFER_BIT, GLES30.GL_NEAREST);
        if (!isRb) {
            GLES30.glBindFramebuffer(GLES30.GL_READ_FRAMEBUFFER, readFbo);
            GLES30.glReadBuffer(GLES30.GL_COLOR_ATTACHMENT0);
            GLES30.glBindFramebuffer(GLES30.GL_DRAW_FRAMEBUFFER, offscreenFbo);
            int[] single = singleAttachmentDrawBuffers(index);
            GLES30.glDrawBuffers(single.length, single, 0);
            GLES30.glBlitFramebuffer(0, height, width, 0, 0, 0, passW, passH,
                    GLES30.GL_COLOR_BUFFER_BIT, GLES30.GL_NEAREST);
            return false;
        }
        if (drawFbo == 0) {
            int[] ids = new int[1];
            GLES30.glGenFramebuffers(1, ids, 0);
            drawFbo = ids[0];
        }
        GLES30.glBindFramebuffer(GLES30.GL_FRAMEBUFFER, drawFbo);
        GLES30.glFramebufferTexture2D(GLES30.GL_FRAMEBUFFER, GLES30.GL_DEPTH_ATTACHMENT,
                GLES30.GL_TEXTURE_2D, 0, 0);
        GLES30.glFramebufferRenderbuffer(GLES30.GL_FRAMEBUFFER, GLES30.GL_COLOR_ATTACHMENT0,
                GLES30.GL_RENDERBUFFER, surfaceColorId[index]);
        GLES30.glDrawBuffers(1, new int[] {GLES30.GL_COLOR_ATTACHMENT0}, 0);
        boolean usedUnit0 = drawSurfaceBlit(drawFbo, blitTex, passW, passH, true);
        GLES30.glBindFramebuffer(GLES30.GL_FRAMEBUFFER, drawFbo);
        GLES30.glFramebufferRenderbuffer(GLES30.GL_FRAMEBUFFER, GLES30.GL_COLOR_ATTACHMENT0,
                GLES30.GL_RENDERBUFFER, 0);
        return usedUnit0;
    }

    private boolean storeSurfaceScratch(int index, boolean surfaceMsaa, int passW, int passH) {
        if (msaaFbo != 0) {
            // OpenGL ES copies into a multisampled framebuffer only by drawing.
            return drawSurfaceBlit(msaaFbo, surfaceColorId[index], passW, passH, false);
        }
        boolean isRb = surfaceColorIsRb[index];
        if (!isRb && !surfaceMsaa) {
            GLES30.glDisable(GLES30.GL_SCISSOR_TEST);
            GLES30.glBindFramebuffer(GLES30.GL_READ_FRAMEBUFFER, offscreenFbo);
            GLES30.glReadBuffer(GLES30.GL_COLOR_ATTACHMENT0 + index);
            GLES30.glBindFramebuffer(GLES30.GL_DRAW_FRAMEBUFFER, 0);
            GLES30.glBlitFramebuffer(0, passH, passW, 0, 0, 0, width, height,
                    GLES30.GL_COLOR_BUFFER_BIT, GLES30.GL_NEAREST);
            return false;
        }
        if (!isRb && surfaceMsaa) {
            return drawSurfaceBlit(0, surfaceColorId[index], width, height, true);
        }
        if (drawFbo == 0) {
            int[] ids = new int[1];
            GLES30.glGenFramebuffers(1, ids, 0);
            drawFbo = ids[0];
        }
        int blitTex = ensureSurfaceBlitTex(passW, passH);
        if (blitTex == 0) return false;
        GLES30.glDisable(GLES30.GL_SCISSOR_TEST);
        GLES30.glBindFramebuffer(GLES30.GL_READ_FRAMEBUFFER, offscreenFbo);
        GLES30.glReadBuffer(GLES30.GL_COLOR_ATTACHMENT0 + index);
        GLES30.glBindFramebuffer(GLES30.GL_DRAW_FRAMEBUFFER, drawFbo);
        GLES30.glFramebufferTexture2D(GLES30.GL_DRAW_FRAMEBUFFER, GLES30.GL_DEPTH_ATTACHMENT,
                GLES30.GL_TEXTURE_2D, 0, 0);
        GLES30.glFramebufferTexture2D(GLES30.GL_DRAW_FRAMEBUFFER, GLES30.GL_COLOR_ATTACHMENT0,
                GLES30.GL_TEXTURE_2D, blitTex, 0);
        GLES30.glDrawBuffers(1, new int[] {GLES30.GL_COLOR_ATTACHMENT0}, 0);
        GLES30.glBlitFramebuffer(0, 0, passW, passH, 0, 0, passW, passH,
                GLES30.GL_COLOR_BUFFER_BIT, GLES30.GL_NEAREST);
        if (!surfaceMsaa) {
            GLES30.glBindFramebuffer(GLES30.GL_READ_FRAMEBUFFER, drawFbo);
            GLES30.glReadBuffer(GLES30.GL_COLOR_ATTACHMENT0);
            GLES30.glBindFramebuffer(GLES30.GL_DRAW_FRAMEBUFFER, 0);
            GLES30.glBlitFramebuffer(0, passH, passW, 0, 0, 0, width, height,
                    GLES30.GL_COLOR_BUFFER_BIT, GLES30.GL_NEAREST);
            return false;
        }
        return drawSurfaceBlit(0, blitTex, width, height, true);
    }

    /** Executes one encoded Protocol.EXT_GPU_FRAME on the shared GL thread, then answers its done token once the GPU has finished it, or at once if it did not run. */
    private void executeFrame(byte[] payload, boolean subresources) {
        long token = Protocol.gpuDoneToken(payload);
        boolean ran = false;
        try {
            ran = runFrame(payload, subresources);
        } finally {
            if (token != 0) {
                if (ran) {
                    fenceFrame(token);
                } else {
                    sendFrameDone(frameDone, token);
                }
            }
        }
    }

    /** Runs one encoded frame, reporting whether its commands went to the GL context with this view's surface current. */
    private boolean runFrame(byte[] payload, boolean subresources) {
        if (destroyed || ShaderNode.glFailed()) return false;
        if (!ready && !outOfMemory) return false;
        EGLDisplay display = ShaderNode.eglDisplay();
        EGLContext context = ShaderNode.eglContext();
        if (!outOfMemory) {
            if (eglSurface == null || display == null || context == null || context == EGL14.EGL_NO_CONTEXT) return false;
            if (eglContextGen != ShaderNode.eglGeneration()) {
                handleContextLost();
                return false;
            }
        }

        DataInputStream in = new DataInputStream(new ByteArrayInputStream(payload));
        int maxUnitUsed = 0;
        boolean contextLost = false;
        boolean current = false;
        try {
            in.readInt(); // surfaceId
            in.readInt(); // viewId
            int frameGen = in.readInt();
            if (frameGen != 0 && frameGen != generation) return false;
            int flags = in.readUnsignedByte();
            boolean present = Protocol.flag(flags, 0);
            if (Protocol.flag(flags, 1)) in.readLong(); // done token, read by executeFrame

            if (outOfMemory) {
                // Already lost out of memory on this generation: fail any readbacks without touching GL.
                int opCount = in.readInt();
                for (int i = 0; i < opCount; i++) {
                    int kind = in.readUnsignedByte();
                    long id = in.readLong();
                    PendingReadback rb = execResourceOp(kind, id, in, subresources);
                    if (rb != null) {
                        emitReadback(generation, rb.readbackId, ShaderNode.OOM_MESSAGE, new byte[0]);
                    }
                }
                return false;
            }

            if (!EGL14.eglMakeCurrent(display, eglSurface, eglSurface, context)) {
                if (EGL14.eglGetError() == EGL14.EGL_CONTEXT_LOST) {
                    contextLost = true;
                    handleContextLost();
                }
                return false;
            }
            current = true;
            if (surfaceSamples > 1 && (msaaW != width || msaaH != height) && !ensureMsaa()) {
                emitError(generation, ERR_OUT_OF_MEMORY, "no 4x multisampled swapchain of " + width + "x" + height
                        + " pixels: the view draws with 1 sample until its size changes");
            }

            // 1. Retained resource ops (create, write, destroy; readbacks run after passes and copies).
            int opCount = in.readInt();
            java.util.ArrayList<PendingReadback> pendingReads = null;
            for (int i = 0; i < opCount; i++) {
                int kind = in.readUnsignedByte();
                long id = in.readLong();
                PendingReadback rb = execResourceOp(kind, id, in, subresources);
                if (rb != null) {
                    if (pendingReads == null) pendingReads = new java.util.ArrayList<>();
                    pendingReads.add(rb);
                }
                if (!outOfMemory && opAllocates(kind)) {
                    ranOutOfMemory();
                }
            }
            if (outOfMemory) {
                loseOutOfMemory(pendingReads);
                return false;
            }

            // 2. Decode copy ops so they can run interleaved with render/compute passes by passIndex.
            int copyCount = in.readInt();
            CopyOp[] copies = copyCount > 0 ? new CopyOp[copyCount] : null;
            for (int i = 0; i < copyCount; i++) {
                copies[i] = readCopyOp(in);
            }

            // 3. Render and compute passes interleaved with copy ops in recorded encoder order.
            int copyIdx = 0;
            int passCount = in.readInt();
            for (int passIdx = 0; passIdx < passCount; passIdx++) {
                while (copies != null && copyIdx < copyCount && copies[copyIdx].passIndex <= passIdx) {
                    execCopyOp(copies[copyIdx++]);
                }
                int colorCount = in.readInt();
                int units;
                if (colorCount == -1) {
                    units = execComputePass(in);
                } else {
                    flushComputeBarrier();
                    units = execRenderPass(in, colorCount);
                }
                if (units > maxUnitUsed) maxUnitUsed = units;
                if (ranOutOfMemory()) {
                    loseOutOfMemory(pendingReads);
                    return false;
                }
            }
            boolean trailingCopies = copies != null && copyIdx < copyCount;
            while (copies != null && copyIdx < copyCount) {
                execCopyOp(copies[copyIdx++]);
            }
            if (trailingCopies && ranOutOfMemory()) {
                loseOutOfMemory(pendingReads);
                return false;
            }

            // 4. Execute deferred texture/buffer readbacks after all passes and copies in this frame.
            if (pendingReads != null) {
                for (PendingReadback rb : pendingReads) {
                    if (rb.isBuffer) {
                        execReadBuffer(rb.id, rb.readbackId, rb.offset, rb.size);
                    } else {
                        execReadTexture(rb.id, rb.readbackId, rb.readSurface,
                                rb.mipLevel, rb.arrayLayer, rb.rx, rb.ry, rb.rw, rb.rh);
                    }
                }
                if (ranOutOfMemory()) {
                    loseOutOfMemory(null);
                    return false;
                }
            }

            // 5. Present swapchain if requested.
            if (present && eglSurface != null) {
                if (msaaFbo != 0) presentMsaa();
                if (!EGL14.eglSwapBuffers(display, eglSurface)) {
                    if (EGL14.eglGetError() == EGL14.EGL_CONTEXT_LOST) {
                        contextLost = true;
                        handleContextLost();
                    }
                }
            }
        } catch (IOException e) {
            Log.w(TAG, "gpu: invalid frame payload", e);
            emitError(generation, ERR_FAILED, "invalid GPU frame: " + e.getMessage());
        } finally {
            if (current && !contextLost) {
                restoreSharedContextState(maxUnitUsed);
            }
        }
        // A lost context has torn this view's surface down, and with it the frames it ran.
        return current && !contextLost && ready && eglSurface != null;
    }

    /** Places a fence sync after the frame just run, whose done token is answered once the GPU passes it (GL thread, this view's surface current). */
    private void fenceFrame(long token) {
        long sync = GLES30.glFenceSync(GLES30.GL_SYNC_GPU_COMMANDS_COMPLETE, 0);
        if (sync == 0) {
            // No fence to wait on: the frame's commands are already submitted.
            sendFrameDone(frameDone, token);
            return;
        }
        // Without a flush the fence might never reach the GPU, and never signal.
        GLES30.glFlush();
        pendingFences.addLast(new long[] {sync, token});
        pollFences();
    }

    /** Answers the done tokens of the frames whose fences have signaled, in order, and polls again shortly while any remain (GL thread, the shared context current). */
    private void pollFences() {
        while (!pendingFences.isEmpty()) {
            long[] fence = pendingFences.peekFirst();
            int status = GLES30.glClientWaitSync(fence[0], 0, 0);
            if (status == GLES30.GL_TIMEOUT_EXPIRED) break;
            // GL_ALREADY_SIGNALED or GL_CONDITION_SATISFIED, or GL_WAIT_FAILED, after which the fence never reports.
            pendingFences.pollFirst();
            GLES30.glDeleteSync(fence[0]);
            sendFrameDone(frameDone, fence[1]);
        }
        if (!pendingFences.isEmpty() && !fencePollPosted) {
            fencePollPosted = true;
            ShaderNode.glHandler().postDelayed(fencePoll, 1);
        }
    }

    private void pollFencesLater() {
        fencePollPosted = false;
        if (pendingFences.isEmpty()) return;
        EGLDisplay display = ShaderNode.eglDisplay();
        EGLContext context = ShaderNode.eglContext();
        boolean alive = ready && eglSurface != null && display != null && context != null
                && context != EGL14.EGL_NO_CONTEXT && eglContextGen == ShaderNode.eglGeneration();
        if (alive && (context.equals(EGL14.eglGetCurrentContext())
                || EGL14.eglMakeCurrent(display, eglSurface, eglSurface, context))) {
            pollFences();
        } else {
            completeFences(false);
        }
    }

    /** Answers every pending done token without waiting, as this view's surface or the shared context goes; deleteSyncs when the shared context is current and alive. */
    private void completeFences(boolean deleteSyncs) {
        while (!pendingFences.isEmpty()) {
            long[] fence = pendingFences.pollFirst();
            if (deleteSyncs) GLES30.glDeleteSync(fence[0]);
            sendFrameDone(frameDone, fence[1]);
        }
    }

    /** Restores default GL state so ShaderNode shares the EGL context cleanly. */
    private void restoreSharedContextState(int maxUnits) {
        if (eglSurface == null) return;
        GLES30.glBindFramebuffer(GLES30.GL_FRAMEBUFFER, 0);
        GLES30.glBindVertexArray(0);
        GLES30.glBindBuffer(GLES30.GL_ARRAY_BUFFER, 0);
        GLES30.glBindBuffer(GLES30.GL_ELEMENT_ARRAY_BUFFER, 0);
        GLES30.glBindBuffer(GLES30.GL_UNIFORM_BUFFER, 0);
        GLES30.glBindBuffer(GLES30.GL_PIXEL_UNPACK_BUFFER, 0);
        if (computeSupported) {
            GLES30.glBindBuffer(GLES31.GL_SHADER_STORAGE_BUFFER, 0);
            GLES30.glBindBuffer(GLES31.GL_DISPATCH_INDIRECT_BUFFER, 0);
        }
        GLES30.glUseProgram(0);
        GLES30.glDisable(GLES30.GL_DEPTH_TEST);
        GLES30.glDepthMask(true);
        GLES30.glDisable(GLES30.GL_CULL_FACE);
        GLES30.glDisable(GLES30.GL_BLEND);
        GLES30.glDisable(GLES30.GL_SCISSOR_TEST);
        GLES30.glDisable(GLES30.GL_POLYGON_OFFSET_FILL);
        GLES30.glColorMask(true, true, true, true);
        for (int u = 0; u < maxUnits; u++) {
            GLES30.glBindSampler(u, 0);
        }
        GLES30.glActiveTexture(GLES30.GL_TEXTURE0);
    }

    /** Destroys this view's EGLSurface and clears retained GL object maps before eglTerminate (GL thread only). */
    void onSharedContextLostBeforeTerminate(EGLDisplay display) {
        lostWasReady = ready;
        lostGeneration = generation;
        EGLSurface s = eglSurface;
        eglSurface = null;
        eglContextGen = 0;
        ready = false;
        outOfMemory = false;
        memoryReported = false;
        clearObjectMaps();
        // The fences go with the context; their frames will never be reported otherwise.
        completeFences(false);
        if (s != null && display != null && display != EGL14.EGL_NO_DISPLAY) {
            EGL14.eglDestroySurface(display, s);
        }
    }

    /** Reports GPUEventDeviceLost if this view was ready before the shared context reset or triggered it (GL thread only). */
    void emitSharedContextLost(boolean forceNotify) {
        boolean notify = lostWasReady || forceNotify;
        int lostGen = lostGeneration;
        lostWasReady = false;
        if (notify) {
            emitDeviceLost(lostGen, LOST_RESET, "EGL_CONTEXT_LOST");
        }
    }

    /** Recreates this view's EGLSurface on the new shared EGLContext and emits GPUEventDeviceReady (GL thread only). */
    void onSharedContextRecreated() {
        if (!destroyed && activeSurfaceTexture != null && !ShaderNode.glFailed()) {
            initSurface(activeSurfaceTexture, Math.max(width, 1), Math.max(height, 1), false);
        }
    }

    private void handleContextLost() {
        ShaderNode.recreateContext(this);
    }

    private void flushComputeBarrier() {
        if (!computeDirty || !computeSupported) return;
        GLES31.glMemoryBarrier(COMPUTE_ALL_BARRIERS);
        computeDirty = false;
    }

    private void flushComputeDispatchBarrier() {
        if (!computeDirty || !computeSupported) return;
        GLES31.glMemoryBarrier(COMPUTE_DISPATCH_BARRIERS);
        computeDirty = false;
    }

    private PendingReadback execResourceOp(int kind, long id, DataInputStream in, boolean subresources) throws IOException {
        switch (kind) {
            case OP_CREATE_BUFFER: {
                long size = in.readLong();
                int usage = in.readInt();
                byte[] data = Protocol.readBytes(in);
                if (outOfMemory) break;
                int target = chooseBufferTarget(usage);
                long allocSize = size;
                if ((usage & BUF_UNIFORM) != 0 && (usage & BUF_STORAGE) == 0 && allocSize > 0) {
                    allocSize = Math.max((allocSize + 15L) & ~15L, 16L);
                }
                int[] ids = new int[1];
                GLES30.glGenBuffers(1, ids, 0);
                int glId = ids[0];
                GLES30.glBindBuffer(target, glId);
                int hint = (usage & (BUF_COPY_DST | BUF_UNIFORM | BUF_STORAGE)) != 0
                        ? GLES30.GL_DYNAMIC_DRAW : GLES30.GL_STATIC_DRAW;
                if (data.length == allocSize && data.length > 0) {
                    GLES30.glBufferData(target, (int) allocSize, ByteBuffer.wrap(data), hint);
                } else if (allocSize != size && data.length > 0) {
                    byte[] padded = new byte[(int) allocSize];
                    System.arraycopy(data, 0, padded, 0, Math.min(data.length, padded.length));
                    GLES30.glBufferData(target, (int) allocSize, ByteBuffer.wrap(padded), hint);
                } else {
                    GLES30.glBufferData(target, (int) allocSize, null, hint);
                    if (data.length > 0 && !ranOutOfMemory()) {
                        int n = (int) Math.min(data.length, allocSize);
                        GLES30.glBufferSubData(target, 0, n, ByteBuffer.wrap(data, 0, n).slice());
                    }
                }
                GLES30.glBindBuffer(target, 0);
                if (ranOutOfMemory()) {
                    GLES30.glDeleteBuffers(1, new int[] {glId}, 0);
                    break;
                }
                BufferObj prev = buffers.put(id, new BufferObj(glId, target, size, allocSize, usage));
                if (prev != null) GLES30.glDeleteBuffers(1, new int[] {prev.glId}, 0);
                break;
            }
            case OP_WRITE_BUFFER: {
                long offset = in.readLong();
                byte[] data = Protocol.readBytes(in);
                if (outOfMemory) break;
                BufferObj buf = buffers.get(id);
                if (buf != null && data.length > 0 && offset >= 0 && offset + data.length <= buf.size) {
                    flushComputeBarrier();
                    GLES30.glBindBuffer(buf.target, buf.glId);
                    GLES30.glBufferSubData(buf.target, (int) offset, data.length, ByteBuffer.wrap(data));
                    GLES30.glBindBuffer(buf.target, 0);
                }
                break;
            }
            case OP_DESTROY_BUFFER: {
                if (outOfMemory) break;
                BufferObj prev = buffers.remove(id);
                if (prev != null) GLES30.glDeleteBuffers(1, new int[] {prev.glId}, 0);
                break;
            }
            case OP_CREATE_TEXTURE: {
                int dim = in.readUnsignedByte();
                int w = Math.max(in.readInt(), 1);
                int h = Math.max(in.readInt(), 1);
                int layers = Math.max(in.readInt(), 1);
                int mipLevels = Math.max(in.readInt(), 1);
                int sampleCount = Math.max(in.readInt(), 1);
                int format = in.readUnsignedByte();
                in.readInt(); // usage
                if (outOfMemory) break;

                int[] fmt = mapTextureFormat(format);
                int internalFmt = fmt[0], pixFmt = fmt[1], pixType = fmt[2], bpp = fmt[3];
                boolean isDepth = fmt[4] != 0;
                boolean isCompressed = fmt[5] != 0;

                TextureObj created;
                if (sampleCount > 1 && dim == DIM_2D && maxSamples > 1 && !isCompressed) {
                    int samples = Math.min(sampleCount, maxSamples);
                    int[] ids = new int[1];
                    GLES30.glGenRenderbuffers(1, ids, 0);
                    int glId = ids[0];
                    GLES30.glBindRenderbuffer(GLES30.GL_RENDERBUFFER, glId);
                    GLES30.glRenderbufferStorageMultisample(GLES30.GL_RENDERBUFFER, samples, internalFmt, w, h);
                    GLES30.glBindRenderbuffer(GLES30.GL_RENDERBUFFER, 0);
                    if (ranOutOfMemory()) {
                        GLES30.glDeleteRenderbuffers(1, new int[] {glId}, 0);
                        break;
                    }
                    created = new TextureObj(glId, GLES30.GL_RENDERBUFFER, w, h, 1, 1, samples,
                            format, internalFmt, pixFmt, pixType, bpp, isDepth, false, true);
                } else {
                    int target = dim == DIM_CUBE ? GLES30.GL_TEXTURE_CUBE_MAP
                            : (dim == DIM_2D_ARRAY ? GLES30.GL_TEXTURE_2D_ARRAY
                            : (dim == DIM_3D ? GLES30.GL_TEXTURE_3D : GLES30.GL_TEXTURE_2D));
                    int[] ids = new int[1];
                    GLES30.glGenTextures(1, ids, 0);
                    int glId = ids[0];
                    GLES30.glBindTexture(target, glId);
                    if (target == GLES30.GL_TEXTURE_2D_ARRAY || target == GLES30.GL_TEXTURE_3D) {
                        GLES30.glTexStorage3D(target, mipLevels, internalFmt, w, h, layers);
                    } else {
                        GLES30.glTexStorage2D(target, mipLevels, internalFmt, w, h);
                    }
                    if (ranOutOfMemory()) {
                        GLES30.glBindTexture(target, 0);
                        GLES30.glDeleteTextures(1, new int[] {glId}, 0);
                        break;
                    }
                    int defaultFilter = isDepth ? GLES30.GL_NEAREST : GLES30.GL_LINEAR;
                    GLES30.glTexParameteri(target, GLES30.GL_TEXTURE_MIN_FILTER, defaultFilter);
                    GLES30.glTexParameteri(target, GLES30.GL_TEXTURE_MAG_FILTER, defaultFilter);
                    GLES30.glTexParameteri(target, GLES30.GL_TEXTURE_WRAP_S, GLES30.GL_CLAMP_TO_EDGE);
                    GLES30.glTexParameteri(target, GLES30.GL_TEXTURE_WRAP_T, GLES30.GL_CLAMP_TO_EDGE);
                    if (target == GLES30.GL_TEXTURE_3D || target == GLES30.GL_TEXTURE_CUBE_MAP) {
                        GLES30.glTexParameteri(target, GLES30.GL_TEXTURE_WRAP_R, GLES30.GL_CLAMP_TO_EDGE);
                    }
                    GLES30.glBindTexture(target, 0);
                    created = new TextureObj(glId, target, w, h, layers, mipLevels, 1,
                            format, internalFmt, pixFmt, pixType, bpp, isDepth, isCompressed, false);
                }

                TextureObj prev = textures.put(id, created);
                if (prev != null) deleteTextureObj(prev);
                break;
            }
            case OP_WRITE_TEXTURE: {
                int mipLevel = in.readInt();
                int arrayLayer = in.readInt();
                int originX = in.readInt();
                int originY = in.readInt();
                long dataOffset = in.readLong();
                int bytesPerRow = in.readInt();
                int rowsPerImage = in.readInt();
                byte[] data = Protocol.readBytes(in);
                if (outOfMemory) break;

                TextureObj tex = textures.get(id);
                if (tex != null && !tex.isRenderbuffer && !tex.isDepth && tex.isCompressed && tex.bpp > 0 && data.length > dataOffset) {
                    int mipW = Math.max(1, tex.width >> mipLevel);
                    int mipH = Math.max(1, tex.height >> mipLevel);
                    int availW = Math.max(0, mipW - originX);
                    int availH = Math.max(0, mipH - originY);
                    if (rowsPerImage > 0 && rowsPerImage * 4 < availH) {
                        availH = rowsPerImage * 4;
                    }
                    int bpb = tex.bpp; // bytes per 4x4 block
                    int blocksX = (availW + 3) / 4;
                    int off = (int) dataOffset;
                    int rem = data.length - off;
                    int rowStride = bytesPerRow > 0 ? bytesPerRow : blocksX * bpb;
                    if (rowStride < blocksX * bpb) {
                        blocksX = rowStride / bpb;
                        availW = Math.min(blocksX * 4, availW);
                    }
                    int minRow = blocksX * bpb;
                    if (blocksX > 0 && rem >= minRow) {
                        int maxBlocksY = (availH + 3) / 4;
                        int blocksY = Math.min((rem - minRow) / rowStride + 1, maxBlocksY);
                        int uploadH = Math.min(blocksY * 4, availH);
                        if (blocksY > 0 && availW > 0 && uploadH > 0) {
                            byte[] packed;
                            int packedOff;
                            int imageSize = blocksX * blocksY * bpb;
                            if (rowStride == minRow) {
                                packed = data;
                                packedOff = off;
                            } else {
                                packed = new byte[imageSize];
                                packedOff = 0;
                                for (int by = 0; by < blocksY; by++) {
                                    System.arraycopy(data, off + by * rowStride, packed, by * minRow, minRow);
                                }
                            }
                            ByteBuffer buf = ByteBuffer.wrap(packed, packedOff, imageSize).slice();
                            flushComputeBarrier();
                            GLES30.glBindTexture(tex.target, tex.glId);
                            if (tex.target == GLES30.GL_TEXTURE_2D_ARRAY) {
                                GLES30.glCompressedTexSubImage3D(tex.target, mipLevel, originX, originY, arrayLayer,
                                        availW, uploadH, 1, tex.internalFormat, imageSize, buf);
                            } else if (tex.target == GLES30.GL_TEXTURE_CUBE_MAP) {
                                GLES30.glCompressedTexSubImage2D(GLES30.GL_TEXTURE_CUBE_MAP_POSITIVE_X + Math.min(arrayLayer, 5),
                                        mipLevel, originX, originY, availW, uploadH, tex.internalFormat, imageSize, buf);
                            } else {
                                GLES30.glCompressedTexSubImage2D(GLES30.GL_TEXTURE_2D, mipLevel, originX, originY,
                                        availW, uploadH, tex.internalFormat, imageSize, buf);
                            }
                            GLES30.glBindTexture(tex.target, 0);
                        }
                    }
                    break;
                }
                if (tex != null && !tex.isRenderbuffer && !tex.isDepth && tex.bpp > 0 && data.length > dataOffset) {
                    int mipW = Math.max(1, tex.width >> mipLevel);
                    int mipH = Math.max(1, tex.height >> mipLevel);
                    int availW = Math.max(0, mipW - originX);
                    int availH = Math.max(0, mipH - originY);
                    int off = (int) dataOffset;
                    int rem = data.length - off;
                    int rowStride = bytesPerRow > 0 ? bytesPerRow : availW * tex.bpp;
                    int uploadW = availW;
                    if (bytesPerRow > 0) {
                        uploadW = Math.min(availW, bytesPerRow / tex.bpp);
                    }
                    int uploadH = rowsPerImage > 0 ? Math.min(availH, rowsPerImage)
                            : (rowStride > 0 ? Math.min(availH, rem / rowStride) : availH);
                    if (uploadW > 0 && uploadH > 0) {
                        byte[] pixels = data;
                        int sliceOff = off;
                        if ((tex.format == FORMAT_BGRA8_UNORM || tex.format == FORMAT_BGRA8_UNORM_SRGB)) {
                            pixels = swapRB(data, off, rem);
                            sliceOff = 0;
                        }
                        ByteBuffer buf = ByteBuffer.wrap(pixels, sliceOff, pixels.length - sliceOff).slice();
                        flushComputeBarrier();
                        GLES30.glBindTexture(tex.target, tex.glId);
                        GLES30.glPixelStorei(GLES30.GL_UNPACK_ALIGNMENT, 1);
                        int rowPixels = (bytesPerRow > 0 && bytesPerRow != uploadW * tex.bpp)
                                ? bytesPerRow / tex.bpp : 0;
                        GLES30.glPixelStorei(GLES30.GL_UNPACK_ROW_LENGTH, rowPixels);
                        if (tex.target == GLES30.GL_TEXTURE_2D_ARRAY) {
                            GLES30.glTexSubImage3D(tex.target, mipLevel, originX, originY, arrayLayer,
                                    uploadW, uploadH, 1, tex.pixelFormat, tex.pixelType, buf);
                        } else if (tex.target == GLES30.GL_TEXTURE_3D) {
                            int mipD = Math.max(1, tex.layers >> mipLevel);
                            int sliceRows = rowsPerImage > 0 ? rowsPerImage : uploadH;
                            int sliceStride = rowStride * Math.max(sliceRows, 1);
                            int minSlice = (uploadH - 1) * rowStride + uploadW * tex.bpp;
                            if (arrayLayer < mipD && sliceStride > 0 && rem >= minSlice) {
                                int uploadD = Math.min(mipD - arrayLayer, (rem - minSlice) / sliceStride + 1);
                                if (sliceRows > uploadH) {
                                    GLES30.glPixelStorei(GLES30.GL_UNPACK_IMAGE_HEIGHT, sliceRows);
                                }
                                GLES30.glTexSubImage3D(tex.target, mipLevel, originX, originY, arrayLayer,
                                        uploadW, uploadH, uploadD, tex.pixelFormat, tex.pixelType, buf);
                                if (sliceRows > uploadH) {
                                    GLES30.glPixelStorei(GLES30.GL_UNPACK_IMAGE_HEIGHT, 0);
                                }
                            }
                        } else if (tex.target == GLES30.GL_TEXTURE_CUBE_MAP) {
                            GLES30.glTexSubImage2D(GLES30.GL_TEXTURE_CUBE_MAP_POSITIVE_X + Math.min(arrayLayer, 5),
                                    mipLevel, originX, originY, uploadW, uploadH, tex.pixelFormat, tex.pixelType, buf);
                        } else {
                            GLES30.glTexSubImage2D(GLES30.GL_TEXTURE_2D, mipLevel, originX, originY,
                                    uploadW, uploadH, tex.pixelFormat, tex.pixelType, buf);
                        }
                        GLES30.glPixelStorei(GLES30.GL_UNPACK_ROW_LENGTH, 0);
                        GLES30.glBindTexture(tex.target, 0);
                    }
                }
                break;
            }
            case OP_CREATE_TEXTURE_FROM_SOURCE: {
                final long requestId = in.readLong();
                final int format = in.readUnsignedByte();
                in.readInt(); // usage
                final int reqMips = in.readInt();
                final int flags = in.readUnsignedByte();
                final boolean generateMipmaps = Protocol.flag(flags, 0);
                final boolean straightAlpha = Protocol.flag(flags, 1);
                final String assetPath = Protocol.readString(in);
                final byte[] encoded = Protocol.readBytes(in);
                if (outOfMemory) {
                    if (requestId != 0) {
                        emitTextureSource(generation, requestId, id, 0, 0, 0, ERR_OUT_OF_MEMORY, "", ShaderNode.OOM_MESSAGE);
                    }
                    break;
                }
                final int expectedGen = generation;
                final Context appCtx = getContext().getApplicationContext();
                decodePool.execute(() -> decodeAndUploadTextureSource(
                        appCtx, expectedGen, id, requestId, format, reqMips, generateMipmaps, straightAlpha, assetPath, encoded));
                break;
            }
            case OP_DESTROY_TEXTURE: {
                if (outOfMemory) break;
                TextureObj prev = textures.remove(id);
                if (prev != null) deleteTextureObj(prev);
                break;
            }
            case OP_CREATE_SAMPLER: {
                int minFilter = in.readUnsignedByte();
                int magFilter = in.readUnsignedByte();
                int mipmapFilter = in.readUnsignedByte();
                int addrU = in.readUnsignedByte();
                int addrV = in.readUnsignedByte();
                int addrW = in.readUnsignedByte();
                int compare = in.readUnsignedByte();
                int aniso = in.readUnsignedShort();
                if (outOfMemory) break;

                int[] ids = new int[1];
                GLES30.glGenSamplers(1, ids, 0);
                int glId = ids[0];
                GLES30.glSamplerParameteri(glId, GLES30.GL_TEXTURE_MIN_FILTER, mapMinFilter(minFilter, mipmapFilter));
                GLES30.glSamplerParameteri(glId, GLES30.GL_TEXTURE_MAG_FILTER,
                        magFilter == FILTER_LINEAR ? GLES30.GL_LINEAR : GLES30.GL_NEAREST);
                GLES30.glSamplerParameteri(glId, GLES30.GL_TEXTURE_WRAP_S, mapAddressMode(addrU));
                GLES30.glSamplerParameteri(glId, GLES30.GL_TEXTURE_WRAP_T, mapAddressMode(addrV));
                GLES30.glSamplerParameteri(glId, GLES30.GL_TEXTURE_WRAP_R, mapAddressMode(addrW));
                if (compare != COMPARE_UNDEFINED) {
                    GLES30.glSamplerParameteri(glId, GLES30.GL_TEXTURE_COMPARE_MODE, GLES30.GL_COMPARE_REF_TO_TEXTURE);
                    GLES30.glSamplerParameteri(glId, GLES30.GL_TEXTURE_COMPARE_FUNC, mapCompare(compare));
                }
                if (anisotropySupported && aniso > 1) {
                    GLES30.glSamplerParameterf(glId, GL_TEXTURE_MAX_ANISOTROPY_EXT, Math.min(aniso, maxAnisotropy));
                }
                Integer prev = samplers.put(id, glId);
                if (prev != null) GLES30.glDeleteSamplers(1, new int[] {prev}, 0);
                break;
            }
            case OP_DESTROY_SAMPLER: {
                if (outOfMemory) break;
                Integer prev = samplers.remove(id);
                if (prev != null) GLES30.glDeleteSamplers(1, new int[] {prev}, 0);
                break;
            }
            case OP_CREATE_BIND_GROUP_LAYOUT: {
                int entryCount = in.readInt();
                Map<Integer, Integer> dynSlots = new HashMap<>();
                int dynIndex = 0;
                for (int i = 0; i < entryCount; i++) {
                    int binding = in.readInt();
                    in.readUnsignedByte(); // visibility
                    in.readUnsignedByte(); // type
                    boolean hasDyn = Protocol.flag(in.readUnsignedByte(), 0);
                    if (hasDyn) dynSlots.put(binding, dynIndex++);
                }
                if (!outOfMemory) bindGroupLayoutDynSlots.put(id, dynSlots);
                break;
            }
            case OP_DESTROY_BIND_GROUP_LAYOUT:
                if (!outOfMemory) bindGroupLayoutDynSlots.remove(id);
                break;
            case OP_CREATE_BIND_GROUP: {
                long layoutId = in.readLong();
                int entryCount = in.readInt();
                BindGroupObj bg = new BindGroupObj(layoutId);
                for (int i = 0; i < entryCount; i++) {
                    int binding = in.readInt();
                    long bufId = in.readLong();
                    long offset = in.readLong();
                    long size = in.readLong();
                    long texId = in.readLong();
                    int mipLevel = subresources ? in.readInt() : 0;
                    int arrayLayer = subresources ? in.readInt() : 0;
                    long sampId = in.readLong();
                    bg.entries.put(binding, new BindGroupEntryObj(binding, bufId, offset, size, texId, mipLevel, arrayLayer, sampId));
                }
                if (!outOfMemory) bindGroups.put(id, bg);
                break;
            }
            case OP_DESTROY_BIND_GROUP:
                if (!outOfMemory) bindGroups.remove(id);
                break;
            case OP_CREATE_PIPELINE: {
                execCreatePipeline(id, in);
                break;
            }
            case OP_DESTROY_PIPELINE: {
                if (outOfMemory) break;
                PipelineObj prev = pipelines.remove(id);
                if (prev != null) {
                    if (prev.program != 0) GLES30.glDeleteProgram(prev.program);
                    if (prev.vao != 0) GLES30.glDeleteVertexArrays(1, new int[] {prev.vao}, 0);
                }
                break;
            }
            case OP_CREATE_COMPUTE_PIPELINE: {
                execCreateComputePipeline(id, in);
                break;
            }
            case OP_DESTROY_COMPUTE_PIPELINE: {
                if (outOfMemory) break;
                ComputePipelineObj prev = computePipelines.remove(id);
                if (prev != null && prev.program != 0) {
                    GLES30.glDeleteProgram(prev.program);
                }
                break;
            }
            case OP_READ_BUFFER: {
                long readbackId = in.readLong();
                long offset = in.readLong();
                long size = in.readLong();
                return new PendingReadback(id, readbackId, offset, size);
            }
            case OP_READ_TEXTURE: {
                long readbackId = in.readLong();
                boolean readSurface = Protocol.flag(in.readUnsignedByte(), 0);
                int mipLevel = in.readInt();
                int arrayLayer = in.readInt();
                int rx = in.readInt();
                int ry = in.readInt();
                int rw = in.readInt();
                int rh = in.readInt();
                return new PendingReadback(id, readbackId, readSurface, mipLevel, arrayLayer, rx, ry, rw, rh);
            }
            default:
                throw new IOException("unknown GPU resource op " + kind);
        }
        return null;
    }

    private void execCreatePipeline(long id, DataInputStream in) throws IOException {
        String vertSrc = Protocol.readString(in);
        String fragSrc = Protocol.readString(in);

        int ubCount = in.readInt();
        UniformBlockSlot[] ubs = new UniformBlockSlot[ubCount];
        for (int i = 0; i < ubCount; i++) {
            int group = in.readInt();
            int binding = in.readInt();
            String blockName = Protocol.readString(in);
            int slot = in.readInt();
            ubs[i] = new UniformBlockSlot(group, binding, blockName, slot);
        }

        int spCount = in.readInt();
        SamplerPair[] sps = new SamplerPair[spCount];
        for (int i = 0; i < spCount; i++) {
            String name = Protocol.readString(in);
            int unit = in.readInt();
            int texGroup = in.readInt();
            int texBinding = in.readInt();
            int sampGroup = in.readInt();
            int sampBinding = in.readInt();
            sps[i] = new SamplerPair(name, unit, texGroup, texBinding, sampGroup, sampBinding, true);
        }

        int vbCount = in.readInt();
        VertexBufferLayout[] vbs = new VertexBufferLayout[vbCount];
        for (int i = 0; i < vbCount; i++) {
            long stride = in.readLong();
            int stepMode = in.readUnsignedByte();
            int divisor = stepMode == STEP_INSTANCE ? 1 : 0;
            if (stepMode == STEP_INSTANCE_RATE) {
                stepMode = STEP_INSTANCE;
                divisor = in.readInt();
            }
            int attrCount = in.readInt();
            VertexAttr[] attrs = new VertexAttr[attrCount];
            for (int j = 0; j < attrCount; j++) {
                int fmt = in.readUnsignedByte();
                long offset = in.readLong();
                int location = in.readInt();
                attrs[j] = new VertexAttr(fmt, offset, location);
            }
            vbs[i] = new VertexBufferLayout(stride, stepMode, divisor, attrs);
        }

        int topology = in.readUnsignedByte();
        int frontFace = in.readUnsignedByte();
        int cullMode = in.readUnsignedByte();

        int dsFlags = in.readUnsignedByte();
        boolean depthEnabled = Protocol.flag(dsFlags, 0);
        boolean depthWrite = Protocol.flag(dsFlags, 1);
        int glDepthCompare = GLES30.GL_LESS;
        int depthBias = 0;
        float depthBiasSlope = 0f;
        if (depthEnabled) {
            in.readUnsignedByte(); // depth format
            glDepthCompare = mapCompare(in.readUnsignedByte());
            depthBias = in.readInt();
            depthBiasSlope = in.readFloat();
        }

        int targetCount = in.readInt();
        ColorTarget[] targets = new ColorTarget[targetCount];
        for (int i = 0; i < targetCount; i++) {
            in.readUnsignedByte(); // format
            int mask = in.readUnsignedByte();
            boolean hasBlend = Protocol.flag(in.readUnsignedByte(), 0);
            int sc = GLES30.GL_ONE, dc = GLES30.GL_ZERO, oc = GLES30.GL_FUNC_ADD;
            int sa = GLES30.GL_ONE, da = GLES30.GL_ZERO, oa = GLES30.GL_FUNC_ADD;
            if (hasBlend) {
                sc = mapBlendFactor(in.readUnsignedByte());
                dc = mapBlendFactor(in.readUnsignedByte());
                oc = mapBlendOp(in.readUnsignedByte());
                sa = mapBlendFactor(in.readUnsignedByte());
                da = mapBlendFactor(in.readUnsignedByte());
                oa = mapBlendOp(in.readUnsignedByte());
            }
            targets[i] = new ColorTarget(mask, hasBlend, sc, dc, oc, sa, da, oa);
        }
        int sampleWord = in.readInt();
        boolean hasStorage = (sampleWord & 0x80000000) != 0;
        StorageBufferSlot[] sbs = new StorageBufferSlot[0];
        StorageImageSlot[] sis = new StorageImageSlot[0];
        if (hasStorage) {
            int sbCount = in.readInt();
            sbs = new StorageBufferSlot[sbCount];
            for (int i = 0; i < sbCount; i++) {
                sbs[i] = new StorageBufferSlot(in.readInt(), in.readInt(), in.readInt());
            }
            int siCount = in.readInt();
            sis = new StorageImageSlot[siCount];
            for (int i = 0; i < siCount; i++) {
                sis[i] = new StorageImageSlot(in.readInt(), in.readInt(), in.readInt(), in.readUnsignedByte());
            }
            if (!computeSupported) {
                if (!outOfMemory) {
                    emitError(generation, ERR_UNSUPPORTED, "storage bindings in render pipelines require OpenGL ES 3.1");
                }
                return;
            }
        }
        if (outOfMemory) return;

        if (fragSrc.isEmpty()) {
            // Depth-only pass needs a minimal valid ES 3.00/3.10 fragment shader matching vertex version.
            fragSrc = vertSrc.startsWith("#version 310 es")
                    ? "#version 310 es\nprecision highp float;\nvoid main() {}\n"
                    : "#version 300 es\nprecision highp float;\nvoid main() {}\n";
        }
        StringBuilder errLog = new StringBuilder();
        int vs = compileShader(GLES30.GL_VERTEX_SHADER, vertSrc, errLog);
        int fs = vs != 0 ? compileShader(GLES30.GL_FRAGMENT_SHADER, fragSrc, errLog) : 0;
        if (vs == 0 || fs == 0) {
            if (vs != 0) GLES30.glDeleteShader(vs);
            if (fs != 0) GLES30.glDeleteShader(fs);
            emitError(generation, ERR_SHADER_COMPILE, errLog.toString());
            return;
        }

        int prog = GLES30.glCreateProgram();
        GLES30.glAttachShader(prog, vs);
        GLES30.glAttachShader(prog, fs);
        GLES30.glLinkProgram(prog);
        GLES30.glDeleteShader(vs);
        GLES30.glDeleteShader(fs);

        int[] ok = new int[1];
        GLES30.glGetProgramiv(prog, GLES30.GL_LINK_STATUS, ok, 0);
        if (ok[0] == 0) {
            String info = GLES30.glGetProgramInfoLog(prog);
            Log.w(TAG, "gpu: program link error: " + info);
            GLES30.glDeleteProgram(prog);
            emitError(generation, ERR_SHADER_COMPILE, "program link failed: " + info);
            return;
        }

        GLES30.glUseProgram(prog);
        for (UniformBlockSlot ub : ubs) {
            int idx = GLES30.glGetUniformBlockIndex(prog, ub.blockName);
            if (idx != GLES30.GL_INVALID_INDEX) {
                GLES30.glUniformBlockBinding(prog, idx, ub.slot);
            }
        }
        for (SamplerPair sp : sps) {
            int loc = GLES30.glGetUniformLocation(prog, sp.name);
            if (loc >= 0) {
                GLES30.glUniform1i(loc, sp.unit);
            }
        }
        GLES30.glUseProgram(0);

        int[] vaos = new int[1];
        GLES30.glGenVertexArrays(1, vaos, 0);
        PipelineObj pipe = new PipelineObj(prog, vaos[0], GLES30.glGetUniformLocation(prog, ROWS_UNIFORM), ubs, sbs, sis, sps, vbs,
                mapTopology(topology),
                frontFace == FRONT_CW ? GLES30.GL_CW : GLES30.GL_CCW,
                cullMode, depthEnabled, depthWrite, glDepthCompare, depthBias, depthBiasSlope,
                targets);
        PipelineObj prev = pipelines.put(id, pipe);
        if (prev != null) {
            if (prev.program != 0) GLES30.glDeleteProgram(prev.program);
            if (prev.vao != 0) GLES30.glDeleteVertexArrays(1, new int[] {prev.vao}, 0);
        }
    }

    private void execCreateComputePipeline(long id, DataInputStream in) throws IOException {
        String compSrc = Protocol.readString(in);

        int ubCount = in.readInt();
        UniformBlockSlot[] ubs = new UniformBlockSlot[ubCount];
        for (int i = 0; i < ubCount; i++) {
            ubs[i] = new UniformBlockSlot(in.readInt(), in.readInt(), Protocol.readString(in), in.readInt());
        }
        int sbCount = in.readInt();
        StorageBufferSlot[] sbs = new StorageBufferSlot[sbCount];
        for (int i = 0; i < sbCount; i++) {
            sbs[i] = new StorageBufferSlot(in.readInt(), in.readInt(), in.readInt());
        }
        int siCount = in.readInt();
        StorageImageSlot[] sis = new StorageImageSlot[siCount];
        for (int i = 0; i < siCount; i++) {
            sis[i] = new StorageImageSlot(in.readInt(), in.readInt(), in.readInt(), in.readUnsignedByte());
        }
        int spCount = in.readInt();
        SamplerPair[] sps = new SamplerPair[spCount];
        for (int i = 0; i < spCount; i++) {
            String name = Protocol.readString(in);
            int unit = in.readInt();
            int tg = in.readInt();
            int tb = in.readInt();
            int sg = in.readInt();
            int sb = in.readInt();
            boolean hasSamp = Protocol.flag(in.readUnsignedByte(), 0);
            sps[i] = new SamplerPair(name, unit, tg, tb, sg, sb, hasSamp);
        }

        if (!computeSupported) {
            if (!outOfMemory) {
                emitError(generation, ERR_UNSUPPORTED, "compute pipelines require OpenGL ES 3.1");
            }
            return;
        }
        if (outOfMemory) return;
        StringBuilder errLog = new StringBuilder();
        int cs = compileShader(GLES31.GL_COMPUTE_SHADER, compSrc, errLog);
        if (cs == 0) {
            emitError(generation, ERR_SHADER_COMPILE, errLog.toString());
            return;
        }
        int prog = GLES30.glCreateProgram();
        GLES30.glAttachShader(prog, cs);
        GLES30.glLinkProgram(prog);
        GLES30.glDeleteShader(cs);
        int[] ok = new int[1];
        GLES30.glGetProgramiv(prog, GLES30.GL_LINK_STATUS, ok, 0);
        if (ok[0] == 0) {
            String info = GLES30.glGetProgramInfoLog(prog);
            Log.w(TAG, "gpu: compute program link error: " + info);
            GLES30.glDeleteProgram(prog);
            emitError(generation, ERR_SHADER_COMPILE, "compute program link failed: " + info);
            return;
        }
        GLES30.glUseProgram(prog);
        for (UniformBlockSlot ub : ubs) {
            int idx = GLES30.glGetUniformBlockIndex(prog, ub.blockName);
            if (idx != GLES30.GL_INVALID_INDEX) {
                GLES30.glUniformBlockBinding(prog, idx, ub.slot);
            }
        }
        for (SamplerPair sp : sps) {
            int loc = GLES30.glGetUniformLocation(prog, sp.name);
            if (loc >= 0) {
                GLES30.glUniform1i(loc, sp.unit);
            }
        }
        GLES30.glUseProgram(0);

        ComputePipelineObj prev = computePipelines.put(id, new ComputePipelineObj(prog, ubs, sbs, sis, sps));
        if (prev != null && prev.program != 0) {
            GLES30.glDeleteProgram(prev.program);
        }
    }

    private void execReadBuffer(long bufId, long readbackId, long offset, long size) {
        if (!computeSupported) {
            emitReadback(generation, readbackId, "buffer readback requires OpenGL ES 3.1", new byte[0]);
            return;
        }
        BufferObj buf = buffers.get(bufId);
        if (buf == null) {
            emitReadback(generation, readbackId, "unknown buffer " + bufId, new byte[0]);
            return;
        }
        long n = size == 0 && offset <= buf.size ? (buf.size - offset) : size;
        if (offset < 0 || n < 0 || offset > buf.size || n > buf.size - offset) {
            emitReadback(generation, readbackId, "buffer readback range out of bounds", new byte[0]);
            return;
        }
        if (n == 0) {
            emitReadback(generation, readbackId, "", new byte[0]);
            return;
        }
        flushComputeBarrier();
        GLES30.glBindBuffer(GLES30.GL_COPY_READ_BUFFER, buf.glId);
        java.nio.Buffer mapped = GLES30.glMapBufferRange(
                GLES30.GL_COPY_READ_BUFFER, (int) offset, (int) n, GLES30.GL_MAP_READ_BIT);
        if (!(mapped instanceof ByteBuffer)) {
            if (mapped != null) GLES30.glUnmapBuffer(GLES30.GL_COPY_READ_BUFFER);
            GLES30.glBindBuffer(GLES30.GL_COPY_READ_BUFFER, 0);
            emitReadback(generation, readbackId, "OpenGL ES could not map buffer for readback", new byte[0]);
            return;
        }
        byte[] out = new byte[(int) n];
        ((ByteBuffer) mapped).get(out);
        GLES30.glUnmapBuffer(GLES30.GL_COPY_READ_BUFFER);
        GLES30.glBindBuffer(GLES30.GL_COPY_READ_BUFFER, 0);
        emitReadback(generation, readbackId, "", out);
    }

    private void execReadTexture(long texId, long readbackId, boolean readSurface,
            int mipLevel, int arrayLayer, int rx, int ry, int rw, int rh) {
        flushComputeBarrier();
        int srcW, srcH;
        // A texture holds its top row first, the window's framebuffer its bottom row.
        boolean flipY = readSurface;
        int wideFormat = FORMAT_UNDEFINED;
        int pixelBytes = 4;
        int pixelType = GLES30.GL_UNSIGNED_BYTE;
        if (readSurface) {
            if (msaaFbo != 0) {
                resolveMsaa();
                flipY = false;
            }
            GLES30.glBindFramebuffer(GLES30.GL_FRAMEBUFFER, msaaResolveFbo);
            srcW = width;
            srcH = height;
        } else {
            TextureObj tex = textures.get(texId);
            if (tex == null || tex.isDepth || tex.sampleCount > 1) {
                emitReadback(generation, readbackId, "texture not found or not directly readable", new byte[0]);
                return;
            }
            srcW = Math.max(1, tex.width >> mipLevel);
            srcH = Math.max(1, tex.height >> mipLevel);
            if (readFbo == 0) {
                int[] ids = new int[1];
                GLES30.glGenFramebuffers(1, ids, 0);
                readFbo = ids[0];
            }
            GLES30.glBindFramebuffer(GLES30.GL_FRAMEBUFFER, readFbo);
            attachTextureToFbo(GLES30.GL_FRAMEBUFFER, GLES30.GL_COLOR_ATTACHMENT0, tex, mipLevel, arrayLayer);
            // OpenGL ES reads float formats back as four 32-bit floats and 16-bit normalized ones as four shorts, which gpu.go packs as the format stores them.
            switch (tex.format) {
                case FORMAT_RGBA16_FLOAT:
                case FORMAT_RG11B10_FLOAT:
                case FORMAT_R32_FLOAT:
                case FORMAT_RGBA32_FLOAT:
                case FORMAT_R16_FLOAT:
                case FORMAT_RG16_FLOAT:
                    wideFormat = tex.format;
                    pixelBytes = 16;
                    pixelType = GLES30.GL_FLOAT;
                    break;
                case FORMAT_R16_UNORM:
                case FORMAT_RG16_UNORM:
                case FORMAT_RGBA16_UNORM:
                    wideFormat = tex.format;
                    pixelBytes = 8;
                    pixelType = GLES30.GL_UNSIGNED_SHORT;
                    break;
                default:
                    break;
            }
            if (GLES30.glCheckFramebufferStatus(GLES30.GL_FRAMEBUFFER) != GLES30.GL_FRAMEBUFFER_COMPLETE) {
                GLES30.glBindFramebuffer(GLES30.GL_FRAMEBUFFER, 0);
                emitReadback(generation, readbackId, "readback framebuffer incomplete", new byte[0]);
                return;
            }
        }
        int w = rw > 0 ? Math.min(rw, srcW - rx) : Math.max(0, srcW - rx);
        int h = rh > 0 ? Math.min(rh, srcH - ry) : Math.max(0, srcH - ry);
        if (w <= 0 || h <= 0) {
            GLES30.glBindFramebuffer(GLES30.GL_FRAMEBUFFER, 0);
            emitReadback(generation, readbackId, "", new byte[0]);
            return;
        }
        int glY = flipY ? Math.max(0, srcH - (ry + h)) : ry;
        byte[] raw = new byte[w * h * pixelBytes];
        ByteBuffer buf = ByteBuffer.wrap(raw);
        GLES30.glPixelStorei(GLES30.GL_PACK_ALIGNMENT, 1);
        GLES30.glReadPixels(rx, glY, w, h, GLES30.GL_RGBA, pixelType, buf);
        GLES30.glBindFramebuffer(GLES30.GL_FRAMEBUFFER, 0);

        if (flipY && h > 1) {
            int rowBytes = w * pixelBytes;
            byte[] tmp = new byte[rowBytes];
            for (int y = 0; y < h / 2; y++) {
                int top = y * rowBytes;
                int bot = (h - 1 - y) * rowBytes;
                System.arraycopy(raw, top, tmp, 0, rowBytes);
                System.arraycopy(raw, bot, raw, top, rowBytes);
                System.arraycopy(tmp, 0, raw, bot, rowBytes);
            }
        }
        emitReadback(generation, readbackId, "", raw, wideFormat);
    }

    private static final class CopyOp {
        int kind;
        int passIndex;
        long srcId, dstId;
        long srcOff, dstOff, size;
        int bytesPerRow, rowsPerImage;
        int srcMip, srcLayer, sx, sy;
        int dstMip, dstLayer, dx, dy;
        int w, h, layers;
    }

    private CopyOp readCopyOp(DataInputStream in) throws IOException {
        CopyOp cp = new CopyOp();
        cp.kind = in.readUnsignedByte();
        cp.passIndex = in.readInt();
        cp.srcId = in.readLong();
        cp.dstId = in.readLong();
        switch (cp.kind) {
            case COPY_BUFFER_TO_BUFFER:
                cp.srcOff = in.readLong();
                cp.dstOff = in.readLong();
                cp.size = in.readLong();
                break;
            case COPY_BUFFER_TO_TEXTURE:
                cp.srcOff = in.readLong();
                cp.bytesPerRow = in.readInt();
                cp.rowsPerImage = in.readInt();
                cp.dstMip = in.readInt();
                cp.dstLayer = in.readInt();
                cp.dx = in.readInt();
                cp.dy = in.readInt();
                cp.w = in.readInt();
                cp.h = in.readInt();
                cp.layers = Math.max(in.readInt(), 1);
                break;
            case COPY_TEXTURE_TO_TEXTURE:
                cp.srcMip = in.readInt();
                cp.srcLayer = in.readInt();
                cp.sx = in.readInt();
                cp.sy = in.readInt();
                cp.dstMip = in.readInt();
                cp.dstLayer = in.readInt();
                cp.dx = in.readInt();
                cp.dy = in.readInt();
                cp.w = in.readInt();
                cp.h = in.readInt();
                cp.layers = Math.max(in.readInt(), 1);
                break;
            default:
                throw new IOException("unknown GPU copy op " + cp.kind);
        }
        return cp;
    }

    private void execCopyOp(CopyOp cp) {
        flushComputeBarrier();
        switch (cp.kind) {
            case COPY_BUFFER_TO_BUFFER: {
                BufferObj src = buffers.get(cp.srcId);
                BufferObj dst = buffers.get(cp.dstId);
                if (src != null && dst != null && cp.size > 0) {
                    GLES30.glBindBuffer(GLES30.GL_COPY_READ_BUFFER, src.glId);
                    GLES30.glBindBuffer(GLES30.GL_COPY_WRITE_BUFFER, dst.glId);
                    GLES30.glCopyBufferSubData(GLES30.GL_COPY_READ_BUFFER, GLES30.GL_COPY_WRITE_BUFFER,
                            (int) cp.srcOff, (int) cp.dstOff, (int) cp.size);
                    GLES30.glBindBuffer(GLES30.GL_COPY_READ_BUFFER, 0);
                    GLES30.glBindBuffer(GLES30.GL_COPY_WRITE_BUFFER, 0);
                }
                break;
            }
            case COPY_BUFFER_TO_TEXTURE: {
                BufferObj src = buffers.get(cp.srcId);
                TextureObj dst = textures.get(cp.dstId);
                if (src != null && dst != null && !dst.isRenderbuffer && !dst.isDepth && dst.bpp > 0 && cp.w > 0 && cp.h > 0) {
                    // dst.bpp is a block's bytes in a compressed format, whose rows are rows of 4x4 blocks.
                    int blocksX = dst.isCompressed ? (cp.w + 3) / 4 : cp.w;
                    int rows = dst.isCompressed ? (cp.h + 3) / 4 : cp.h;
                    int rowBytes = cp.bytesPerRow > 0 ? cp.bytesPerRow : blocksX * dst.bpp;
                    // From one layer, face or slice to the next.
                    int imageBytes = rowBytes * Math.max(cp.rowsPerImage, rows);
                    int copyLen = (int) Math.min(src.size - cp.srcOff,
                            (long) imageBytes * (cp.layers - 1) + (long) rowBytes * (rows - 1) + blocksX * dst.bpp);
                    if (copyLen > 0) {
                        GLES30.glBindBuffer(GLES30.GL_COPY_READ_BUFFER, src.glId);
                        java.nio.Buffer mapped = GLES30.glMapBufferRange(
                                GLES30.GL_COPY_READ_BUFFER, (int) cp.srcOff, copyLen, GLES30.GL_MAP_READ_BIT);
                        if (mapped != null) {
                            java.nio.Buffer upload = mapped;
                            if ((dst.format == FORMAT_BGRA8_UNORM || dst.format == FORMAT_BGRA8_UNORM_SRGB) && mapped instanceof ByteBuffer) {
                                byte[] tmp = new byte[copyLen];
                                ((ByteBuffer) mapped).get(tmp);
                                upload = ByteBuffer.wrap(swapRB(tmp, 0, tmp.length));
                            }
                            GLES30.glBindTexture(dst.target, dst.glId);
                            GLES30.glPixelStorei(GLES30.GL_UNPACK_ALIGNMENT, 1);
                            if (!dst.isCompressed && (dst.target == GLES30.GL_TEXTURE_2D_ARRAY || dst.target == GLES30.GL_TEXTURE_3D)) {
                                int rowPixels = (cp.bytesPerRow > 0 && cp.bytesPerRow != cp.w * dst.bpp) ? cp.bytesPerRow / dst.bpp : 0;
                                GLES30.glPixelStorei(GLES30.GL_UNPACK_ROW_LENGTH, rowPixels);
                                GLES30.glPixelStorei(GLES30.GL_UNPACK_IMAGE_HEIGHT, cp.rowsPerImage > 0 ? cp.rowsPerImage : 0);
                                GLES30.glTexSubImage3D(dst.target, cp.dstMip, cp.dx, cp.dy, cp.dstLayer, cp.w, cp.h, cp.layers,
                                        dst.pixelFormat, dst.pixelType, upload);
                                GLES30.glPixelStorei(GLES30.GL_UNPACK_ROW_LENGTH, 0);
                                GLES30.glPixelStorei(GLES30.GL_UNPACK_IMAGE_HEIGHT, 0);
                            } else {
                                copyImages(dst, cp, (ByteBuffer) upload, blocksX * dst.bpp, rows, rowBytes, imageBytes);
                            }
                            GLES30.glBindTexture(dst.target, 0);
                            GLES30.glUnmapBuffer(GLES30.GL_COPY_READ_BUFFER);
                        }
                        GLES30.glBindBuffer(GLES30.GL_COPY_READ_BUFFER, 0);
                    }
                }
                break;
            }
            case COPY_TEXTURE_TO_TEXTURE: {
                TextureObj src = textures.get(cp.srcId);
                TextureObj dst = textures.get(cp.dstId);
                if (src != null && dst != null && (src.isCompressed || dst.isCompressed || src.sampleCount > 1)) {
                    // A framebuffer takes no compressed texture and a multisampled one takes no blit.
                    if (!es32) {
                        emitError(generation, ERR_UNSUPPORTED, "CopyTextureToTexture: " + (src.sampleCount > 1 ? "multisampled" : "compressed")
                                + " textures need OpenGL ES 3.2");
                        break;
                    }
                    GLES32.glCopyImageSubData(src.glId, src.target, cp.srcMip, cp.sx, cp.sy, cp.srcLayer,
                            dst.glId, dst.target, cp.dstMip, cp.dx, cp.dy, cp.dstLayer, cp.w, cp.h, cp.layers);
                    break;
                }
                if (src != null && dst != null && cp.w > 0 && cp.h > 0) {
                    if (readFbo == 0) {
                        int[] ids = new int[1];
                        GLES30.glGenFramebuffers(1, ids, 0);
                        readFbo = ids[0];
                    }
                    if (drawFbo == 0) {
                        int[] ids = new int[1];
                        GLES30.glGenFramebuffers(1, ids, 0);
                        drawFbo = ids[0];
                    }
                    GLES30.glDisable(GLES30.GL_SCISSOR_TEST);
                    int attachment = GLES30.GL_COLOR_ATTACHMENT0;
                    int mask = GLES30.GL_COLOR_BUFFER_BIT;
                    if (src.isDepth) {
                        attachment = GLES30.GL_DEPTH_ATTACHMENT;
                        mask = GLES30.GL_DEPTH_BUFFER_BIT;
                        if (src.format == FORMAT_DEPTH24_PLUS_STENCIL8) {
                            attachment = GLES30.GL_DEPTH_STENCIL_ATTACHMENT;
                            mask |= GLES30.GL_STENCIL_BUFFER_BIT;
                        }
                    }
                    GLES30.glBindFramebuffer(GLES30.GL_READ_FRAMEBUFFER, readFbo);
                    GLES30.glBindFramebuffer(GLES30.GL_DRAW_FRAMEBUFFER, drawFbo);
                    if (src.isDepth) {
                        // What an earlier copy left attached need not fit a depth buffer.
                        detachFromFbos(GLES30.GL_COLOR_ATTACHMENT0);
                    }
                    for (int l = 0; l < cp.layers; l++) {
                        attachTextureToFbo(GLES30.GL_READ_FRAMEBUFFER, attachment, src, cp.srcMip, cp.srcLayer + l);
                        attachTextureToFbo(GLES30.GL_DRAW_FRAMEBUFFER, attachment, dst, cp.dstMip, cp.dstLayer + l);
                        GLES30.glBlitFramebuffer(cp.sx, cp.sy, cp.sx + cp.w, cp.sy + cp.h, cp.dx, cp.dy, cp.dx + cp.w, cp.dy + cp.h,
                                mask, GLES30.GL_NEAREST);
                    }
                    if (src.isDepth) {
                        detachFromFbos(attachment);
                    }
                    GLES30.glBindFramebuffer(GLES30.GL_FRAMEBUFFER, 0);
                }
                break;
            }
        }
    }

    /** Uploads a buffer copy image by image without the gaps between its rows, as OpenGL ES has no row length for compressed pixels and takes a cube's faces one by one. */
    private static void copyImages(TextureObj dst, CopyOp cp, ByteBuffer pixels, int row, int rows, int rowBytes, int imageBytes) {
        ByteBuffer packed = ByteBuffer.allocateDirect(row * rows);
        byte[] line = new byte[row];
        for (int l = 0; l < cp.layers; l++) {
            packed.clear();
            for (int y = 0; y < rows; y++) {
                pixels.position(l * imageBytes + y * rowBytes);
                pixels.get(line);
                packed.put(line);
            }
            packed.flip();
            int target = dst.target == GLES30.GL_TEXTURE_CUBE_MAP
                    ? GLES30.GL_TEXTURE_CUBE_MAP_POSITIVE_X + Math.min(cp.dstLayer + l, 5) : dst.target;
            if (!dst.isCompressed) {
                GLES30.glTexSubImage2D(target, cp.dstMip, cp.dx, cp.dy, cp.w, cp.h, dst.pixelFormat, dst.pixelType, packed);
            } else if (target == GLES30.GL_TEXTURE_2D_ARRAY) {
                GLES30.glCompressedTexSubImage3D(target, cp.dstMip, cp.dx, cp.dy, cp.dstLayer + l,
                        cp.w, cp.h, 1, dst.internalFormat, row * rows, packed);
            } else {
                GLES30.glCompressedTexSubImage2D(target, cp.dstMip, cp.dx, cp.dy, cp.w, cp.h, dst.internalFormat, row * rows, packed);
            }
        }
    }

    private int execComputePass(DataInputStream in) throws IOException {
        ComputePipelineObj activePipe = null;
        BindGroupObj[] boundGroups = new BindGroupObj[8];
        int[][] boundDynOffsets = new int[8][];
        boolean bindingsDirty = true;
        int maxUnitUsed = 0;

        int cmdCount = in.readInt();
        for (int i = 0; i < cmdCount; i++) {
            int cmd = in.readUnsignedByte();
            switch (cmd) {
                case CMD_SET_COMPUTE_PIPELINE: {
                    long pipeId = in.readLong();
                    activePipe = computePipelines.get(pipeId);
                    if (activePipe != null) {
                        GLES30.glUseProgram(activePipe.program);
                        bindingsDirty = true;
                    }
                    break;
                }
                case CMD_SET_BIND_GROUP: {
                    int slot = in.readInt();
                    long bgId = in.readLong();
                    int dynCount = in.readInt();
                    int[] dyn = dynCount > 0 ? new int[dynCount] : null;
                    for (int d = 0; d < dynCount; d++) dyn[d] = in.readInt();
                    if (slot >= 0 && slot < boundGroups.length) {
                        boundGroups[slot] = bindGroups.get(bgId);
                        boundDynOffsets[slot] = dyn;
                        bindingsDirty = true;
                    }
                    break;
                }
                case CMD_DISPATCH: {
                    int gx = in.readInt();
                    int gy = in.readInt();
                    int gz = in.readInt();
                    if (!computeSupported) {
                        emitError(generation, ERR_UNSUPPORTED, "compute dispatch requires OpenGL ES 3.1");
                        break;
                    }
                    if (activePipe != null && gx > 0 && gy > 0 && gz > 0) {
                        flushComputeDispatchBarrier();
                        if (bindingsDirty) {
                            maxUnitUsed = Math.max(maxUnitUsed, bindStageResources(
                                    activePipe.uniformBlocks, activePipe.storageBuffers,
                                    activePipe.storageImages, activePipe.samplerPairs,
                                    boundGroups, boundDynOffsets));
                            bindingsDirty = false;
                        }
                        GLES31.glDispatchCompute(gx, gy, gz);
                        computeDirty = true;
                    }
                    break;
                }
                case CMD_DISPATCH_INDIRECT: {
                    long bufId = in.readLong();
                    long offset = in.readLong();
                    if (!computeSupported) {
                        emitError(generation, ERR_UNSUPPORTED, "indirect compute dispatch requires OpenGL ES 3.1");
                        break;
                    }
                    BufferObj indirectBuf = buffers.get(bufId);
                    if (activePipe != null && indirectBuf != null) {
                        flushComputeDispatchBarrier();
                        if (bindingsDirty) {
                            maxUnitUsed = Math.max(maxUnitUsed, bindStageResources(
                                    activePipe.uniformBlocks, activePipe.storageBuffers,
                                    activePipe.storageImages, activePipe.samplerPairs,
                                    boundGroups, boundDynOffsets));
                            bindingsDirty = false;
                        }
                        GLES30.glBindBuffer(GLES31.GL_DISPATCH_INDIRECT_BUFFER, indirectBuf.glId);
                        GLES31.glDispatchComputeIndirect(offset);
                        GLES30.glBindBuffer(GLES31.GL_DISPATCH_INDIRECT_BUFFER, 0);
                        computeDirty = true;
                    }
                    break;
                }
                default:
                    throw new IOException("unknown GPU compute command " + cmd);
            }
        }
        return maxUnitUsed;
    }

    private int execRenderPass(DataInputStream in, int colorCount) throws IOException {
        long[] colorTexIds = new long[colorCount];
        long[] resolveTexIds = new long[colorCount];
        int[] colorMips = new int[colorCount];
        int[] colorLayers = new int[colorCount];
        int[] colorLoadOps = new int[colorCount];
        int[] colorStoreOps = new int[colorCount];
        int[] colorClears = new int[colorCount];
        for (int i = 0; i < colorCount; i++) {
            colorTexIds[i] = in.readLong();
            resolveTexIds[i] = in.readLong();
            colorMips[i] = in.readInt();
            colorLayers[i] = in.readInt();
            colorLoadOps[i] = in.readUnsignedByte();
            colorStoreOps[i] = in.readUnsignedByte();
            colorClears[i] = in.readInt();
        }

        boolean hasDepth = Protocol.flag(in.readUnsignedByte(), 0);
        long depthTexId = 0;
        int depthLoadOp = 0;
        float clearDepth = 1f;
        int stencilLoadOp = 0;
        int clearStencil = 0;
        if (hasDepth) {
            depthTexId = in.readLong();
            depthLoadOp = in.readUnsignedByte();
            in.readUnsignedByte(); // depthStoreOp
            clearDepth = in.readFloat();
            stencilLoadOp = in.readUnsignedByte();
            in.readUnsignedByte(); // stencilStoreOp
            clearStencil = in.readInt();
        }

        boolean surfaceColor = false;
        boolean hasOffscreenColor = false;
        for (int i = 0; i < colorCount; i++) {
            if (colorTexIds[i] == 0) surfaceColor = true;
            else hasOffscreenColor = true;
        }
        boolean needsSurfaceScratch = surfaceColor && ((hasDepth && depthTexId != 0) || hasOffscreenColor || colorCount > 1);
        boolean offscreen = (colorCount > 0 && !surfaceColor) || (colorCount == 0 && hasDepth && depthTexId != 0)
                || needsSurfaceScratch;
        int passW = width;
        int passH = height;
        int[] drawBufs = new int[Math.max(colorCount, 1)];
        int drawBufCount = 1;
        boolean surfaceMsaa = false;
        boolean surfaceDirect = false;
        int passSamples = msaaFbo != 0 ? 4 : 1;

        if (!offscreen) {
            GLES30.glBindFramebuffer(GLES30.GL_FRAMEBUFFER, msaaFbo);
        } else {
            if (needsSurfaceScratch) {
                GLES30.glBindFramebuffer(GLES30.GL_FRAMEBUFFER, 0);
                surfaceMsaa = glInt(GLES30.GL_SAMPLE_BUFFERS, 0) > 0 || glInt(GLES30.GL_SAMPLES, 0) > 1;
                boolean foundSamples = false;
                for (int i = 0; i < colorCount; i++) {
                    if (colorTexIds[i] == 0) continue;
                    TextureObj tex = textures.get(colorTexIds[i]);
                    if (tex != null) {
                        passSamples = Math.max(tex.sampleCount, 1);
                        foundSamples = true;
                        break;
                    }
                }
                if (!foundSamples && hasDepth && depthTexId != 0) {
                    TextureObj dtex = textures.get(depthTexId);
                    if (dtex != null) {
                        passSamples = Math.max(dtex.sampleCount, 1);
                    }
                }
            }
            // The view's 4x color buffer goes beside other 4x attachments as it is, which keeps its samples.
            surfaceDirect = needsSurfaceScratch && msaaFbo != 0 && passSamples > 1;
            if (offscreenFbo == 0) {
                int[] ids = new int[1];
                GLES30.glGenFramebuffers(1, ids, 0);
                offscreenFbo = ids[0];
            }
            GLES30.glBindFramebuffer(GLES30.GL_FRAMEBUFFER, offscreenFbo);
            int attachedColors = 0;
            boolean haveSize = needsSurfaceScratch;
            for (int i = 0; i < colorCount; i++) {
                long texId = colorTexIds[i];
                if (texId == 0) {
                    if (surfaceDirect) {
                        GLES30.glFramebufferRenderbuffer(GLES30.GL_FRAMEBUFFER,
                                GLES30.GL_COLOR_ATTACHMENT0 + i, GLES30.GL_RENDERBUFFER, msaaColorRb);
                        drawBufs[i] = GLES30.GL_COLOR_ATTACHMENT0 + i;
                        attachedColors++;
                    } else if (needsSurfaceScratch) {
                        int targetId = ensureSurfaceColorTarget(i, passW, passH, passSamples);
                        if (targetId == 0) {
                            GLES30.glBindFramebuffer(GLES30.GL_FRAMEBUFFER, 0);
                            return 0;
                        }
                        if (surfaceColorIsRb[i]) {
                            GLES30.glFramebufferRenderbuffer(GLES30.GL_FRAMEBUFFER,
                                    GLES30.GL_COLOR_ATTACHMENT0 + i, GLES30.GL_RENDERBUFFER, targetId);
                        } else {
                            GLES30.glFramebufferTexture2D(GLES30.GL_FRAMEBUFFER,
                                    GLES30.GL_COLOR_ATTACHMENT0 + i, GLES30.GL_TEXTURE_2D, targetId, 0);
                        }
                        drawBufs[i] = GLES30.GL_COLOR_ATTACHMENT0 + i;
                        attachedColors++;
                    } else {
                        GLES30.glFramebufferTexture2D(GLES30.GL_FRAMEBUFFER, GLES30.GL_COLOR_ATTACHMENT0 + i,
                                GLES30.GL_TEXTURE_2D, 0, 0);
                        drawBufs[i] = GLES30.GL_NONE;
                    }
                    continue;
                }
                TextureObj tex = textures.get(texId);
                if (tex != null) {
                    attachTextureToFbo(GLES30.GL_FRAMEBUFFER, GLES30.GL_COLOR_ATTACHMENT0 + i,
                            tex, colorMips[i], colorLayers[i]);
                    drawBufs[i] = GLES30.GL_COLOR_ATTACHMENT0 + i;
                    attachedColors++;
                    if (!haveSize) {
                        passW = Math.max(1, tex.width >> colorMips[i]);
                        passH = Math.max(1, tex.height >> colorMips[i]);
                        haveSize = true;
                    }
                } else {
                    GLES30.glFramebufferTexture2D(GLES30.GL_FRAMEBUFFER, GLES30.GL_COLOR_ATTACHMENT0 + i,
                            GLES30.GL_TEXTURE_2D, 0, 0);
                    drawBufs[i] = GLES30.GL_NONE;
                }
            }
            for (int i = colorCount; i < maxAttachedColors; i++) {
                GLES30.glFramebufferTexture2D(GLES30.GL_FRAMEBUFFER, GLES30.GL_COLOR_ATTACHMENT0 + i,
                        GLES30.GL_TEXTURE_2D, 0, 0);
            }
            maxAttachedColors = Math.max(maxAttachedColors, colorCount);
            if (attachedColors == 0) {
                drawBufs[0] = GLES30.GL_NONE;
                drawBufCount = 1;
                GLES30.glDrawBuffers(1, drawBufs, 0);
            } else {
                drawBufCount = colorCount;
                GLES30.glDrawBuffers(colorCount, drawBufs, 0);
            }
            GLES30.glFramebufferTexture2D(GLES30.GL_FRAMEBUFFER, GLES30.GL_DEPTH_STENCIL_ATTACHMENT,
                    GLES30.GL_TEXTURE_2D, 0, 0);
            if (hasDepth && depthTexId != 0) {
                TextureObj dtex = textures.get(depthTexId);
                if (dtex != null) {
                    int att = dtex.format == FORMAT_DEPTH24_PLUS_STENCIL8
                            ? GLES30.GL_DEPTH_STENCIL_ATTACHMENT : GLES30.GL_DEPTH_ATTACHMENT;
                    attachTextureToFbo(GLES30.GL_FRAMEBUFFER, att, dtex, 0, 0);
                    if (attachedColors == 0) {
                        passW = dtex.width;
                        passH = dtex.height;
                    }
                }
            } else if (hasDepth && surfaceDirect) {
                attachMsaaDepth();
            }
        }

        // Whether the pass's attachments hold their top row first, as all but the window's framebuffer do.
        boolean topFirst = offscreen || msaaFbo != 0;
        if (surfaceColor || !offscreen) msaaDirty = msaaFbo != 0;
        int rows = topFirst ? ROWS_DOWN : passH;

        // Default pass viewport, scissor, and clear ops.
        GLES30.glViewport(0, 0, passW, passH);
        GLES30.glDepthRangef(0f, 1f);
        GLES30.glDisable(GLES30.GL_SCISSOR_TEST);
        GLES30.glColorMask(true, true, true, true);
        GLES30.glDepthMask(true);

        if (colorCount == 1 && colorLoadOps[0] == LOAD_CLEAR) {
            int c = colorClears[0];
            GLES30.glClearColor(((c >>> 24) & 0xff) / 255f, ((c >>> 16) & 0xff) / 255f,
                    ((c >>> 8) & 0xff) / 255f, (c & 0xff) / 255f);
            int mask = GLES30.GL_COLOR_BUFFER_BIT;
            if (hasDepth && depthLoadOp == LOAD_CLEAR) {
                GLES30.glClearDepthf(clearDepth);
                mask |= GLES30.GL_DEPTH_BUFFER_BIT;
            }
            if (hasDepth && stencilLoadOp == LOAD_CLEAR) {
                GLES30.glClearStencil(clearStencil);
                mask |= GLES30.GL_STENCIL_BUFFER_BIT;
            }
            GLES30.glClear(mask);
        } else {
            for (int i = 0; i < colorCount; i++) {
                if (colorLoadOps[i] == LOAD_CLEAR) {
                    int c = colorClears[i];
                    float[] rgba = {((c >>> 24) & 0xff) / 255f, ((c >>> 16) & 0xff) / 255f,
                            ((c >>> 8) & 0xff) / 255f, (c & 0xff) / 255f};
                    GLES30.glClearBufferfv(GLES30.GL_COLOR, i, rgba, 0);
                }
            }
            int dsMask = 0;
            if (hasDepth && depthLoadOp == LOAD_CLEAR) {
                GLES30.glClearDepthf(clearDepth);
                dsMask |= GLES30.GL_DEPTH_BUFFER_BIT;
            }
            if (hasDepth && stencilLoadOp == LOAD_CLEAR) {
                GLES30.glClearStencil(clearStencil);
                dsMask |= GLES30.GL_STENCIL_BUFFER_BIT;
            }
            if (dsMask != 0) GLES30.glClear(dsMask);
        }

        int maxUnitUsed = 0;
        if (needsSurfaceScratch && !surfaceDirect) {
            boolean loaded = false;
            for (int i = 0; i < colorCount; i++) {
                if (colorTexIds[i] != 0 || colorLoadOps[i] != LOAD_LOAD) continue;
                loaded = true;
                if (loadSurfaceScratch(i, surfaceMsaa, passW, passH)) {
                    maxUnitUsed = Math.max(maxUnitUsed, 1);
                }
                if (outOfMemory) {
                    GLES30.glBindFramebuffer(GLES30.GL_FRAMEBUFFER, 0);
                    return maxUnitUsed;
                }
            }
            if (loaded) {
                GLES30.glBindFramebuffer(GLES30.GL_FRAMEBUFFER, offscreenFbo);
                GLES30.glDrawBuffers(drawBufCount, drawBufs, 0);
                GLES30.glViewport(0, 0, passW, passH);
                GLES30.glDepthMask(true);
            }
        }

        // Pass dynamic binding state.
        PipelineObj activePipe = null;
        BindGroupObj[] boundGroups = new BindGroupObj[8];
        int[][] boundDynOffsets = new int[8][];
        BufferObj[] boundVBs = new BufferObj[16];
        long[] boundVBOffsets = new long[16];
        BufferObj boundIB = null;
        int boundIBFormat = INDEX_UINT16;
        long boundIBOffset = 0;
        boolean bindingsDirty = true;
        boolean vertexDirty = true;

        int cmdCount = in.readInt();
        for (int i = 0; i < cmdCount; i++) {
            int cmd = in.readUnsignedByte();
            switch (cmd) {
                case CMD_SET_VIEWPORT: {
                    float vx = in.readFloat();
                    float vy = in.readFloat();
                    float vw = in.readFloat();
                    float vh = in.readFloat();
                    float minD = in.readFloat();
                    float maxD = in.readFloat();
                    int glY = Math.round(topFirst ? vy : passH - (vy + vh));
                    GLES30.glViewport(Math.round(vx), glY, Math.round(vw), Math.round(vh));
                    GLES30.glDepthRangef(minD, maxD);
                    break;
                }
                case CMD_SET_SCISSOR: {
                    int sx = in.readInt();
                    int sy = in.readInt();
                    int sw = in.readInt();
                    int sh = in.readInt();
                    int glY = topFirst ? sy : passH - (sy + sh);
                    GLES30.glEnable(GLES30.GL_SCISSOR_TEST);
                    GLES30.glScissor(sx, glY, Math.max(sw, 0), Math.max(sh, 0));
                    break;
                }
                case CMD_SET_PIPELINE: {
                    long pipeId = in.readLong();
                    activePipe = pipelines.get(pipeId);
                    if (activePipe != null) {
                        applyPipelineState(activePipe, rows);
                        bindingsDirty = true;
                        vertexDirty = true;
                    }
                    break;
                }
                case CMD_SET_BIND_GROUP: {
                    int slot = in.readInt();
                    long bgId = in.readLong();
                    int dynCount = in.readInt();
                    int[] dyn = dynCount > 0 ? new int[dynCount] : null;
                    for (int d = 0; d < dynCount; d++) dyn[d] = in.readInt();
                    if (slot >= 0 && slot < boundGroups.length) {
                        boundGroups[slot] = bindGroups.get(bgId);
                        boundDynOffsets[slot] = dyn;
                        bindingsDirty = true;
                    }
                    break;
                }
                case CMD_SET_VERTEX_BUFFER: {
                    int slot = in.readInt();
                    long bufId = in.readLong();
                    long offset = in.readLong();
                    if (slot >= 0 && slot < boundVBs.length) {
                        boundVBs[slot] = buffers.get(bufId);
                        boundVBOffsets[slot] = offset;
                        vertexDirty = true;
                    }
                    break;
                }
                case CMD_SET_INDEX_BUFFER: {
                    long bufId = in.readLong();
                    boundIBFormat = in.readUnsignedByte();
                    boundIBOffset = in.readLong();
                    boundIB = buffers.get(bufId);
                    break;
                }
                case CMD_SET_STENCIL_REFERENCE: {
                    in.readInt();
                    break;
                }
                case CMD_SET_BLEND_CONSTANT: {
                    float r = in.readFloat();
                    float g = in.readFloat();
                    float b = in.readFloat();
                    float a = in.readFloat();
                    GLES30.glBlendColor(r, g, b, a);
                    break;
                }
                case CMD_DRAW: {
                    int vertexCount = in.readInt();
                    int firstVertex = in.readInt();
                    if (activePipe != null && vertexCount > 0) {
                        if (vertexDirty) {
                            bindVertexBuffers(activePipe, boundVBs, boundVBOffsets, 0, 0);
                            vertexDirty = false;
                        }
                        if (bindingsDirty) {
                            maxUnitUsed = Math.max(maxUnitUsed, bindResources(activePipe, boundGroups, boundDynOffsets));
                            bindingsDirty = false;
                        }
                        GLES30.glDrawArrays(activePipe.glTopology, firstVertex, vertexCount);
                    }
                    break;
                }
                case CMD_DRAW_INDEXED: {
                    int indexCount = in.readInt();
                    int firstIndex = in.readInt();
                    int baseVertex = in.readInt();
                    if (activePipe != null && boundIB != null && indexCount > 0) {
                        if (vertexDirty || baseVertex != 0) {
                            bindVertexBuffers(activePipe, boundVBs, boundVBOffsets, baseVertex, 0);
                            vertexDirty = baseVertex != 0;
                        }
                        if (bindingsDirty) {
                            maxUnitUsed = Math.max(maxUnitUsed, bindResources(activePipe, boundGroups, boundDynOffsets));
                            bindingsDirty = false;
                        }
                        GLES30.glBindBuffer(GLES30.GL_ELEMENT_ARRAY_BUFFER, boundIB.glId);
                        int type = boundIBFormat == INDEX_UINT32 ? GLES30.GL_UNSIGNED_INT : GLES30.GL_UNSIGNED_SHORT;
                        int elemBytes = boundIBFormat == INDEX_UINT32 ? 4 : 2;
                        GLES30.glDrawElements(activePipe.glTopology, indexCount, type,
                                (int) (boundIBOffset + (long) firstIndex * elemBytes));
                    }
                    break;
                }
                case CMD_DRAW_INSTANCED: {
                    int vertexCount = in.readInt();
                    int instanceCount = in.readInt();
                    int firstVertex = in.readInt();
                    int firstInstance = in.readInt();
                    if (activePipe != null && vertexCount > 0 && instanceCount > 0) {
                        if (vertexDirty || firstInstance != 0) {
                            bindVertexBuffers(activePipe, boundVBs, boundVBOffsets, 0, firstInstance);
                            vertexDirty = firstInstance != 0;
                        }
                        if (bindingsDirty) {
                            maxUnitUsed = Math.max(maxUnitUsed, bindResources(activePipe, boundGroups, boundDynOffsets));
                            bindingsDirty = false;
                        }
                        GLES30.glDrawArraysInstanced(activePipe.glTopology, firstVertex, vertexCount, instanceCount);
                    }
                    break;
                }
                case CMD_DRAW_INDEXED_INSTANCED: {
                    int indexCount = in.readInt();
                    int instanceCount = in.readInt();
                    int firstIndex = in.readInt();
                    int firstInstance = in.readInt();
                    int baseVertex = in.readInt();
                    if (activePipe != null && boundIB != null && indexCount > 0 && instanceCount > 0) {
                        if (vertexDirty || baseVertex != 0 || firstInstance != 0) {
                            bindVertexBuffers(activePipe, boundVBs, boundVBOffsets, baseVertex, firstInstance);
                            vertexDirty = baseVertex != 0 || firstInstance != 0;
                        }
                        if (bindingsDirty) {
                            maxUnitUsed = Math.max(maxUnitUsed, bindResources(activePipe, boundGroups, boundDynOffsets));
                            bindingsDirty = false;
                        }
                        GLES30.glBindBuffer(GLES30.GL_ELEMENT_ARRAY_BUFFER, boundIB.glId);
                        int type = boundIBFormat == INDEX_UINT32 ? GLES30.GL_UNSIGNED_INT : GLES30.GL_UNSIGNED_SHORT;
                        int elemBytes = boundIBFormat == INDEX_UINT32 ? 4 : 2;
                        GLES30.glDrawElementsInstanced(activePipe.glTopology, indexCount, type,
                                (int) (boundIBOffset + (long) firstIndex * elemBytes), instanceCount);
                    }
                    break;
                }
                case CMD_DRAW_INDIRECT: {
                    long bufId = in.readLong();
                    long offset = in.readLong();
                    if (!drawIndirectSupported) {
                        emitError(generation, ERR_UNSUPPORTED, "indirect draw requires OpenGL ES 3.1");
                        break;
                    }
                    BufferObj indirectBuf = buffers.get(bufId);
                    if (activePipe != null && indirectBuf != null) {
                        if (vertexDirty) {
                            bindVertexBuffers(activePipe, boundVBs, boundVBOffsets, 0, 0);
                            vertexDirty = false;
                        }
                        if (bindingsDirty) {
                            maxUnitUsed = Math.max(maxUnitUsed, bindResources(activePipe, boundGroups, boundDynOffsets));
                            bindingsDirty = false;
                        }
                        GLES30.glBindBuffer(GLES31.GL_DRAW_INDIRECT_BUFFER, indirectBuf.glId);
                        GLES31.glDrawArraysIndirect(activePipe.glTopology, offset);
                        GLES30.glBindBuffer(GLES31.GL_DRAW_INDIRECT_BUFFER, 0);
                    }
                    break;
                }
                case CMD_DRAW_INDEXED_INDIRECT: {
                    long bufId = in.readLong();
                    long offset = in.readLong();
                    if (!drawIndirectSupported) {
                        emitError(generation, ERR_UNSUPPORTED, "indirect draw requires OpenGL ES 3.1");
                        break;
                    }
                    BufferObj indirectBuf = buffers.get(bufId);
                    if (activePipe != null && boundIB != null && indirectBuf != null) {
                        if (vertexDirty) {
                            bindVertexBuffers(activePipe, boundVBs, boundVBOffsets, 0, 0);
                            vertexDirty = false;
                        }
                        if (bindingsDirty) {
                            maxUnitUsed = Math.max(maxUnitUsed, bindResources(activePipe, boundGroups, boundDynOffsets));
                            bindingsDirty = false;
                        }
                        GLES30.glBindBuffer(GLES30.GL_ELEMENT_ARRAY_BUFFER, boundIB.glId);
                        int type = boundIBFormat == INDEX_UINT32 ? GLES30.GL_UNSIGNED_INT : GLES30.GL_UNSIGNED_SHORT;
                        GLES30.glBindBuffer(GLES31.GL_DRAW_INDIRECT_BUFFER, indirectBuf.glId);
                        GLES31.glDrawElementsIndirect(activePipe.glTopology, type, offset);
                        GLES30.glBindBuffer(GLES31.GL_DRAW_INDIRECT_BUFFER, 0);
                    }
                    break;
                }
                default:
                    throw new IOException("unknown GPU render command " + cmd);
            }
        }
        if (offscreen) {
            for (int i = 0; i < colorCount; i++) {
                if (colorTexIds[i] == 0 || resolveTexIds[i] == 0) continue;
                TextureObj dst = textures.get(resolveTexIds[i]);
                if (dst == null) continue;
                if (drawFbo == 0) {
                    int[] ids = new int[1];
                    GLES30.glGenFramebuffers(1, ids, 0);
                    drawFbo = ids[0];
                }
                GLES30.glDisable(GLES30.GL_SCISSOR_TEST);
                GLES30.glBindFramebuffer(GLES30.GL_READ_FRAMEBUFFER, offscreenFbo);
                GLES30.glReadBuffer(GLES30.GL_COLOR_ATTACHMENT0 + i);
                GLES30.glBindFramebuffer(GLES30.GL_DRAW_FRAMEBUFFER, drawFbo);
                GLES30.glFramebufferTexture2D(GLES30.GL_DRAW_FRAMEBUFFER, GLES30.GL_DEPTH_ATTACHMENT,
                        GLES30.GL_TEXTURE_2D, 0, 0);
                attachTextureToFbo(GLES30.GL_DRAW_FRAMEBUFFER, GLES30.GL_COLOR_ATTACHMENT0, dst, 0, 0);
                GLES30.glBlitFramebuffer(0, 0, passW, passH, 0, 0, dst.width, dst.height,
                        GLES30.GL_COLOR_BUFFER_BIT, GLES30.GL_NEAREST);
            }
            if (needsSurfaceScratch && !surfaceDirect) {
                for (int i = 0; i < colorCount; i++) {
                    if (colorTexIds[i] != 0 || colorStoreOps[i] == STORE_DISCARD) continue;
                    if (storeSurfaceScratch(i, surfaceMsaa, passW, passH)) {
                        maxUnitUsed = Math.max(maxUnitUsed, 1);
                    }
                }
            }
            GLES30.glBindFramebuffer(GLES30.GL_FRAMEBUFFER, 0);
        }
        return maxUnitUsed;
    }

    private void applyPipelineState(PipelineObj p, int rows) {
        GLES30.glUseProgram(p.program);
        GLES30.glUniform1i(p.rowsLoc, rows);
        GLES30.glBindVertexArray(p.vao);
        // Mirroring y reverses the winding.
        boolean clockwise = (p.glFrontFace == GLES30.GL_CW) != (rows == ROWS_DOWN);
        GLES30.glFrontFace(clockwise ? GLES30.GL_CW : GLES30.GL_CCW);
        if (p.cullMode == CULL_NONE) {
            GLES30.glDisable(GLES30.GL_CULL_FACE);
        } else {
            GLES30.glEnable(GLES30.GL_CULL_FACE);
            GLES30.glCullFace(p.cullMode == CULL_FRONT ? GLES30.GL_FRONT : GLES30.GL_BACK);
        }
        if (p.depthEnabled) {
            GLES30.glEnable(GLES30.GL_DEPTH_TEST);
            GLES30.glDepthMask(p.depthWrite);
            GLES30.glDepthFunc(p.glDepthCompare);
            if (p.depthBias != 0 || p.depthBiasSlopeScale != 0f) {
                GLES30.glEnable(GLES30.GL_POLYGON_OFFSET_FILL);
                GLES30.glPolygonOffset(p.depthBiasSlopeScale, p.depthBias);
            } else {
                GLES30.glDisable(GLES30.GL_POLYGON_OFFSET_FILL);
            }
        } else {
            GLES30.glDisable(GLES30.GL_DEPTH_TEST);
            GLES30.glDepthMask(false);
            GLES30.glDisable(GLES30.GL_POLYGON_OFFSET_FILL);
        }
        if (p.targets.length > 1 && maxColorAttachments > 1) {
            applyColorTargets(p.targets);
            return;
        }
        // These calls set every draw buffer, so they also undo applyColorTargets.
        if (p.targets.length == 0) {
            GLES30.glColorMask(true, true, true, true);
            GLES30.glDisable(GLES30.GL_BLEND);
            return;
        }
        ColorTarget t = p.targets[0];
        GLES30.glColorMask((t.writeMask & 1) != 0, (t.writeMask & 2) != 0,
                (t.writeMask & 4) != 0, (t.writeMask & 8) != 0);
        if (t.blendEnabled) {
            GLES30.glEnable(GLES30.GL_BLEND);
            GLES30.glBlendFuncSeparate(t.srcColor, t.dstColor, t.srcAlpha, t.dstAlpha);
            GLES30.glBlendEquationSeparate(t.opColor, t.opAlpha);
        } else {
            GLES30.glDisable(GLES30.GL_BLEND);
        }
    }

    /** Sets the write mask and blend state of each draw buffer from its own target. */
    private void applyColorTargets(ColorTarget[] targets) {
        for (int i = 0; i < targets.length; i++) {
            ColorTarget t = targets[i];
            if (!es32) {
                GLES31Ext.glColorMaskiEXT(i, (t.writeMask & 1) != 0, (t.writeMask & 2) != 0,
                        (t.writeMask & 4) != 0, (t.writeMask & 8) != 0);
                if (t.blendEnabled) {
                    GLES31Ext.glEnableiEXT(GLES30.GL_BLEND, i);
                    GLES31Ext.glBlendFuncSeparateiEXT(i, t.srcColor, t.dstColor, t.srcAlpha, t.dstAlpha);
                    GLES31Ext.glBlendEquationSeparateiEXT(i, t.opColor, t.opAlpha);
                } else {
                    GLES31Ext.glDisableiEXT(GLES30.GL_BLEND, i);
                }
                continue;
            }
            GLES32.glColorMaski(i, (t.writeMask & 1) != 0, (t.writeMask & 2) != 0,
                    (t.writeMask & 4) != 0, (t.writeMask & 8) != 0);
            if (t.blendEnabled) {
                GLES32.glEnablei(GLES30.GL_BLEND, i);
                GLES32.glBlendFuncSeparatei(i, t.srcColor, t.dstColor, t.srcAlpha, t.dstAlpha);
                GLES32.glBlendEquationSeparatei(i, t.opColor, t.opAlpha);
            } else {
                GLES32.glDisablei(GLES30.GL_BLEND, i);
            }
        }
    }

    private void bindVertexBuffers(PipelineObj p, BufferObj[] vbs, long[] offsets, int baseVertex, int firstInstance) {
        GLES30.glBindVertexArray(p.vao);
        for (int slot = 0; slot < p.vertexBuffers.length && slot < vbs.length; slot++) {
            VertexBufferLayout layout = p.vertexBuffers[slot];
            BufferObj vb = vbs[slot];
            if (vb == null) continue;
            GLES30.glBindBuffer(GLES30.GL_ARRAY_BUFFER, vb.glId);
            long baseOffset = offsets[slot];
            if (layout.stepMode == STEP_INSTANCE) {
                baseOffset += (long) firstInstance * layout.stride;
            } else {
                baseOffset += (long) baseVertex * layout.stride;
            }
            for (VertexAttr a : layout.attrs) {
                GLES30.glEnableVertexAttribArray(a.location);
                int attrOff = (int) (baseOffset + a.offset);
                int stride = (int) layout.stride;
                switch (a.format) {
                    case VTX_FLOAT32:
                        GLES30.glVertexAttribPointer(a.location, 1, GLES30.GL_FLOAT, false, stride, attrOff);
                        break;
                    case VTX_FLOAT32X2:
                        GLES30.glVertexAttribPointer(a.location, 2, GLES30.GL_FLOAT, false, stride, attrOff);
                        break;
                    case VTX_FLOAT32X3:
                        GLES30.glVertexAttribPointer(a.location, 3, GLES30.GL_FLOAT, false, stride, attrOff);
                        break;
                    case VTX_FLOAT32X4:
                        GLES30.glVertexAttribPointer(a.location, 4, GLES30.GL_FLOAT, false, stride, attrOff);
                        break;
                    case VTX_UNORM8X4:
                        GLES30.glVertexAttribPointer(a.location, 4, GLES30.GL_UNSIGNED_BYTE, true, stride, attrOff);
                        break;
                    case VTX_SINT32:
                        GLES30.glVertexAttribIPointer(a.location, 1, GLES30.GL_INT, stride, attrOff);
                        break;
                    case VTX_SINT32X2:
                        GLES30.glVertexAttribIPointer(a.location, 2, GLES30.GL_INT, stride, attrOff);
                        break;
                    case VTX_SINT32X3:
                        GLES30.glVertexAttribIPointer(a.location, 3, GLES30.GL_INT, stride, attrOff);
                        break;
                    case VTX_SINT32X4:
                        GLES30.glVertexAttribIPointer(a.location, 4, GLES30.GL_INT, stride, attrOff);
                        break;
                    case VTX_UINT32:
                        GLES30.glVertexAttribIPointer(a.location, 1, GLES30.GL_UNSIGNED_INT, stride, attrOff);
                        break;
                    case VTX_UINT32X2:
                        GLES30.glVertexAttribIPointer(a.location, 2, GLES30.GL_UNSIGNED_INT, stride, attrOff);
                        break;
                    case VTX_UINT32X3:
                        GLES30.glVertexAttribIPointer(a.location, 3, GLES30.GL_UNSIGNED_INT, stride, attrOff);
                        break;
                    case VTX_UINT32X4:
                        GLES30.glVertexAttribIPointer(a.location, 4, GLES30.GL_UNSIGNED_INT, stride, attrOff);
                        break;
                    default:
                        break;
                }
                GLES30.glVertexAttribDivisor(a.location, layout.divisor);
            }
        }
    }

    private int bindResources(PipelineObj p, BindGroupObj[] groups, int[][] dynOffsets) {
        return bindStageResources(p.uniformBlocks, p.storageBuffers, p.storageImages, p.samplerPairs, groups, dynOffsets);
    }

    private int bindStageResources(UniformBlockSlot[] uniformBlocks, StorageBufferSlot[] storageBuffers,
            StorageImageSlot[] storageImages, SamplerPair[] samplerPairs,
            BindGroupObj[] groups, int[][] dynOffsets) {
        for (UniformBlockSlot ub : uniformBlocks) {
            if (ub.group < 0 || ub.group >= groups.length) continue;
            BindGroupObj bg = groups[ub.group];
            if (bg == null) continue;
            BindGroupEntryObj entry = bg.entries.get(ub.binding);
            if (entry == null || entry.bufferId == 0) continue;
            BufferObj buf = buffers.get(entry.bufferId);
            if (buf == null) continue;
            long off = entry.offset;
            if (dynOffsets[ub.group] != null) {
                Map<Integer, Integer> dynSlots = bindGroupLayoutDynSlots.get(bg.layoutId);
                Integer dynIdx = dynSlots != null ? dynSlots.get(ub.binding) : null;
                if (dynIdx != null && dynIdx >= 0 && dynIdx < dynOffsets[ub.group].length) {
                    off += dynOffsets[ub.group][dynIdx] & 0xffffffffL;
                }
            }
            long sz = entry.size > 0 ? entry.size : (buf.size - off);
            if (off == 0 && sz >= buf.size) {
                GLES30.glBindBufferBase(GLES30.GL_UNIFORM_BUFFER, ub.slot, buf.glId);
            } else if (off < buf.size && sz > 0) {
                if (off + sz > buf.size) sz = buf.size - off;
                long padded = (sz + 15L) & ~15L;
                long bindSz = (padded > sz && off + padded <= buf.allocSize) ? padded : sz;
                GLES30.glBindBufferRange(GLES30.GL_UNIFORM_BUFFER, ub.slot, buf.glId, (int) off, (int) bindSz);
            }
        }
        if (computeSupported && storageBuffers != null) {
            for (StorageBufferSlot sb : storageBuffers) {
                if (sb.group < 0 || sb.group >= groups.length) continue;
                BindGroupObj bg = groups[sb.group];
                if (bg == null) continue;
                BindGroupEntryObj entry = bg.entries.get(sb.binding);
                if (entry == null || entry.bufferId == 0) continue;
                BufferObj buf = buffers.get(entry.bufferId);
                if (buf == null) continue;
                long off = entry.offset;
                if (dynOffsets[sb.group] != null) {
                    Map<Integer, Integer> dynSlots = bindGroupLayoutDynSlots.get(bg.layoutId);
                    Integer dynIdx = dynSlots != null ? dynSlots.get(sb.binding) : null;
                    if (dynIdx != null && dynIdx >= 0 && dynIdx < dynOffsets[sb.group].length) {
                        off += dynOffsets[sb.group][dynIdx] & 0xffffffffL;
                    }
                }
                long sz = entry.size > 0 ? entry.size : (buf.size - off);
                if (off == 0 && sz >= buf.size) {
                    GLES30.glBindBufferBase(GLES31.GL_SHADER_STORAGE_BUFFER, sb.slot, buf.glId);
                } else if (off < buf.size && sz > 0) {
                    if (off + sz > buf.size) sz = buf.size - off;
                    GLES30.glBindBufferRange(GLES31.GL_SHADER_STORAGE_BUFFER, sb.slot, buf.glId, (int) off, (int) sz);
                }
            }
        }
        if (computeSupported && storageImages != null) {
            for (StorageImageSlot si : storageImages) {
                if (si.group < 0 || si.group >= groups.length) continue;
                BindGroupObj bg = groups[si.group];
                if (bg == null) continue;
                BindGroupEntryObj entry = bg.entries.get(si.binding);
                if (entry == null || entry.textureId == 0) continue;
                TextureObj tex = textures.get(entry.textureId);
                if (tex == null || tex.isRenderbuffer) continue;
                int access = GLES31.GL_READ_WRITE;
                if (si.access == STORAGE_ACCESS_READ) access = GLES31.GL_READ_ONLY;
                else if (si.access == STORAGE_ACCESS_WRITE) access = GLES31.GL_WRITE_ONLY;
                // The entry's mip level binds; a 3D texture binds layered so the shader addresses every depth slice, and an array or cube texture binds the one layer the entry names.
                boolean layered = tex.target == GLES30.GL_TEXTURE_3D;
                GLES31.glBindImageTexture(si.slot, tex.glId, entry.mipLevel, layered, entry.arrayLayer, access, tex.internalFormat);
            }
        }
        int maxUnits = 0;
        for (SamplerPair sp : samplerPairs) {
            GLES30.glActiveTexture(GLES30.GL_TEXTURE0 + sp.unit);
            int texGlId = 0;
            int texTarget = GLES30.GL_TEXTURE_2D;
            if (sp.texGroup >= 0 && sp.texGroup < groups.length && groups[sp.texGroup] != null) {
                BindGroupEntryObj te = groups[sp.texGroup].entries.get(sp.texBinding);
                if (te != null && te.textureId != 0) {
                    TextureObj tex = textures.get(te.textureId);
                    if (tex != null) {
                        texGlId = tex.glId;
                        texTarget = tex.target;
                    }
                }
            }
            GLES30.glBindTexture(texTarget, texGlId);

            int sampGlId = 0;
            if (sp.hasSampler && sp.sampGroup >= 0 && sp.sampGroup < groups.length && groups[sp.sampGroup] != null) {
                BindGroupEntryObj se = groups[sp.sampGroup].entries.get(sp.sampBinding);
                if (se != null && se.samplerId != 0) {
                    Integer sId = samplers.get(se.samplerId);
                    if (sId != null) sampGlId = sId;
                }
            }
            GLES30.glBindSampler(sp.unit, sampGlId);
            if (sp.unit + 1 > maxUnits) maxUnits = sp.unit + 1;
        }
        return maxUnits;
    }

    // --- Event emission back to Go (Protocol.GPU_EVENT) ---

    private void emitDeviceReady(int gen, int w, int h, int surfaceFmt,
            int maxTex, int max3D, long maxBuf, long maxUbo, int maxBindGroups, int maxVBs, int maxAttrs, int uboAlign,
            boolean storageBuffers, boolean compute, boolean msaa4x, boolean depth32f, boolean aniso, boolean texture3D,
            String vendor, String renderer, boolean compETC2, boolean compASTC, boolean compBC, boolean compRGTC,
            boolean storageTextures, boolean storageSubresources, long maxSSBO, int wgSizeX, int wgSizeY, int wgSizeZ, int wgInvocations, int wgCount,
            int maxColorAttachments, int floatCaps, int surfaceSamples) {
        ByteArrayOutputStream bytes = new ByteArrayOutputStream();
        DataOutputStream d = new DataOutputStream(bytes);
        try {
            d.writeInt(surfaceId);
            d.writeInt(viewId);
            d.writeByte(EVENT_DEVICE_READY);
            d.writeInt(gen);
            d.writeInt(w);
            d.writeInt(h);
            d.writeByte(surfaceFmt);
            d.writeInt(maxTex);
            d.writeLong(maxBuf);
            d.writeLong(maxUbo);
            d.writeInt(maxBindGroups);
            d.writeInt(maxVBs);
            d.writeInt(maxAttrs);
            d.writeInt(uboAlign);
            int feats = (storageBuffers ? 1 : 0) | (compute ? 2 : 0) | (msaa4x ? 4 : 0)
                    | (depth32f ? 8 : 0) | (aniso ? 16 : 0) | (texture3D ? 32 : 0)
                    | (compETC2 ? 64 : 0) | (compASTC ? 128 : 0);
            d.writeByte(feats);
            d.writeInt(max3D);
            Protocol.writeString(d, vendor == null ? "" : vendor);
            Protocol.writeString(d, renderer == null ? "" : renderer);
            int feats2 = (compBC ? 1 : 0) | (storageTextures ? 2 : 0) | (storageSubresources ? 4 : 0)
                    | (compRGTC ? 8 : 0) | 16; // 16: maps the EAC R11 and RG11 formats
            d.writeByte(feats2);
            d.writeLong(maxSSBO);
            d.writeInt(wgSizeX);
            d.writeInt(wgSizeY);
            d.writeInt(wgSizeZ);
            d.writeInt(wgInvocations);
            d.writeInt(wgCount);
            d.writeInt(maxColorAttachments);
            d.writeByte(floatCaps);
            d.writeByte(1); // reads STEP_INSTANCE_RATE
            d.writeByte(surfaceSamples);
        } catch (IOException impossible) {
            throw new AssertionError(impossible);
        }
        reporter.send(bytes.toByteArray());
    }

    private void emitResize(int gen, int w, int h) {
        ByteArrayOutputStream bytes = new ByteArrayOutputStream();
        DataOutputStream d = new DataOutputStream(bytes);
        try {
            d.writeInt(surfaceId);
            d.writeInt(viewId);
            d.writeByte(EVENT_RESIZE);
            d.writeInt(gen);
            d.writeInt(w);
            d.writeInt(h);
        } catch (IOException impossible) {
            throw new AssertionError(impossible);
        }
        reporter.send(bytes.toByteArray());
    }

    private void emitDeviceLost(int gen, int reason, String message) {
        ByteArrayOutputStream bytes = new ByteArrayOutputStream();
        DataOutputStream d = new DataOutputStream(bytes);
        try {
            d.writeInt(surfaceId);
            d.writeInt(viewId);
            d.writeByte(EVENT_DEVICE_LOST);
            d.writeInt(gen);
            d.writeByte(reason);
            Protocol.writeString(d, message == null ? "" : message);
        } catch (IOException impossible) {
            throw new AssertionError(impossible);
        }
        reporter.send(bytes.toByteArray());
    }

    private void emitError(int gen, int errorCode, String message) {
        ByteArrayOutputStream bytes = new ByteArrayOutputStream();
        DataOutputStream d = new DataOutputStream(bytes);
        try {
            d.writeInt(surfaceId);
            d.writeInt(viewId);
            d.writeByte(EVENT_ERROR);
            d.writeInt(gen);
            d.writeByte(errorCode);
            Protocol.writeString(d, message == null ? "" : message);
        } catch (IOException impossible) {
            throw new AssertionError(impossible);
        }
        reporter.send(bytes.toByteArray());
    }

    private void decodeAndUploadTextureSource(Context appCtx, int expectedGen, long texId, long requestId,
            int format, int reqMips, boolean generateMipmaps, boolean straightAlpha, String assetPath, byte[] encoded) {
        if (destroyed || generation != expectedGen) return;
        BitmapFactory.Options opts = new BitmapFactory.Options();
        opts.inPreferredConfig = Bitmap.Config.ARGB_8888;
        opts.inPremultiplied = !straightAlpha;
        if (Build.VERSION.SDK_INT >= 26) {
            opts.inPreferredColorSpace = ColorSpace.get(ColorSpace.Named.SRGB);
        }
        Bitmap bmp = null;
        try {
            if (assetPath != null && !assetPath.isEmpty()) {
                try (InputStream is = appCtx.getAssets().open(assetPath);
                        Exif.Source header = new Exif.Source(() -> appCtx.getAssets().open(assetPath))) {
                    bmp = BitmapFactory.decodeStream(is, null, opts);
                    bmp = Upright.turn(bmp, Exif.orientation(header));
                } catch (IOException e) {
                    if (requestId != 0) {
                        emitTextureSource(expectedGen, requestId, texId, 0, 0, 0, ERR_FAILED, "network", e.getMessage());
                    }
                    return;
                }
            } else if (encoded != null && encoded.length > 0) {
                bmp = Upright.turn(BitmapFactory.decodeByteArray(encoded, 0, encoded.length, opts), encoded);
            }
        } catch (Throwable t) {
            if (requestId != 0) {
                emitTextureSource(expectedGen, requestId, texId, 0, 0, 0, ERR_FAILED, "decode", t.getMessage());
            }
            return;
        }
        if (bmp == null || bmp.getWidth() <= 0 || bmp.getHeight() <= 0) {
            if (bmp != null) bmp.recycle();
            if (requestId != 0) {
                emitTextureSource(expectedGen, requestId, texId, 0, 0, 0, ERR_FAILED, "decode", "android: cannot decode image");
            }
            return;
        }
        if (bmp.getConfig() != Bitmap.Config.ARGB_8888) {
            Bitmap converted = bmp.copy(Bitmap.Config.ARGB_8888, false);
            bmp.recycle();
            bmp = converted;
            if (bmp == null) {
                if (requestId != 0) {
                    emitTextureSource(expectedGen, requestId, texId, 0, 0, 0, ERR_FAILED, "decode", "android: cannot convert bitmap to RGBA8");
                }
                return;
            }
        }
        final Bitmap readyBmp = bmp;
        ShaderNode.glHandler().post(() -> {
            try {
                if (destroyed || ShaderNode.glFailed() || generation != expectedGen) {
                    return;
                }
                if (outOfMemory) {
                    if (requestId != 0) {
                        emitTextureSource(expectedGen, requestId, texId, 0, 0, 0, ERR_OUT_OF_MEMORY, "", ShaderNode.OOM_MESSAGE);
                    }
                    return;
                }
                if (!ready || eglSurface == null) {
                    return;
                }
                EGLDisplay display = ShaderNode.eglDisplay();
                EGLContext context = ShaderNode.eglContext();
                if (display == null || context == null || context == EGL14.EGL_NO_CONTEXT) return;
                if (!EGL14.eglMakeCurrent(display, eglSurface, eglSurface, context)) {
                    if (EGL14.eglGetError() == EGL14.EGL_CONTEXT_LOST) handleContextLost();
                    return;
                }
                int w = readyBmp.getWidth();
                int h = readyBmp.getHeight();
                int maxDim = glInt(GLES30.GL_MAX_TEXTURE_SIZE, 4096);
                if (w > maxDim || h > maxDim) {
                    if (requestId != 0) {
                        emitTextureSource(expectedGen, requestId, texId, 0, 0, 0, ERR_INVALID_DESCRIPTOR, "",
                                "android: decoded texture " + w + "x" + h + " exceeds limit " + maxDim);
                    }
                    return;
                }
                int fullMips = 1;
                int m = Math.max(w, h);
                while (m > 1) { m >>= 1; fullMips++; }
                int mips = reqMips;
                if (generateMipmaps) {
                    if (mips == 0) mips = fullMips;
                    else if (mips > fullMips) {
                        if (requestId != 0) {
                            emitTextureSource(expectedGen, requestId, texId, 0, 0, 0, ERR_INVALID_DESCRIPTOR, "",
                                    "android: mip levels " + mips + " exceed maximum " + fullMips);
                        }
                        return;
                    }
                } else {
                    if (mips == 0) mips = 1;
                    else if (mips > fullMips) {
                        if (requestId != 0) {
                            emitTextureSource(expectedGen, requestId, texId, 0, 0, 0, ERR_INVALID_DESCRIPTOR, "",
                                    "android: mip levels " + mips + " exceed maximum " + fullMips);
                        }
                        return;
                    }
                }

                int[] fmt = mapTextureFormat(format);
                int internalFmt = fmt[0], pixFmt = fmt[1], pixType = fmt[2], bpp = fmt[3];
                int[] ids = new int[1];
                GLES30.glGenTextures(1, ids, 0);
                int glId = ids[0];
                GLES30.glBindTexture(GLES30.GL_TEXTURE_2D, glId);
                GLES30.glTexStorage2D(GLES30.GL_TEXTURE_2D, mips, internalFmt, w, h);
                if (ranOutOfMemory()) {
                    GLES30.glBindTexture(GLES30.GL_TEXTURE_2D, 0);
                    GLES30.glDeleteTextures(1, new int[] {glId}, 0);
                    if (requestId != 0) {
                        emitTextureSource(expectedGen, requestId, texId, 0, 0, 0, ERR_OUT_OF_MEMORY, "", ShaderNode.OOM_MESSAGE);
                    }
                    loseOutOfMemory(null);
                    return;
                }
                GLES30.glPixelStorei(GLES30.GL_UNPACK_ALIGNMENT, 1);
                GLES30.glPixelStorei(GLES30.GL_UNPACK_ROW_LENGTH, 0);
                GLUtils.texSubImage2D(GLES30.GL_TEXTURE_2D, 0, 0, 0, readyBmp, pixFmt, pixType);
                if (generateMipmaps && mips > 1) {
                    GLES30.glGenerateMipmap(GLES30.GL_TEXTURE_2D);
                }
                GLES30.glTexParameteri(GLES30.GL_TEXTURE_2D, GLES30.GL_TEXTURE_MIN_FILTER, GLES30.GL_LINEAR);
                GLES30.glTexParameteri(GLES30.GL_TEXTURE_2D, GLES30.GL_TEXTURE_MAG_FILTER, GLES30.GL_LINEAR);
                GLES30.glTexParameteri(GLES30.GL_TEXTURE_2D, GLES30.GL_TEXTURE_WRAP_S, GLES30.GL_CLAMP_TO_EDGE);
                GLES30.glTexParameteri(GLES30.GL_TEXTURE_2D, GLES30.GL_TEXTURE_WRAP_T, GLES30.GL_CLAMP_TO_EDGE);
                GLES30.glBindTexture(GLES30.GL_TEXTURE_2D, 0);
                if (ranOutOfMemory()) {
                    GLES30.glDeleteTextures(1, new int[] {glId}, 0);
                    if (requestId != 0) {
                        emitTextureSource(expectedGen, requestId, texId, 0, 0, 0, ERR_OUT_OF_MEMORY, "", ShaderNode.OOM_MESSAGE);
                    }
                    loseOutOfMemory(null);
                    return;
                }

                TextureObj created = new TextureObj(glId, GLES30.GL_TEXTURE_2D, w, h, 1, mips, 1,
                        format, internalFmt, pixFmt, pixType, bpp, false, false, false);
                TextureObj prev = textures.put(texId, created);
                if (prev != null) deleteTextureObj(prev);

                if (requestId != 0) {
                    emitTextureSource(expectedGen, requestId, texId, w, h, mips, 0, "", "");
                }
            } finally {
                readyBmp.recycle();
            }
        });
    }

    private void emitTextureSource(int gen, long requestId, long textureId, int w, int h, int mipLevels,
            int errorCode, String imageError, String message) {
        ByteArrayOutputStream bytes = new ByteArrayOutputStream(64);
        DataOutputStream d = new DataOutputStream(bytes);
        try {
            d.writeInt(surfaceId);
            d.writeInt(viewId);
            d.writeByte(EVENT_TEXTURE_SOURCE);
            d.writeInt(gen);
            d.writeLong(requestId);
            d.writeLong(textureId);
            d.writeInt(w);
            d.writeInt(h);
            d.writeInt(mipLevels);
            d.writeByte(errorCode);
            Protocol.writeString(d, imageError == null ? "" : imageError);
            Protocol.writeString(d, message == null ? "" : message);
        } catch (IOException impossible) {
            throw new AssertionError(impossible);
        }
        reporter.send(bytes.toByteArray());
    }

    private void emitReadback(int gen, long readbackId, String errorMessage, byte[] pixels) {
        emitReadback(gen, readbackId, errorMessage, pixels, FORMAT_UNDEFINED);
    }

    private void emitReadback(int gen, long readbackId, String errorMessage, byte[] pixels, int wideFormat) {
        ByteArrayOutputStream bytes = new ByteArrayOutputStream(32 + pixels.length);
        DataOutputStream d = new DataOutputStream(bytes);
        try {
            d.writeInt(surfaceId);
            d.writeInt(viewId);
            d.writeByte(EVENT_READBACK);
            d.writeInt(gen);
            d.writeLong(readbackId);
            Protocol.writeString(d, errorMessage == null ? "" : errorMessage);
            d.writeInt(pixels.length);
            d.write(pixels);
            d.writeByte(wideFormat);
        } catch (IOException impossible) {
            throw new AssertionError(impossible);
        }
        reporter.send(bytes.toByteArray());
    }

    // --- OpenGL ES 3.0 helpers & enum mappings ---

    private static int glInt(int pname, int fallback) {
        int[] v = new int[1];
        GLES30.glGetIntegerv(pname, v, 0);
        return v[0] > 0 ? v[0] : fallback;
    }

    private static int glIntIndexed(int pname, int index, int fallback) {
        int[] v = new int[1];
        GLES30.glGetIntegeri_v(pname, index, v, 0);
        return v[0] > 0 ? v[0] : fallback;
    }

    private static long glLong(int pname, long fallback) {
        long[] v = new long[1];
        GLES30.glGetInteger64v(pname, v, 0);
        return v[0] > 0 ? v[0] : fallback;
    }

    /**
     * Whether glBindImageTexture binds the mip level it names, asked with an OpenGL ES 3.1 context current. An ANGLE without google/angle@57524dc99ea5 (June 2024), such as Android 14's, goes on writing the level of a texture that was bound first, without an error. Its GL_VERSION does not tell, since Android's own builds do not number their revision, so any ANGLE writes two levels of a small texture and reads them back, and one that does not return both has the fault. The other drivers have not shown it.
     */
    static boolean bindsImageLevels(String glVersion) {
        if (glVersion != null && !glVersion.contains("ANGLE")) return true;
        int cs = compileShader(GLES31.GL_COMPUTE_SHADER, "#version 310 es\n"
                + "layout(local_size_x = 1) in;\n"
                + "layout(rgba8, binding = 0) writeonly uniform highp image2D dst;\n"
                + "uniform highp float red;\n"
                + "void main() { imageStore(dst, ivec2(0), vec4(red, 1.0 - red, 0.0, 1.0)); }\n", new StringBuilder());
        if (cs == 0) return false;
        int prog = GLES30.glCreateProgram();
        GLES30.glAttachShader(prog, cs);
        GLES30.glLinkProgram(prog);
        GLES30.glDeleteShader(cs);
        int[] tex = new int[1], fbo = new int[1];
        GLES30.glGenTextures(1, tex, 0);
        GLES30.glBindTexture(GLES30.GL_TEXTURE_2D, tex[0]);
        GLES30.glTexStorage2D(GLES30.GL_TEXTURE_2D, 2, GLES30.GL_RGBA8, 2, 2);
        GLES30.glBindTexture(GLES30.GL_TEXTURE_2D, 0);
        GLES30.glUseProgram(prog);
        int red = GLES30.glGetUniformLocation(prog, "red");
        for (int level = 0; level < 2; level++) {
            GLES30.glUniform1f(red, 1 - level);
            GLES31.glBindImageTexture(0, tex[0], level, false, 0, GLES31.GL_WRITE_ONLY, GLES30.GL_RGBA8);
            GLES31.glDispatchCompute(1, 1, 1);
            GLES31.glMemoryBarrier(COMPUTE_ALL_BARRIERS);
        }
        GLES30.glUseProgram(0);
        GLES30.glGenFramebuffers(1, fbo, 0);
        GLES30.glBindFramebuffer(GLES30.GL_FRAMEBUFFER, fbo[0]);
        boolean ok = true;
        for (int level = 0; level < 2; level++) {
            byte[] px = new byte[4];
            GLES30.glFramebufferTexture2D(GLES30.GL_FRAMEBUFFER, GLES30.GL_COLOR_ATTACHMENT0, GLES30.GL_TEXTURE_2D, tex[0], level);
            GLES30.glReadPixels(0, 0, 1, 1, GLES30.GL_RGBA, GLES30.GL_UNSIGNED_BYTE, ByteBuffer.wrap(px));
            ok &= px[level] == (byte) 255 && px[1 - level] == 0;
        }
        GLES30.glBindFramebuffer(GLES30.GL_FRAMEBUFFER, 0);
        GLES30.glDeleteFramebuffers(1, fbo, 0);
        GLES30.glDeleteTextures(1, tex, 0);
        GLES30.glDeleteProgram(prog);
        return ok;
    }

    private static int compileShader(int type, String source, StringBuilder errOut) {
        int sh = GLES30.glCreateShader(type);
        GLES30.glShaderSource(sh, source);
        GLES30.glCompileShader(sh);
        int[] ok = new int[1];
        GLES30.glGetShaderiv(sh, GLES30.GL_COMPILE_STATUS, ok, 0);
        if (ok[0] == 0) {
            String info = GLES30.glGetShaderInfoLog(sh);
            Log.w(TAG, "gpu: shader compile error: " + info);
            String stage = type == GLES30.GL_VERTEX_SHADER ? "vertex: "
                    : (type == GLES31.GL_COMPUTE_SHADER ? "compute: " : "fragment: ");
            errOut.append(stage).append(info);
            GLES30.glDeleteShader(sh);
            return 0;
        }
        return sh;
    }

    private static void deleteTextureObj(TextureObj tex) {
        if (tex.isRenderbuffer) {
            GLES30.glDeleteRenderbuffers(1, new int[] {tex.glId}, 0);
        } else {
            GLES30.glDeleteTextures(1, new int[] {tex.glId}, 0);
        }
    }

    private static void detachFromFbos(int attachment) {
        GLES30.glFramebufferTexture2D(GLES30.GL_READ_FRAMEBUFFER, attachment, GLES30.GL_TEXTURE_2D, 0, 0);
        GLES30.glFramebufferTexture2D(GLES30.GL_DRAW_FRAMEBUFFER, attachment, GLES30.GL_TEXTURE_2D, 0, 0);
    }

    private static void attachTextureToFbo(int fboTarget, int attachment, TextureObj tex, int mip, int layer) {
        if (tex.isRenderbuffer) {
            GLES30.glFramebufferRenderbuffer(fboTarget, attachment, GLES30.GL_RENDERBUFFER, tex.glId);
        } else if (tex.target == GLES30.GL_TEXTURE_2D_ARRAY || tex.target == GLES30.GL_TEXTURE_3D) {
            GLES30.glFramebufferTextureLayer(fboTarget, attachment, tex.glId, mip, layer);
        } else if (tex.target == GLES30.GL_TEXTURE_CUBE_MAP) {
            GLES30.glFramebufferTexture2D(fboTarget, attachment,
                    GLES30.GL_TEXTURE_CUBE_MAP_POSITIVE_X + Math.min(layer, 5), tex.glId, mip);
        } else {
            GLES30.glFramebufferTexture2D(fboTarget, attachment, GLES30.GL_TEXTURE_2D, tex.glId, mip);
        }
    }

    private static int chooseBufferTarget(int usage) {
        if ((usage & BUF_INDEX) != 0 && (usage & (BUF_VERTEX | BUF_UNIFORM)) == 0) {
            return GLES30.GL_ELEMENT_ARRAY_BUFFER;
        }
        if ((usage & BUF_UNIFORM) != 0) {
            return GLES30.GL_UNIFORM_BUFFER;
        }
        return GLES30.GL_ARRAY_BUFFER;
    }

    static int[] mapTextureFormat(int fmt) {
        // {internalFormat, pixelFormat, pixelType, bytesPerPixelOrBlock, isDepth, isCompressed}
        switch (fmt) {
            case FORMAT_RGBA8_UNORM_SRGB:
            case FORMAT_BGRA8_UNORM_SRGB:
                return new int[] {GLES30.GL_SRGB8_ALPHA8, GLES30.GL_RGBA, GLES30.GL_UNSIGNED_BYTE, 4, 0, 0};
            case FORMAT_RG8_UNORM:
                return new int[] {GLES30.GL_RG8, GLES30.GL_RG, GLES30.GL_UNSIGNED_BYTE, 2, 0, 0};
            case FORMAT_R8_UNORM:
                return new int[] {GLES30.GL_R8, GLES30.GL_RED, GLES30.GL_UNSIGNED_BYTE, 1, 0, 0};
            case FORMAT_RGBA16_FLOAT:
                return new int[] {GLES30.GL_RGBA16F, GLES30.GL_RGBA, GLES30.GL_HALF_FLOAT, 8, 0, 0};
            case FORMAT_RG11B10_FLOAT:
                return new int[] {GLES30.GL_R11F_G11F_B10F, GLES30.GL_RGB, GLES30.GL_UNSIGNED_INT_10F_11F_11F_REV, 4, 0, 0};
            case FORMAT_R32_FLOAT:
                return new int[] {GLES30.GL_R32F, GLES30.GL_RED, GLES30.GL_FLOAT, 4, 0, 0};
            case FORMAT_RGBA32_FLOAT:
                return new int[] {GLES30.GL_RGBA32F, GLES30.GL_RGBA, GLES30.GL_FLOAT, 16, 0, 0};
            case FORMAT_R16_UNORM:
                return new int[] {GL_R16_EXT, GLES30.GL_RED, GLES30.GL_UNSIGNED_SHORT, 2, 0, 0};
            case FORMAT_RG16_UNORM:
                return new int[] {GL_RG16_EXT, GLES30.GL_RG, GLES30.GL_UNSIGNED_SHORT, 4, 0, 0};
            case FORMAT_RGBA16_UNORM:
                return new int[] {GL_RGBA16_EXT, GLES30.GL_RGBA, GLES30.GL_UNSIGNED_SHORT, 8, 0, 0};
            case FORMAT_R16_FLOAT:
                return new int[] {GLES30.GL_R16F, GLES30.GL_RED, GLES30.GL_HALF_FLOAT, 2, 0, 0};
            case FORMAT_RG16_FLOAT:
                return new int[] {GLES30.GL_RG16F, GLES30.GL_RG, GLES30.GL_HALF_FLOAT, 4, 0, 0};
            case FORMAT_BC1_RGBA_UNORM:
                return new int[] {GL_COMPRESSED_RGBA_S3TC_DXT1_EXT, 0, 0, 8, 0, 1};
            case FORMAT_BC1_RGBA_UNORM_SRGB:
                return new int[] {GL_COMPRESSED_SRGB_ALPHA_S3TC_DXT1_EXT, 0, 0, 8, 0, 1};
            case FORMAT_BC3_RGBA_UNORM:
                return new int[] {GL_COMPRESSED_RGBA_S3TC_DXT5_EXT, 0, 0, 16, 0, 1};
            case FORMAT_BC3_RGBA_UNORM_SRGB:
                return new int[] {GL_COMPRESSED_SRGB_ALPHA_S3TC_DXT5_EXT, 0, 0, 16, 0, 1};
            case FORMAT_BC4_R_UNORM:
                return new int[] {GL_COMPRESSED_RED_RGTC1_EXT, 0, 0, 8, 0, 1};
            case FORMAT_BC5_RG_UNORM:
                return new int[] {GL_COMPRESSED_RED_GREEN_RGTC2_EXT, 0, 0, 16, 0, 1};
            case FORMAT_BC6H_RGB_UFLOAT:
                return new int[] {GL_COMPRESSED_RGB_BPTC_UNSIGNED_FLOAT_EXT, 0, 0, 16, 0, 1};
            case FORMAT_BC6H_RGB_FLOAT:
                return new int[] {GL_COMPRESSED_RGB_BPTC_SIGNED_FLOAT_EXT, 0, 0, 16, 0, 1};
            case FORMAT_BC7_RGBA_UNORM:
                return new int[] {GL_COMPRESSED_RGBA_BPTC_UNORM_EXT, 0, 0, 16, 0, 1};
            case FORMAT_BC7_RGBA_UNORM_SRGB:
                return new int[] {GL_COMPRESSED_SRGB_ALPHA_BPTC_UNORM_EXT, 0, 0, 16, 0, 1};
            case FORMAT_ETC2_RGB8_UNORM:
                return new int[] {GL_COMPRESSED_RGB8_ETC2, 0, 0, 8, 0, 1};
            case FORMAT_ETC2_RGB8_UNORM_SRGB:
                return new int[] {GL_COMPRESSED_SRGB8_ETC2, 0, 0, 8, 0, 1};
            case FORMAT_ETC2_RGBA8_UNORM:
                return new int[] {GL_COMPRESSED_RGBA8_ETC2_EAC, 0, 0, 16, 0, 1};
            case FORMAT_ETC2_RGBA8_UNORM_SRGB:
                return new int[] {GL_COMPRESSED_SRGB8_ALPHA8_ETC2_EAC, 0, 0, 16, 0, 1};
            case FORMAT_EAC_R11_UNORM:
                return new int[] {GL_COMPRESSED_R11_EAC, 0, 0, 8, 0, 1};
            case FORMAT_EAC_RG11_UNORM:
                return new int[] {GL_COMPRESSED_RG11_EAC, 0, 0, 16, 0, 1};
            case FORMAT_ASTC_4X4_UNORM:
                return new int[] {GL_COMPRESSED_RGBA_ASTC_4x4_KHR, 0, 0, 16, 0, 1};
            case FORMAT_ASTC_4X4_UNORM_SRGB:
                return new int[] {GL_COMPRESSED_SRGB8_ALPHA8_ASTC_4x4_KHR, 0, 0, 16, 0, 1};
            case FORMAT_DEPTH24_PLUS:
                return new int[] {GLES30.GL_DEPTH_COMPONENT24, GLES30.GL_DEPTH_COMPONENT, GLES30.GL_UNSIGNED_INT, 0, 1, 0};
            case FORMAT_DEPTH24_PLUS_STENCIL8:
                return new int[] {GLES30.GL_DEPTH24_STENCIL8, GLES30.GL_DEPTH_STENCIL, GLES30.GL_UNSIGNED_INT_24_8, 0, 1, 0};
            case FORMAT_DEPTH32_FLOAT:
                return new int[] {GLES30.GL_DEPTH_COMPONENT32F, GLES30.GL_DEPTH_COMPONENT, GLES30.GL_FLOAT, 0, 1, 0};
            case FORMAT_RGBA8_UNORM:
            case FORMAT_BGRA8_UNORM:
            default:
                return new int[] {GLES30.GL_RGBA8, GLES30.GL_RGBA, GLES30.GL_UNSIGNED_BYTE, 4, 0, 0};
        }
    }

    private static byte[] swapRB(byte[] src, int offset, int len) {
        byte[] out = new byte[len];
        for (int i = 0; i + 3 < len; i += 4) {
            out[i] = src[offset + i + 2];
            out[i + 1] = src[offset + i + 1];
            out[i + 2] = src[offset + i];
            out[i + 3] = src[offset + i + 3];
        }
        return out;
    }

    private static int mapMinFilter(int minF, int mipF) {
        if (minF == FILTER_LINEAR) {
            return mipF == FILTER_LINEAR ? GLES30.GL_LINEAR_MIPMAP_LINEAR : GLES30.GL_LINEAR_MIPMAP_NEAREST;
        }
        return mipF == FILTER_LINEAR ? GLES30.GL_NEAREST_MIPMAP_LINEAR : GLES30.GL_NEAREST_MIPMAP_NEAREST;
    }

    private static int mapAddressMode(int mode) {
        switch (mode) {
            case ADDR_REPEAT: return GLES30.GL_REPEAT;
            case ADDR_MIRROR_REPEAT: return GLES30.GL_MIRRORED_REPEAT;
            default: return GLES30.GL_CLAMP_TO_EDGE;
        }
    }

    private static int mapCompare(int cmp) {
        switch (cmp) {
            case COMPARE_NEVER: return GLES30.GL_NEVER;
            case COMPARE_LESS: return GLES30.GL_LESS;
            case COMPARE_EQUAL: return GLES30.GL_EQUAL;
            case COMPARE_LESS_EQUAL: return GLES30.GL_LEQUAL;
            case COMPARE_GREATER: return GLES30.GL_GREATER;
            case COMPARE_NOT_EQUAL: return GLES30.GL_NOTEQUAL;
            case COMPARE_GREATER_EQUAL: return GLES30.GL_GEQUAL;
            case COMPARE_ALWAYS: return GLES30.GL_ALWAYS;
            default: return GLES30.GL_LESS;
        }
    }

    private static int mapTopology(int topo) {
        switch (topo) {
            case TOPO_TRIANGLE_STRIP: return GLES30.GL_TRIANGLE_STRIP;
            case TOPO_LINE_LIST: return GLES30.GL_LINES;
            case TOPO_LINE_STRIP: return GLES30.GL_LINE_STRIP;
            case TOPO_POINT_LIST: return GLES30.GL_POINTS;
            default: return GLES30.GL_TRIANGLES;
        }
    }

    private static int mapBlendFactor(int f) {
        switch (f) {
            case BLEND_ZERO: return GLES30.GL_ZERO;
            case BLEND_ONE: return GLES30.GL_ONE;
            case BLEND_SRC: return GLES30.GL_SRC_COLOR;
            case BLEND_ONE_MINUS_SRC: return GLES30.GL_ONE_MINUS_SRC_COLOR;
            case BLEND_SRC_ALPHA: return GLES30.GL_SRC_ALPHA;
            case BLEND_ONE_MINUS_SRC_ALPHA: return GLES30.GL_ONE_MINUS_SRC_ALPHA;
            case BLEND_DST: return GLES30.GL_DST_COLOR;
            case BLEND_ONE_MINUS_DST: return GLES30.GL_ONE_MINUS_DST_COLOR;
            case BLEND_DST_ALPHA: return GLES30.GL_DST_ALPHA;
            case BLEND_ONE_MINUS_DST_ALPHA: return GLES30.GL_ONE_MINUS_DST_ALPHA;
            case BLEND_CONSTANT: return GLES30.GL_CONSTANT_COLOR;
            case BLEND_ONE_MINUS_CONSTANT: return GLES30.GL_ONE_MINUS_CONSTANT_COLOR;
            default: return GLES30.GL_ONE;
        }
    }

    private static int mapBlendOp(int op) {
        switch (op) {
            case BLEND_SUBTRACT: return GLES30.GL_FUNC_SUBTRACT;
            case BLEND_REVERSE_SUBTRACT: return GLES30.GL_FUNC_REVERSE_SUBTRACT;
            case BLEND_MIN: return GLES30.GL_MIN;
            case BLEND_MAX: return GLES30.GL_MAX;
            default: return GLES30.GL_FUNC_ADD;
        }
    }
}
