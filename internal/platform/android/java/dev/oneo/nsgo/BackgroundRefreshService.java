package dev.oneo.nsgo;

import android.app.job.JobInfo;
import android.app.job.JobParameters;
import android.app.job.JobScheduler;
import android.app.job.JobService;
import android.content.ComponentName;
import android.content.Context;
import android.content.pm.PackageManager;
import android.content.pm.ServiceInfo;
import android.os.Build;
import android.os.Bundle;
import android.os.Handler;
import android.os.Looper;
import android.util.Log;
import java.io.IOException;
import java.nio.charset.StandardCharsets;
import java.util.ArrayList;
import java.util.Collections;
import java.util.HashMap;
import java.util.Iterator;
import java.util.List;
import org.json.JSONException;
import org.json.JSONObject;

/**
 * Runs core's background refresh (core.OnBackgroundRefresh) as a periodic JobScheduler job that waits for a network, the platform's own scheduler, as the prebuilt runtime has no WorkManager.
 *
 * Only apps whose manifest declares this service use it: nsgo.yaml's background.refresh declares it with BIND_JOB_SERVICE and RECEIVE_BOOT_COMPLETED, which keeps the schedule across restarts of the device. A run goes to the app's running engine, a view's or an embedding host's, or, with none, to an engine this service starts without a view, whose process it ends once the run does. A view that starts meanwhile takes that engine over (adopt), or ends it before it starts its own process (endHeadless), so that two processes of the app never write its data at once. The Go process asks for the schedule, shows notifications and ends each run through EXT_BACKGROUND_REFRESH, and hears of runs and the answers to its schedules and notifications through BACKGROUND_REFRESH, both JSON (background.go).
 */
public final class BackgroundRefreshService extends JobService {
    private static final String TAG = "nsgo";
    /** The job's ID. On Android 14 and later it is in NAMESPACE, clear of an embedding host's jobs; before it, it is in the app's own namespace, where a host must not use it. */
    static final int JOB_ID = 0x6e736772;
    /** The job ID for one-shot constrained background processing tasks (core.OnBackgroundProcessing). */
    static final int PROCESSING_JOB_ID = 0x6e736770;
    /** Service meta-data keys declared by nsgo build for background.refresh and background.processing. */
    static final String META_REFRESH = "dev.oneo.nsgo.background.refresh";
    static final String META_PROCESSING = "dev.oneo.nsgo.background.processing";
    /** The JobScheduler namespace of the job on Android 14 and later. */
    static final String NAMESPACE = "dev.oneo.nsgo";
    /** How long a process this service started may take to end its run after the system stops the job, before the service ends the process. */
    static long stopGraceMs = 10_000;

    private static final Handler main = new Handler(Looper.getMainLooper());

    // Guarded by BackgroundRefreshService.class.
    private static long nextRun;
    private static final HashMap<Long, Run> runs = new HashMap<>();
    /** The engine this service started without a view, until it ends or a view takes it over; null for none. */
    private static NsgoEngine headless;
    /** Set once headless's last run ended, while its end waits on the main thread: no view takes it over then. */
    private static boolean headlessEnding;

    /** One run the system started: the job it belongs to and the engine running it. */
    private static final class Run {
        final long id;
        final JobService service;
        final JobParameters params;
        final NsgoEngine engine;
        /** Set once the system stopped the job, after which it takes no jobFinished. Main-thread owned. */
        boolean stopped;

        Run(long id, JobService service, JobParameters params, NsgoEngine engine) {
            this.id = id;
            this.service = service;
            this.params = params;
            this.engine = engine;
        }
    }

    private static ServiceInfo serviceInfo(Context context) {
        try {
            return context.getPackageManager().getServiceInfo(
                    new ComponentName(context, BackgroundRefreshService.class),
                    PackageManager.GET_META_DATA);
        } catch (PackageManager.NameNotFoundException e) {
            return null;
        }
    }

    private static boolean metaEnabled(Bundle meta, String key) {
        if (meta == null) return false;
        Object value = meta.get(key);
        if (value instanceof Boolean) return (Boolean) value;
        if (value instanceof String) return "true".equalsIgnoreCase((String) value);
        return false;
    }

    /** Reports whether the app's manifest declares BackgroundRefreshService for periodic refreshes. */
    static boolean declared(Context context) {
        ServiceInfo info = serviceInfo(context);
        if (info == null) return false;
        Bundle meta = info.metaData;
        if (meta == null || (!meta.containsKey(META_REFRESH) && !meta.containsKey(META_PROCESSING))) {
            return true;
        }
        return metaEnabled(meta, META_REFRESH);
    }

