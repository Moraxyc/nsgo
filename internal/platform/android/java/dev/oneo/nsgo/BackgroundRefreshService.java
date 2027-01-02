package dev.oneo.nsgo;

import android.app.job.JobInfo;
import android.app.job.JobParameters;
import android.app.job.JobScheduler;
import android.app.job.JobService;
import android.app.job.JobWorkItem;
import android.content.ComponentName;
import android.content.Context;
import android.content.Intent;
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
import java.util.HashSet;
import java.util.Iterator;
import java.util.List;
import java.util.UUID;
import java.util.function.Supplier;
import org.json.JSONArray;
import org.json.JSONException;
import org.json.JSONObject;

/**
 * Runs core's background refresh (core.OnBackgroundRefresh) as a periodic JobScheduler job that waits for a network, the platform's own scheduler, as the prebuilt runtime has no WorkManager. Push events (mobile.OnPush) and presses of widgets' buttons (widget.OnAction) run the same way, in jobs that take them from the system's queue.
 *
 * Only apps whose manifest declares this service use it: nsgo.yaml's background, android.push or widgets for Android declare it with BIND_JOB_SERVICE, and background with RECEIVE_BOOT_COMPLETED, which keeps the schedule across restarts of the device. A run goes to the app's running engine, a view's or an embedding host's, or, with none, to an engine this service starts without a view, whose process it ends once the run does. A view that starts meanwhile takes that engine over (adopt), or ends it before it starts its own process (endHeadless), so that two processes of the app never write its data at once. The Go process asks for the schedule, shows notifications and ends each run through EXT_BACKGROUND_REFRESH, and hears of runs and the answers to its schedules and notifications through BACKGROUND_REFRESH, both JSON (background.go).
 */
public final class BackgroundRefreshService extends JobService {
    private static final String TAG = "nsgo";
    /** The job's ID. On Android 14 and later it is in NAMESPACE, clear of an embedding host's jobs; before it, it is in the app's own namespace, where a host must not use it. */
    static final int JOB_ID = 0x6e736772;
    /** The job ID for one-shot constrained background processing tasks (core.OnBackgroundProcessing). */
    static final int PROCESSING_JOB_ID = 0x6e736770;
    /** The job ID for push events (mobile.OnPush), each a JobWorkItem. */
    static final int PUSH_JOB_ID = 0x6e736775;
    /** The job ID for presses of widgets' buttons (widget.OnAction), each a JobWorkItem. */
    static final int WIDGET_JOB_ID = 0x6e736777;
    /** How often a push event or a press is given to an app that fails on it. */
    private static final int WORK_DELIVERIES = 5;
    /** The extras of a press's work: the button's action, and an ID of the press. */
    private static final String PRESS_ACTION = "action", PRESS_ID = "press";
    /** Service meta-data keys declared by nsgo build for background.refresh, background.processing, android.push and widgets. */
    static final String META_REFRESH = "dev.oneo.nsgo.background.refresh";
    static final String META_PROCESSING = "dev.oneo.nsgo.background.processing";
    static final String META_PUSH = "dev.oneo.nsgo.background.push";
    static final String META_WIDGETS = "dev.oneo.nsgo.background.widgets";
    /** The JobScheduler namespace of the job on Android 14 and later. */
    static final String NAMESPACE = "dev.oneo.nsgo";
    /** How long a process this service started may take to end its run after the system stops the job, before the service ends the process. */
    static long stopGraceMs = 10_000;
    /** How long a headless engine stays warm after a successful run of a push or a press, to serve the next without a cold restart. */
    static long headlessIdleGraceMs = 20_000;

    private static final Handler main = new Handler(Looper.getMainLooper());

    // Guarded by BackgroundRefreshService.class.
    private static long nextRun;
    private static final HashMap<Long, Run> runs = new HashMap<>();
    /** The presses whose handler began after the system took their job back, which it gives to the next job though they must not run twice. */
    private static final HashSet<String> pressed = new HashSet<>();
    /** The engine this service started without a view, until it ends or a view takes it over; null for none. */
    private static NsgoEngine headless;
    /** Set once headless's last run ended, while its end waits on the main thread: no view takes it over then. */
    private static boolean headlessEnding;
    /** Generation and pending idle-shutdown task for warm headless push reuse. */
    private static long headlessIdleGen;
    private static Runnable headlessIdleTask;

