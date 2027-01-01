package android.app;

import android.content.Context;
import android.content.Intent;
import android.os.Parcelable;

public class PendingIntent implements Parcelable {
    public static final int FLAG_IMMUTABLE = 1 << 26;
    public static PendingIntent getBroadcast(Context context, int code, Intent intent, int flags) { return new PendingIntent(); }
}
