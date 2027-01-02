package android;

import android.app.Activity;
import android.app.AppOpsManager;
import android.app.ForegroundServiceStartNotAllowedException;
import android.app.Service;
import android.content.Context;
import android.content.Intent;
import android.graphics.Insets;
import android.graphics.Rect;
import android.os.Build;
import android.os.Looper;
import android.view.View;
import android.view.WindowManager;
import java.util.ArrayList;
import java.util.List;

/**
 * The phone the overlay checks run on: the grant, the windows, the op watch and the foreground service, with Android's rules for them at Build.VERSION.SDK_INT. What an API level lacks throws (need), and what belongs on the main thread throws off it.
 */
public final class FakeSystem {
    public static boolean declared, granted, serviceDeclared;
    /** Whether an activity of the app is in front, which may start a foreground service whatever else holds. */
    public static boolean foreground;
    /** How many times the system refuses to start the service, and to let it into the foreground, whatever the rules say. */
    public static int refuseStarts, refuseForeground;
    public static boolean refuseWindows, refuseActivities;
    public static final List<Intent> activities = new ArrayList<>();
    /** The contexts each of activities started from. */
    public static final List<Context> launchers = new ArrayList<>();
    public static final List<View> windows = new ArrayList<>();
    public static int added, updated, removed;
    public static AppOpsManager.OnOpChangedListener watcher;
    public static Service service;
    public static int starts, startAttempts, serviceStops;
    /** Whether the running service owes the system a startForeground, without which its end crashes the app. */
    public static boolean owesForeground;
    public static int foregroundType;
    public static boolean notified;
    public static Rect bounds;
    public static Insets insets;
    /** What the display's cutout alone takes of insets, or null where it has none. */
    public static Insets cutout;
    public static Context app;

    private FakeSystem() {}

    public static void boot(int sdk) {
        Build.VERSION.SDK_INT = sdk;
        Looper.reset();
        declared = granted = serviceDeclared = true;
        foreground = refuseWindows = refuseActivities = owesForeground = notified = false;
        refuseStarts = refuseForeground = added = updated = removed = starts = startAttempts = serviceStops = 0;
        foregroundType = 0;
        activities.clear();
        launchers.clear();
        windows.clear();
        watcher = null;
        service = null;
        bounds = new Rect(0, 0, 1000, 2000);
        insets = Insets.of(0, 100, 0, 50);
        cutout = null;
        app = new Context();
    }

    /** Fails a call to what came with API level. */
    public static void need(int level) {
        if (Build.VERSION.SDK_INT < level) {
            throw new AssertionError("API " + level + " called on API " + Build.VERSION.SDK_INT);
        }
    }

    public static void startActivity(Context from, Intent intent) {
        Looper.checkMain();
        if (refuseActivities) throw new RuntimeException("no activity handles the intent");
        activities.add(intent);
        launchers.add(from);
    }

    /** Whether a window of the app's showing over others has a frame on screen. */
    private static boolean overlayVisible() {
        for (View v : windows) if (v.committed()) return true;
        return false;
    }

    /** Starts the service as Android does: from Android 12 not from the background, but for an app that holds SYSTEM_ALERT_WINDOW, from Android 15 only while an overlay of its own is visible. */
    public static boolean startForegroundService(Class<?> type) {
        Looper.checkMain();
        startAttempts++;
        if (!serviceDeclared) return false;
        if (refuseStarts > 0) {
            refuseStarts--;
            throw new ForegroundServiceStartNotAllowedException("refused");
        }
        int sdk = Build.VERSION.SDK_INT;
        if (sdk >= 31 && !foreground && !(granted && (sdk < 35 || overlayVisible()))) {
            throw new ForegroundServiceStartNotAllowedException("started from the background");
        }
        starts++;
        Looper.main.post(() -> {
            try {
                if (service == null) service = (Service) type.getDeclaredConstructor().newInstance();
            } catch (ReflectiveOperationException e) {
                throw new AssertionError(e);
            }
            owesForeground = true;
            service.onStartCommand(new Intent(app, type), 0, starts);
        });
        return true;
    }

    public static void startForeground(int type) {
        Looper.checkMain();
        owesForeground = false;
        if (refuseForeground > 0) {
            refuseForeground--;
            throw new ForegroundServiceStartNotAllowedException("refused the foreground");
        }
        foregroundType = type;
        notified = true;
    }

    /** Stops the service for the app, the system or the user. */
    public static void stopService(Service s) {
        Looper.checkMain();
        if (service != s) return;
        if (owesForeground) throw new AssertionError("ForegroundServiceDidNotStartInTimeException");
        service = null;
        notified = false;
        serviceStops++;
        Looper.main.post(s::onDestroy);
    }

    /** The system changes the grant and tells the watcher of pkg's op, on the calling thread as on a binder thread. */
    public static void opChanged(String pkg) {
        AppOpsManager.OnOpChangedListener w = watcher;
        if (w != null) w.onOpChanged(AppOpsManager.OPSTR_SYSTEM_ALERT_WINDOW, pkg);
    }

    /** The app's process ends with no callback, taking its windows, service and posted work with it. */
    public static void kill() {
        Looper.reset();
        windows.clear();
        watcher = null;
        service = null;
        notified = owesForeground = false;
    }

    /** The manager of the app's windows. */
    public static final class Windows implements WindowManager {
        @Override public void addView(View view, LayoutParams params) {
            Looper.checkMain();
            if (refuseWindows || !granted) throw new BadTokenException("permission denied for window type " + params.type);
            if (windows.contains(view)) throw new IllegalStateException("added already");
            windows.add(view);
            added++;
            view.params = params;
            Looper.main.post(() -> { if (windows.contains(view)) view.attach(); });
        }

        @Override public void updateViewLayout(View view, LayoutParams params) {
            Looper.checkMain();
            if (!windows.contains(view)) throw new IllegalArgumentException("not attached to window manager");
            updated++;
        }

        @Override public void removeView(View view) {
            Looper.checkMain();
            if (!windows.remove(view)) throw new IllegalArgumentException("not attached to window manager");
            removed++;
            // As ViewRootImpl.die does, the view hears of it after the call.
            Looper.main.post(view::detach);
        }
    }
}
