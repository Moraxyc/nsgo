package dev.oneo.nsgo;

import android.app.AlarmManager;
import android.app.PendingIntent;
import android.appwidget.AppWidgetManager;
import android.appwidget.AppWidgetProvider;
import android.appwidget.AppWidgetProviderInfo;
import android.content.ComponentName;
import android.content.Context;
import android.content.Intent;
import android.content.SharedPreferences;
import android.content.pm.ActivityInfo;
import android.content.pm.PackageInfo;
import android.content.pm.PackageManager;
import android.content.res.Configuration;
import android.graphics.Bitmap;
import android.graphics.RectF;
import android.net.Uri;
import android.os.Build;
import android.os.Bundle;
import android.os.FileObserver;
import android.os.Handler;
import android.os.Looper;
import android.os.SystemClock;
import android.util.Log;
import android.util.TypedValue;
import android.widget.RemoteViews;

import org.json.JSONArray;
import org.json.JSONObject;

import java.io.File;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.StandardCopyOption;
import java.util.ArrayList;
import java.util.LinkedHashMap;
import java.util.Map;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;

/**
 * Package widget's persisted timelines as launcher RemoteViews, with no Go process needed to display or advance them.
 * An APK's per-kind receivers are this class through NsgoComponents; a library's are subclasses nsgo build -embed generates, as a host's own component factory would replace NsgoComponents.
 */
public class AppWidgets extends AppWidgetProvider {
    private static final String TAG = "nsgo";
    private static final String KIND = "dev.oneo.nsgo.widget.kind";
    private static final String FAMILIES = "dev.oneo.nsgo.widget.families";
    /** The kind's parameters, a JSON array of names and localized titles, which WidgetConfigure lets the user pick. */
    static final String PARAMETERS = "dev.oneo.nsgo.widget.parameters";
    /** What the user picked for each widget, by "config." and its ID, as JSON objects of option IDs by parameter. */
    private static final String CONFIGURATIONS = "nsgo_widgets";
    private static final String HOST_ACTIVITY = "dev.oneo.nsgo.widget.activity";
    /** The extra of the broadcast a press of a widget.Button sends LiveUpdateReceiver: the button's Action. */
    static final String EXTRA_ACTION = "dev.oneo.nsgo.widget.action";
    private static final String ADVANCE = "dev.oneo.nsgo.widget.ADVANCE";
    private static final ExecutorService worker = Executors.newSingleThreadExecutor();
    private static final Map<String, FileObserver> observers = new LinkedHashMap<>();
    private static final Handler main = new Handler(Looper.getMainLooper());
    private static final Map<ComponentName, Runnable> advances = new LinkedHashMap<>();

    /** Installs bounded process-wide file watches before Go starts, including a pre-Run Update. Contexts retained here are applications alone. */
    static void prepare(Context context, ProcessBuilder builder) {
        Context app = context.getApplicationContext();
        File root = new File(app.getFilesDir(), "NSGoWidgets");
        Map<String, ComponentName> kinds = providers(app);
        if (kinds.isEmpty()) return;
        if (!root.isDirectory() && !root.mkdirs()) return;
        ArrayList<String> ready = new ArrayList<>();
        synchronized (observers) {
            for (Map.Entry<String, ComponentName> item : kinds.entrySet()) {
                String kind = item.getKey();
                File dir = new File(root, kind);
                if (!dir.isDirectory() && !dir.mkdirs()) continue;
                ready.add(kind);
                if (observers.containsKey(kind)) continue;
                ComponentName component = item.getValue();
                FileObserver observer = new FileObserver(dir.getAbsolutePath(), FileObserver.MOVED_TO | FileObserver.CLOSE_WRITE) {
                    @Override public void onEvent(int event, String path) {
                        // package widget rewrites "configured" after a configuration's timeline, in a directory of its own, changes.
                        if ("timeline.json".equals(path) || "configured".equals(path)) worker.execute(() -> refresh(app, component));
                    }
                };
                observers.put(kind, observer);
                observer.startWatching();
            }
        }
        // Each kind with parameters, '=' and their names joined by ',', the kinds joined by ';', which package widget checks names against.
        ArrayList<String> parameters = new ArrayList<>();
        for (String kind : ready) {
            ArrayList<String> names = parameterNames(app, kinds.get(kind));
            if (!names.isEmpty()) parameters.add(kind + "=" + String.join(",", names));
        }
        builder.environment().put("NSGO_WIDGETS_DIR", root.getAbsolutePath());
        builder.environment().put("NSGO_WIDGET_KINDS", String.join(",", ready));
        builder.environment().put("NSGO_WIDGET_PARAMETERS", String.join(";", parameters));
        if (writePlacements(app)) builder.environment().put("NSGO_WIDGET_PLACEMENTS", placements(app).getAbsolutePath());
    }

