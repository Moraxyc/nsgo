package android.app;

import android.FakeSystem;
import android.os.Looper;

public class AppOpsManager {
    public static final String OPSTR_SYSTEM_ALERT_WINDOW = "android:system_alert_window";

    public interface OnOpChangedListener {
        void onOpChanged(String op, String packageName);
    }

    public void startWatchingMode(String op, String packageName, OnOpChangedListener listener) {
        Looper.checkMain();
        if (FakeSystem.watcher != null) throw new AssertionError("the op is watched twice");
        FakeSystem.watcher = listener;
    }

    public void stopWatchingMode(OnOpChangedListener listener) {
        Looper.checkMain();
        if (FakeSystem.watcher == listener) FakeSystem.watcher = null;
    }
}
