package dev.oneo.nsgo;

import android.app.Activity;
import android.content.Context;
import android.content.pm.PackageManager;
import android.graphics.ImageFormat;
import android.hardware.camera2.CameraAccessException;
import android.hardware.camera2.CameraCaptureSession;
import android.hardware.camera2.CameraCharacteristics;
import android.hardware.camera2.CameraDevice;
import android.hardware.camera2.CameraManager;
import android.hardware.camera2.CaptureRequest;
import android.hardware.camera2.params.StreamConfigurationMap;
import android.media.Image;
import android.media.ImageReader;
import android.os.Handler;
import android.os.HandlerThread;
import android.os.Looper;
import android.util.Range;
import android.util.Size;
import android.view.Surface;

import java.io.ByteArrayOutputStream;
import java.io.DataInputStream;
import java.io.DataOutputStream;
import java.io.IOException;
import java.nio.ByteBuffer;
import java.util.ArrayList;
import java.util.Arrays;
import java.util.Collections;
import java.util.List;
import java.util.concurrent.ConcurrentHashMap;
import java.util.concurrent.atomic.AtomicBoolean;
import java.util.function.Consumer;
import java.util.function.Supplier;

/**
 * Real-time Camera2 + ImageReader frame streaming for package camera (camera_androidruntime.go).
 *
 * Streams raw NV12 or I420 frames from Camera2's YUV_420_888 ImageReader over
 * Protocol.CAMERA_REPORT with bounded credit-based flow control and a
 * latest-frame overwrite slot so slow consumers never stall the camera thread
 * or grow pipe memory without bound.
 */
final class CameraStream {
    static final int PERMISSION_REQUEST = 0x6e80;

    static final int FACING_UNKNOWN = 0;
    static final int FACING_FRONT = 1;
    static final int FACING_BACK = 2;
    static final int FACING_EXTERNAL = 3;

    static final int FORMAT_ANY = 0;
    static final int FORMAT_BGRA = 1;
    static final int FORMAT_RGBA = 2;
    static final int FORMAT_NV12 = 3;
    static final int FORMAT_I420 = 4;

    static final int ERR_OK = 0;
    static final int ERR_UNSUPPORTED = 1;
    static final int ERR_DENIED = 2;
    static final int ERR_NOT_FOUND = 3;
    static final int ERR_INTERRUPTED = 4;
    static final int ERR_INVALID = 5;
    static final int ERR_FAILED = 6;

    /** Default cap on capture resolution when the app passes zero width/height. */
    private static final int DEFAULT_MAX_WIDTH = 1280;
    private static final int DEFAULT_MAX_HEIGHT = 720;
    /** Maximum unacknowledged frames allowed in flight over the pipe at once. */
    static final int MAX_IN_FLIGHT_FRAMES = 2;

    interface Writer {
        void write(int kind, byte[] payload);
    }

    /** Asks the user for the camera on the UI thread. */
    interface Prompt {
        /** Calls answered once, after the user answered or no longer can, and returns true; or returns false, without an activity to ask from. */
        boolean ask(Consumer<Boolean> answered);
    }

    static final class DeviceEntry {
        final String id;
        final String name;
        final int facing;
        final boolean isDefault;

        DeviceEntry(String id, String name, int facing, boolean isDefault) {
            this.id = id;
            this.name = name;
            this.facing = facing;
            this.isDefault = isDefault;
        }
    }

    static final class PendingFrame {
        final int format;
        final int width;
        final int height;
        final int rotation;
        final boolean mirrored;
        final long timestampNs;
        final int[] offsets;
        final int[] strides;
        final int[] rows;
        final byte[] data;

        PendingFrame(int format, int width, int height, int rotation, boolean mirrored,
                long timestampNs, int[] offsets, int[] strides, int[] rows, byte[] data) {
            this.format = format;
            this.width = width;
            this.height = height;
            this.rotation = rotation;
            this.mirrored = mirrored;
            this.timestampNs = timestampNs;
            this.offsets = offsets;
            this.strides = strides;
            this.rows = rows;
            this.data = data;
        }
    }