    /** The list of placed widgets, which no kind's directory can be named as: kinds start with a letter or digit. */
    private static File placements(Context context) { return new File(new File(context.getFilesDir(), "NSGoWidgets"), ".placements.json"); }

    /** Lists the app's placed widgets, each its kind and what the user picked, for package widget's Placements: before Go starts and as the user adds, configures or removes one. False when the system does not say, which leaves no list rather than an old one. */
    private static synchronized boolean writePlacements(Context context) {
        File file = placements(context);
        try {
            JSONArray list = new JSONArray();
            AppWidgetManager manager = AppWidgetManager.getInstance(context);
            for (Map.Entry<String, ComponentName> item : providers(context).entrySet()) {
                for (int id : manager.getAppWidgetIds(item.getValue())) {
                    list.put(new JSONObject().put("kind", item.getKey()).put("configuration", configuration(context, id)));
                }
            }
            File next = new File(file.getPath() + ".tmp");
            Files.write(next.toPath(), list.toString().getBytes(StandardCharsets.UTF_8));
            Files.move(next.toPath(), file.toPath(), StandardCopyOption.ATOMIC_MOVE, StandardCopyOption.REPLACE_EXISTING);
            return true;
        } catch (Exception error) {
            Log.w(TAG, "widgets: list the placed widgets", error);
            file.delete();
            return false;
        }
    }

    /** The names of a kind's parameters, as its receiver's PARAMETERS lists them. */
    private static ArrayList<String> parameterNames(Context context, ComponentName component) {
        ArrayList<String> names = new ArrayList<>();
        try {
            ActivityInfo receiver = context.getPackageManager().getReceiverInfo(component, PackageManager.GET_META_DATA);
            JSONArray list = new JSONArray(receiver.metaData == null ? "[]" : receiver.metaData.getString(PARAMETERS, "[]"));
            for (int i = 0; i < list.length(); i++) names.add(list.getJSONObject(i).getString("name"));
        } catch (Exception error) { Log.w(TAG, "widgets: parameters of " + component.getClassName(), error); }
        return names;
    }

    private static Map<String, ComponentName> providers(Context context) {
        LinkedHashMap<String, ComponentName> out = new LinkedHashMap<>();
        try {
            PackageInfo info = context.getPackageManager().getPackageInfo(context.getPackageName(), PackageManager.GET_RECEIVERS | PackageManager.GET_META_DATA);
            if (info.receivers != null) for (ActivityInfo receiver : info.receivers) {
                String kind = receiver.metaData == null ? null : receiver.metaData.getString(KIND);
                if (receiver.name.startsWith(NsgoComponents.WIDGET_PREFIX) && validKind(kind)) out.put(kind, new ComponentName(context.getPackageName(), receiver.name));
            }
        } catch (PackageManager.NameNotFoundException impossible) { Log.w(TAG, "widgets: missing own package", impossible); }
        return out;
    }

    /** TestAgent's opt-in launcher acceptance uses the system's ordinary pin UI. */
    static boolean pin(Context context, String kind) {
        ComponentName component = providers(context).get(kind);
        if (component == null) throw new IllegalArgumentException("unknown widget kind " + kind);
        AppWidgetManager manager = AppWidgetManager.getInstance(context);
        return manager.isRequestPinAppWidgetSupported() && manager.requestPinAppWidget(component, null, null);
    }

    static JSONObject probe(Context context, String kind) throws Exception {
        ComponentName component = providers(context).get(kind);
        if (component == null) throw new IllegalArgumentException("unknown widget kind " + kind);
        JSONArray ids = new JSONArray();
        for (int id : AppWidgetManager.getInstance(context).getAppWidgetIds(component)) ids.put(id);
        JSONObject timeline = readTimeline(new File(new File(new File(context.getFilesDir(), "NSGoWidgets"), kind), "timeline.json"));
        return new JSONObject().put("component", component.flattenToString()).put("ids", ids).put("current", current(timeline, System.currentTimeMillis()));
    }

