package android

import (
	"encoding/binary"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestCameraUnavailableReply(t *testing.T) {
	// List command -> synthetic repDevices with errUnsupported.
	listCmd := make([]byte, 5)
	listCmd[0] = 1
	binary.BigEndian.PutUint32(listCmd[1:5], 77)
	rep := cameraUnavailableReply(listCmd)
	if len(rep) < 10 || rep[0] != 1 || binary.BigEndian.Uint32(rep[1:5]) != 77 || rep[5] != 1 {
		t.Fatalf("cameraUnavailableReply(list) = %x", rep)
	}

	// Start command -> synthetic repStarted with errUnsupported.
	startCmd := make([]byte, 9)
	startCmd[0] = 2
	binary.BigEndian.PutUint32(startCmd[1:5], 5)
	binary.BigEndian.PutUint32(startCmd[5:9], 88)
	rep = cameraUnavailableReply(startCmd)
	if len(rep) < 10 || rep[0] != 2 || binary.BigEndian.Uint32(rep[1:5]) != 5 || binary.BigEndian.Uint32(rep[5:9]) != 88 || rep[9] != 1 {
		t.Fatalf("cameraUnavailableReply(start) = %x", rep)
	}
}

// TestCameraStreamJava compiles CameraStream.java and Protocol.java against
// minimal Android Camera2/ImageReader stubs and verifies YUV_420_888 packing
// (NV12 and I420 with non-contiguous row/pixel strides), bounded credit-window
// drop semantics, size/FPS/rotation helpers, and binary report encoding.
func TestCameraStreamJava(t *testing.T) {
	javac, java := androidJDK(t)
	tmp := t.TempDir()
	srcDir := filepath.Join(tmp, "src")
	outDir := filepath.Join(tmp, "classes")
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatal(err)
	}

	writeStub := func(rel, content string) string {
		p := filepath.Join(srcDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}

	stubs := []string{
		writeStub("android/content/pm/PackageInfo.java", `package android.content.pm; public class PackageInfo { public String[] requestedPermissions = { "android.permission.CAMERA" }; }`),
		writeStub("android/content/pm/PackageManager.java", `package android.content.pm;
public class PackageManager {
    public static final int GET_PERMISSIONS = 4096;
    public static final int PERMISSION_GRANTED = 0;
    public static final int PERMISSION_DENIED = -1;
    public static class NameNotFoundException extends Exception {}
    public PackageInfo getPackageInfo(String pkg, int flags) throws NameNotFoundException { return new PackageInfo(); }
}`),
		writeStub("android/content/Context.java", `package android.content;
import android.content.pm.PackageManager;
public class Context {
    public static final String CAMERA_SERVICE = "camera";
    public Context getApplicationContext() { return this; }
    public PackageManager getPackageManager() { return new PackageManager(); }
    public String getPackageName() { return "dev.nsgo.test"; }
    public static int permission = PackageManager.PERMISSION_GRANTED;
    public int checkSelfPermission(String p) { return permission; }
    public Object getSystemService(String name) { return null; }
}`),
		writeStub("android/view/Display.java", `package android.view; public class Display { public int getRotation() { return Surface.ROTATION_0; } }`),
		writeStub("android/view/WindowManager.java", `package android.view; public interface WindowManager { Display getDefaultDisplay(); }`),
		writeStub("android/view/Surface.java", `package android.view;
public class Surface {
    public static final int ROTATION_0 = 0;
    public static final int ROTATION_90 = 1;
    public static final int ROTATION_180 = 2;
    public static final int ROTATION_270 = 3;
}`),
		writeStub("android/app/Activity.java", `package android.app;
import android.content.Context;
import android.view.WindowManager;
public class Activity extends Context {
    public WindowManager getWindowManager() { return null; }
    public void requestPermissions(String[] perms, int code) {}
}`),
		writeStub("android/graphics/ImageFormat.java", `package android.graphics; public class ImageFormat { public static final int YUV_420_888 = 35; }`),
		writeStub("android/os/Looper.java", `package android.os; public class Looper { public static Looper getMainLooper() { return new Looper(); } }`),
		writeStub("android/os/Handler.java", `package android.os;
public class Handler {
    public Handler(Looper l) {}
    public boolean post(Runnable r) { r.run(); return true; }
}`),
		writeStub("android/os/HandlerThread.java", `package android.os;
public class HandlerThread {
    public HandlerThread(String name) {}
    public void start() {}
    public Looper getLooper() { return Looper.getMainLooper(); }
    public boolean quitSafely() { return true; }
}`),
		writeStub("android/util/Size.java", `package android.util;
public final class Size {
    private final int w, h;
    public Size(int w, int h) { this.w = w; this.h = h; }
    public int getWidth() { return w; }
    public int getHeight() { return h; }
}`),
		writeStub("android/util/Range.java", `package android.util;
public final class Range<T extends Comparable<? super T>> {
    private final T lo, hi;
    public Range(T lo, T hi) { this.lo = lo; this.hi = hi; }
    public T getLower() { return lo; }
    public T getUpper() { return hi; }
}`),
		writeStub("android/media/Image.java", `package android.media;
import java.nio.ByteBuffer;
public abstract class Image implements AutoCloseable {
    public static abstract class Plane {
        public abstract ByteBuffer getBuffer();
        public abstract int getRowStride();
        public abstract int getPixelStride();
    }
    public abstract int getWidth();
    public abstract int getHeight();
    public abstract long getTimestamp();
    public abstract Plane[] getPlanes();
    public abstract void close();
}`),
		writeStub("android/media/ImageReader.java", `package android.media;
import android.os.Handler;
import android.view.Surface;
public class ImageReader {
    public interface OnImageAvailableListener { void onImageAvailable(ImageReader reader); }
    public static ImageReader newInstance(int w, int h, int fmt, int maxImages) { return new ImageReader(); }
    public void setOnImageAvailableListener(OnImageAvailableListener l, Handler h) {}
    public Surface getSurface() { return new Surface(); }
    public Image acquireLatestImage() { return null; }
    public void close() {}
}`),
		writeStub("android/hardware/camera2/CameraAccessException.java", `package android.hardware.camera2; public class CameraAccessException extends Exception {}`),
		writeStub("android/hardware/camera2/params/StreamConfigurationMap.java", `package android.hardware.camera2.params;
import android.util.Size;
public class StreamConfigurationMap {
    public Size[] getOutputSizes(int format) { return new Size[0]; }
}`),
		writeStub("android/hardware/camera2/CameraCharacteristics.java", `package android.hardware.camera2;
import android.hardware.camera2.params.StreamConfigurationMap;
import android.util.Range;
import java.util.HashMap;
import java.util.Map;
public class CameraCharacteristics {
    public static final class Key<T> {}
    public static final int LENS_FACING_FRONT = 0;
    public static final int LENS_FACING_BACK = 1;
    public static final int LENS_FACING_EXTERNAL = 2;
    public static final Key<Integer> LENS_FACING = new Key<>();
    public static final Key<Integer> SENSOR_ORIENTATION = new Key<>();
    public static final Key<StreamConfigurationMap> SCALER_STREAM_CONFIGURATION_MAP = new Key<>();
    public static final Key<Range<Integer>[]> CONTROL_AE_AVAILABLE_TARGET_FPS_RANGES = new Key<>();
    private final Map<Key<?>, Object> values = new HashMap<>();
    public <T> void put(Key<T> k, T v) { values.put(k, v); }
    @SuppressWarnings("unchecked")
    public <T> T get(Key<T> k) { return (T) values.get(k); }
}`),
		writeStub("android/hardware/camera2/CaptureRequest.java", `package android.hardware.camera2;
import android.util.Range;
import android.view.Surface;
public class CaptureRequest {
    public static final class Key<T> {}
    public static final int CONTROL_AF_MODE_CONTINUOUS_VIDEO = 3;
    public static final Key<Integer> CONTROL_AF_MODE = new Key<>();
    public static final Key<Range<Integer>> CONTROL_AE_TARGET_FPS_RANGE = new Key<>();
    public static class Builder {
        public void addTarget(Surface s) {}
        public <T> void set(Key<T> k, T v) {}
        public CaptureRequest build() { return new CaptureRequest(); }
    }
}`),
		writeStub("android/hardware/camera2/CameraCaptureSession.java", `package android.hardware.camera2;
import android.os.Handler;
public class CameraCaptureSession {
    public static abstract class StateCallback {
        public abstract void onConfigured(CameraCaptureSession s);
        public abstract void onConfigureFailed(CameraCaptureSession s);
    }
    public int setRepeatingRequest(CaptureRequest r, Object cb, Handler h) throws CameraAccessException { return 0; }
    public void close() {}
}`),
		writeStub("android/hardware/camera2/CameraDevice.java", `package android.hardware.camera2;
import android.os.Handler;
import android.view.Surface;
import java.util.List;
public class CameraDevice {
    public static final int TEMPLATE_PREVIEW = 1;
    public static abstract class StateCallback {
        public abstract void onOpened(CameraDevice d);
        public abstract void onDisconnected(CameraDevice d);
        public abstract void onError(CameraDevice d, int error);
    }
    public CaptureRequest.Builder createCaptureRequest(int template) throws CameraAccessException { return new CaptureRequest.Builder(); }
    public void createCaptureSession(List<Surface> outputs, CameraCaptureSession.StateCallback cb, Handler h) throws CameraAccessException {}
    public void close() {}
}`),
		writeStub("android/hardware/camera2/CameraManager.java", `package android.hardware.camera2;
import android.os.Handler;
public class CameraManager {
    public String[] getCameraIdList() throws CameraAccessException { return new String[0]; }
    public CameraCharacteristics getCameraCharacteristics(String id) throws CameraAccessException { return new CameraCharacteristics(); }
    public void openCamera(String id, CameraDevice.StateCallback cb, Handler h) throws CameraAccessException {}
}`),
		writeStub("dev/oneo/nsgo/Services.java", `package dev.oneo.nsgo; final class Services { static final String CAMERA_PERMISSION = "android.permission.CAMERA"; }`),
		writeStub("dev/oneo/nsgo/CameraStreamCheck.java", `package dev.oneo.nsgo;
import android.util.Range;
import android.util.Size;
import java.nio.ByteBuffer;
import java.util.Arrays;
import java.util.List;

public final class CameraStreamCheck {
    public static void main(String[] args) throws Exception {
        // 1. Pack YUV_420_888 with padded rowStride=6 and interleaved UV pixelStride=2 into NV12 and I420.
        int w = 4, h = 2;
        byte[] yRaw = new byte[] {
            10, 11, 12, 13, 0, 0,
            20, 21, 22, 23, 0, 0
        };
        byte[] uRaw = new byte[] { 100, 0, 102, 0 };
        byte[] vRaw = new byte[] { (byte)200, 0, (byte)202, 0 };

        CameraStream.PendingFrame nv12 = CameraStream.packYUV420(
            w, h,
            ByteBuffer.wrap(yRaw), 6, 1,
            ByteBuffer.wrap(uRaw), 4, 2,
            ByteBuffer.wrap(vRaw), 4, 2,
            false, 90, true, 555_000_000L);
        if (nv12.format != CameraStream.FORMAT_NV12 || nv12.data.length != 12) {
            throw new AssertionError("bad NV12 len=" + nv12.data.length);
        }
        byte[] wantNV12 = new byte[] { 10, 11, 12, 13, 20, 21, 22, 23, 100, (byte)200, 102, (byte)202 };
        if (!Arrays.equals(nv12.data, wantNV12)) {
            throw new AssertionError("NV12 mismatch: " + Arrays.toString(nv12.data));
        }

        CameraStream.PendingFrame i420 = CameraStream.packYUV420(
            w, h,
            ByteBuffer.wrap(yRaw), 6, 1,
            ByteBuffer.wrap(uRaw), 4, 2,
            ByteBuffer.wrap(vRaw), 4, 2,
            true, 270, false, 777_000_000L);
        byte[] wantI420 = new byte[] { 10, 11, 12, 13, 20, 21, 22, 23, 100, 102, (byte)200, (byte)202 };
        if (i420.format != CameraStream.FORMAT_I420 || !Arrays.equals(i420.data, wantI420)) {
            throw new AssertionError("I420 mismatch: " + Arrays.toString(i420.data));
        }

        // 2. BoundedFrameGate enforces MAX_IN_FLIGHT_FRAMES=2 and overwrites stale queued frames.
        CameraStream.BoundedFrameGate gate = new CameraStream.BoundedFrameGate(2);
        if (gate.offer(nv12) == null) throw new AssertionError("frame 1 must send");
        if (gate.offer(nv12) == null) throw new AssertionError("frame 2 must send");
        if (gate.offer(nv12) != null) throw new AssertionError("frame 3 must queue");
        if (gate.offer(i420) != null) throw new AssertionError("frame 4 must overwrite queued");
        if (gate.droppedCount() != 1) throw new AssertionError("droppedCount=" + gate.droppedCount());
        CameraStream.PendingFrame released = gate.addCredits(1);
        if (released != i420) throw new AssertionError("credit must release latest frame");

        // 3. Device selection, size selection, FPS selection, and rotation math.
        List<CameraStream.DeviceEntry> devs = Arrays.asList(
            new CameraStream.DeviceEntry("1", "Front", CameraStream.FACING_FRONT, false),
            new CameraStream.DeviceEntry("0", "Back", CameraStream.FACING_BACK, true)
        );
        if (!"0".equals(CameraStream.selectDevice(devs, "", CameraStream.FACING_UNKNOWN).id)) {
            throw new AssertionError("default select failed");
        }
        if (!"1".equals(CameraStream.selectDevice(devs, "", CameraStream.FACING_FRONT).id)) {
            throw new AssertionError("front select failed");
        }
        Size chosen = CameraStream.chooseSize(new Size[] { new Size(1920, 1080), new Size(1280, 720), new Size(640, 480) }, 0, 0);
        if (chosen.getWidth() != 1280 || chosen.getHeight() != 720) {
            throw new AssertionError("default size cap failed");
        }
        @SuppressWarnings("unchecked")
        Range<Integer>[] ranges = new Range[] { new Range<>(15, 30), new Range<>(30, 30), new Range<>(60, 60) };
        Range<Integer> fps = CameraStream.chooseFpsRange(ranges, 30);
        if (fps.getLower() != 30 || fps.getUpper() != 30) {
            throw new AssertionError("fps select failed");
        }
        if (CameraStream.computeRotationDegrees(90, false, 0) != 90) throw new AssertionError("back rot 0");
        if (CameraStream.computeRotationDegrees(270, true, 90) != 0) throw new AssertionError("front rot 90");

        // 4. Encode reports to ensure wire codec compiles and produces valid frames.
        byte[] encoded = CameraStream.encodeFrameReport(7, nv12);
        if (encoded[0] != Protocol.CAMERA_REP_FRAME) throw new AssertionError("bad report tag");

        // 5. A start waiting for the user's answer is answered once: as granted or refused, at once without an activity to ask from, and not at all once stopped.
        android.content.Context.permission = android.content.pm.PackageManager.PERMISSION_DENIED;
        List<java.util.function.Consumer<Boolean>> asks = new java.util.ArrayList<>();
        List<Integer> answers = new java.util.ArrayList<>();
        boolean[] activity = { true };
        CameraStream streams = new CameraStream(new android.content.Context(), () -> null, answered -> {
            if (activity[0]) asks.add(answered);
            return activity[0];
        }, (kind, payload) -> answers.add(ByteBuffer.wrap(payload, 1, 4).getInt()));
        for (int id = 1; id <= 3; id++) streams.message(start(id));
        streams.message(new java.io.DataInputStream(new java.io.ByteArrayInputStream(
            ByteBuffer.allocate(5).put((byte) Protocol.CAMERA_CMD_STOP).putInt(2).array())));
        activity[0] = false;
        streams.message(start(4));
        if (!answers.equals(Arrays.asList(4))) throw new AssertionError("answers before the user's: " + answers);
        for (int round = 0; round < 2; round++) for (java.util.function.Consumer<Boolean> a : asks) a.accept(true);
        if (!answers.equals(Arrays.asList(4, 1, 3))) throw new AssertionError("answers after the user's: " + answers);
        System.out.println("CAMERA_STREAM_OK");
    }

    private static java.io.DataInputStream start(int id) throws java.io.IOException {
        java.io.ByteArrayOutputStream bytes = new java.io.ByteArrayOutputStream();
        java.io.DataOutputStream out = new java.io.DataOutputStream(bytes);
        out.writeByte(Protocol.CAMERA_CMD_START);
        out.writeInt(id);
        out.writeInt(100 + id);
        Protocol.writeString(out, "");
        out.writeByte(0);
        for (int i = 0; i < 3; i++) out.writeInt(0);
        out.writeByte(0);
        return new java.io.DataInputStream(new java.io.ByteArrayInputStream(bytes.toByteArray()));
    }
}`),
	}

	sources := append(stubs,
		filepath.Join("java", "dev", "oneo", "nsgo", "Protocol.java"),
		filepath.Join("java", "dev", "oneo", "nsgo", "CameraStream.java"),
	)
	if out, err := exec.CommandContext(t.Context(), javac, append([]string{"--release", "17", "-d", outDir}, sources...)...).CombinedOutput(); err != nil {
		t.Fatalf("javac CameraStream.java: %v\n%s", err, out)
	}
	out, err := exec.CommandContext(t.Context(), java, "-cp", outDir, "dev.oneo.nsgo.CameraStreamCheck").CombinedOutput()
	if err != nil {
		t.Fatalf("CameraStreamCheck failed: %v\n%s", err, out)
	}
	if !strings.Contains(string(out), "CAMERA_STREAM_OK") {
		t.Fatalf("unexpected CameraStreamCheck output: %s", out)
	}
}
