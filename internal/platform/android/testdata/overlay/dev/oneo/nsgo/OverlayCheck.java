package dev.oneo.nsgo;

import android.FakeSystem;
import android.app.Activity;
import android.graphics.Insets;
import android.graphics.Rect;
import android.os.Build;
import android.os.Looper;
import android.provider.Settings;
import android.view.View;
import android.view.WindowManager.LayoutParams;
import java.lang.reflect.Field;
import java.nio.ByteBuffer;
import java.util.List;

/** Overlays, OverlayService and NsgoActivity against FakeSystem: the scenario and API level the arguments name. */
public final class OverlayCheck {
    /** ITEM_OPEN_SURFACE's flags. */
    private static final int OVERLAY = 1, PLACED = 2, HIDDEN = 4, FOCUSABLE = 8, PASSIVE = 16, ACCESSIBLE = 32;
    private static final String ENDED = "1:";

    private static int sdk;
    private static NsgoView first;

    public static void main(String[] args) throws Exception {
        sdk = Integer.parseInt(args[1]);
        FakeSystem.boot(sdk);
        first = new NsgoView(FakeSystem.app);
        switch (args[0]) {
            case "permission": permission(); break;
            case "setting": setting(); break;
            case "modes": modes(); break;
            case "frame": frame(); break;
            case "refusedWindow": refusedWindow(); break;
            case "revoked": revoked(); break;
            case "revokedOnReturn": revokedOnReturn(); break;
            case "revokedAsHidden": revokedAsHidden(); break;
            case "binder": binder(); break;
            case "serviceAfterWindow": serviceAfterWindow(); break;
            case "backgroundRule": backgroundRule(); break;
            case "serviceRetry": serviceRetry(); break;
            case "serviceRefused": serviceRefused(); break;
            case "hiddenBeforeRetry": hiddenBeforeRetry(); break;
            case "foregroundRefused": foregroundRefused(); break;
            case "serviceStopped": serviceStopped(); break;
            case "serviceUndeclared": serviceUndeclared(); break;
            case "duplicateClose": duplicateClose(); break;
            case "closedBeforeService": closedBeforeService(); break;
            case "activityRecreated": activityRecreated(); break;
            case "activityRemoved": activityRemoved(); break;
            case "processEnded": processEnded(); break;
            case "processKilled": processKilled(); break;
            default: throw new AssertionError("no scenario " + args[0]);
        }
        System.out.println("ok");
    }

    private static void permission() {
        FakeSystem.declared = FakeSystem.granted = false;
        first.overlays.permission(first, 1, true);
        open(0);
        FakeSystem.declared = true;
        first.overlays.permission(first, 2, false);
        open(0);
        FakeSystem.granted = true;
        first.overlays.permission(first, 3, true);
        run();
        equal(first.answers, List.of("1:" + Protocol.OVERLAY_UNAVAILABLE, "2:" + Protocol.OVERLAY_DENIED, "3:" + Protocol.OVERLAY_GRANTED));
        equal(first.ends, List.of(ENDED + Protocol.OVERLAY_END_UNAVAILABLE, ENDED + Protocol.OVERLAY_END_DENIED));
        // Refused, it makes no window, reports no frame and asks for no service.
        equal(FakeSystem.added, 0);
        equal(first.states.size(), 0);
        equal(FakeSystem.startAttempts, 0);
        equal(FakeSystem.activities.size(), 0);
    }

    private static void setting() {
        FakeSystem.granted = false;
        first.overlays.permission(first, 1, true);
        equal(FakeSystem.activities.size(), 1);
        equal(FakeSystem.activities.get(0).getAction(), Settings.ACTION_MANAGE_OVERLAY_PERMISSION);
        equal(FakeSystem.activities.get(0).getData().toString(), "package:app");
        equal(FakeSystem.activities.get(0).flags, android.content.Intent.FLAG_ACTIVITY_NEW_TASK);
        equal(first.answers.size(), 0);
        FakeSystem.granted = true;
        first.overlays.returned();
        first.overlays.returned();
        equal(first.answers, List.of("1:" + Protocol.OVERLAY_GRANTED));
        // From an activity it opens in its task.
        Activity activity = new Activity();
        first = new NsgoView(activity);
        FakeSystem.granted = false;
        first.overlays.permission(first, 2, true);
        equal(FakeSystem.launchers.get(1) == activity, true);
        equal(FakeSystem.activities.get(1).flags, 0);
        first.overlays.returned();
        // A phone with no such setting answers at once.
        FakeSystem.refuseActivities = true;
        first.overlays.permission(first, 3, true);
        equal(first.answers, List.of("2:" + Protocol.OVERLAY_DENIED, "3:" + Protocol.OVERLAY_DENIED));
    }