    static boolean validKind(String kind) { return kind != null && kind.matches("[A-Za-z0-9][A-Za-z0-9._-]{0,63}"); }

    static File kindDir(Context context, String kind) { return new File(new File(context.getFilesDir(), "NSGoWidgets"), kind); }

    /** What the user picked for a widget's parameters, empty before they pick. */
    static JSONObject configuration(Context context, int id) {
        try {
            return new JSONObject(context.getSharedPreferences(CONFIGURATIONS, Context.MODE_PRIVATE).getString("config." + id, "{}"));
        } catch (Exception corrupt) { return new JSONObject(); }
    }

    /** Keeps what the user picked for a widget and draws it with its configuration's timeline. */
    static void configure(Context context, int id, JSONObject configuration) {
        Context app = context.getApplicationContext();
        app.getSharedPreferences(CONFIGURATIONS, Context.MODE_PRIVATE).edit().putString("config." + id, configuration.toString()).commit();
        AppWidgetProviderInfo info = AppWidgetManager.getInstance(app).getAppWidgetInfo(id);
        worker.execute(() -> {
            writePlacements(app);
            if (info != null) refresh(app, info.provider);
        });
    }

    /** The directory of a configuration's timeline in its kind's, "" for none (WidgetConfigurations). */
    static String configurationDirectory(JSONObject configuration) {
        LinkedHashMap<String, String> values = new LinkedHashMap<>();
        for (java.util.Iterator<String> keys = configuration.keys(); keys.hasNext(); ) {
            String name = keys.next();
            values.put(name, configuration.optString(name, ""));
        }
        return WidgetConfigurations.directory(values);
    }

    @Override public void onReceive(Context context, Intent intent) {
        if (intent == null) return;
        ComponentName component = intent.getComponent();
        if (component == null || !component.getPackageName().equals(context.getPackageName())) return;
        String action = intent.getAction();
        if (!(ADVANCE.equals(action) || AppWidgetManager.ACTION_APPWIDGET_UPDATE.equals(action)
                || AppWidgetManager.ACTION_APPWIDGET_OPTIONS_CHANGED.equals(action)
                || AppWidgetManager.ACTION_APPWIDGET_ENABLED.equals(action) || AppWidgetManager.ACTION_APPWIDGET_DISABLED.equals(action)
                || AppWidgetManager.ACTION_APPWIDGET_DELETED.equals(action) || AppWidgetManager.ACTION_APPWIDGET_RESTORED.equals(action)
                || Intent.ACTION_BOOT_COMPLETED.equals(action) || Intent.ACTION_MY_PACKAGE_REPLACED.equals(action)
                || Intent.ACTION_TIME_CHANGED.equals(action) || Intent.ACTION_TIMEZONE_CHANGED.equals(action) || Intent.ACTION_LOCALE_CHANGED.equals(action))) return;
        Context app = context.getApplicationContext();
        Bundle extras = intent.getExtras();
        if (extras != null && AppWidgetManager.ACTION_APPWIDGET_DELETED.equals(action)) {
            int[] ids = extras.getIntArray(AppWidgetManager.EXTRA_APPWIDGET_IDS);
            SharedPreferences.Editor edit = app.getSharedPreferences(CONFIGURATIONS, Context.MODE_PRIVATE).edit();
            if (ids != null) for (int id : ids) edit.remove("config." + id);
            edit.apply();
        } else if (extras != null && AppWidgetManager.ACTION_APPWIDGET_RESTORED.equals(action)) {
            // Restored widgets take new IDs; their configurations follow them.
            int[] old = extras.getIntArray(AppWidgetManager.EXTRA_APPWIDGET_OLD_IDS), ids = extras.getIntArray(AppWidgetManager.EXTRA_APPWIDGET_IDS);
            SharedPreferences prefs = app.getSharedPreferences(CONFIGURATIONS, Context.MODE_PRIVATE);
            SharedPreferences.Editor edit = prefs.edit();
            for (Map.Entry<String, String> e : WidgetConfigurations.restored(prefs.getAll(), old, ids).entrySet()) {
                if (e.getValue() == null) edit.remove(e.getKey()); else edit.putString(e.getKey(), e.getValue());
            }
            edit.commit();
        }
        PendingResult result = goAsync();
        worker.execute(() -> {
            try {
                // An advance changes no widget, and a provider that runs before the app ever did has no directory to list in.
                if (!ADVANCE.equals(action) && placements(app).getParentFile().isDirectory()) writePlacements(app);
                refresh(app, component);
            } finally { result.finish(); }
        });
    }

