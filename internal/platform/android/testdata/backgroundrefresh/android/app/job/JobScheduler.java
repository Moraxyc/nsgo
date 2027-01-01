package android.app.job;

import java.util.HashMap;
import java.util.Map;

/** The app's JobScheduler namespaces, each a map of its pending jobs by ID. */
public class JobScheduler {
    public static final int RESULT_FAILURE = 0, RESULT_SUCCESS = 1;
    public static final Map<String, JobScheduler> namespaces = new HashMap<>();
    public static boolean refuse;
    public final Map<Integer, JobInfo> jobs = new HashMap<>();

    public static JobScheduler app() { return namespaces.computeIfAbsent("", k -> new JobScheduler()); }
    public JobScheduler forNamespace(String namespace) { return namespaces.computeIfAbsent(namespace, k -> new JobScheduler()); }
    public int schedule(JobInfo job) {
        if (refuse) return RESULT_FAILURE;
        jobs.put(job.id, job);
        return RESULT_SUCCESS;
    }
    /** The work enqueued for each job. */
    public final Map<Integer, java.util.List<JobWorkItem>> work = new HashMap<>();
    /** Set to refuse expedited jobs, as of an app that used its quota of them, or all work. */
    public static boolean outOfQuota, refuseWork;
    public int enqueue(JobInfo job, JobWorkItem item) {
        if (refuseWork || (outOfQuota && job.isExpedited()) || schedule(job) != RESULT_SUCCESS) return RESULT_FAILURE;
        work.computeIfAbsent(job.id, k -> new java.util.ArrayList<>()).add(item);
        return RESULT_SUCCESS;
    }
    public JobInfo getPendingJob(int id) { return jobs.get(id); }
    public void cancel(int id) { jobs.remove(id); }
}
