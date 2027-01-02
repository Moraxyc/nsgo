package android.app;

import android.content.Context;
import android.os.Bundle;

public class Application extends Context {
    public interface ActivityLifecycleCallbacks {
        void onActivityCreated(Activity activity, Bundle state);
        void onActivityStarted(Activity activity);
        void onActivityResumed(Activity activity);
        void onActivityPaused(Activity activity);
        void onActivityStopped(Activity activity);
        void onActivitySaveInstanceState(Activity activity, Bundle state);
        void onActivityDestroyed(Activity activity);
    }

    /** What watches the activities, null for none. */
    public ActivityLifecycleCallbacks callbacks;
    public void registerActivityLifecycleCallbacks(ActivityLifecycleCallbacks next) { callbacks = next; }
    public void unregisterActivityLifecycleCallbacks(ActivityLifecycleCallbacks old) { if (callbacks == old) callbacks = null; }
}