    /** Reads a complete atomic timeline, renders all current instances, and keeps one future alarm per kind. */
    private static void refresh(Context context, ComponentName component) {
        try {
            ActivityInfo receiver = context.getPackageManager().getReceiverInfo(component, PackageManager.GET_META_DATA);
            String kind = receiver.metaData == null ? null : receiver.metaData.getString(KIND);
            if (!validKind(kind)) return;
            AppWidgetManager manager = AppWidgetManager.getInstance(context);
            int[] ids = manager.getAppWidgetIds(component);
            if (ids.length == 0) { schedule(context, component, 0); return; }
            File kindDir = kindDir(context, kind);
            JSONObject kindTimeline = readTimeline(new File(kindDir, "timeline.json"));
            long now = System.currentTimeMillis();
            long next = nextDate(kindTimeline, now);
            for (int id : ids) {
                AppWidgetProviderInfo info = manager.getAppWidgetInfo(id);
                if (info == null || !info.provider.equals(component)) continue;
                // A widget shows its configuration's timeline, else the kind's.
                File dir = kindDir;
                JSONObject timeline = kindTimeline;
                String sub = configurationDirectory(configuration(context, id));
                if (!sub.isEmpty()) {
                    JSONObject configured = readTimeline(new File(new File(kindDir, sub), "timeline.json"));
                    if (configured != null) {
                        dir = new File(kindDir, sub);
                        timeline = configured;
                        long after = nextDate(configured, now);
                        if (after > 0 && (next == 0 || after < next)) next = after;
                    }
                }
                JSONObject entry = current(timeline, now);
                Bundle options = manager.getAppWidgetOptions(id);
                boolean portrait = context.getResources().getConfiguration().orientation != Configuration.ORIENTATION_LANDSCAPE;
                int width = options.getInt(portrait ? AppWidgetManager.OPTION_APPWIDGET_MIN_WIDTH : AppWidgetManager.OPTION_APPWIDGET_MAX_WIDTH, 158);
                int height = options.getInt(portrait ? AppWidgetManager.OPTION_APPWIDGET_MAX_HEIGHT : AppWidgetManager.OPTION_APPWIDGET_MIN_HEIGHT, 158);
                width = Math.max(1, Math.min(width, 2048)); height = Math.max(1, Math.min(height, 2048));
                String families = receiver.metaData.getString(FAMILIES, "small,medium,large");
                String family = WidgetFamilies.family(families, width, height);
                JSONObject view = entry == null ? null : entry.optJSONObject("view");
                JSONObject overrides = entry == null ? null : entry.optJSONObject("families");
                if (overrides != null && overrides.optJSONObject(family) != null) view = overrides.optJSONObject(family);
                if (view == null) view = new JSONObject().put("t", "column").put("gap", 4).put("children", new JSONArray()
                        .put(new JSONObject().put("t", "text").put("text", receiver.loadLabel(context.getPackageManager())))
                        .put(new JSONObject().put("t", "text").put("text", context.getText(receiver.metaData.getInt("dev.oneo.nsgo.widget.description")))));
                JSONObject bg = entry == null ? null : entry.optJSONObject("bg");
                JSONObject familyBgs = entry == null ? null : entry.optJSONObject("familyBgs");
                if (familyBgs != null && familyBgs.optJSONObject(family) != null) bg = familyBgs.optJSONObject(family);
                WidgetRenderer.Result rendered = WidgetRenderer.render(context, dir, view, bg, width, height, now);
                RemoteViews remote = remote(context, id, entry, rendered, width, height);
                manager.updateAppWidget(id, remote);
                if (rendered.nextRefresh > now && (next == 0 || rendered.nextRefresh < next)) next = rendered.nextRefresh;
            }
            schedule(context, component, next);
        } catch (Exception error) { Log.w(TAG, "widgets: refresh " + component, error); }
    }

    static JSONObject readTimeline(File file) {
        try {
            if (file.length() > 8 * 1024 * 1024) return null;
            JSONObject timeline = new JSONObject(new String(Files.readAllBytes(file.toPath()), StandardCharsets.UTF_8));
            return timeline.optInt("v", 0) == 1 ? timeline : null;
        } catch (Exception missing) { return null; }
    }

