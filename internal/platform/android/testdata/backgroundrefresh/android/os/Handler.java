package android.os;

import java.util.ArrayList;
import java.util.List;

/** The main thread, which the check runs by hand: posts and delayed posts wait in one queue until it drains them. */
public class Handler {
    public interface Callback {
        boolean handleMessage(Message message);
    }

    public static final List<Runnable> queue = new ArrayList<>();
    public static final List<Runnable> delayed = new ArrayList<>();
    private final Callback callback;
    public Handler(Looper looper) { this(looper, null); }
    public Handler(Looper looper, Callback callback) { this.callback = callback; }
    public boolean post(Runnable r) { queue.add(r); return true; }
    public boolean postDelayed(Runnable r, long delay) { delayed.add(r); return true; }
    public void removeCallbacks(Runnable r) { queue.remove(r); delayed.remove(r); }
    public void dispatchMessage(Message message) { if (callback != null) callback.handleMessage(message); }
    public static void drainImmediate() {
        while (!queue.isEmpty()) queue.remove(0).run();
    }
    public static void drain() {
        while (!queue.isEmpty() || !delayed.isEmpty()) {
            if (!queue.isEmpty()) queue.remove(0).run();
            else delayed.remove(0).run();
        }
    }
}