    private static final class PendingPermission {
        final int streamID;
        final int reqID;
        final String deviceID;
        final int facing;
        final int width;
        final int height;
        final int fps;
        final int format;

        PendingPermission(int streamID, int reqID, String deviceID, int facing,
                int width, int height, int fps, int format) {
            this.streamID = streamID;
            this.reqID = reqID;
            this.deviceID = deviceID;
            this.facing = facing;
            this.width = width;
            this.height = height;
            this.fps = fps;
            this.format = format;
        }
    }

    private final Context context;
    private final Supplier<Activity> activitySupplier;
    private final Prompt prompt;
    private final Writer out;
    private final Handler mainHandler;
    private final ConcurrentHashMap<Integer, ActiveStream> streams = new ConcurrentHashMap<>();
    private final Object permLock = new Object();
    private final List<PendingPermission> pendingPermissionStarts = new ArrayList<>();
    private volatile boolean closed;

    CameraStream(Context context, Supplier<Activity> activitySupplier, Prompt prompt, Writer out) {
        this(context, activitySupplier, prompt, out, new Handler(Looper.getMainLooper()));
    }

    CameraStream(Context context, Supplier<Activity> activitySupplier, Prompt prompt, Writer out, Handler mainHandler) {
        this.context = context.getApplicationContext();
        this.activitySupplier = activitySupplier;
        this.prompt = prompt;
        this.out = out;
        this.mainHandler = mainHandler;
    }

    /** Reads one Protocol.EXT_CAMERA payload on the pipe reader thread without blocking. */
    void message(DataInputStream in) throws IOException {
        if (closed) return;
        int op = in.readUnsignedByte();
        switch (op) {
            case Protocol.CAMERA_CMD_LIST: {
                int reqID = in.readInt();
                handleList(reqID);
                break;
            }
            case Protocol.CAMERA_CMD_START: {
                int streamID = in.readInt();
                int reqID = in.readInt();
                String deviceID = Protocol.readString(in);
                int facing = in.readUnsignedByte();
                int width = in.readInt();
                int height = in.readInt();
                int fps = in.readInt();
                int format = in.readUnsignedByte();
                handleStart(streamID, reqID, deviceID, facing, width, height, fps, format);
                break;
            }
            case Protocol.CAMERA_CMD_STOP: {
                int streamID = in.readInt();
                handleStop(streamID);
                break;
            }
            case Protocol.CAMERA_CMD_CREDIT: {
                int streamID = in.readInt();
                int credits = in.readInt();
                ActiveStream s = streams.get(streamID);
                if (s != null) {
                    s.addCredits(credits);
                }
                break;
            }
            default:
                break;
        }
    }

    /** Stops and releases all active camera streams when the Go process ends. */
    void closeAll() {
        if (closed) return;
        closed = true;
        synchronized (permLock) {
            pendingPermissionStarts.clear();
        }
        List<ActiveStream> all = new ArrayList<>(streams.values());
        streams.clear();
        for (ActiveStream s : all) {
            s.close(false, ERR_OK, "");
        }
    }

    private boolean declaresCameraPermission() {
        try {
            String[] asked = context.getPackageManager()
                    .getPackageInfo(context.getPackageName(), PackageManager.GET_PERMISSIONS)
                    .requestedPermissions;
            return asked != null && Arrays.asList(asked).contains(Services.CAMERA_PERMISSION);
        } catch (Throwable ignored) {
            return false;
        }
    }

    private boolean hasCameraPermission() {
        return context.checkSelfPermission(Services.CAMERA_PERMISSION) == PackageManager.PERMISSION_GRANTED;
    }

    private void handleList(int reqID) {
        if (!declaresCameraPermission()) {
            sendDevices(reqID, ERR_DENIED, "manifest declares no android.permission.CAMERA", Collections.emptyList());
            return;
        }
        CameraManager mgr = (CameraManager) context.getSystemService(Context.CAMERA_SERVICE);
        if (mgr == null) {
            sendDevices(reqID, ERR_UNSUPPORTED, "CameraManager unavailable", Collections.emptyList());
            return;
        }
        try {
            List<DeviceEntry> list = listDevices(mgr);
            sendDevices(reqID, ERR_OK, "", list);
        } catch (SecurityException e) {
            sendDevices(reqID, ERR_DENIED, safeMessage(e, "camera access denied"), Collections.emptyList());
        } catch (CameraAccessException e) {
            sendDevices(reqID, ERR_FAILED, safeMessage(e, "failed to enumerate cameras"), Collections.emptyList());
        }
    }