    private static void modes() {
        int base = LayoutParams.FLAG_LAYOUT_IN_SCREEN | LayoutParams.FLAG_NOT_TOUCH_MODAL;
        LayoutParams p = open(0).params;
        equal(p.type, LayoutParams.TYPE_APPLICATION_OVERLAY);
        equal(p.flags, base | LayoutParams.FLAG_NOT_FOCUSABLE);
        equal(p.alpha, 1f);
        equal(overlay().accessibility, View.IMPORTANT_FOR_ACCESSIBILITY_NO_HIDE_DESCENDANTS);
        close();
        NsgoView view = open(FOCUSABLE | ACCESSIBLE);
        equal(view.params.flags, base);
        equal(view.accessibility, 0);
        close();
        // A passive one never takes the focus, and from Android 12 stays faint enough for the system to pass touches through.
        p = open(PASSIVE | FOCUSABLE).params;
        equal(p.flags, base | LayoutParams.FLAG_NOT_FOCUSABLE | LayoutParams.FLAG_NOT_TOUCHABLE);
        equal(p.alpha, sdk >= 31 ? 0.8f : 1f);
    }

    private static void frame() {
        NsgoView view = open(PLACED);
        run();
        // 100 by 50 points at 10, 10, on a display of 2 pixels a point: below the status bar where the insets are known.
        int top = sdk >= 30 ? 100 : 0, bottom = sdk >= 30 ? 50 : 0;
        window(view, 20, Math.max(20, top), 200, 100);
        reported(20, Math.max(20, top), 200, 100);
        command(view, Protocol.WINDOW_FRAME, 900, 1900, 0, 0, true, false);
        window(view, 800, 2000 - bottom - 100, 200, 100);
        reported(800, 2000 - bottom - 100, 200, 100);
        command(view, Protocol.WINDOW_FRAME, 0, 0, 450, 600, false, true);
        window(view, 100, 2000 - bottom - 1200, 900, 1200);
        // Rotated with a cutout on its left, it keeps what fits, and takes its size again as the display turns back.
        FakeSystem.bounds = new Rect(0, 0, 2000, 1000);
        FakeSystem.insets = Insets.of(120, 0, 0, 40);
        FakeSystem.cutout = Insets.of(120, 0, 0, 0);
        first.overlays.fit(view);
        int height = sdk >= 30 ? 960 : 1000;
        window(view, sdk >= 29 ? 120 : 100, 0, 900, height);
        int updates = FakeSystem.updated;
        first.overlays.fit(view);
        equal(FakeSystem.updated, updates);
        FakeSystem.bounds = new Rect(0, 0, 1000, 2000);
        FakeSystem.insets = Insets.of(0, 100, 0, 50);
        FakeSystem.cutout = null;
        first.overlays.fit(view);
        window(view, 100, top, 900, 1200);
        close();
        // Unplaced, it is centered on the usable area.
        view = open(0);
        window(view, 400, top + (2000 - top - bottom - 100) / 2, 200, 100);
    }

    private static void refusedWindow() {
        FakeSystem.refuseWindows = true;
        open(0);
        run();
        equal(first.ends, List.of(ENDED + Protocol.OVERLAY_END_FAILED));
        gone(0, 0);
        equal(FakeSystem.startAttempts, 0);
        FakeSystem.refuseWindows = false;
        open(0);
        run();
        running();
    }

    private static void revoked() {
        NsgoView view = open(0);
        run();
        running();
        // The op changes while the grant still reads as it was: the second reading finds it gone.
        FakeSystem.opChanged("other");
        FakeSystem.opChanged("app");
        run();
        FakeSystem.granted = false;
        run();
        equal(first.ends.size(), 0);
        Looper.main.advance(500);
        equal(first.ends, List.of(ENDED + Protocol.OVERLAY_END_REVOKED));
        equal(view.releases, 1);
        gone(1, 1);
        // Nothing opens until the user grants it again.
        open(0);
        equal(first.ends.get(1), ENDED + Protocol.OVERLAY_END_DENIED);
        FakeSystem.granted = true;
        open(0);
        run();
        running();
    }

