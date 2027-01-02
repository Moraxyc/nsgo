package android.provider;

import android.FakeSystem;
import android.content.Context;

public class Settings {
    public static final String ACTION_MANAGE_OVERLAY_PERMISSION = "android.settings.action.MANAGE_OVERLAY_PERMISSION";
    public static boolean canDrawOverlays(Context context) { return FakeSystem.granted; }
}
