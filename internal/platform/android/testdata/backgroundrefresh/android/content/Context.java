package android.content;

import android.app.job.JobScheduler;
import android.content.pm.PackageManager;
import android.os.Bundle;
import java.util.ArrayList;
import java.util.List;

public class Context {
    public static final int MODE_PRIVATE = 0;
    public static final int BIND_AUTO_CREATE = 1;
    public static final List<ServiceConnection> bindings = new ArrayList<>();
    public boolean bindService(Intent intent, ServiceConnection connection, int flags) {
        if (!"com.google.android.c2dm.intent.REGISTER".equals(intent.getAction()) || !"com.google.android.gms".equals(intent.getPackage()) || flags != BIND_AUTO_CREATE) throw new AssertionError("unexpected binding");
        if (failServices) return false;
        bindings.add(connection);
        new android.os.Handler(android.os.Looper.getMainLooper()).post(() ->
            connection.onServiceConnected(new ComponentName(intent.getPackage(), "Service"), () -> "android.os.IMessenger"));
        return true;
    }
    public void unbindService(ServiceConnection connection) {
        if (!bindings.remove(connection)) throw new IllegalArgumentException("not bound");
    }
    private static final SharedPreferences preferences = new SharedPreferences();
    /** The broadcasts sent, in order, and whether each shared the app's identity. */
    public static final List<Intent> sent = new ArrayList<>();
    public static final List<Boolean> identified = new ArrayList<>();

    public static boolean failServices;
    public Context getApplicationContext() { return this; }
    public int checkSelfPermission(String name) { return PackageManager.PERMISSION_GRANTED; }
    public PackageManager getPackageManager() { return new PackageManager(); }
    public String getPackageName() { return "dev.oneo.nsgo.test"; }
    public SharedPreferences getSharedPreferences(String name, int mode) { return preferences; }
    public void sendBroadcast(Intent intent) { sendBroadcast(intent, null, null); }
    public void sendBroadcast(Intent intent, String permission, Bundle options) { sent.add(intent); identified.add(options != null); }
    public <T> T getSystemService(Class<T> type) { return type == JobScheduler.class ? type.cast(JobScheduler.app()) : null; }
}
