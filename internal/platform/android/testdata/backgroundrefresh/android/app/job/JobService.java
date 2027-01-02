package android.app.job;

import android.content.Context;
import java.util.ArrayList;
import java.util.List;

public abstract class JobService extends Context {
    /** Each jobFinished's wantsReschedule, in order. */
    public final List<Boolean> finished = new ArrayList<>();
    public abstract boolean onStartJob(JobParameters params);
    public abstract boolean onStopJob(JobParameters params);
    public void onNetworkChanged(JobParameters params) {}
    public final void jobFinished(JobParameters params, boolean wantsReschedule) { finished.add(wantsReschedule); }
}
