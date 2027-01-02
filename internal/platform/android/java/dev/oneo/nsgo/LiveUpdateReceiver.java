package dev.oneo.nsgo;

import android.content.BroadcastReceiver;
import android.content.Context;
import android.content.Intent;

/** Delivers a Live Update's action, or the user's dismissal of one, to the engine that posted it, while it runs, and the press of a widget's button to the app, which BackgroundRefreshService starts without a view if it does not run. */
public final class LiveUpdateReceiver extends BroadcastReceiver {
    @Override
    public void onReceive(Context context, Intent intent) {
        if (intent == null) return;
        String widgetAction = intent.getStringExtra(AppWidgets.EXTRA_ACTION);
        if (widgetAction != null) {
            BackgroundRefreshService.press(context, widgetAction);
            return;
        }
        String engine = intent.getStringExtra(LiveUpdates.EXTRA_ENGINE);
        if (LiveUpdates.dismissed(intent)) {
            NsgoEngine.deliverLiveAction(engine, LiveUpdates.state(context));
            return;
        }
        NsgoEngine.deliverLiveAction(engine, LiveUpdates.press(intent));
        // A receiver must not launch an Activity as a notification trampoline. Stale presses are dropped when the posting engine has ended.
    }
}