    /** One run the system started: the job it belongs to and the engine running it. */
    private static final class Run {
        final long id;
        final JobService service;
        final JobParameters params;
        /** The push events or the press the run is for, null for other jobs. */
        final List<JobWorkItem> work;
        final NsgoEngine engine;
        /** Set once the system stopped the job, after which it takes no jobFinished. Main-thread owned. */
        boolean stopped;
        /** Set once the app began to handle a press, whose work is complete from then on, before its finish is posted. */
        boolean taken;

        Run(long id, JobService service, JobParameters params, List<JobWorkItem> work, NsgoEngine engine) {
            this.id = id;
            this.service = service;
            this.params = params;
            this.work = work;
            this.engine = engine;
        }

        /** Tells the system how the run ended, on the main thread. */
        void finish(boolean ok) {
            if (work == null || !ok) {
                service.jobFinished(params, !ok);
                return;
            }
            try {
                if (!taken) for (JobWorkItem item : work) params.completeWork(item);
            } catch (SecurityException stopped) {
                // The system took the job back and gives its work to the next.
                return;
            }
            // The work that came meanwhile. With none left the system ends the job itself.
            runWork(service, params);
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
        if (meta == null || (!meta.containsKey(META_REFRESH) && !meta.containsKey(META_PROCESSING) && !meta.containsKey(META_PUSH) && !meta.containsKey(META_WIDGETS))) {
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

    /** Reports whether the app's manifest declares BackgroundRefreshService for push events. */
    static boolean declaredPush(Context context) {
        ServiceInfo info = serviceInfo(context);
        return info != null && metaEnabled(info.metaData, META_PUSH);
    }

    /** Reports whether the app's manifest declares BackgroundRefreshService for presses of widgets' buttons. */
    static boolean declaredWidgets(Context context) {
        ServiceInfo info = serviceInfo(context);
        return info != null && metaEnabled(info.metaData, META_WIDGETS);
    }

    /** Tells the app's process which background schedulers the manifest declares. */
    static void prepare(Context context, ProcessBuilder builder) {
        if (declared(context)) builder.environment().put("NSGO_BACKGROUND_REFRESH", "1");
        if (declaredProcessing(context)) builder.environment().put("NSGO_BACKGROUND_PROCESSING", "1");
        if (declaredPush(context)) builder.environment().put("NSGO_PUSH", "1");
        if (declaredWidgets(context)) builder.environment().put("NSGO_WIDGET_ACTIONS", "1");
    }

    /** Queues an event of PushReceiver's for the app, and reports whether the system took it. Its job is expedited from Android 12, which runs it at once also while the device is idle. Before, and once the app used its quota of expedited jobs, an idle device may put it off. */
    static boolean push(Context context, Intent event) {
        return enqueue(context, event, () -> new JobInfo.Builder(PUSH_JOB_ID, new ComponentName(context, BackgroundRefreshService.class))
                .setRequiredNetworkType(JobInfo.NETWORK_TYPE_ANY));
    }

    /** Queues a press of a widget's button for the app, as push queues an event, in a job that waits for nothing. */
    static void press(Context context, String action) {
        Intent press = new Intent().putExtra(PRESS_ACTION, action).putExtra(PRESS_ID, UUID.randomUUID().toString());
        enqueue(context, press, () -> new JobInfo.Builder(WIDGET_JOB_ID, new ComponentName(context, BackgroundRefreshService.class)));
    }

    private static boolean enqueue(Context context, Intent event, Supplier<JobInfo.Builder> job) {
        JobScheduler scheduler = scheduler(context);
        if (scheduler == null) return false;
        JobWorkItem work = new JobWorkItem(event);
        try {
            if (Build.VERSION.SDK_INT >= 31 && scheduler.enqueue(job.get().setExpedited(true).build(), work) == JobScheduler.RESULT_SUCCESS) return true;
            // Without quota left the system refuses an expedited job rather than run it as a regular one.
            // Before Android 12 a job must name a condition, which no latency is.
            if (scheduler.enqueue(job.get().setMinimumLatency(0).build(), work) == JobScheduler.RESULT_SUCCESS) return true;
            Log.w(TAG, "the system refused the job of a push event or a widget's button");
        } catch (RuntimeException e) {
            Log.w(TAG, "cannot queue a push event or a widget's button", e);
        }
        return false;
    }

    @Override
    public boolean onStartJob(JobParameters params) {
        if (params.getJobId() != PUSH_JOB_ID && params.getJobId() != WIDGET_JOB_ID) return start(this, params, null);
        runWork(this, params);
        return true;
    }

    /** Runs the app for what waits in params's job, if anything: all push events, or the first press, as each is a run of its own. */
    private static void runWork(JobService service, JobParameters params) {
        List<JobWorkItem> work = new ArrayList<>();
        try {
            for (JobWorkItem item = params.dequeueWork(); item != null; item = params.dequeueWork()) {
                boolean again;
                synchronized (BackgroundRefreshService.class) {
                    again = pressed.remove(item.getIntent().getStringExtra(PRESS_ID));
                }
                if (again || item.getDeliveryCount() > WORK_DELIVERIES) {
                    params.completeWork(item);
                } else {
                    work.add(item);
                    if (params.getJobId() == WIDGET_JOB_ID) break;
                }
            }
        } catch (SecurityException stopped) {
            return;
        }
        // Finishing the job would drop its work, so one that could not start is retried.
        if (!work.isEmpty() && !start(service, params, work)) main.post(() -> service.jobFinished(params, true));
    }

    /** Starts a run of the app for service's job, in the engine that runs or one without a view, and reports whether it did. */
    private static boolean start(JobService service, JobParameters params, List<JobWorkItem> work) {
        NsgoEngine engine;
        Run run;
        synchronized (NsgoEngine.startLock) {
            engine = NsgoEngine.running();
            boolean started = false;
            if (engine == null) {
                engine = new NsgoEngine(service.getApplicationContext());
                engine.setProcessHandler(NsgoView.createProcessHandler(engine));
                try {
                    engine.startExclusive(NsgoView.processBuilder(service, Collections.emptyList(), null));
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
                // A run keeps an engine whose last run just ended or is idling warm.
                if (engine == headless) {
                    headlessEnding = false;
                    cancelHeadlessIdleLocked();
                }
                run = new Run(++nextRun, service, params, work, engine);
                runs.put(run.id, run);
            }
        }
        JSONObjectBuilder message = new JSONObjectBuilder().put("op", "run").put("run", run.id);
        if (params.getJobId() == WIDGET_JOB_ID) {
            message.put("kind", "widget").put("action", work.get(0).getIntent().getStringExtra(PRESS_ACTION));
        } else if (work != null) {
            message.put("kind", "push").put("events", pushEvents(work));
        } else {
            message.put("kind", params.getJobId() == PROCESSING_JOB_ID ? "processing" : "refresh");
        }
        if (!engine.write(Protocol.BACKGROUND_REFRESH, report(message))) {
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

    private static JSONArray pushEvents(List<JobWorkItem> work) {
        JSONArray events = new JSONArray();
        for (JobWorkItem item : work) {
            Intent event = item.getIntent();
            JSONObjectBuilder o = new JSONObjectBuilder();
            for (String key : new String[] {"kind", "instance", "endpoint", "reason"}) o.put(key, event.getStringExtra(key));
            byte[] message = event.getByteArrayExtra("message");
            if (message != null) o.put("message", java.util.Base64.getEncoder().encodeToString(message));
            events.put(o.json);
        }
        return events;
    }

    @Override
    public void onNetworkChanged(JobParameters params) {
        // The Go client monitors network transitions directly when running.
        Log.d(TAG, "background refresh: network changed for job " + params.getJobId());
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
        // The periodic job runs again at its next period; push events and presses the app has not taken are given to a new job.
        return run.work != null;
    }

    /** Reports whether any active run uses engine. Caller holds BackgroundRefreshService.class. */
    private static boolean hasRunsLocked(NsgoEngine engine) {
        for (Run r : runs.values()) {
            if (r.engine == engine) return true;
        }
        return false;
    }

    /** Cancels any pending warm-idle shutdown for headless. Caller holds BackgroundRefreshService.class. */
    private static void cancelHeadlessIdleLocked() {
        headlessIdleGen++;
        Runnable task = headlessIdleTask;
        headlessIdleTask = null;
        if (task != null) main.removeCallbacks(task);
    }

    /** Reports whether engine is the one this service started and no run still uses it, which its end then waits for. The caller removed the run that ended and holds BackgroundRefreshService.class. */
    private static boolean lastHeadlessRunLocked(NsgoEngine engine) {
        if (engine != headless || hasRunsLocked(engine)) return false;
        cancelHeadlessIdleLocked();
        headlessEnding = true;
        return true;
    }

    /** Schedules an opportunistic idle shutdown after a successful run of a push or a press, keeping the process warm briefly for bursts without holding the JobScheduler job open. */
    private static void scheduleHeadlessIdle(NsgoEngine engine) {
        final long gen;
        final Runnable task;
        synchronized (BackgroundRefreshService.class) {
            if (engine != headless || headlessEnding || hasRunsLocked(engine)) return;
            cancelHeadlessIdleLocked();
            gen = headlessIdleGen;
            task = () -> {
                synchronized (BackgroundRefreshService.class) {
                    if (engine != headless || gen != headlessIdleGen || hasRunsLocked(engine)) return;
                    headless = null;
                    headlessEnding = false;
                    headlessIdleTask = null;
                }
                engine.destroy();
            };
            headlessIdleTask = task;
        }
        main.postDelayed(task, headlessIdleGraceMs);
    }

    /** Ends engine, on the main thread, unless a run or a view took it back since its last run ended. */
    private static void endHeadless(NsgoEngine engine) {
        synchronized (BackgroundRefreshService.class) {
            if (engine != headless || !headlessEnding) return;
            cancelHeadlessIdleLocked();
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
            cancelHeadlessIdleLocked();
            NsgoEngine engine = headless;
            headless = null;
            return engine;
        }
    }

    /** Ends the engine this service started without a view, if any, before a view starts the app's process with a launch of its own: its runs end unfinished, for the system to retry. Call on the main thread. */
    static void endHeadless() {
        NsgoEngine engine;
        synchronized (BackgroundRefreshService.class) {
            cancelHeadlessIdleLocked();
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
            case "close_notification":
                Notifications.close(context, cmd.optString("id"));
                break;
            case "push_distributors": {
                JSONObjectBuilder answer = new JSONObjectBuilder().put("op", "distributors").put("seq", cmd.optLong("seq"));
                try {
                    answer.put("distributors", Push.distributors(context));
                } catch (JSONException | RuntimeException e) {
                    Log.w(TAG, "cannot list the push distributors", e);
                }
                owner.write(Protocol.BACKGROUND_REFRESH, report(answer));
                break;
            }
            case "push_registrations": {
                JSONObjectBuilder answer = new JSONObjectBuilder().put("op", "registrations").put("seq", cmd.optLong("seq"));
                try {
                    answer.put("registrations", Push.registrations(context));
                } catch (JSONException | RuntimeException e) {
                    Log.w(TAG, "cannot list the push registrations", e);
                }
                owner.write(Protocol.BACKGROUND_REFRESH, report(answer));
                break;
            }
            case "push_register":
                Push.register(context, cmd.optString("distributor"), cmd.optString("instance"), cmd.optString("description"));
                break;
            case "push_unregister":
                Push.unregister(context, cmd.optString("instance"));
                break;
            case "took":
                take(cmd.optLong("run"));
                break;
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

    /** Completes the press a run is for as its handler begins, rather than as it ends, so that a process that ends meanwhile does not have it run again. */
    private static void take(long id) {
        synchronized (BackgroundRefreshService.class) {
            Run run = runs.get(id);
            if (run == null || run.work == null || run.taken) return;
            run.taken = true;
            for (JobWorkItem item : run.work) {
                try {
                    run.params.completeWork(item);
                } catch (RuntimeException stopped) {
                    pressed.add(item.getIntent().getStringExtra(PRESS_ID));
                }
            }
        }
    }

    /** Ends a run as its handler returned: the job finishes, retried sooner after a failure, and an engine this service started ends with its last run (or stays warm briefly after a push event or a press). */
    private static void finish(long id, boolean ok) {
        Run run;
        boolean endImmediate = false;
        boolean keepWarm = false;
        synchronized (BackgroundRefreshService.class) {
            run = runs.remove(id);
            if (run == null) return;
            if (run.engine == headless && !hasRunsLocked(run.engine)) {
                if (ok && run.work != null && headlessIdleGraceMs > 0) {
                    keepWarm = true;
                } else {
                    cancelHeadlessIdleLocked();
                    headlessEnding = true;
                    endImmediate = true;
                }
            }
        }
        final boolean immediate = endImmediate;
        final boolean idle = keepWarm;
        main.post(() -> {
            if (!run.stopped) run.finish(ok);
            if (immediate) {
                endHeadless(run.engine);
            } else if (idle) {
                scheduleHeadlessIdle(run.engine);
            }
        });
    }

    /** Finishes the runs owner held, as its process ended before their handlers returned. */
    static void ownerEnded(NsgoEngine owner) {
        List<Run> ended = new ArrayList<>();
        synchronized (BackgroundRefreshService.class) {
            if (owner == headless) {
                cancelHeadlessIdleLocked();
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
