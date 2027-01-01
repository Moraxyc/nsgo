package dev.oneo.nsgo;

import android.content.BroadcastReceiver;
import android.content.Context;
import android.content.Intent;
import android.content.IntentFilter;
import android.hardware.usb.UsbConstants;
import android.hardware.usb.UsbDevice;
import android.hardware.usb.UsbInterface;
import android.hardware.usb.UsbManager;
import android.os.Build;
import android.os.Environment;
import android.os.storage.StorageManager;
import android.os.storage.StorageVolume;

import java.io.ByteArrayOutputStream;
import java.io.DataInputStream;
import java.io.DataOutputStream;
import java.io.File;
import java.io.IOException;
import java.util.ArrayList;
import java.util.Arrays;
import java.util.Collections;
import java.util.Comparator;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import java.util.concurrent.TimeUnit;

/**
 * Monitors read-only removable storage volumes and USB mass-storage devices
 * without requiring privileged USB access or manual mounting
 * (EXT_REMOVABLE_STORAGE, REMOVABLE_STORAGE, removablestorage.go).
 *
 * Uses StorageManager.getStorageVolumes() (isRemovable) and UsbManager
 * (USB_CLASS_MASS_STORAGE) together with dynamically registered media/USB
 * BroadcastReceivers (and StorageVolumeCallback on API 30+) that unregister
 * cleanly when watching stops or the engine closes.
 */
final class RemovableStorage {
    static final class Volume {
        final String id;
        final String name;
        final String path;
        final boolean readOnly;

        Volume(String id, String name, String path, boolean readOnly) {
            this.id = id == null ? "" : id.trim();
            this.name = name == null ? "" : name.trim();
            this.path = path == null ? "" : path.trim();
            this.readOnly = readOnly;
        }
    }

    interface Writer { void write(int kind, byte[] payload); }

    interface Provider {
        List<Volume> storageVolumes(Context context);
        List<Volume> usbMassStorage(Context context);
    }

    private static final Object lock = new Object();
    private static Provider provider = new AndroidProvider();
    private static Context watchedContext;
    private static BroadcastReceiver mediaReceiver;
    private static BroadcastReceiver usbReceiver;
    private static Object volumeCallback;
    private static Writer writer;
    private static byte[] last;

    private static final ExecutorService worker = Executors.newSingleThreadExecutor(r -> {
        Thread t = new Thread(r, "NsgoRemovableStorage");
        t.setDaemon(true);
        return t;
    });

    private RemovableStorage() {}

    static void setProvider(Provider p) {
        synchronized (lock) {
            provider = p != null ? p : new AndroidProvider();
            last = null;
        }
    }

    static void handle(Context context, DataInputStream in, Writer w) throws IOException {
        int op = in.readUnsignedByte();
        if (op == Protocol.REMOVABLE_STORAGE_WATCH) {
            start(context, w);
        } else {
            stop();
        }
    }

    static void start(Context context, Writer w) {
        Context app = context == null ? null : context.getApplicationContext();
        if (app == null) app = context;
        synchronized (lock) {
            unregisterLocked();
            watchedContext = app;
            writer = w;
            last = null;
            if (app != null) {
                registerLocked(app);
            }
        }
        worker.execute(() -> send(true));
    }

    static void stop() {
        synchronized (lock) {
            unregisterLocked();
            watchedContext = null;
            writer = null;
            last = null;
        }
    }

    static void refresh() {
        worker.execute(() -> send(false));
    }

    static void settle() throws Exception {
        worker.submit(() -> {}).get(1, TimeUnit.MINUTES);
    }

    private static void registerLocked(Context app) {
        mediaReceiver = new BroadcastReceiver() {
            @Override
            public void onReceive(Context ctx, Intent intent) {
                refresh();
            }
        };
        IntentFilter mediaFilter = new IntentFilter();
        mediaFilter.addAction(Intent.ACTION_MEDIA_MOUNTED);
        mediaFilter.addAction(Intent.ACTION_MEDIA_UNMOUNTED);
        mediaFilter.addAction(Intent.ACTION_MEDIA_EJECT);
        mediaFilter.addAction(Intent.ACTION_MEDIA_REMOVED);
        mediaFilter.addAction(Intent.ACTION_MEDIA_BAD_REMOVAL);
        // Media broadcasts carry a file:// URI data scheme; without this scheme Android does not deliver them.
        mediaFilter.addDataScheme("file");
        registerReceiver(app, mediaReceiver, mediaFilter);

        usbReceiver = new BroadcastReceiver() {
            @Override
            public void onReceive(Context ctx, Intent intent) {
                refresh();
            }
        };
        IntentFilter usbFilter = new IntentFilter();
        usbFilter.addAction(UsbManager.ACTION_USB_DEVICE_ATTACHED);
        usbFilter.addAction(UsbManager.ACTION_USB_DEVICE_DETACHED);
        registerReceiver(app, usbReceiver, usbFilter);

        if (Build.VERSION.SDK_INT >= 30) {
            StorageManager sm = app.getSystemService(StorageManager.class);
            if (sm != null) {
                volumeCallback = Api30.register(sm, worker, RemovableStorage::refresh);
            }
        }
    }