    /** Reports whether the app's manifest declares BackgroundRefreshService for constrained processing tasks. */
    static boolean declaredProcessing(Context context) {
        ServiceInfo info = serviceInfo(context);
        if (info == null || info.metaData == null) return false;
        return metaEnabled(info.metaData, META_PROCESSING);
    }

    /** Tells the app's process which background schedulers the manifest declares. */
    static void prepare(Context context, ProcessBuilder builder) {
        if (declared(context)) builder.environment().put("NSGO_BACKGROUND_REFRESH", "1");
        if (declaredProcessing(context)) builder.environment().put("NSGO_BACKGROUND_PROCESSING", "1");
    }

    @Override
    public boolean onStartJob(JobParameters params) {
        NsgoEngine engine;
        Run run;
        synchronized (NsgoEngine.startLock) {
            engine = NsgoEngine.running();
            boolean started = false;
            if (engine == null) {
                engine = new NsgoEngine(getApplicationContext());
                engine.setProcessHandler(NsgoView.createProcessHandler(engine));
                try {
                    engine.startExclusive(NsgoView.processBuilder(this, Collections.emptyList(), null));
                } catch (IOException | RuntimeException e) {
                    Log.w(TAG, "cannot start the app for a background refresh", e);
                    engine.destroy();
                    return false;
                }
                engine.serveWithoutSurface();
                started = true;
            }
            synchronized (BackgroundRefreshService.class) {
                if (started) headless = engine;
                // A run keeps an engine whose last run just ended.
                if (engine == headless) headlessEnding = false;
                run = new Run(++nextRun, this, params, engine);
                runs.put(run.id, run);
            }
        }
        String kind = params != null && params.getJobId() == PROCESSING_JOB_ID ? "processing" : "refresh";
        if (!engine.write(Protocol.BACKGROUND_REFRESH, report(new JSONObjectBuilder().put("op", "run").put("run", run.id).put("kind", kind)))) {
            boolean end;
            synchronized (BackgroundRefreshService.class) {
                runs.remove(run.id);
                end = lastHeadlessRunLocked(engine);
            }
            if (end) endHeadless(engine);
            return false;
        }
        return true;
    }

    @Override
    public boolean onStopJob(JobParameters params) {
        Run run = null;
        synchronized (BackgroundRefreshService.class) {
            for (Run r : runs.values()) {
                // The stop has a fresh JobParameters. A previous run may still be winding down during its grace period.
                if (r.service == this && !r.stopped && r.params.getJobId() == params.getJobId()) {
                    run = r;
                    break;
                }
            }
        }
        if (run == null) return false;
        run.stopped = true;
        run.engine.write(Protocol.BACKGROUND_REFRESH, report(new JSONObjectBuilder().put("op", "stop").put("run", run.id)));
        final Run stopping = run;
        main.postDelayed(() -> {
            boolean end;
            synchronized (BackgroundRefreshService.class) {
                end = runs.remove(stopping.id) != null && lastHeadlessRunLocked(stopping.engine);
            }
            if (end) endHeadless(stopping.engine);
        }, stopGraceMs);
        // The periodic job runs again at its next period.
        return false;
    }

    /** Reports whether engine is the one this service started and no run still uses it, which its end then waits for. The caller removed the run that ended and holds BackgroundRefreshService.class. */
    private static boolean lastHeadlessRunLocked(NsgoEngine engine) {
        if (engine != headless) return false;
        for (Run r : runs.values()) {
            if (r.engine == engine) return false;
        }
        headlessEnding = true;
        return true;
    }

    /** Ends engine, on the main thread, unless a run or a view took it back since its last run ended. */
    private static void endHeadless(NsgoEngine engine) {
        synchronized (BackgroundRefreshService.class) {
            if (engine != headless || !headlessEnding) return;
            headless = null;
            headlessEnding = false;
        }
        engine.destroy();
    }

    /**
     * Hands a view the engine this service started without one, so that the app's views show the process that already runs rather than start a second one on the same data; null for none. Its runs go on and end without ending the engine, which is the view's from now on. Call on the main thread.
     */
    static NsgoEngine adopt() {
        synchronized (BackgroundRefreshService.class) {
            if (headless == null || headlessEnding) return null;
            NsgoEngine engine = headless;
            headless = null;
            return engine;
        }
    }

    /** Ends the engine this service started without a view, if any, before a view starts the app's process with a launch of its own: its runs end unfinished, for the system to retry. Call on the main thread. */
    static void endHeadless() {
        NsgoEngine engine;
        synchronized (BackgroundRefreshService.class) {
            engine = headless;
            headless = null;
            headlessEnding = false;
        }
        if (engine != null) engine.destroy();
    }

