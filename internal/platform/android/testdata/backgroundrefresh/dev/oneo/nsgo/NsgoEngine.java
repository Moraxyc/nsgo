package dev.oneo.nsgo;

import android.content.Context;
import java.io.IOException;
import java.nio.charset.StandardCharsets;
import java.util.ArrayList;
import java.util.List;

/** An engine whose process is a list of what Java wrote it, as BackgroundRefreshService reaches the real one. */
final class NsgoEngine {
    interface ProcessHandler {
        boolean onProcessMessage(int kind, byte[] payload);
    }

    static final Object startLock = new Object();
    static final List<NsgoEngine> live = new ArrayList<>();
    static int started;
    /** Has every write fail, as a process that ended before its run reached it. */
    static boolean refuseWrites;
    final List<String> written = new ArrayList<>();
    boolean alive, destroyed, served, exclusive;
    ProcessHandler processHandler;

    NsgoEngine(Context context) {}

    android.app.Activity currentActivityFor(int surfaceId) { return null; }

    void setProcessHandler(ProcessHandler handler) { processHandler = handler; }

    boolean hasProcessHandler() { return processHandler != null; }

    static NsgoEngine running() {
        for (NsgoEngine e : live) {
            if (e.isAlive()) return e;
        }
        return null;
    }

    void startExclusive(ProcessBuilder builder) throws IOException {
        synchronized (startLock) {
            exclusive = true;
            start(builder);
        }
    }

    synchronized void start(ProcessBuilder builder) throws IOException {
        started++;
        alive = true;
        live.add(this);
    }

    void serveWithoutSurface() { served = true; }

    synchronized boolean isAlive() { return alive && !destroyed; }

    boolean write(int kind, byte[] payload) {
        if (kind != Protocol.BACKGROUND_REFRESH) throw new AssertionError("kind " + kind);
        if (refuseWrites) return false;
        written.add(new String(payload, StandardCharsets.UTF_8));
        return true;
    }

    void destroy() {
        BackgroundRefreshService.ownerEnded(this);
        synchronized (this) {
            destroyed = true;
        }
        live.remove(this);
    }
}
