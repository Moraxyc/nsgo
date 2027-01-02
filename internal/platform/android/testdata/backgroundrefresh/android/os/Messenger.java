package android.os;

/** What GMS answers a registration through: the check sends to it as GMS would. */
public final class Messenger implements Parcelable {
    private final Handler target;
    public Messenger(Handler target) { this.target = target; }
    public static final java.util.List<Message> requests = new java.util.ArrayList<>();
    public Messenger(IBinder binder) { target = null; }
    public void send(Message message) {
        if (target == null) requests.add(message);
        else target.dispatchMessage(message);
    }
}