    static List<DeviceEntry> listDevices(CameraManager mgr) throws CameraAccessException {
        String[] ids = mgr.getCameraIdList();
        if (ids == null || ids.length == 0) {
            return Collections.emptyList();
        }
        int defaultIdx = 0;
        int[] facings = new int[ids.length];
        for (int i = 0; i < ids.length; i++) {
            CameraCharacteristics chars = mgr.getCameraCharacteristics(ids[i]);
            Integer lens = chars.get(CameraCharacteristics.LENS_FACING);
            facings[i] = mapLensFacing(lens);
            if (facings[i] == FACING_BACK && facings[defaultIdx] != FACING_BACK) {
                defaultIdx = i;
            }
        }
        List<DeviceEntry> out = new ArrayList<>(ids.length);
        for (int i = 0; i < ids.length; i++) {
            String name;
            switch (facings[i]) {
                case FACING_FRONT:
                    name = "Front Camera (" + ids[i] + ")";
                    break;
                case FACING_BACK:
                    name = "Back Camera (" + ids[i] + ")";
                    break;
                case FACING_EXTERNAL:
                    name = "External Camera (" + ids[i] + ")";
                    break;
                default:
                    name = "Camera " + ids[i];
                    break;
            }
            out.add(new DeviceEntry(ids[i], name, facings[i], i == defaultIdx));
        }
        return out;
    }

    static int mapLensFacing(Integer lens) {
        if (lens == null) return FACING_UNKNOWN;
        if (lens == CameraCharacteristics.LENS_FACING_FRONT) return FACING_FRONT;
        if (lens == CameraCharacteristics.LENS_FACING_BACK) return FACING_BACK;
        if (lens == CameraCharacteristics.LENS_FACING_EXTERNAL) return FACING_EXTERNAL;
        return FACING_UNKNOWN;
    }

    private void handleStart(int streamID, int reqID, String deviceID, int facing,
            int width, int height, int fps, int format) {
        if (!declaresCameraPermission()) {
            sendStarted(streamID, reqID, ERR_DENIED, "manifest declares no android.permission.CAMERA");
            return;
        }
        if (!hasCameraPermission()) {
            PendingPermission start = new PendingPermission(streamID, reqID, deviceID, facing, width, height, fps, format);
            synchronized (permLock) {
                pendingPermissionStarts.add(start);
            }
            mainHandler.post(() -> {
                if (!prompt.ask(answered -> permissionAnswered(start))) permissionAnswered(start);
            });
            return;
        }
        openStream(streamID, reqID, deviceID, facing, width, height, fps, format);
    }

    /** Goes on with a start that waited for the camera's permission, unless it was stopped meanwhile. */
    private void permissionAnswered(PendingPermission p) {
        synchronized (permLock) {
            if (!pendingPermissionStarts.remove(p) || closed) return;
        }
        if (!hasCameraPermission()) {
            sendStarted(p.streamID, p.reqID, ERR_DENIED, "camera access denied");
            return;
        }
        openStream(p.streamID, p.reqID, p.deviceID, p.facing, p.width, p.height, p.fps, p.format);
    }

    private void handleStop(int streamID) {
        synchronized (permLock) {
            pendingPermissionStarts.removeIf(p -> p.streamID == streamID);
        }
        ActiveStream s = streams.remove(streamID);
        if (s != null) {
            s.close(false, ERR_OK, "");
        }
    }

