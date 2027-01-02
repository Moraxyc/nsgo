package dev.oneo.nsgo;

import android.app.job.JobParameters;
import android.app.job.JobScheduler;
import android.app.job.JobWorkItem;
import android.content.Context;
import android.os.Build;
import android.os.Handler;
import java.nio.charset.StandardCharsets;
import java.util.List;
import org.json.JSONObject;

/** Runs presses of widgets' buttons through the real BackgroundRefreshService against stubbed JobScheduler and engines: each reaches the app once, whether it runs or not. */
public final class WidgetPressCheck {
    private static final int JOB = BackgroundRefreshService.WIDGET_JOB_ID;
    private static final Context context = new Context();

    public static void main(String[] args) throws Exception {
        // A press waits for nothing, and out of quota for expedited jobs a regular one takes it.
        for (int sdk : new int[] {30, 34}) {
            Build.VERSION.SDK_INT = sdk;
            expect(queue("sdk").size() == 1 && scheduler().getPendingJob(JOB).isExpedited() == (sdk >= 31) && scheduler().getPendingJob(JOB).getNetworkType() == 0, "the job on API " + sdk);
            scheduler().work.clear();
        }
        JobScheduler.outOfQuota = true;
        expect(queue("quota").size() == 1 && !scheduler().getPendingJob(JOB).isExpedited(), "a press out of quota was dropped");
        JobScheduler.outOfQuota = false;
        scheduler().work.clear();

        // Without a running app the press starts an engine, which takes the presses in turn and ends once they are done.
        BackgroundRefreshService service = new BackgroundRefreshService();
        JobParameters job = new JobParameters(JOB);
        queue("one");
        queue("two");
        job.waiting.addAll(scheduler().work.remove(JOB));
        expect(service.onStartJob(job), "the job did not start");
        NsgoEngine engine = NsgoEngine.running();
        int started = NsgoEngine.started;
        JSONObject run = new JSONObject(engine.written.get(0));
        expect(run.optString("kind").equals("widget") && run.optString("action").equals("one") && engine.written.size() == 1, "the first run carries " + engine.written);
        send(engine, 0, "took");
        expect(job.running.isEmpty(), "a taken press was not completed");
        done(engine, 0);
        expect(engine.written.size() == 2 && new JSONObject(engine.written.get(1)).optString("action").equals("two"), "the second run carries " + engine.written);
        send(engine, 1, "took");
        done(engine, 1);
        Handler.drain();
        expect(!engine.isAlive() && NsgoEngine.started == started && service.finished.isEmpty() && job.running.isEmpty(), "the presses ended with " + service.finished);

        // A press goes to the app that runs.
        NsgoEngine view = new NsgoEngine(context);
        view.start(null);
        service = new BackgroundRefreshService();
        job = press("running");
        service.onStartJob(job);
        expect(NsgoEngine.started == started + 1 && view.written.size() == 1, "a press started a second process");
        send(view, 0, "took");
        done(view, 0);
        Handler.drain();
        expect(view.isAlive(), "a press ended the view's engine");
        view.destroy();

        // An app that ends before its handler began has the press delivered again, one that ends in its handler does not.
        for (boolean taken : new boolean[] {false, true}) {
            service = new BackgroundRefreshService();
            job = press("crash");
            service.onStartJob(job);
            engine = NsgoEngine.running();
            if (taken) send(engine, 0, "took");
            engine.destroy();
            Handler.drain();
            expect(service.finished.equals(List.of(true)) && job.running.size() == (taken ? 0 : 1), "taken " + taken + ": " + job.running.size() + " presses left");
        }

        // A press whose handler began as the system took the job back is given to the next job, which drops it.
        service = new BackgroundRefreshService();
        job = press("race");
        service.onStartJob(job);
        engine = NsgoEngine.running();
        job.stopped = true;
        expect(service.onStopJob(new JobParameters(JOB)), "a stopped job is not run again");
        send(engine, 0, "took");
        done(engine, 0);
        Handler.drain();
        started = NsgoEngine.started;
        JobParameters next = new JobParameters(JOB);
        next.waiting.addAll(job.running);
        new BackgroundRefreshService().onStartJob(next);
        expect(NsgoEngine.started == started && next.running.isEmpty(), "a press ran twice");
        System.out.println("ok");
    }

    private static List<JobWorkItem> queue(String action) {
        BackgroundRefreshService.press(context, action);
        return scheduler().work.get(JOB);
    }

    private static JobParameters press(String action) {
        JobParameters job = new JobParameters(JOB);
        queue(action);
        job.waiting.addAll(scheduler().work.remove(JOB));
        return job;
    }

    private static JobScheduler scheduler() { return Build.VERSION.SDK_INT < 34 ? context.getSystemService(JobScheduler.class) : new JobScheduler().forNamespace(BackgroundRefreshService.NAMESPACE); }

    private static void send(NsgoEngine engine, int written, String op) throws Exception {
        long run = new JSONObject(engine.written.get(written)).optLong("run");
        BackgroundRefreshService.message(context, engine, ("{\"op\":\"" + op + "\",\"run\":" + run + ",\"ok\":true}").getBytes(StandardCharsets.UTF_8));
    }

    private static void done(NsgoEngine engine, int written) throws Exception {
        send(engine, written, "done");
        Handler.drainImmediate();
    }

    private static void expect(boolean ok, String what) {
        if (!ok) throw new AssertionError(what);
    }
}
