package android.app.job;

import java.util.ArrayDeque;
import java.util.ArrayList;
import java.util.List;

public class JobParameters {
    private final int jobId;
    /** The work the job was given, which completeWork takes out of running. */
    public final ArrayDeque<JobWorkItem> waiting = new ArrayDeque<>();
    public final List<JobWorkItem> running = new ArrayList<>();
    /** Set once the system took the job back, after which it takes no calls. */
    public boolean stopped;
    public JobParameters() { this(0x6e736772); }
    public JobParameters(int jobId) { this.jobId = jobId; }
    public int getJobId() { return jobId; }
    public JobWorkItem dequeueWork() {
        if (stopped) throw new SecurityException("stopped");
        JobWorkItem item = waiting.poll();
        if (item == null) return null;
        item.deliveries++;
        running.add(item);
        return item;
    }
    public void completeWork(JobWorkItem item) {
        if (stopped || !running.remove(item)) throw new SecurityException("not this job's work");
    }
}
