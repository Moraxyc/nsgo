package dev.oneo.nsgo;

import android.app.Activity;
import android.content.Context;

final class Notifications {
    static final java.util.List<String> closed = new java.util.ArrayList<>();
    static void close(Context context, String id) { closed.add(id); }
    static boolean showNow(Context context, Activity activity, String id, String title, String body, boolean silent, String actions, String sound) { return true; }
    static boolean showNow(Context context, Activity activity, String id, String title, String body, boolean silent, String actions, String sound, byte[] icon, byte[] image) { return true; }
    static boolean schedule(Context context, String id, String title, String body, boolean silent, String actions, String sound, long at, int repeat) { return true; }
    static boolean schedule(Context context, String id, String title, String body, boolean silent, String actions, String sound, long at, int repeat, byte[] icon, byte[] image) { return true; }
}