    private static void registerReceiver(Context app, BroadcastReceiver receiver, IntentFilter filter) {
        try {
            if (Build.VERSION.SDK_INT >= 33) {
                app.registerReceiver(receiver, filter, Context.RECEIVER_NOT_EXPORTED);
            } else {
                app.registerReceiver(receiver, filter);
            }
        } catch (RuntimeException ignored) {
        }
    }

    private static void unregisterLocked() {
        Context app = watchedContext;
        if (app != null) {
            if (mediaReceiver != null) {
                try { app.unregisterReceiver(mediaReceiver); } catch (RuntimeException ignored) {}
            }
            if (usbReceiver != null) {
                try { app.unregisterReceiver(usbReceiver); } catch (RuntimeException ignored) {}
            }
            if (volumeCallback != null && Build.VERSION.SDK_INT >= 30) {
                StorageManager sm = app.getSystemService(StorageManager.class);
                if (sm != null) {
                    Api30.unregister(sm, volumeCallback);
                }
            }
        }
        mediaReceiver = null;
        usbReceiver = null;
        volumeCallback = null;
    }

    private static void send(boolean force) {
        Context app;
        Provider p;
        Writer w;
        synchronized (lock) {
            app = watchedContext;
            p = provider;
            w = writer;
        }
        if (w == null || p == null) return;
        List<Volume> storage = safeList(p.storageVolumes(app));
        List<Volume> usb = safeList(p.usbMassStorage(app));
        List<Volume> combined = combine(storage, usb);
        byte[] payload = encode(true, combined);
        synchronized (lock) {
            if (writer != w) return;
            if (!force && Arrays.equals(last, payload)) return;
            last = payload;
        }
        w.write(Protocol.REMOVABLE_STORAGE, payload);
    }

    private static List<Volume> safeList(List<Volume> in) {
        return in == null ? Collections.emptyList() : in;
    }

    /**
     * Combines mounted removable StorageVolumes with USB mass-storage devices.
     * Mounted StorageVolumes take precedence when present so a mounted USB flash
     * drive is not double-counted; USB mass-storage entries surface presence
     * immediately on attach before mounting or for unmounted filesystems.
     */
    static List<Volume> combine(List<Volume> storage, List<Volume> usb) {
        List<Volume> source = (storage != null && !storage.isEmpty()) ? storage : usb;
        if (source == null || source.isEmpty()) {
            return Collections.emptyList();
        }
        Map<String, Volume> byId = new LinkedHashMap<>();
        for (Volume v : source) {
            if (v == null) continue;
            String id = v.id.isEmpty() ? (!v.path.isEmpty() ? v.path : v.name) : v.id;
            if (id.isEmpty()) continue;
            Volume normalized = new Volume(id, v.name, v.path, v.readOnly);
            Volume prev = byId.get(id);
            if (prev == null || (prev.path.isEmpty() && !normalized.path.isEmpty()) || (prev.name.isEmpty() && !normalized.name.isEmpty())) {
                byId.put(id, normalized);
            }
        }
        List<Volume> out = new ArrayList<>(byId.values());
        out.sort(Comparator.comparing((Volume v) -> v.id)
                .thenComparing(v -> v.path)
                .thenComparing(v -> v.name));
        return out;
    }

    static byte[] encode(boolean supported, List<Volume> volumes) {
        ByteArrayOutputStream bytes = new ByteArrayOutputStream(64);
        DataOutputStream out = new DataOutputStream(bytes);
        try {
            out.writeBoolean(supported);
            int n = volumes == null ? 0 : volumes.size();
            out.writeInt(n);
            for (int i = 0; i < n; i++) {
                Volume v = volumes.get(i);
                Protocol.writeString(out, v.id);
                Protocol.writeString(out, v.name);
                Protocol.writeString(out, v.path);
                out.writeBoolean(v.readOnly);
            }
        } catch (IOException impossible) {
            throw new AssertionError(impossible);
        }
        return bytes.toByteArray();
    }

