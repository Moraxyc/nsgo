package dev.oneo.nsgo.embedhost;

import android.app.Notification;
import android.app.NotificationChannel;
import android.app.NotificationManager;
import android.app.PendingIntent;
import android.app.Service;
import android.content.Context;
import android.content.Intent;
import android.os.IBinder;
import android.util.Log;
import dev.oneo.nsgo.NsgoEngine;

/**
 * Keeps one NsgoEngine, and so one process of the app, running while
 * SharedEngineActivity comes and goes. The service only holds the engine: the
 * first view attached to it starts its process. Ending the service, from the
 * activity or the notification, destroys the engine.
 */
public class EngineService extends Service {
    private static final String TAG = "embedhost";
    private static final String CHANNEL = "engine";

    /** The engine activities show, which holds no Activity; null once stop was called. Used on the UI thread. */
    private static NsgoEngine engine;
    /** The engine this service keeps running: the system may end a stopped service only after the next one has an engine of its own. */
    private NsgoEngine held;

    /** Starts the service if it does not run and returns its engine. Call it while an activity shows, as Android 12 and later start no foreground service from the background. */
    static NsgoEngine start(Context context) {
        if (engine == null) {
            context.startForegroundService(new Intent(context, EngineService.class));
            engine = new NsgoEngine(context.getApplicationContext());
        }
        return engine;
    }

    /** Ends the app and its service. The system ends the service later, so an activity opened meanwhile gets a new engine rather than this one. */
    static void stop(Context context) {
        context.stopService(new Intent(context, EngineService.class));
        end(engine);
    }

    private static void end(NsgoEngine ending) {
        // Ended already, by stop, or replaced since.
        if (ending == null || ending != engine) return;
        Log.i(TAG, "destroying the engine");
        engine = null;
        ending.destroy();
    }

    @Override
    public void onCreate() {
        super.onCreate();
        held = engine;
        getSystemService(NotificationManager.class).createNotificationChannel(
                new NotificationChannel(CHANNEL, "Running app", NotificationManager.IMPORTANCE_LOW));
    }

    @Override
    public int onStartCommand(Intent intent, int flags, int id) {
        PendingIntent open = PendingIntent.getActivity(this, 0,
                new Intent(this, SharedEngineActivity.class), PendingIntent.FLAG_IMMUTABLE);
        startForeground(1, new Notification.Builder(this, CHANNEL)
                .setSmallIcon(android.R.drawable.stat_notify_sync)
                .setContentTitle("The embedded app is running")
                .setContentIntent(open)
                .build());
        // Its state is the app's process, which a restarted service could not bring back.
        return START_NOT_STICKY;
    }

    @Override
    public void onDestroy() {
        end(held);
        super.onDestroy();
    }

    @Override
    public IBinder onBind(Intent intent) {
        return null;
    }
}