    static JSONObject current(JSONObject timeline, long now) {
        JSONArray entries = timeline == null ? null : timeline.optJSONArray("entries");
        if (entries == null || entries.length() == 0) return null;
        JSONObject selected = entries.optJSONObject(0);
        double latest = -Double.MAX_VALUE;
        for (int i = 0; i < entries.length(); i++) {
            JSONObject entry = entries.optJSONObject(i);
            if (entry == null) continue;
            double date = entry.optDouble("date", Double.MAX_VALUE);
            if (date * 1000 <= now && date >= latest) { selected = entry; latest = date; }
        }
        return selected;
    }

    static long nextDate(JSONObject timeline, long now) {
        JSONArray entries = timeline == null ? null : timeline.optJSONArray("entries");
        long next = 0;
        if (entries != null) for (int i = 0; i < entries.length(); i++) {
            JSONObject entry = entries.optJSONObject(i);
            if (entry == null) continue;
            double date = entry.optDouble("date", 0) * 1000;
            if (Double.isFinite(date) && date > now && date < Long.MAX_VALUE && (next == 0 || date < next)) next = (long) Math.ceil(date);
        }
        return next;
    }

    private static void schedule(Context context, ComponentName component, long when) {
        Intent intent = new Intent(ADVANCE).setComponent(component);
        PendingIntent pending = PendingIntent.getBroadcast(context, 0, intent, PendingIntent.FLAG_UPDATE_CURRENT | PendingIntent.FLAG_IMMUTABLE);
        AlarmManager alarm = (AlarmManager) context.getSystemService(Context.ALARM_SERVICE);
        if (alarm == null) return;
        alarm.cancel(pending);
        synchronized (advances) {
            Runnable previous = advances.remove(component);
            if (previous != null) main.removeCallbacks(previous);
            if (when > 0) {
                Runnable advance = () -> worker.execute(() -> refresh(context.getApplicationContext(), component));
                advances.put(component, advance);
                main.postDelayed(advance, Math.max(1000, when - System.currentTimeMillis()));
            }
        }
        // Inexact alarms need no exact-alarm permission. The OS may defer a
        // background timeline transition for its power budget, as WidgetKit does.
        if (when > 0) alarm.set(AlarmManager.RTC, Math.max(when, System.currentTimeMillis() + 1000), pending);
    }

    /** What a press of a widget.Button sends. The action is in the data too, as intents that differ by extras alone share one PendingIntent; the same action in two widgets is the same press. */
    private static PendingIntent press(Context context, String action) {
        Intent intent = new Intent(context, LiveUpdateReceiver.class).putExtra(EXTRA_ACTION, action)
                .setData(new Uri.Builder().scheme("nsgo-widget-action").authority("press").appendPath(action).build())
                .addFlags(Intent.FLAG_RECEIVER_FOREGROUND);
        return PendingIntent.getBroadcast(context, 0, intent, PendingIntent.FLAG_UPDATE_CURRENT | PendingIntent.FLAG_IMMUTABLE);
    }