    /** Takes an EXT_BACKGROUND_REFRESH JSON command from Go on NsgoEngine's reader thread. */
    static void message(Context context, NsgoEngine owner, byte[] payload) {
        JSONObject cmd;
        try {
            cmd = new JSONObject(new String(payload, StandardCharsets.UTF_8));
        } catch (JSONException e) {
            Log.w(TAG, "invalid background refresh message from app");
            return;
        }
        switch (cmd.optString("op")) {
            case "schedule": {
                String error = schedule(context, cmd.optLong("interval"));
                owner.write(Protocol.BACKGROUND_REFRESH, report(new JSONObjectBuilder()
                        .put("op", "scheduled").put("seq", cmd.optLong("seq")).put("error", error)));
                break;
            }
            case "cancel": {
                JobScheduler scheduler = scheduler(context);
                if (scheduler != null) scheduler.cancel(JOB_ID);
                break;
            }
            case "schedule_processing": {
                String error = scheduleProcessing(context, cmd.optLong("earliest"), cmd.optBoolean("needs_network"), cmd.optBoolean("needs_power"));
                owner.write(Protocol.BACKGROUND_REFRESH, report(new JSONObjectBuilder()
                        .put("op", "scheduled").put("seq", cmd.optLong("seq")).put("error", error)));
                break;
            }
            case "cancel_processing": {
                JobScheduler scheduler = scheduler(context);
                if (scheduler != null) scheduler.cancel(PROCESSING_JOB_ID);
                break;
            }
            case "notify":
                notify(context, owner, cmd);
                break;
            case "background_status": {
                JSONObjectBuilder answer = new JSONObjectBuilder().put("op", "background_status").put("seq", cmd.optLong("seq"));
                try {
                    answer.put("status", BackgroundSettings.status(context, cmd.optString("package_id")));
                } catch (JSONException | RuntimeException e) {
                    Log.w(TAG, "cannot read background status", e);
                }
                owner.write(Protocol.BACKGROUND_REFRESH, report(answer));
                break;
            }
            case "open_background_settings": {
                boolean opened = BackgroundSettings.openSettings(context, owner, cmd.optString("target"), cmd.optString("package_id"));
                owner.write(Protocol.BACKGROUND_REFRESH, report(new JSONObjectBuilder()
                        .put("op", "background_settings").put("seq", cmd.optLong("seq")).put("opened", opened)));
                break;
            }
            case "done":
                finish(cmd.optLong("run"), cmd.optBoolean("ok"));
                break;
            default:
        }
    }

    /** The JobScheduler of the job: NAMESPACE's on Android 14 and later, the app's before; null without one. */
    private static JobScheduler scheduler(Context context) {
        JobScheduler scheduler = context.getSystemService(JobScheduler.class);
        if (scheduler == null || Build.VERSION.SDK_INT < 34) return scheduler;
        // A job an older Android scheduled in the app's namespace, before the device was updated, gives way to the namespace's.
        ComponentName service = new ComponentName(context, BackgroundRefreshService.class);
        for (int jobId : new int[] {JOB_ID, PROCESSING_JOB_ID}) {
            JobInfo old = scheduler.getPendingJob(jobId);
            if (old != null && service.equals(old.getService())) scheduler.cancel(jobId);
        }
        return scheduler.forNamespace(NAMESPACE);
    }

    /**
     * Schedules the periodic job, unless it is already scheduled with this interval, as rescheduling starts its period anew, and returns what the Go side's schedule reports (background.go): "" once scheduled, "unavailable" without the service in the manifest or a JobScheduler, else the system's refusal.
     */
    private static String schedule(Context context, long interval) {
        if (!declared(context)) return "unavailable";
        JobScheduler scheduler = scheduler(context);
        if (scheduler == null) return "unavailable";
        long period = Math.max(interval, JobInfo.getMinPeriodMillis());
        JobInfo pending = scheduler.getPendingJob(JOB_ID);
        if (pending != null && pending.isPeriodic() && pending.getIntervalMillis() == period) return "";
        JobInfo.Builder job = new JobInfo.Builder(JOB_ID, new ComponentName(context, BackgroundRefreshService.class))
                .setPeriodic(period)
                .setRequiredNetworkType(JobInfo.NETWORK_TYPE_ANY);
        // A persisted job needs the permission, which the manifest nsgo build writes has; a host's may not.
        if (context.checkSelfPermission("android.permission.RECEIVE_BOOT_COMPLETED") == PackageManager.PERMISSION_GRANTED) {
            job.setPersisted(true);
        }
        try {
            if (scheduler.schedule(job.build()) != JobScheduler.RESULT_SUCCESS) return "the system refused the job";
        } catch (RuntimeException e) {
            // As one the app schedules too many jobs or too often for.
            return "cannot schedule the job: " + e.getMessage();
        }
        return "";
    }

