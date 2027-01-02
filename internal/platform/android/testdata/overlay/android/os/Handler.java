package android.os;

public class Handler {
    private final Looper looper;
    public Handler(Looper looper) { this.looper = looper; }
    public boolean post(Runnable r) { return looper.post(r); }
    public boolean postDelayed(Runnable r, long ms) { return looper.postDelayed(r, ms); }
    public void removeCallbacks(Runnable r) { looper.remove(r); }
}
