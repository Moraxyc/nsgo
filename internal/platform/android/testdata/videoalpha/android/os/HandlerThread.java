package android.os;

public class HandlerThread {
    public static HandlerThread lastInstance;
    private final Looper looper = new Looper();

    public HandlerThread(String name) { lastInstance = this; }
    public void start() {}
    public Looper getLooper() { return looper; }
    public boolean quitSafely() {
        looper.quit();
        return true;
    }
}