    /** Schedules a one-time constrained background processing job (earliest latency, network, charging). */
    private static String scheduleProcessing(Context context, long earliest, boolean needsNetwork, boolean needsPower) {
        if (!declaredProcessing(context)) return "unavailable";
        JobScheduler scheduler = scheduler(context);
        if (scheduler == null) return "unavailable";
        JobInfo.Builder job = new JobInfo.Builder(PROCESSING_JOB_ID, new ComponentName(context, BackgroundRefreshService.class))
                .setRequiredNetworkType(needsNetwork ? JobInfo.NETWORK_TYPE_ANY : JobInfo.NETWORK_TYPE_NONE)
                .setRequiresCharging(needsPower);
        if (earliest > 0) {
            job.setMinimumLatency(earliest);
        }
        if (context.checkSelfPermission("android.permission.RECEIVE_BOOT_COMPLETED") == PackageManager.PERMISSION_GRANTED) {
            job.setPersisted(true);
        }
        try {
            if (scheduler.schedule(job.build()) != JobScheduler.RESULT_SUCCESS) return "the system refused the job";
        } catch (RuntimeException e) {
            return "cannot schedule the job: " + e.getMessage();
        }
        return "";
    }

    /** The bytes of a base64 command field, null when empty or not base64. */
    private static byte[] decodeBase64(String s) {
        if (s.isEmpty()) return null;
        try {
            return java.util.Base64.getDecoder().decode(s);
        } catch (IllegalArgumentException e) {
            return null;
        }
    }

    /** Shows or schedules a notification without a view, and answers whether the system took it. */
    private static void notify(Context context, NsgoEngine owner, JSONObject cmd) {
        String id = cmd.optString("id"), title = cmd.optString("title"), body = cmd.optString("body");
        String actions = cmd.optString("actions"), sound = cmd.optString("sound");
        boolean silent = cmd.optBoolean("silent");
        long at = cmd.optLong("at");
        byte[] icon = decodeBase64(cmd.optString("icon")), image = decodeBase64(cmd.optString("image"));
        boolean shown = at == 0 ? Notifications.showNow(context, null, id, title, body, silent, actions, sound, icon, image)
                : Notifications.schedule(context, id, title, body, silent, actions, sound, at, cmd.optInt("repeat"), icon, image);
        owner.write(Protocol.BACKGROUND_REFRESH, report(new JSONObjectBuilder()
                .put("op", "notified").put("seq", cmd.optLong("seq")).put("shown", shown)));
    }

    /** Ends a run as its handler returned: the job finishes, retried sooner after a failure, and an engine this service started ends with its last run. */
    private static void finish(long id, boolean ok) {
        Run run;
        boolean end;
        synchronized (BackgroundRefreshService.class) {
            run = runs.remove(id);
            if (run == null) return;
            end = lastHeadlessRunLocked(run.engine);
        }
        main.post(() -> {
            if (!run.stopped) run.service.jobFinished(run.params, !ok);
            if (end) endHeadless(run.engine);
        });
    }

    /** Finishes the runs owner held, as its process ended before their handlers returned. */
    static void ownerEnded(NsgoEngine owner) {
        List<Run> ended = new ArrayList<>();
        synchronized (BackgroundRefreshService.class) {
            if (owner == headless) {
                headless = null;
                headlessEnding = false;
            }
            for (Iterator<Run> it = runs.values().iterator(); it.hasNext(); ) {
                Run run = it.next();
                if (run.engine == owner) {
                    ended.add(run);
                    it.remove();
                }
            }
        }
        if (ended.isEmpty()) return;
        main.post(() -> {
            for (Run run : ended) {
                if (!run.stopped) run.service.jobFinished(run.params, true);
            }
        });
    }

    private static byte[] report(JSONObjectBuilder b) {
        return b.json.toString().getBytes(StandardCharsets.UTF_8);
    }

    /** A JSONObject whose puts cannot fail, as their keys are literals. */
    private static final class JSONObjectBuilder {
        final JSONObject json = new JSONObject();

        JSONObjectBuilder put(String key, Object value) {
            try {
                json.put(key, value);
            } catch (JSONException impossible) {
                throw new AssertionError(impossible);
            }
            return this;
        }
    }
}
