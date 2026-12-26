package dev.oneo.nsgo;

import android.app.Activity;
import android.app.ActivityManager;
import android.app.usage.UsageStatsManager;
import android.content.ComponentName;
import android.content.Context;
import android.content.Intent;
import android.content.pm.PackageInfo;
import android.content.pm.PackageManager;
import android.net.Uri;
import android.os.Build;
import android.os.PowerManager;
import android.provider.Settings;
import android.util.Log;
import java.util.ArrayList;
import java.util.List;
import java.util.Locale;
import org.json.JSONException;
import org.json.JSONObject;

/**
 * Inspects Android battery optimization and background restriction state, and
 * opens battery, OEM auto-start / associated-launch, or app-details settings
 * pages with safe fallbacks.
 */
final class BackgroundSettings {
    private static final String TAG = "nsgo";
    private static final String PERM_REQUEST_IGNORE_BATTERY = "android.permission.REQUEST_IGNORE_BATTERY_OPTIMIZATIONS";

    private BackgroundSettings() {}

    /** Candidate specification for unit testing without Android framework intents. */
    static final class Candidate {
        final String action;
        final String dataPackage;
        final String componentPkg;
        final String componentCls;

        private Candidate(String action, String dataPackage, String componentPkg, String componentCls) {
            this.action = action;
            this.dataPackage = dataPackage;
            this.componentPkg = componentPkg;
            this.componentCls = componentCls;
        }

        static Candidate action(String action, String dataPackage) {
            return new Candidate(action, dataPackage, null, null);
        }

        static Candidate component(String pkg, String cls) {
            return new Candidate(null, null, pkg, cls);
        }
    }

    /** Reads battery optimization and background restriction status for packageID (or self when empty). */
    static JSONObject status(Context context, String packageID) throws JSONException {
        String self = context.getPackageName();
        String pkg = (packageID == null || packageID.isEmpty()) ? self : packageID;
        boolean isSelf = pkg.equals(self);

        boolean ignoring = false;
        PowerManager pm = context.getSystemService(PowerManager.class);
        if (pm != null) {
            try {
                ignoring = pm.isIgnoringBatteryOptimizations(pkg);
            } catch (RuntimeException e) {
                Log.w(TAG, "cannot check battery optimizations for " + pkg, e);
            }
        }

        boolean restricted = false;
        int bucket = 0;
        if (isSelf && Build.VERSION.SDK_INT >= 28) {
            ActivityManager am = context.getSystemService(ActivityManager.class);
            if (am != null) {
                try {
                    restricted = am.isBackgroundRestricted();
                } catch (RuntimeException e) {
                    Log.w(TAG, "cannot check background restriction", e);
                }
            }
            UsageStatsManager usm = context.getSystemService(UsageStatsManager.class);
            if (usm != null) {
                try {
                    bucket = usm.getAppStandbyBucket();
                } catch (RuntimeException e) {
                    Log.w(TAG, "cannot check standby bucket", e);
                }
            }
        }

        return new JSONObject()
                .put("ignoring_battery_optimizations", ignoring)
                .put("background_restricted", restricted)
                .put("standby_bucket", bucket);
    }