    private static void revokedOnReturn() {
        open(0);
        run();
        first.overlays.returned();
        equal(first.ends.size(), 0);
        FakeSystem.granted = false;
        first.overlays.returned();
        equal(first.ends, List.of(ENDED + Protocol.OVERLAY_END_REVOKED));
        run();
        gone(1, 1);
    }

    private static void revokedAsHidden() {
        NsgoView view = open(0);
        run();
        // The system hides it for a while, as over its own prompts, with the grant held.
        view.showWindow(View.GONE);
        view.showWindow(View.VISIBLE);
        run();
        running();
        equal(FakeSystem.starts, 1);
        FakeSystem.granted = false;
        view.showWindow(View.GONE);
        equal(first.ends, List.of(ENDED + Protocol.OVERLAY_END_REVOKED));
        run();
        gone(1, 1);
    }

    private static void binder() throws Exception {
        open(0);
        run();
        FakeSystem.granted = false;
        Throwable[] failed = new Throwable[1];
        Thread binder = new Thread(() -> FakeSystem.opChanged("app"), "binder");
        binder.setUncaughtExceptionHandler((t, e) -> failed[0] = e);
        binder.start();
        binder.join();
        if (failed[0] != null) throw new AssertionError("the op's listener touched what is the main thread's", failed[0]);
        // The binder thread only posted: the main thread, which runs nothing meanwhile, ends the overlay.
        equal(FakeSystem.windows.size(), 1);
        equal(first.ends.size(), 0);
        run();
        equal(first.ends, List.of(ENDED + Protocol.OVERLAY_END_REVOKED));
        gone(1, 1);
        // One heard after the watch ended finds nothing to end.
        Looper.main.advance(1000);
        equal(first.ends.size(), 1);
    }

    private static void serviceAfterWindow() {
        NsgoView view = open(HIDDEN);
        run();
        // A hidden overlay has its window and its tree, and no service.
        equal(FakeSystem.added, 1);
        equal(first.states.size() > 0, true);
        equal(FakeSystem.startAttempts, 0);
        command(view, Protocol.WINDOW_SHOW);
        equal(FakeSystem.startAttempts, 0);
        run();
        // From API 29 it waited for the window's first frame too.
        if (sdk >= 29) equal(view.committed(), true);
        running();
        // Hiding it keeps the service, and showing it starts no second.
        command(view, Protocol.WINDOW_HIDE);
        run();
        running();
        command(view, Protocol.WINDOW_FRONT);
        run();
        equal(FakeSystem.startAttempts, 1);
    }

    private static void backgroundRule() {
        // The rule the order exists for: from Android 15 the system refuses the service before the window shows, from Android 12 without the grant.
        equal(startsNow(), sdk < 35);
        FakeSystem.granted = false;
        equal(startsNow(), sdk < 31);
        FakeSystem.foreground = true;
        equal(startsNow(), true);
        FakeSystem.boot(sdk);
        first = new NsgoView(FakeSystem.app);
        open(0);
        equal(FakeSystem.startAttempts, 0);
        run();
        equal(FakeSystem.startAttempts, 1);
        running();
        equal(FakeSystem.foregroundType, sdk >= 34 ? 0x40000000 : 0);
    }

    private static boolean startsNow() {
        try {
            return FakeSystem.startForegroundService(OverlayService.class);
        } catch (IllegalStateException e) {
            return false;
        }
    }

    private static void serviceRetry() {
        FakeSystem.refuseStarts = 1;
        open(0);
        run();
        equal(FakeSystem.startAttempts, 1);
        equal(first.ends.size(), 0);
        Looper.main.advance(250);
        equal(FakeSystem.startAttempts, 2);
        running();
    }

    private static void serviceRefused() {
        FakeSystem.refuseStarts = 2;
        open(0);
        Looper.main.advance(1000);
        equal(first.ends, List.of(ENDED + Protocol.OVERLAY_END_FAILED));
        equal(FakeSystem.startAttempts, 2);
        gone(1, 0);
    }

