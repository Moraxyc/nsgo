package android.app;

import android.FakeSystem;
import android.content.ContextWrapper;
import android.content.Intent;
import android.os.IBinder;

public abstract class Service extends ContextWrapper {
    public static final int START_NOT_STICKY = 2;

    public Service() { super(FakeSystem.app); }

    public int onStartCommand(Intent intent, int flags, int startId) { return 0; }
    public void onDestroy() {}
    public abstract IBinder onBind(Intent intent);
    public final void startForeground(int id, Notification notification) {
        // An app targeting Android 14 or later names the type from there on.
        if (android.os.Build.VERSION.SDK_INT >= 34) throw new AssertionError("startForeground without a type");
        FakeSystem.startForeground(0);
    }
    public final void startForeground(int id, Notification notification, int type) {
        FakeSystem.need(29);
        FakeSystem.startForeground(type);
    }
    public final void stopSelf() { FakeSystem.stopService(this); }
}
