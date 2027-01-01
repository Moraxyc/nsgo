package android

import (
	"bytes"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestDecodeRemovableStorage(t *testing.T) {
	// Empty or truncated payloads decode as unsupported empty.
	if got := decodeRemovableStorage(nil); got.Supported || got.Present() {
		t.Fatalf("nil payload = %+v, want unsupported empty", got)
	}

	// Supported with two volumes (unordered input normalizes deterministically).
	var w writer
	w.byte(1)
	w.u32(2)
	w.str("usb:1234:5678:1")
	w.str("SanDisk Ultra")
	w.str("")
	w.byte(0)
	w.str("storage:1A2B-3C4D")
	w.str("SD Card")
	w.str("/storage/1A2B-3C4D")
	w.byte(1)

	got := decodeRemovableStorage(w.buf)
	want := driver.RemovableStorage{
		Supported: true,
		Volumes: []driver.RemovableStorageVolume{
			{ID: "storage:1A2B-3C4D", Name: "SD Card", Path: "/storage/1A2B-3C4D", ReadOnly: true},
			{ID: "usb:1234:5678:1", Name: "SanDisk Ultra", Path: "", ReadOnly: false},
		},
	}
	if !got.Equal(want) {
		t.Fatalf("decodeRemovableStorage = %+v, want %+v", got, want)
	}

	// Unsupported flag ignores any trailing entries.
	w = writer{}
	w.byte(0)
	w.u32(1)
	w.str("storage:X")
	w.str("X")
	w.str("/storage/X")
	w.byte(0)
	if got := decodeRemovableStorage(w.buf); got.Supported || len(got.Volumes) != 0 {
		t.Fatalf("unsupported payload = %+v, want unsupported empty", got)
	}

	// Supported with zero volumes reports Supported true and Present false.
	w = writer{}
	w.byte(1)
	w.u32(0)
	if got := decodeRemovableStorage(w.buf); !got.Supported || got.Present() || !slices.Equal(got.Volumes, nil) {
		t.Fatalf("empty supported payload = %+v", got)
	}
}

// TestRemovableStorageJava compiles and runs the real RemovableStorage.java and
// Protocol.java on the JVM against minimal Android framework stubs, verifying:
//   - StorageVolume/UsbManager combination and deterministic ordering,
//   - BroadcastReceiver registration (media filter with "file" scheme + USB filter)
//     and complete unregistration on stop,
//   - Wire format parity between Java's RemovableStorage.encode and Go's decodeRemovableStorage.
func TestRemovableStorageJava(t *testing.T) {
	javac, java := androidJDK(t)
	tmp := t.TempDir()
	stubs := map[string]string{
		"android/content/Intent.java": `package android.content;
public class Intent {
    public static final String ACTION_MEDIA_MOUNTED = "android.intent.action.MEDIA_MOUNTED";
    public static final String ACTION_MEDIA_UNMOUNTED = "android.intent.action.MEDIA_UNMOUNTED";
    public static final String ACTION_MEDIA_EJECT = "android.intent.action.MEDIA_EJECT";
    public static final String ACTION_MEDIA_REMOVED = "android.intent.action.MEDIA_REMOVED";
    public static final String ACTION_MEDIA_BAD_REMOVAL = "android.intent.action.MEDIA_BAD_REMOVAL";
}`,
		"android/content/IntentFilter.java": `package android.content;
import java.util.*;
public class IntentFilter {
    public final List<String> actions = new ArrayList<>();
    public final List<String> schemes = new ArrayList<>();
    public void addAction(String action) { actions.add(action); }
    public void addDataScheme(String scheme) { schemes.add(scheme); }
}`,
		"android/content/BroadcastReceiver.java": `package android.content;
public abstract class BroadcastReceiver {
    public abstract void onReceive(Context context, Intent intent);
}`,
		"android/content/Context.java": `package android.content;
import java.util.*;
public class Context {
    public static final int RECEIVER_NOT_EXPORTED = 4;
    public final List<BroadcastReceiver> registered = new ArrayList<>();
    public final List<IntentFilter> filters = new ArrayList<>();
    public Context getApplicationContext() { return this; }
    public <T> T getSystemService(Class<T> c) { return null; }
    public Intent registerReceiver(BroadcastReceiver r, IntentFilter f) {
        registered.add(r);
        filters.add(f);
        return null;
    }
    public Intent registerReceiver(BroadcastReceiver r, IntentFilter f, int flags) {
        return registerReceiver(r, f);
    }
    public void unregisterReceiver(BroadcastReceiver r) {
        if (!registered.remove(r)) throw new IllegalArgumentException("not registered");
    }
}`,
		"android/hardware/usb/UsbConstants.java": `package android.hardware.usb;
public final class UsbConstants {
    public static final int USB_CLASS_MASS_STORAGE = 8;
}`,
		"android/hardware/usb/UsbInterface.java": `package android.hardware.usb;
public class UsbInterface {
    public int getInterfaceClass() { return 0; }
}`,
		"android/hardware/usb/UsbDevice.java": `package android.hardware.usb;
public class UsbDevice {
    public int getDeviceClass() { return 0; }
    public int getInterfaceCount() { return 0; }
    public UsbInterface getInterface(int i) { return null; }
    public int getVendorId() { return 0; }
    public int getProductId() { return 0; }
    public int getDeviceId() { return 0; }
    public String getProductName() { return null; }
    public String getManufacturerName() { return null; }
    public String getDeviceName() { return null; }
}`,
		"android/hardware/usb/UsbManager.java": `package android.hardware.usb;
import java.util.*;
public class UsbManager {
    public static final String ACTION_USB_DEVICE_ATTACHED = "android.hardware.usb.action.USB_DEVICE_ATTACHED";
    public static final String ACTION_USB_DEVICE_DETACHED = "android.hardware.usb.action.USB_DEVICE_DETACHED";
    public HashMap<String, UsbDevice> getDeviceList() { return new HashMap<>(); }
}`,
		"android/os/Build.java": `package android.os;
public final class Build {
    public static final class VERSION {
        public static int SDK_INT = 34;
    }
}`,
		"android/os/Environment.java": `package android.os;
public final class Environment {
    public static final String MEDIA_MOUNTED = "mounted";
    public static final String MEDIA_MOUNTED_READ_ONLY = "mounted_ro";
}`,
		"android/os/storage/StorageVolume.java": `package android.os.storage;
import android.content.Context;
import java.io.File;
public class StorageVolume {
    public boolean isRemovable() { return false; }
    public String getState() { return ""; }
    public String getDescription(Context c) { return ""; }
    public String getUuid() { return null; }
    public File getDirectory() { return null; }
}`,
		"android/os/storage/StorageManager.java": `package android.os.storage;
import java.util.*;
import java.util.concurrent.Executor;
public class StorageManager {
    public static class StorageVolumeCallback {
        public void onStateChanged(StorageVolume volume) {}
    }
    public List<StorageVolume> getStorageVolumes() { return Collections.emptyList(); }
    public void registerStorageVolumeCallback(Executor e, StorageVolumeCallback cb) {}
    public void unregisterStorageVolumeCallback(StorageVolumeCallback cb) {}
}`,
		"dev/oneo/nsgo/RemovableStorageCheck.java": `package dev.oneo.nsgo;
import android.content.*;
import android.hardware.usb.UsbManager;
import java.io.*;
import java.util.*;
public final class RemovableStorageCheck {
    private static String toHex(byte[] b) {
        StringBuilder sb = new StringBuilder(b.length * 2);
        for (byte v : b) sb.append(String.format("%02x", v & 0xff));
        return sb.toString();
    }
    public static void main(String[] args) throws Exception {
        Context ctx = new Context();
        final List<RemovableStorage.Volume>[] state = new List[]{
            Collections.emptyList(),
            Collections.singletonList(new RemovableStorage.Volume("usb:1:2:3", "USB Stick", "", false))
        };
        RemovableStorage.setProvider(new RemovableStorage.Provider() {
            public List<RemovableStorage.Volume> storageVolumes(Context c) { return state[0]; }
            public List<RemovableStorage.Volume> usbMassStorage(Context c) { return state[1]; }
        });

        List<byte[]> sent = Collections.synchronizedList(new ArrayList<>());
        RemovableStorage.Writer writer = (kind, payload) -> {
            if (kind != Protocol.REMOVABLE_STORAGE) throw new AssertionError("kind=" + kind);
            sent.add(payload);
        };

        DataInputStream watchIn = new DataInputStream(new ByteArrayInputStream(new byte[]{Protocol.REMOVABLE_STORAGE_WATCH}));
        RemovableStorage.handle(ctx, watchIn, writer);
        RemovableStorage.settle();

        if (ctx.registered.size() != 2) throw new AssertionError("registered=" + ctx.registered.size());
        if (!ctx.filters.get(0).schemes.contains("file")) throw new AssertionError("media filter missing file scheme");
        if (!ctx.filters.get(1).schemes.isEmpty()) throw new AssertionError("usb filter must not have data scheme");
        if (!ctx.filters.get(1).actions.contains(UsbManager.ACTION_USB_DEVICE_ATTACHED)) throw new AssertionError("usb filter missing attach");
        if (sent.size() != 1) throw new AssertionError("initial sent=" + sent.size());

        // Trigger media mount broadcast: mounted StorageVolume replaces USB fallback.
        state[0] = Collections.singletonList(new RemovableStorage.Volume("storage:AA-BB", "Backup Drive", "/storage/AA-BB", true));
        ctx.registered.get(0).onReceive(ctx, new Intent());
        RemovableStorage.settle();
        if (sent.size() != 2) throw new AssertionError("after mount sent=" + sent.size());

        // Stop unregisters both receivers.
        DataInputStream stopIn = new DataInputStream(new ByteArrayInputStream(new byte[]{Protocol.REMOVABLE_STORAGE_STOP}));
        RemovableStorage.handle(ctx, stopIn, writer);
        if (!ctx.registered.isEmpty()) throw new AssertionError("receivers leaked: " + ctx.registered.size());

        System.out.println(toHex(sent.get(0)));
        System.out.println(toHex(sent.get(1)));
    }
}`,
	}

	var sources []string
	for rel, content := range stubs {
		p := filepath.Join(tmp, "src", filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		sources = append(sources, p)
	}
	sources = append(sources,
		"java/dev/oneo/nsgo/Protocol.java",
		"java/dev/oneo/nsgo/RemovableStorage.java",
	)
	classes := filepath.Join(tmp, "classes")
	if err := os.MkdirAll(classes, 0o755); err != nil {
		t.Fatal(err)
	}
	args := append([]string{"-d", classes}, sources...)
	if out, err := exec.CommandContext(t.Context(), javac, args...).CombinedOutput(); err != nil {
		t.Fatalf("javac: %v\n%s", err, out)
	}
	out, err := exec.CommandContext(t.Context(), java, "-Xmx64m", "-cp", classes, "dev.oneo.nsgo.RemovableStorageCheck").CombinedOutput()
	if err != nil {
		t.Fatalf("RemovableStorageCheck: %v\n%s", err, out)
	}
	lines := strings.Split(strings.TrimSpace(string(bytes.TrimSpace(out))), "\n")
	if len(lines) != 2 {
		t.Fatalf("unexpected output lines (%d): %q", len(lines), string(out))
	}
	firstRaw, err := hex.DecodeString(strings.TrimSpace(lines[0]))
	if err != nil {
		t.Fatal(err)
	}
	secondRaw, err := hex.DecodeString(strings.TrimSpace(lines[1]))
	if err != nil {
		t.Fatal(err)
	}
	wantFirst := driver.RemovableStorage{
		Supported: true,
		Volumes:   []driver.RemovableStorageVolume{{ID: "usb:1:2:3", Name: "USB Stick"}},
	}
	if got := decodeRemovableStorage(firstRaw); !got.Equal(wantFirst) {
		t.Fatalf("first decoded Java payload = %+v, want %+v", got, wantFirst)
	}
	wantSecond := driver.RemovableStorage{
		Supported: true,
		Volumes:   []driver.RemovableStorageVolume{{ID: "storage:AA-BB", Name: "Backup Drive", Path: "/storage/AA-BB", ReadOnly: true}},
	}
	if got := decodeRemovableStorage(secondRaw); !got.Equal(wantSecond) {
		t.Fatalf("second decoded Java payload = %+v, want %+v", got, wantSecond)
	}
}
