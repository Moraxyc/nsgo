package android.os;

public final class Message {
    public int what, arg1;
    public Messenger replyTo;
    private final Bundle data = new Bundle();
    public Bundle getData() { return data; }
    public static Message obtain() { return new Message(); }
}