    private void openStream(int streamID, int reqID, String deviceID, int facing,
            int width, int height, int fps, int format) {
        CameraManager mgr = (CameraManager) context.getSystemService(Context.CAMERA_SERVICE);
        if (mgr == null) {
            sendStarted(streamID, reqID, ERR_UNSUPPORTED, "CameraManager unavailable");
            return;
        }
        try {
            List<DeviceEntry> devices = listDevices(mgr);
            DeviceEntry chosen = selectDevice(devices, deviceID, facing);
            if (chosen == null) {
                sendStarted(streamID, reqID, ERR_NOT_FOUND,
                        deviceID != null && !deviceID.isEmpty() ? "device " + deviceID + " not found" : "no camera is available");
                return;
            }
            CameraCharacteristics chars = mgr.getCameraCharacteristics(chosen.id);
            StreamConfigurationMap map = chars.get(CameraCharacteristics.SCALER_STREAM_CONFIGURATION_MAP);
            Size[] sizes = map != null ? map.getOutputSizes(ImageFormat.YUV_420_888) : null;
            if (sizes == null || sizes.length == 0) {
                sendStarted(streamID, reqID, ERR_FAILED, "camera provides no YUV_420_888 stream");
                return;
            }
            Size targetSize = chooseSize(sizes, width, height);
            Range<Integer> fpsRange = chooseFpsRange(chars.get(CameraCharacteristics.CONTROL_AE_AVAILABLE_TARGET_FPS_RANGES), fps);
            Integer sensorObj = chars.get(CameraCharacteristics.SENSOR_ORIENTATION);
            int sensorOrientation = sensorObj != null ? sensorObj : 90;
            int rotation = computeRotationDegrees(sensorOrientation, chosen.facing == FACING_FRONT, currentDisplayRotationDegrees());
            boolean wantI420 = (format == FORMAT_I420);

            ActiveStream stream = new ActiveStream(
                    streamID, reqID, chosen.id, chosen.facing == FACING_FRONT,
                    rotation, targetSize, fpsRange, wantI420);
            streams.put(streamID, stream);
            stream.open(mgr);
        } catch (SecurityException e) {
            sendStarted(streamID, reqID, ERR_DENIED, safeMessage(e, "camera access denied"));
        } catch (CameraAccessException | IllegalArgumentException e) {
            sendStarted(streamID, reqID, ERR_FAILED, safeMessage(e, "failed to open camera"));
        }
    }

    static DeviceEntry selectDevice(List<DeviceEntry> devices, String deviceID, int facing) {
        if (devices == null || devices.isEmpty()) return null;
        if (deviceID != null && !deviceID.isEmpty()) {
            for (DeviceEntry d : devices) {
                if (deviceID.equals(d.id)) return d;
            }
            return null;
        }
        if (facing != FACING_UNKNOWN) {
            DeviceEntry first = null;
            for (DeviceEntry d : devices) {
                if (d.facing == facing) {
                    if (d.isDefault) return d;
                    if (first == null) first = d;
                }
            }
            return first;
        }
        for (DeviceEntry d : devices) {
            if (d.isDefault) return d;
        }
        return devices.get(0);
    }

    static Size chooseSize(Size[] sizes, int wantW, int wantH) {
        if (wantW > 0 && wantH > 0) {
            Size best = sizes[0];
            long bestScore = Long.MAX_VALUE;
            for (Size s : sizes) {
                long dw = s.getWidth() - wantW;
                long dh = s.getHeight() - wantH;
                long score = dw * dw + dh * dh;
                if (score < bestScore) {
                    bestScore = score;
                    best = s;
                }
            }
            return best;
        }
        Size best = null;
        Size smallest = sizes[0];
        for (Size s : sizes) {
            long area = (long) s.getWidth() * s.getHeight();
            if (area < (long) smallest.getWidth() * smallest.getHeight()) {
                smallest = s;
            }
            if (s.getWidth() <= DEFAULT_MAX_WIDTH && s.getHeight() <= DEFAULT_MAX_HEIGHT) {
                if (best == null || area > (long) best.getWidth() * best.getHeight()) {
                    best = s;
                }
            }
        }
        return best != null ? best : smallest;
    }

