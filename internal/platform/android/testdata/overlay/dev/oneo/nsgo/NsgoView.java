package dev.oneo.nsgo;

import android.app.Activity;
import android.content.Context;
import android.content.ContextWrapper;
import android.net.LocalSocket;
import android.os.Bundle;
import android.os.Handler;
import android.os.Looper;
import android.util.Log;
import android.view.View;
import android.view.ViewGroup;
import java.io.IOException;
import java.util.ArrayList;
import java.util.Arrays;
import java.util.List;

/**
 * NsgoView without its tree: what overlays and NsgoActivity ask of it, recording what it sends Go. The test puts the runtime's own keeping of a view without an activity in place of the METHODS line.
 */
public class NsgoView extends ViewGroup {
    private static final String TAG = "nsgo";

    /** The app's process. */
    static final class Engine {
        final Services services = new Services();
        boolean alive = true;
        boolean isAlive() { return alive; }
        void destroy() { alive = false; }
    }
    static final class Services {
        boolean hasBackgroundSensors() { return false; }
    }
    static final class InputGate {
        boolean allowInput() { return true; }
    }

    final InputGate inputGate = new InputGate();
    final Overlays overlays;
    final Engine engine;
    final List<String> ends = new ArrayList<>(), answers = new ArrayList<>();
    final List<byte[]> states = new ArrayList<>();
    int attaches = 1, releases;
    private final NsgoView primary;
    private final int surface;
    private final Handler ui = new Handler(Looper.getMainLooper());
    private boolean ownsEngine = true, keptOffScreen, quit;
    private Object pendingPixels;
    private byte[] environment;

    NsgoView(Context context) { this(context, null, 0); }

    NsgoView(Context context, NsgoView first, int surface) {
        super(context);
        primary = first;
        this.surface = surface;
        overlays = first == null ? new Overlays(this) : null;
        engine = first == null ? new Engine() : first.engine;
    }

    // METHODS

    private void detach(boolean keepAudio) { attaches--; }
    void showAgain() {
        keptOffScreen = false;
        attaches++;
    }
    void stop() {
        engine.destroy();
        release();
    }
    private void release() {
        keptOffScreen = false;
        overlays.closeAll();
    }

    @Override protected void onWindowVisibilityChanged(int visibility) {
        environment();
        if (primary != null) primary.overlays.visibility(this, visibility);
    }

    Activity activity() {
        Context c = getContext();
        while (c instanceof ContextWrapper) {
            if (c instanceof Activity) return (Activity) c;
            c = ((ContextWrapper) c).getBaseContext();
        }
        return null;
    }
    int surfaceId() { return surface; }
    float density() { return 2; }
    boolean shows() { return isAttachedToWindow() && getWindowVisibility() == View.VISIBLE; }
    boolean giveFrame() { return false; }
    void redrawCanvases() {}
    void releaseOverlay() {
        Looper.checkMain();
        releases++;
    }
    void answerOverlayPermission(long count, int permission) {
        Looper.checkMain();
        answers.add(count + ":" + permission);
    }
    void environment() {
        if (primary == null) return;
        byte[] state = primary.overlays.state(this, new byte[0]);
        if (state == null || Arrays.equals(state, environment)) return;
        environment = state;
        primary.write(Protocol.SURFACE, state);
    }
    void write(int kind, byte[] payload) {
        Looper.checkMain();
        if (kind != Protocol.SURFACE) throw new AssertionError("message " + kind);
        if (payload[4] == Protocol.SURFACE_ENDED) ends.add(payload[3] + ":" + payload[5]);
        else states.add(payload);
    }

    void setStandalone(boolean standalone) {}
    void setFlags(Bundle extras) {}
    void setTest(String run) {}
    void setAutomation(boolean on) {}
    void setHostSocket(LocalSocket socket) {}
    void stopHostView() {}
    void notificationPressed(String id) {}
    void liveActionPressed(android.content.Intent intent) {}
    void openLink(String link) {}
    boolean back() { return false; }
    void activityResult(int request, int result, android.content.Intent data) {}
    void permissionResult(int request, String[] permissions, int[] results) {}
    void onPictureInPictureModeChanged(boolean active) {}
    void onPictureInPictureTransition(boolean active) {}
    void onUserLeaveHint() {}
}
