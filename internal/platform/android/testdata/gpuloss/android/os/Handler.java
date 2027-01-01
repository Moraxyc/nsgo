package android.os;

import java.util.ArrayDeque;
import java.util.Deque;

public class Handler {
    private static final Deque<Runnable> queue = new ArrayDeque<>();
    public static boolean runImmediately;

    public Handler(Looper looper) {}

    private static final Deque<Runnable> delayed = new ArrayDeque<>();

    public boolean post(Runnable r) {
        if (runImmediately) {
            r.run();
            return true;
        }
        queue.addLast(r);
        return true;
    }

    /** Keeps r until runDelayed, so drain ends while a delayed task keeps posting itself. */
    public boolean postDelayed(Runnable r, long delayMillis) {
        delayed.addLast(r);
        return true;
    }

    /** Runs the delayed tasks posted so far, then drains what they posted. */
    public static void runDelayed() {
        int n = delayed.size();
        for (int i = 0; i < n; i++) {
            delayed.removeFirst().run();
        }
        drain();
    }

    public static int delayedCount() { return delayed.size(); }

    public static void drain() {
        while (!queue.isEmpty()) {
            Runnable r = queue.removeFirst();
            r.run();
        }
    }
}