    static Range<Integer> chooseFpsRange(Range<Integer>[] ranges, int wantFPS) {
        if (ranges == null || ranges.length == 0 || wantFPS <= 0) return null;
        Range<Integer> best = null;
        int bestDist = Integer.MAX_VALUE;
        for (Range<Integer> r : ranges) {
            int low = r.getLower();
            int high = r.getUpper();
            int dist;
            if (wantFPS >= low && wantFPS <= high) {
                dist = (high - low);
            } else if (wantFPS < low) {
                dist = (low - wantFPS) * 10 + (high - low);
            } else {
                dist = (wantFPS - high) * 10 + (high - low);
            }
            if (best == null || dist < bestDist) {
                best = r;
                bestDist = dist;
            }
        }
        return best;
    }

    static int computeRotationDegrees(int sensorOrientation, boolean frontFacing, int displayRotationDegrees) {
        int rot;
        if (frontFacing) {
            rot = (sensorOrientation + displayRotationDegrees) % 360;
        } else {
            rot = (sensorOrientation - displayRotationDegrees + 360) % 360;
        }
        return ((rot % 360) + 360) % 360;
    }

    private int currentDisplayRotationDegrees() {
        Activity activity = activitySupplier != null ? activitySupplier.get() : null;
        if (activity == null || activity.getWindowManager() == null || activity.getWindowManager().getDefaultDisplay() == null) {
            return 0;
        }
        switch (activity.getWindowManager().getDefaultDisplay().getRotation()) {
            case Surface.ROTATION_90:
                return 90;
            case Surface.ROTATION_180:
                return 180;
            case Surface.ROTATION_270:
                return 270;
            default:
                return 0;
        }
    }

    /**
     * Packs an Android YUV_420_888 Image (planes Y, U, V with arbitrary row/pixel strides)
     * into tightly packed NV12 (interleaved UV) or I420 (planar Y, U, V) bytes.
     */
    static PendingFrame packYUV420(int width, int height,
            ByteBuffer yBuf, int yRowStride, int yPixelStride,
            ByteBuffer uBuf, int uRowStride, int uPixelStride,
            ByteBuffer vBuf, int vRowStride, int vPixelStride,
            boolean wantI420, int rotation, boolean mirrored, long timestampNs) {
        int cW = (width + 1) / 2;
        int cH = (height + 1) / 2;
        int ySize = width * height;

        ByteBuffer yDup = yBuf.duplicate();
        ByteBuffer uDup = uBuf.duplicate();
        ByteBuffer vDup = vBuf.duplicate();

        if (wantI420) {
            int cSize = cW * cH;
            byte[] data = new byte[ySize + 2 * cSize];
            copyPlane(yDup, yRowStride, yPixelStride, width, height, data, 0, width);
            copyPlane(uDup, uRowStride, uPixelStride, cW, cH, data, ySize, cW);
            copyPlane(vDup, vRowStride, vPixelStride, cW, cH, data, ySize + cSize, cW);
            return new PendingFrame(
                    FORMAT_I420, width, height, rotation, mirrored, timestampNs,
                    new int[] {0, ySize, ySize + cSize},
                    new int[] {width, cW, cW},
                    new int[] {height, cH, cH},
                    data);
        }

        int uvStride = cW * 2;
        int uvSize = uvStride * cH;
        byte[] data = new byte[ySize + uvSize];
        copyPlane(yDup, yRowStride, yPixelStride, width, height, data, 0, width);
        int uvBase = ySize;
        int uLimit = uDup.limit();
        int vLimit = vDup.limit();
        for (int row = 0; row < cH; row++) {
            int dstRow = uvBase + row * uvStride;
            int uRowOff = row * uRowStride;
            int vRowOff = row * vRowStride;
            for (int col = 0; col < cW; col++) {
                int uPos = uRowOff + col * uPixelStride;
                int vPos = vRowOff + col * vPixelStride;
                data[dstRow + col * 2] = uPos < uLimit ? uDup.get(uPos) : (byte) 128;
                data[dstRow + col * 2 + 1] = vPos < vLimit ? vDup.get(vPos) : (byte) 128;
            }
        }
        return new PendingFrame(
                FORMAT_NV12, width, height, rotation, mirrored, timestampNs,
                new int[] {0, ySize},
                new int[] {width, uvStride},
                new int[] {height, cH},
                data);
    }

