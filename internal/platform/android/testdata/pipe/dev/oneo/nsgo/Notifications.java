package dev.oneo.nsgo;

import android.app.Activity;
import android.content.Context;

/** Notifications that show once the permission, which a check grants, is there. */
final class Notifications {
    static final String PERMISSION = "notifications";
    static final int PERMISSION_REQUEST = 4;
    static volatile boolean granted, asked;
    static volatile int badge;
    static volatile String closed;

    static int permission(Context context) {
        if (granted) return Protocol.NOTIFICATIONS_GRANTED;
        return asked ? Protocol.NOTIFICATIONS_DENIED : Protocol.NOTIFICATIONS_NOT_ASKED;
    }
    static boolean needsPrompt(Context context) { return !granted && !asked; }
    static void markAsked(Context context) { asked = true; }
    static boolean showNow(Context context, Activity activity, String id, String title, String body, boolean silent, String actions, String sound, byte[] icon, byte[] image) {
        return granted;
    }
    static boolean schedule(Context context, String id, String title, String body, boolean silent, String actions, String sound, long at, int repeat, byte[] icon, byte[] image) {
        return granted;
    }
    static void close(Context context, String id) { closed = id; }
}
