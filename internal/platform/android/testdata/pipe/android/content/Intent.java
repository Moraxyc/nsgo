package android.content;

import android.net.Uri;

public class Intent {
    public static final String ACTION_TIMEZONE_CHANGED = "android.intent.action.TIMEZONE_CHANGED";
    public static final String EXTRA_TIMEZONE = "time-zone";
    public final String action;
    public final Uri data;

    public Intent() {
        this(null, null);
    }

    public Intent(String action, Uri data) {
        this.action = action;
        this.data = data;
    }

    public String getStringExtra(String name) { return null; }
}
