package android.os;

public class Handler {
    public int postDelayedCalls;
    private final Looper looper;
    private Runnable delayed;

    public Handler() { this(Looper.getMainLooper()); }
    public Handler(Looper looper) { this.looper = looper; }

    public boolean post(Runnable r) { return looper.post(r); }
    public void removeCallbacks(Runnable r) {
        if (delayed == r) delayed = null;
    }
    public boolean postDelayed(Runnable r, long delayMillis) {
        postDelayedCalls++;
        delayed = r;
        return true;
    }
    /** Runs the delayed callback as its time comes. */
    public void runDelayed() {
        Runnable r = delayed;
        delayed = null;
        if (r != null) post(r);
    }
}
