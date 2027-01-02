package android.content;

import android.content.pm.PackageManager;
import android.media.AudioManager;
import java.io.File;
import java.util.HashSet;
import java.util.Set;

/** Only the application-context calls the engine makes; no Android UI. */
public class Context {
    public static final int MODE_PRIVATE = 0;

    public final PackageManager pm = new PackageManager();
    public final Set<String> granted = new HashSet<>();
    public final SharedPreferences prefs = new SharedPreferences();
    public final AudioManager audio = new AudioManager();

    public Context getApplicationContext() { return this; }
    public Resources getResources() { return new Resources(); }
    public File getFilesDir() { return new File("."); }
    public String getPackageName() { return "dev.oneo.nsgo.test"; }
    public PackageManager getPackageManager() { return pm; }
    public int checkSelfPermission(String permission) {
        return granted.contains(permission) ? PackageManager.PERMISSION_GRANTED : PackageManager.PERMISSION_DENIED;
    }
    public SharedPreferences getSharedPreferences(String name, int mode) { return prefs; }
    public void startActivity(Intent intent) {}
    public Intent registerReceiver(BroadcastReceiver receiver, IntentFilter filter) { return null; }
    public void unregisterReceiver(BroadcastReceiver receiver) {}
    public void registerComponentCallbacks(ComponentCallbacks2 callbacks) {}
    public void unregisterComponentCallbacks(ComponentCallbacks2 callbacks) {}

    public <T> T getSystemService(Class<T> type) { return type == AudioManager.class ? type.cast(audio) : null; }

    public static final class Resources {
        public Metrics getDisplayMetrics() { return new Metrics(); }
    }

    public static final class Metrics {
        public float density = 1;
    }
}