    private static void copyPlane(ByteBuffer src, int rowStride, int pixelStride,
            int width, int height, byte[] dst, int dstOffset, int dstStride) {
        int limit = src.limit();
        if (pixelStride == 1 && rowStride == width && dstStride == width) {
            int count = Math.min(width * height, Math.max(0, limit));
            src.position(0);
            src.get(dst, dstOffset, count);
            return;
        }
        for (int row = 0; row < height; row++) {
            int srcRow = row * rowStride;
            int dstRow = dstOffset + row * dstStride;
            if (pixelStride == 1) {
                int avail = Math.min(width, Math.max(0, limit - srcRow));
                if (avail > 0) {
                    src.position(srcRow);
                    src.get(dst, dstRow, avail);
                }
            } else {
                for (int col = 0; col < width; col++) {
                    int pos = srcRow + col * pixelStride;
                    dst[dstRow + col] = pos < limit ? src.get(pos) : 0;
                }
            }
        }
    }

    /** Bounded latest-frame mailbox + credit window for one active stream. */
    static final class BoundedFrameGate {
        private final int maxInFlight;
        private int credits;
        private PendingFrame latest;
        private int dropped;

        BoundedFrameGate(int maxInFlight) {
            this.maxInFlight = Math.max(1, maxInFlight);
            this.credits = this.maxInFlight;
        }

        synchronized PendingFrame offer(PendingFrame frame) {
            if (credits > 0) {
                credits--;
                return frame;
            }
            if (latest != null) {
                dropped++;
            }
            latest = frame;
            return null;
        }

        synchronized PendingFrame addCredits(int n) {
            if (n <= 0) return null;
            credits = Math.min(maxInFlight, credits + n);
            if (credits > 0 && latest != null) {
                PendingFrame next = latest;
                latest = null;
                credits--;
                return next;
            }
            return null;
        }

        synchronized int droppedCount() {
            return dropped;
        }
    }

    private final class ActiveStream {
        final int streamID;
        final int reqID;
        final String cameraID;
        final boolean mirrored;
        final int rotation;
        final Size size;
        final Range<Integer> fpsRange;
        final boolean wantI420;
        final BoundedFrameGate gate = new BoundedFrameGate(MAX_IN_FLIGHT_FRAMES);
        final AtomicBoolean ended = new AtomicBoolean(false);
        final AtomicBoolean startedSent = new AtomicBoolean(false);

        HandlerThread thread;
        Handler handler;
        CameraDevice device;
        CameraCaptureSession session;
        ImageReader reader;

        ActiveStream(int streamID, int reqID, String cameraID, boolean mirrored,
                int rotation, Size size, Range<Integer> fpsRange, boolean wantI420) {
            this.streamID = streamID;
            this.reqID = reqID;
            this.cameraID = cameraID;
            this.mirrored = mirrored;
            this.rotation = rotation;
            this.size = size;
            this.fpsRange = fpsRange;
            this.wantI420 = wantI420;
        }

        void open(CameraManager mgr) {
            thread = new HandlerThread("nsgo-camera-" + streamID);
            thread.start();
            handler = new Handler(thread.getLooper());
            reader = ImageReader.newInstance(size.getWidth(), size.getHeight(), ImageFormat.YUV_420_888, 3);
            reader.setOnImageAvailableListener(this::onImageAvailable, handler);
            try {
                mgr.openCamera(cameraID, new CameraDevice.StateCallback() {
                    @Override
                    public void onOpened(CameraDevice d) {
                        if (ended.get()) {
                            d.close();
                            return;
                        }
                        device = d;
                        startCaptureSession();
                    }

                    @Override
                    public void onDisconnected(CameraDevice d) {
                        d.close();
                        failOrInterrupt(ERR_INTERRUPTED, "camera disconnected");
                    }

                    @Override
                    public void onError(CameraDevice d, int error) {
                        d.close();
                        failOrInterrupt(ERR_INTERRUPTED, "camera device error (" + error + ")");
                    }
                }, handler);
            } catch (CameraAccessException | SecurityException | IllegalArgumentException e) {
                int code = (e instanceof SecurityException) ? ERR_DENIED : ERR_FAILED;
                failOrInterrupt(code, safeMessage(e, "failed to open camera"));
            }
        }

