package dev.oneo.nsgo;

import android.app.ActivityManager;
import android.app.usage.UsageStatsManager;
import android.content.Context;
import android.content.Intent;
import android.content.pm.PackageManager;
import android.os.Build;
import android.os.PowerManager;
import android.provider.Settings;
import java.nio.charset.StandardCharsets;
import org.json.JSONObject;

/** Verifies BackgroundSettings status queries, battery exemption prompts, OEM auto-start fallbacks, and distributor app settings. */
public final class BackgroundSettingsCheck {
    private static final Context context = new Context();

    public static void main(String[] args) throws Exception {
        statusCheck();
        batteryCheck();
        oemAutoStartCheck();
        distributorAppCheck();
        System.out.println("ok");
    }

    private static void statusCheck() throws Exception {
        PowerManager.ignoring.clear();
        PowerManager.ignoring.add("io.heckel.ntfy");
        ActivityManager.backgroundRestricted = true;
        UsageStatsManager.standbyBucket = 40;

        NsgoEngine owner = new NsgoEngine(context);
        command(owner, "{\"op\":\"background_status\",\"seq\":1}");
        JSONObject selfAns = new JSONObject(owner.written.get(0));
        expect(selfAns.optLong("seq") == 1 && selfAns.optString("status").contains("\"ignoring_battery_optimizations\":false")
                && selfAns.optString("status").contains("\"background_restricted\":true")
                && selfAns.optString("status").contains("\"standby_bucket\":40"), "self status: " + selfAns);

        command(owner, "{\"op\":\"background_status\",\"seq\":2,\"package_id\":\"io.heckel.ntfy\"}");
        JSONObject ntfyAns = new JSONObject(owner.written.get(1));
        expect(ntfyAns.optLong("seq") == 2 && ntfyAns.optString("status").contains("\"ignoring_battery_optimizations\":true")
                && ntfyAns.optString("status").contains("\"background_restricted\":false")
                && ntfyAns.optString("status").contains("\"standby_bucket\":0"), "ntfy status: " + ntfyAns);
    }

    private static void batteryCheck() throws Exception {
        Context.startedActivities.clear();
        PowerManager.ignoring.clear();
        PackageManager.resolveAll = true;
        PackageManager.requestedPermissions = new String[] {"android.permission.REQUEST_IGNORE_BATTERY_OPTIMIZATIONS"};

        NsgoEngine owner = new NsgoEngine(context);
        command(owner, "{\"op\":\"open_background_settings\",\"seq\":3,\"target\":\"battery\"}");
        JSONObject ans = new JSONObject(owner.written.get(0));
        expect(ans.optBoolean("opened"), "battery prompt did not open: " + ans);
        Intent opened = Context.startedActivities.get(Context.startedActivities.size() - 1);
        expect(Settings.ACTION_REQUEST_IGNORE_BATTERY_OPTIMIZATIONS.equals(opened.getAction())
                && "package:dev.oneo.nsgo.test".equals(String.valueOf(opened.getData())), "battery prompt intent: " + opened.getAction() + " " + opened.getData());

        // Without permission, falls back to ACTION_IGNORE_BATTERY_OPTIMIZATION_SETTINGS.
        PackageManager.requestedPermissions = new String[0];
        command(owner, "{\"op\":\"open_background_settings\",\"seq\":4,\"target\":\"battery\"}");
        opened = Context.startedActivities.get(Context.startedActivities.size() - 1);
        expect(Settings.ACTION_IGNORE_BATTERY_OPTIMIZATION_SETTINGS.equals(opened.getAction()), "battery fallback intent: " + opened.getAction());
    }

    private static void oemAutoStartCheck() throws Exception {
        Context.startedActivities.clear();
        Context.failStart.clear();
        PackageManager.resolveAll = false;
        PackageManager.resolvable.clear();
        Build.MANUFACTURER = "OnePlus";
        Build.BRAND = "OnePlus";
        // First ColorOS candidate throws SecurityException; second succeeds.
        String first = "com.oplus.battery/com.oplus.powermanager.fuelgaue.PowerUsageModelActivity";
        String second = "com.coloros.safecenter/com.coloros.safecenter.startupapp.StartupAppListActivity";
        PackageManager.resolvable.add(first);
        PackageManager.resolvable.add(second);
        Context.failStart.add(first);

        NsgoEngine owner = new NsgoEngine(context);
        command(owner, "{\"op\":\"open_background_settings\",\"seq\":5,\"target\":\"autostart\"}");
        JSONObject ans = new JSONObject(owner.written.get(0));
        expect(ans.optBoolean("opened"), "ColorOS autostart did not open: " + ans);
        Intent opened = Context.startedActivities.get(Context.startedActivities.size() - 1);
        expect(second.equals(String.valueOf(opened.getComponent())), "ColorOS component: " + opened.getComponent());

        // When no OEM activity resolves, falls back to app details.
        PackageManager.resolvable.clear();
        PackageManager.resolvable.add(Settings.ACTION_APPLICATION_DETAILS_SETTINGS);
        Build.MANUFACTURER = "UnknownVendor";
        Build.BRAND = "Unknown";
        command(owner, "{\"op\":\"open_background_settings\",\"seq\":6,\"target\":\"autostart\"}");
        opened = Context.startedActivities.get(Context.startedActivities.size() - 1);
        expect(Settings.ACTION_APPLICATION_DETAILS_SETTINGS.equals(opened.getAction())
                && "package:dev.oneo.nsgo.test".equals(String.valueOf(opened.getData())), "autostart fallback: " + opened.getAction() + " " + opened.getData());
    }

    private static void distributorAppCheck() throws Exception {
        Context.startedActivities.clear();
        PackageManager.resolveAll = true;
        NsgoEngine owner = new NsgoEngine(context);
        command(owner, "{\"op\":\"open_background_settings\",\"seq\":7,\"target\":\"app\",\"package_id\":\"io.heckel.ntfy\"}");
        JSONObject ans = new JSONObject(owner.written.get(0));
        expect(ans.optBoolean("opened"), "distributor app settings did not open");
        Intent opened = Context.startedActivities.get(Context.startedActivities.size() - 1);
        expect(Settings.ACTION_APPLICATION_DETAILS_SETTINGS.equals(opened.getAction())
                && "package:io.heckel.ntfy".equals(String.valueOf(opened.getData())), "distributor intent: " + opened.getAction() + " " + opened.getData());
    }

    private static void command(NsgoEngine owner, String json) {
        BackgroundRefreshService.message(context, owner, json.getBytes(StandardCharsets.UTF_8));
    }

    private static void expect(boolean ok, String what) {
        if (!ok) throw new AssertionError(what);
    }
}
