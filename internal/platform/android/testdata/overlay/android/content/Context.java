package android.content;

import android.FakeSystem;
import android.app.AppOpsManager;
import android.app.NotificationManager;
import android.content.pm.ApplicationInfo;
import android.content.pm.PackageManager;
import android.content.res.Resources;
import android.hardware.display.DisplayManager;
import android.hardware.input.InputManager;
import android.os.Bundle;
import android.view.Display;
import android.view.WindowManager;

/** The app's context; what wraps one is a ContextWrapper. */
public class Context {
    private final WindowManager windows = new FakeSystem.Windows();

    public Context getApplicationContext() { return this; }
    public String getPackageName() { return "app"; }
    public PackageManager getPackageManager() { return new PackageManager(); }
    public ApplicationInfo getApplicationInfo() { return new ApplicationInfo(); }
    public Resources getResources() { return new Resources(); }
    public void startActivity(Intent intent) { FakeSystem.startActivity(this, intent); }
    public Context createDisplayContext(Display display) { return new ContextWrapper(this); }
    public Context createWindowContext(int type, Bundle options) {
        FakeSystem.need(30);
        if (type != WindowManager.LayoutParams.TYPE_APPLICATION_OVERLAY) throw new AssertionError("window context of type " + type);
        return new ContextWrapper(this);
    }

    public ComponentName startForegroundService(Intent intent) {
        return FakeSystem.startForegroundService(intent.type) ? new ComponentName(intent.type.getName()) : null;
    }

    public <T> T getSystemService(Class<T> type) {
        Object service = null;
        if (type == WindowManager.class) service = windows;
        else if (type == AppOpsManager.class) service = new AppOpsManager();
        else if (type == InputManager.class) service = new InputManager();
        else if (type == DisplayManager.class) service = new DisplayManager();
        else if (type == NotificationManager.class) service = new NotificationManager();
        return type.cast(service);
    }
}
