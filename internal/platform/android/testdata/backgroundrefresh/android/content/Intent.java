package android.content;

public class Intent {
    public static final int FLAG_ACTIVITY_NEW_TASK = 0x10000000;
    private final String action;
    private android.net.Uri data;
    private ComponentName component;
    private int flags;
    public Intent() { this(null); }
    public Intent(String action) { this.action = action; }
    public Intent(String action, android.net.Uri uri) { this.action = action; this.data = uri; }
    public String getAction() { return action; }
    public android.net.Uri getData() { return data; }
    public Intent setComponent(ComponentName c) { this.component = c; return this; }
    public ComponentName getComponent() { return component; }
    public Intent addFlags(int f) { this.flags |= f; return this; }
    public int getFlags() { return flags; }
}