    private static PendingIntent open(Context context, int widgetID, String url, int index) {
        Intent launch = new Intent(context, NsgoActivity.class);
        // Intent.resolveActivity returns an explicit component unchecked; PackageManager.resolveActivity checks that it is declared.
        if (context.getPackageManager().resolveActivity(launch, 0) == null) {
            // An embedded host declares no NsgoActivity: the activity it names, or else its launcher activity, hands the link to its NsgoView.
            Intent host = hostActivity(context);
            if (host != null) launch = host;
        }
        launch.setAction(Intent.ACTION_VIEW)
                .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK | Intent.FLAG_ACTIVITY_CLEAR_TOP | Intent.FLAG_ACTIVITY_SINGLE_TOP);
        if (url != null && !url.isEmpty()) launch.setData(Uri.parse(url));
        // Intent identity includes data; request codes distinguish equal links in
        // different widgets. No mutable extras are supplied by the launcher.
        return PendingIntent.getActivity(context, widgetID * 257 + index, launch, PendingIntent.FLAG_UPDATE_CURRENT | PendingIntent.FLAG_IMMUTABLE);
    }

    /** The activity of an embedded host that opens widget links: the application's dev.oneo.nsgo.widget.activity meta-data, a fully qualified class name, or else the launcher activity. Null, with a warning, when neither resolves. */
    private static Intent hostActivity(Context context) {
        PackageManager pm = context.getPackageManager();
        try {
            Bundle meta = pm.getApplicationInfo(context.getPackageName(), PackageManager.GET_META_DATA).metaData;
            String name = meta == null ? null : meta.getString(HOST_ACTIVITY);
            if (name != null && !name.isEmpty()) {
                Intent named = new Intent().setClassName(context.getPackageName(), name);
                if (pm.resolveActivity(named, 0) != null) return named;
                Log.w(TAG, "widgets: " + HOST_ACTIVITY + " names " + name + ", which is no activity of the app; using the launcher activity");
            }
        } catch (PackageManager.NameNotFoundException e) {
            // The app's own package is always installed.
        }
        Intent launcher = pm.getLaunchIntentForPackage(context.getPackageName());
        if (launcher != null) return new Intent().setComponent(launcher.getComponent());
        Log.w(TAG, "widgets: the app has no launcher activity and names none in " + HOST_ACTIVITY + ", so taps on its widgets open nothing");
        return null;
    }

    private static RemoteViews remote(Context context, int id, JSONObject entry, WidgetRenderer.Result rendered, int width, int height) {
        int layout = context.getResources().getIdentifier("nsgo_widget", "layout", context.getPackageName());
        RemoteViews remote = new RemoteViews(context.getPackageName(), layout);
        remote.removeAllViews(android.R.id.empty);
        remote.setImageViewBitmap(android.R.id.icon, rendered.bitmap);
        remote.setContentDescription(android.R.id.icon, rendered.description);
        String url = entry == null ? "" : entry.optString("url", "");
        remote.setOnClickPendingIntent(android.R.id.content, open(context, id, url, 0));
        float density = context.getResources().getDisplayMetrics().density;
        int index = 1, overlays = 0;
        for (WidgetRenderer.Link link : rendered.links) {
            RemoteViews overlay = new RemoteViews(context.getPackageName(), layout);
            RectF r = link.bounds;
            overlay.setViewPadding(android.R.id.content, Math.round(r.left * density), Math.round(r.top * density),
                    Math.max(0, Math.round((width - r.right) * density)), Math.max(0, Math.round((height - r.bottom) * density)));
            overlay.setContentDescription(android.R.id.icon, link.label);
            overlay.setOnClickPendingIntent(android.R.id.icon, link.action.isEmpty() ? open(context, id, link.url, index++) : press(context, link.action));
            add(remote, overlay, ++overlays);
        }
        for (WidgetRenderer.Timer timer : rendered.timers) {
            // The launcher keeps a timer of the same font and inflates one of another, as their layouts differ, and every update sets the rest below, so none shows an earlier style.
            int timerLayout = context.getResources().getIdentifier(timer.layout, "layout", context.getPackageName());
            RemoteViews overlay = new RemoteViews(context.getPackageName(), timerLayout);
            RectF r = timer.bounds;
            overlay.setViewPadding(android.R.id.content, Math.round(r.left * density), Math.round(r.top * density),
                    Math.max(0, Math.round((width - r.right) * density)), 0);
            overlay.setTextViewTextSize(android.R.id.text1, TypedValue.COMPLEX_UNIT_PX, timer.size * density);
            overlay.setTextColor(android.R.id.text1, timer.color);
            overlay.setString(android.R.id.text1, "setFontFeatureSettings", timer.features == null ? "" : timer.features);
            // The container places the text: before Android 12 a launcher rejects the whole widget for a TextView's setGravity.
            overlay.setInt(android.R.id.content, "setGravity", timer.gravity);
            long base = SystemClock.elapsedRealtime() + timer.date - System.currentTimeMillis();
            overlay.setChronometer(android.R.id.text1, base, null, true);
            overlay.setChronometerCountDown(android.R.id.text1, timer.date > System.currentTimeMillis());
            add(remote, overlay, ++overlays);
        }
        return remote;
    }

    /**
     * Adds an overlay the launcher keeps, with its bounds, when an update has one at the same place. A new one has none until the launcher's next layout: a tap before it, such as a quick second press of a button whose handler updates the widget, falls through to the background and opens the app, as it still may before Android 12.
     */
    private static void add(RemoteViews remote, RemoteViews overlay, int id) {
        if (Build.VERSION.SDK_INT >= 31) remote.addStableView(android.R.id.empty, overlay, id);
        else remote.addView(android.R.id.empty, overlay);
    }
}