        private void startCaptureSession() {
            try {
                Surface surface = reader.getSurface();
                CaptureRequest.Builder req = device.createCaptureRequest(CameraDevice.TEMPLATE_PREVIEW);
                req.addTarget(surface);
                req.set(CaptureRequest.CONTROL_AF_MODE, CaptureRequest.CONTROL_AF_MODE_CONTINUOUS_VIDEO);
                if (fpsRange != null) {
                    req.set(CaptureRequest.CONTROL_AE_TARGET_FPS_RANGE, fpsRange);
                }
                device.createCaptureSession(Collections.singletonList(surface), new CameraCaptureSession.StateCallback() {
                    @Override
                    public void onConfigured(CameraCaptureSession s) {
                        if (ended.get()) {
                            s.close();
                            return;
                        }
                        session = s;
                        try {
                            s.setRepeatingRequest(req.build(), null, handler);
                            if (startedSent.compareAndSet(false, true)) {
                                sendStarted(streamID, reqID, ERR_OK, "");
                            }
                        } catch (CameraAccessException | IllegalStateException e) {
                            failOrInterrupt(ERR_FAILED, safeMessage(e, "failed to start repeating capture"));
                        }
                    }

                    @Override
                    public void onConfigureFailed(CameraCaptureSession s) {
                        failOrInterrupt(ERR_FAILED, "camera capture session configuration failed");
                    }
                }, handler);
            } catch (CameraAccessException | IllegalStateException e) {
                failOrInterrupt(ERR_FAILED, safeMessage(e, "failed to configure camera session"));
            }
        }

        private void onImageAvailable(ImageReader r) {
            Image image = null;
            try {
                image = r.acquireLatestImage();
                if (image == null || ended.get()) return;
                Image.Plane[] planes = image.getPlanes();
                if (planes == null || planes.length < 3) return;
                PendingFrame packed = packYUV420(
                        image.getWidth(), image.getHeight(),
                        planes[0].getBuffer(), planes[0].getRowStride(), planes[0].getPixelStride(),
                        planes[1].getBuffer(), planes[1].getRowStride(), planes[1].getPixelStride(),
                        planes[2].getBuffer(), planes[2].getRowStride(), planes[2].getPixelStride(),
                        wantI420, rotation, mirrored, image.getTimestamp());
                PendingFrame toSend = gate.offer(packed);
                if (toSend != null && !ended.get()) {
                    sendFrame(streamID, toSend);
                }
            } catch (Throwable ignored) {
            } finally {
                if (image != null) {
                    image.close();
                }
            }
        }

        void addCredits(int n) {
            if (ended.get()) return;
            PendingFrame next = gate.addCredits(n);
            if (next != null && !ended.get()) {
                Handler h = handler;
                if (h != null) {
                    h.post(() -> {
                        if (!ended.get()) {
                            sendFrame(streamID, next);
                        }
                    });
                } else {
                    sendFrame(streamID, next);
                }
            }
        }

        private void failOrInterrupt(int errCode, String msg) {
            streams.remove(streamID, this);
            boolean wasStarted = startedSent.getAndSet(true);
            close(wasStarted, errCode, msg);
            if (!wasStarted) {
                sendStarted(streamID, reqID, errCode, msg);
            }
        }

        void close(boolean reportEnded, int errCode, String msg) {
            if (!ended.compareAndSet(false, true)) return;
            Handler h = handler;
            HandlerThread t = thread;
            if (h != null) {
                h.post(() -> {
                    if (session != null) {
                        try { session.close(); } catch (Throwable ignored) {}
                        session = null;
                    }
                    if (device != null) {
                        try { device.close(); } catch (Throwable ignored) {}
                        device = null;
                    }
                    if (reader != null) {
                        try { reader.close(); } catch (Throwable ignored) {}
                        reader = null;
                    }
                    if (t != null) {
                        t.quitSafely();
                    }
                });
            } else {
                if (session != null) {
                    try { session.close(); } catch (Throwable ignored) {}
                    session = null;
                }
                if (device != null) {
                    try { device.close(); } catch (Throwable ignored) {}
                    device = null;
                }
                if (reader != null) {
                    try { reader.close(); } catch (Throwable ignored) {}
                    reader = null;
                }
            }
            if (reportEnded) {
                sendEnded(streamID, errCode, msg);
            }
        }
    }