    private static void hiddenBeforeRetry() {
        // Refused as it shows, then hidden by the app: the service waits for it to show again rather than ending it.
        FakeSystem.refuseStarts = 1;
        NsgoView view = open(0);
        run();
        command(view, Protocol.WINDOW_HIDE);
        Looper.main.advance(1000);
        equal(first.ends.size(), 0);
        equal(FakeSystem.startAttempts, 1);
        command(view, Protocol.WINDOW_SHOW);
        run();
        running();
    }

    private static void foregroundRefused() {
        FakeSystem.refuseForeground = 1;
        open(0);
        Looper.main.advance(1000);
        equal(first.ends, List.of(ENDED + Protocol.OVERLAY_END_FAILED));
        gone(1, 1);
    }

    private static void serviceStopped() {
        open(0);
        run();
        FakeSystem.stopService(FakeSystem.service);
        run();
        equal(first.ends, List.of(ENDED + Protocol.OVERLAY_END_REMOVED));
        gone(1, 1);
    }

    private static void serviceUndeclared() {
        FakeSystem.serviceDeclared = false;
        open(0);
        Looper.main.advance(1000);
        equal(first.ends, List.of(ENDED + Protocol.OVERLAY_END_FAILED));
        gone(1, 0);
    }

    private static void duplicateClose() {
        NsgoView view = open(0);
        run();
        command(view, Protocol.WINDOW_DESTROY);
        command(view, Protocol.WINDOW_DESTROY);
        command(view, Protocol.WINDOW_FRAME, 0, 0, 10, 10, true, true);
        first.overlays.fit(view);
        first.overlays.closeAll();
        run();
        // The app closed it, so it hears no end.
        equal(first.ends.size(), 0);
        equal(view.releases, 1);
        gone(1, 1);
        // The app closes one the system ended, and the system one it removed itself.
        view = open(0);
        run();
        FakeSystem.granted = false;
        first.overlays.returned();
        command(view, Protocol.WINDOW_DESTROY);
        FakeSystem.granted = true;
        equal(first.ends, List.of(ENDED + Protocol.OVERLAY_END_REVOKED));
        run();
        gone(2, 2);
        NsgoView old = view;
        view = open(0);
        run();
        // A late command of the closed view leaves the one opened after it.
        command(old, Protocol.WINDOW_DESTROY);
        running();
        FakeSystem.windows.clear();
        command(view, Protocol.WINDOW_FRAME, 0, 0, 10, 10, true, true);
        command(view, Protocol.WINDOW_DESTROY);
        run();
        equal(view.releases, 1);
        gone(2, 3);
    }

    private static void closedBeforeService() {
        // Closed with its service on the way, which must reach the foreground before it stops, or the system crashes the app.
        NsgoView view = open(0);
        while (FakeSystem.starts == 0) Looper.main.step();
        equal(FakeSystem.service, null);
        command(view, Protocol.WINDOW_DESTROY);
        run();
        equal(first.ends.size(), 0);
        gone(1, 1);
        // Opened again before the first start arrived, the one service keeps it.
        view = open(0);
        while (FakeSystem.starts == 1) Looper.main.step();
        command(view, Protocol.WINDOW_DESTROY);
        open(0);
        run();
        equal(first.ends.size(), 0);
        running();
    }

    private static void activityRecreated() throws Exception {
        NsgoActivity activity = new NsgoActivity();
        activity.onCreate(null);
        first = (NsgoView) activity.content;
        NsgoView view = open(0);
        run();
        activity.changingConfigurations = true;
        activity.onDestroy();
        // Between the two activities the overlay, its service and the process stay.
        running();
        equal(first.engine.isAlive(), true);
        equal(first.activity(), null);
        command(view, Protocol.WINDOW_FRAME, 0, 100, 0, 0, true, false);
        NsgoActivity next = new NsgoActivity();
        next.onCreate(null);
        equal(next.content == first, true);
        equal(first.activity() == next, true);
        equal(first.attaches, 1);
        running();
        equal(FakeSystem.starts, 1);
        // Closed with an activity showing, it ends nothing else.
        command(view, Protocol.WINDOW_DESTROY);
        run();
        equal(first.engine.isAlive(), true);
        gone(1, 1);
        next.onDestroy();
        equal(first.engine.isAlive(), false);
    }