    private static String safeTrim(CharSequence s) {
        return s == null ? "" : s.toString().trim();
    }

    private static boolean isMassStorage(UsbDevice device) {
        if (device == null) return false;
        if (device.getDeviceClass() == UsbConstants.USB_CLASS_MASS_STORAGE) return true;
        int count = device.getInterfaceCount();
        for (int i = 0; i < count; i++) {
            UsbInterface iface = device.getInterface(i);
            if (iface != null && iface.getInterfaceClass() == UsbConstants.USB_CLASS_MASS_STORAGE) {
                return true;
            }
        }
        return false;
    }

    private static final class AndroidProvider implements Provider {
        @Override
        public List<Volume> storageVolumes(Context context) {
            if (context == null) return Collections.emptyList();
            StorageManager sm = context.getSystemService(StorageManager.class);
            if (sm == null) return Collections.emptyList();
            List<StorageVolume> raw;
            try {
                raw = sm.getStorageVolumes();
            } catch (RuntimeException e) {
                return Collections.emptyList();
            }
            if (raw == null || raw.isEmpty()) return Collections.emptyList();
            List<Volume> out = new ArrayList<>();
            for (StorageVolume vol : raw) {
                if (vol == null || !vol.isRemovable()) continue;
                String state = vol.getState();
                boolean rw = Environment.MEDIA_MOUNTED.equals(state);
                boolean ro = Environment.MEDIA_MOUNTED_READ_ONLY.equals(state);
                if (!rw && !ro) continue;
                String name = safeTrim(vol.getDescription(context));
                String path = "";
                if (Build.VERSION.SDK_INT >= 30) {
                    File dir = Api30.directory(vol);
                    if (dir != null) path = safeTrim(dir.getAbsolutePath());
                }
                String uuid = safeTrim(vol.getUuid());
                String id;
                if (!uuid.isEmpty()) {
                    id = "storage:" + uuid;
                } else if (!path.isEmpty()) {
                    id = "storage:" + path;
                } else if (!name.isEmpty()) {
                    id = "storage:" + name;
                } else {
                    continue;
                }
                out.add(new Volume(id, name, path, ro));
            }
            return out;
        }

        @Override
        public List<Volume> usbMassStorage(Context context) {
            if (context == null) return Collections.emptyList();
            UsbManager usb = context.getSystemService(UsbManager.class);
            if (usb == null) return Collections.emptyList();
            Map<String, UsbDevice> devices;
            try {
                devices = usb.getDeviceList();
            } catch (RuntimeException e) {
                return Collections.emptyList();
            }
            if (devices == null || devices.isEmpty()) return Collections.emptyList();
            List<Volume> out = new ArrayList<>();
            for (UsbDevice dev : devices.values()) {
                if (!isMassStorage(dev)) continue;
                String id = "usb:" + dev.getVendorId() + ":" + dev.getProductId() + ":" + dev.getDeviceId();
                String name = safeTrim(dev.getProductName());
                if (name.isEmpty()) name = safeTrim(dev.getManufacturerName());
                if (name.isEmpty()) name = safeTrim(dev.getDeviceName());
                if (name.isEmpty()) name = "USB Storage";
                out.add(new Volume(id, name, "", false));
            }
            return out;
        }
    }

    /** Isolates API 30 StorageVolumeCallback and StorageVolume.getDirectory from API 28-29 class verification. */
    private static final class Api30 {
        static File directory(StorageVolume vol) {
            return vol.getDirectory();
        }

        static Object register(StorageManager sm, ExecutorService executor, Runnable onChange) {
            StorageManager.StorageVolumeCallback cb = new StorageManager.StorageVolumeCallback() {
                @Override
                public void onStateChanged(StorageVolume volume) {
                    if (volume == null || volume.isRemovable()) {
                        onChange.run();
                    }
                }
            };
            try {
                sm.registerStorageVolumeCallback(executor, cb);
                return cb;
            } catch (RuntimeException e) {
                return null;
            }
        }

        static void unregister(StorageManager sm, Object cb) {
            if (cb instanceof StorageManager.StorageVolumeCallback) {
                try {
                    sm.unregisterStorageVolumeCallback((StorageManager.StorageVolumeCallback) cb);
                } catch (RuntimeException ignored) {
                }
            }
        }
    }
}
