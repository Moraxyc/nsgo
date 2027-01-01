package android.os;

import java.util.ArrayDeque;
import java.util.Deque;

/** Runs what its Handlers post at once, or, while held as by a call that waits for the network, keeps it in order until resume. */
public class Looper {
    private static final Looper MAIN = new Looper();
    private static Looper current = MAIN;
    private final Deque<Runnable> waiting = new ArrayDeque<>();
    private boolean held, quit;

    public static Looper myLooper() { return current; }
    public static Looper getMainLooper() { return MAIN; }

    public void hold() { held = true; }

    public void resume() {
        held = false;
        while (!held && !waiting.isEmpty()) run(waiting.remove());
    }

    void quit() { quit = true; }

    boolean post(Runnable r) {
        if (quit) return false;
        if (held) waiting.add(r); else run(r);
        return true;
    }

    private void run(Runnable r) {
        Looper outer = current;
        current = this;
        try {
            r.run();
        } finally {
            current = outer;
        }
    }
}