    private static void activityRemoved() {
        NsgoActivity activity = new NsgoActivity();
        activity.onCreate(null);
        first = (NsgoView) activity.content;
        NsgoView view = open(0);
        run();
        activity.onDestroy();
        run();
        running();
        equal(first.engine.isAlive(), true);
        // The next launch shows the kept view again.
        NsgoActivity next = new NsgoActivity();
        next.onCreate(null);
        equal(next.content == first, true);
        next.onDestroy();
        running();
        // With no activity back, the process ends with its last overlay.
        command(view, Protocol.WINDOW_DESTROY);
        run();
        equal(first.engine.isAlive(), false);
        gone(1, 1);
        // The next activity starts afresh.
        next = new NsgoActivity();
        next.onCreate(null);
        equal(next.content != first, true);
    }

    private static void processEnded() {
        NsgoView view = open(0);
        run();
        first.engine.destroy();
        first.onProcessEnded(null);
        // Heard on the reader's thread, it is handled on the main one.
        equal(FakeSystem.windows.size(), 1);
        run();
        gone(1, 1);
        equal(first.ends.size(), 0);
        equal(view.releases, 1);
        first.onProcessEnded(null);
        run();
        gone(1, 1);
    }

    private static void processKilled() throws Exception {
        open(0);
        run();
        FakeSystem.kill();
        // The new process has the classes' first values.
        for (String name : new String[] {"owner", "wanted", "running"}) {
            Field f = OverlayService.class.getDeclaredField(name);
            f.setAccessible(true);
            f.set(null, f.getType() == boolean.class ? (Object) false : null);
        }
        // A start the system still held reaches it with no overlay: it goes into the foreground, as it must, and stops.
        FakeSystem.foreground = true;
        equal(startsNow(), true);
        run();
        equal(FakeSystem.service, null);
        equal(FakeSystem.notified, false);
        FakeSystem.foreground = false;
        // Nothing opens by itself, and the app opens it again.
        first = new NsgoView(FakeSystem.app);
        equal(FakeSystem.windows.size(), 0);
        open(0);
        run();
        running();
    }

    /** Opens overlay 1, 100 by 50 points at 10, 10, and returns its view, or null where it was refused. */
    private static NsgoView open(int flags) {
        first.overlays.open(1, 100, 50, 10, 10, OVERLAY | flags);
        return overlay();
    }

    private static NsgoView overlay() {
        return first.overlays.view(1);
    }

    private static void close() {
        command(overlay(), Protocol.WINDOW_DESTROY);
        run();
    }

    private static void command(NsgoView view, int op) {
        command(view, op, 0, 0, 0, 0, false, false);
    }

    private static void command(NsgoView view, int op, float x, float y, float width, float height, boolean move, boolean resize) {
        first.overlays.command(view, op, x, y, width, height, move, resize);
    }

    private static void run() {
        Looper.main.advance(0);
    }

    /** The overlay shows, kept by its service and watched. */
    private static void running() {
        equal(FakeSystem.windows.size(), 1);
        equal(FakeSystem.service != null, true);
        equal(FakeSystem.notified, true);
        equal(FakeSystem.watcher != null, true);
    }

    /** No overlay, window, service or watch is left, after removed windows and stops of the service. */
    private static void gone(int removed, int stops) {
        equal(first.overlays.any(), false);
        equal(overlay(), null);
        equal(FakeSystem.windows.size(), 0);
        equal(FakeSystem.watcher, null);
        equal(FakeSystem.service, null);
        equal(FakeSystem.notified, false);
        equal(FakeSystem.removed, removed);
        equal(FakeSystem.serviceStops, stops);
    }

    /** The window's frame in pixels. */
    private static void window(NsgoView view, int x, int y, int width, int height) {
        LayoutParams p = view.params;
        equal(List.of(p.x, p.y, p.width, p.height), List.of(x, y, width, height));
    }

    /** The frame Go last heard, in points, of one in pixels. */
    private static void reported(int x, int y, int width, int height) {
        ByteBuffer b = ByteBuffer.wrap(first.states.get(first.states.size() - 1));
        equal(List.of(b.getInt(), (int) b.get(), b.getFloat(), b.getFloat(), b.getFloat(), b.getFloat()),
                List.of(1, Protocol.SURFACE_STATE, width / 2f, height / 2f, x / 2f, y / 2f));
    }

    private static void equal(Object got, Object want) {
        if (got == null ? want != null : !got.equals(want)) throw new AssertionError("API " + Build.VERSION.SDK_INT + ": got " + got + ", want " + want);
    }
}
