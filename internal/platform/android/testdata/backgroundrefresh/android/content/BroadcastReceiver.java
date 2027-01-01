package android.content;

public abstract class BroadcastReceiver {
    public static int pending;
    public PendingResult goAsync() { pending++; return new PendingResult(); }
    public static class PendingResult {
        public void finish() { pending--; }
    }
    public abstract void onReceive(Context context, Intent intent);
}
