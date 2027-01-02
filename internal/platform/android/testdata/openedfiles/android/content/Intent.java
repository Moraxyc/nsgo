package android.content;

import android.net.Uri;
import java.util.Locale;

public class Intent {
    public static final String ACTION_VIEW = "android.intent.action.VIEW";
    public static final int FLAG_ACTIVITY_LAUNCHED_FROM_HISTORY = 0x00100000;

    private final String action;
    private Uri data;
    private String type;
    private int flags;

    public Intent(String action) { this.action = action; }

    public Intent setDataAndType(Uri data, String type) {
        this.data = data;
        this.type = type;
        return this;
    }

    public Intent addFlags(int flags) {
        this.flags |= flags;
        return this;
    }

    public String getAction() { return action; }

    public Uri getData() { return data; }

    public String getType() { return type; }

    public int getFlags() { return flags; }

    public static String normalizeMimeType(String type) { return type == null ? null : type.trim().toLowerCase(Locale.ROOT); }
}