    /** Opens the requested settings page with safe fallbacks; returns whether an activity started. */
    static boolean openSettings(Context context, NsgoEngine owner, String target, String packageID) {
        String self = context.getPackageName();
        String pkg = (packageID == null || packageID.isEmpty()) ? self : packageID;
        boolean hasPerm = hasManifestPermission(context, PERM_REQUEST_IGNORE_BATTERY);
        boolean ignoring = false;
        PowerManager pm = context.getSystemService(PowerManager.class);
        if (pm != null) {
            try {
                ignoring = pm.isIgnoringBatteryOptimizations(pkg);
            } catch (RuntimeException ignored) {}
        }

        List<Candidate> list = candidates(target, pkg, self, Build.MANUFACTURER, Build.BRAND, hasPerm, ignoring);
        Activity activity = owner != null ? owner.currentActivityFor(0) : null;
        Context launcher = activity != null ? activity : context;
        PackageManager packages = context.getPackageManager();

        for (Candidate c : list) {
            Intent intent = toIntent(c);
            if (activity == null) intent.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK);
            try {
                if (packages.resolveActivity(intent, 0) == null) continue;
                launcher.startActivity(intent);
                return true;
            } catch (RuntimeException e) {
                Log.d(TAG, "background settings candidate failed: " + c.action + "/" + c.componentPkg + ": " + e.getMessage());
            }
        }
        return false;
    }

    /** Builds the ordered list of settings candidates for target and device vendor. */
    static List<Candidate> candidates(
            String target,
            String pkg,
            String selfPkg,
            String manufacturer,
            String brand,
            boolean hasRequestIgnorePerm,
            boolean ignoringBattery) {
        List<Candidate> out = new ArrayList<>();
        if ("battery".equals(target)) {
            if (pkg.equals(selfPkg) && hasRequestIgnorePerm && !ignoringBattery) {
                out.add(Candidate.action(Settings.ACTION_REQUEST_IGNORE_BATTERY_OPTIMIZATIONS, pkg));
            }
            out.add(Candidate.action(Settings.ACTION_IGNORE_BATTERY_OPTIMIZATION_SETTINGS, null));
            out.add(Candidate.action(Settings.ACTION_APPLICATION_DETAILS_SETTINGS, pkg));
            return out;
        }
        if ("autostart".equals(target)) {
            addVendorAutoStart(out, manufacturer, brand);
            out.add(Candidate.action(Settings.ACTION_APPLICATION_DETAILS_SETTINGS, pkg));
            return out;
        }
        out.add(Candidate.action(Settings.ACTION_APPLICATION_DETAILS_SETTINGS, pkg));
        return out;
    }

    private static void addVendorAutoStart(List<Candidate> out, String manufacturer, String brand) {
        String m = ((manufacturer == null ? "" : manufacturer) + " " + (brand == null ? "" : brand)).toLowerCase(Locale.ROOT);
        if (m.contains("oppo") || m.contains("oneplus") || m.contains("realme") || m.contains("oplus")) {
            out.add(Candidate.component("com.oplus.battery", "com.oplus.powermanager.fuelgaue.PowerUsageModelActivity"));
            out.add(Candidate.component("com.coloros.safecenter", "com.coloros.safecenter.startupapp.StartupAppListActivity"));
            out.add(Candidate.component("com.coloros.safecenter", "com.coloros.safecenter.permission.startup.StartupAppListActivity"));
            out.add(Candidate.component("com.oppo.safe", "com.oppo.safe.permission.startup.StartupAppListActivity"));
            out.add(Candidate.component("com.coloros.oppoguardelf", "com.coloros.powermanager.fuelgaue.PowerUsageModelActivity"));
            out.add(Candidate.component("com.oplus.safecenter", "com.oplus.safecenter.startupapp.StartupAppListActivity"));
        } else if (m.contains("xiaomi") || m.contains("redmi") || m.contains("poco")) {
            out.add(Candidate.component("com.miui.securitycenter", "com.miui.permcenter.autostart.AutoStartManagementActivity"));
            out.add(Candidate.component("com.miui.powerkeeper", "com.miui.powerkeeper.ui.HiddenAppsConfigActivity"));
        } else if (m.contains("honor")) {
            out.add(Candidate.component("com.hihonor.systemmanager", "com.hihonor.systemmanager.startupmgr.ui.StartupNormalAppListActivity"));
            out.add(Candidate.component("com.huawei.systemmanager", "com.huawei.systemmanager.startupmgr.ui.StartupNormalAppListActivity"));
        } else if (m.contains("huawei")) {
            out.add(Candidate.component("com.huawei.systemmanager", "com.huawei.systemmanager.startupmgr.ui.StartupNormalAppListActivity"));
            out.add(Candidate.component("com.huawei.systemmanager", "com.huawei.systemmanager.optimize.process.ProtectActivity"));
        } else if (m.contains("vivo") || m.contains("iqoo")) {
            out.add(Candidate.component("com.vivo.permissionmanager", "com.vivo.permissionmanager.activity.BgStartUpManagerActivity"));
            out.add(Candidate.component("com.iqoo.secure", "com.iqoo.secure.ui.phoneoptimize.BgStartUpManagerActivity"));
            out.add(Candidate.component("com.iqoo.secure", "com.iqoo.secure.ui.phoneoptimize.AddWhiteListActivity"));
        } else if (m.contains("samsung")) {
            out.add(Candidate.component("com.samsung.android.lool", "com.samsung.android.sm.battery.ui.BatteryActivity"));
            out.add(Candidate.component("com.samsung.android.lool", "com.samsung.android.sm.ui.battery.BatteryActivity"));
            out.add(Candidate.component("com.samsung.android.sm", "com.samsung.android.sm.ui.battery.BatteryActivity"));
        }
    }

    private static Intent toIntent(Candidate c) {
        if (c.componentPkg != null) {
            return new Intent().setComponent(new ComponentName(c.componentPkg, c.componentCls));
        }
        if (c.dataPackage != null) {
            return new Intent(c.action, Uri.fromParts("package", c.dataPackage, null));
        }
        return new Intent(c.action);
    }

    private static boolean hasManifestPermission(Context context, String permission) {
        try {
            PackageInfo info = context.getPackageManager().getPackageInfo(
                    context.getPackageName(), PackageManager.GET_PERMISSIONS);
            if (info == null || info.requestedPermissions == null) return false;
            for (String p : info.requestedPermissions) {
                if (permission.equals(p)) return true;
            }
        } catch (PackageManager.NameNotFoundException | RuntimeException ignored) {}
        return false;
    }
}
