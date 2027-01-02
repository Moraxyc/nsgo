package android.os;

import java.util.ArrayList;
import java.util.List;

/** The main thread's queue, on a clock only advance moves, which any thread posts to and the checks' own thread runs. */
public final class Looper {
    public static final Looper main = new Looper();
    private static Thread thread;

    private static final class Message {
        final Runnable run;
        final long at;
        Message(Runnable run, long at) { this.run = run; this.at = at; }
    }

    private final List<Message> queue = new ArrayList<>();
    private long now;

    public static Looper getMainLooper() { return main; }

    /** Drops all posted work and makes the calling thread the main one. */
    public static void reset() {
        thread = Thread.currentThread();
        synchronized (main) { main.queue.clear(); }
    }

    public static void checkMain() {
        if (Thread.currentThread() != thread) throw new AssertionError("called on " + Thread.currentThread() + ", not the main thread");
    }

    public boolean post(Runnable r) { return postDelayed(r, 0); }

    public synchronized boolean postDelayed(Runnable r, long ms) {
        queue.add(new Message(r, now + ms));
        return true;
    }

    public synchronized void remove(Runnable r) { queue.removeIf(m -> m.run == r); }

    /** Runs what is due within ms from now, in order of its time, including what that posts. */
    public void advance(long ms) {
        long end = now + ms;
        while (step(end)) {}
        now = end;
    }

    /** Runs the next piece of work due now. */
    public void step() {
        if (!step(now)) throw new AssertionError("nothing is posted");
    }

    private boolean step(long end) {
        checkMain();
        Message next = null;
        synchronized (this) {
            for (Message m : queue) if (m.at <= end && (next == null || m.at < next.at)) next = m;
            if (next == null) return false;
            queue.remove(next);
            now = Math.max(now, next.at);
        }
        next.run.run();
        return true;
    }
}