    private void sendDevices(int reqID, int errCode, String errMsg, List<DeviceEntry> list) {
        out.write(Protocol.CAMERA_REPORT, encodeDevicesReport(reqID, errCode, errMsg, list));
    }

    private void sendStarted(int streamID, int reqID, int errCode, String errMsg) {
        out.write(Protocol.CAMERA_REPORT, encodeStartedReport(streamID, reqID, errCode, errMsg));
    }

    private void sendFrame(int streamID, PendingFrame f) {
        out.write(Protocol.CAMERA_REPORT, encodeFrameReport(streamID, f));
    }

    private void sendEnded(int streamID, int errCode, String errMsg) {
        out.write(Protocol.CAMERA_REPORT, encodeEndedReport(streamID, errCode, errMsg));
    }

    static byte[] encodeDevicesReport(int reqID, int errCode, String errMsg, List<DeviceEntry> list) {
        ByteArrayOutputStream bytes = new ByteArrayOutputStream(128);
        DataOutputStream d = new DataOutputStream(bytes);
        try {
            d.writeByte(Protocol.CAMERA_REP_DEVICES);
            d.writeInt(reqID);
            d.writeByte(errCode);
            Protocol.writeString(d, errMsg == null ? "" : errMsg);
            d.writeInt(list.size());
            for (DeviceEntry e : list) {
                Protocol.writeString(d, e.id);
                Protocol.writeString(d, e.name);
                d.writeByte(e.facing);
                d.writeByte(e.isDefault ? 1 : 0);
            }
        } catch (IOException impossible) {
            throw new AssertionError(impossible);
        }
        return bytes.toByteArray();
    }

    static byte[] encodeStartedReport(int streamID, int reqID, int errCode, String errMsg) {
        ByteArrayOutputStream bytes = new ByteArrayOutputStream(64);
        DataOutputStream d = new DataOutputStream(bytes);
        try {
            d.writeByte(Protocol.CAMERA_REP_STARTED);
            d.writeInt(streamID);
            d.writeInt(reqID);
            d.writeByte(errCode);
            Protocol.writeString(d, errMsg == null ? "" : errMsg);
        } catch (IOException impossible) {
            throw new AssertionError(impossible);
        }
        return bytes.toByteArray();
    }

    static byte[] encodeFrameReport(int streamID, PendingFrame f) {
        ByteArrayOutputStream bytes = new ByteArrayOutputStream(64 + f.data.length);
        DataOutputStream d = new DataOutputStream(bytes);
        try {
            d.writeByte(Protocol.CAMERA_REP_FRAME);
            d.writeInt(streamID);
            d.writeByte(f.format);
            d.writeInt(f.width);
            d.writeInt(f.height);
            d.writeShort(f.rotation);
            d.writeByte(f.mirrored ? 1 : 0);
            d.writeLong(f.timestampNs);
            d.writeByte(f.offsets.length);
            for (int i = 0; i < f.offsets.length; i++) {
                d.writeInt(f.offsets[i]);
                d.writeInt(f.strides[i]);
                d.writeInt(f.rows[i]);
            }
            d.writeInt(f.data.length);
            d.write(f.data);
        } catch (IOException impossible) {
            throw new AssertionError(impossible);
        }
        return bytes.toByteArray();
    }

    static byte[] encodeEndedReport(int streamID, int errCode, String errMsg) {
        ByteArrayOutputStream bytes = new ByteArrayOutputStream(64);
        DataOutputStream d = new DataOutputStream(bytes);
        try {
            d.writeByte(Protocol.CAMERA_REP_ENDED);
            d.writeInt(streamID);
            d.writeByte(errCode);
            Protocol.writeString(d, errMsg == null ? "" : errMsg);
        } catch (IOException impossible) {
            throw new AssertionError(impossible);
        }
        return bytes.toByteArray();
    }

    private static String safeMessage(Throwable t, String fallback) {
        String m = t != null ? t.getMessage() : null;
        return (m != null && !m.isEmpty()) ? m : fallback;
    }
}
