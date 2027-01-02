package android.content;

import android.net.Uri;
import android.os.Bundle;

public class Intent {
    public static final String ACTION_MAIN = "main", ACTION_VIEW = "view", ACTION_SEND = "send", ACTION_SEND_MULTIPLE = "send-multiple";
    public static final String CATEGORY_BROWSABLE = "browsable";
    public static final int FLAG_ACTIVITY_NEW_TASK = 0x10000000;
    public Class<?> type;
    public int flags;
    private String action;
    private Uri data;

    public Intent(String action) { this.action = action; }
    public Intent(String action, Uri data) { this.action = action; this.data = data; }
    public Intent(Context context, Class<?> type) { this.type = type; }
    public Intent addFlags(int flags) { this.flags |= flags; return this; }
    public Intent addCategory(String category) { return this; }
    public Intent setType(String type) { return this; }
    public Intent setPackage(String name) { return this; }
    public String getAction() { return action; }
    public Uri getData() { return data; }
    public String getType() { return null; }
    public Bundle getExtras() { return null; }
    public String getStringExtra(String name) { return null; }
    public boolean getBooleanExtra(String name, boolean missing) { return missing; }
    public static String normalizeMimeType(String type) { return type; }
}
