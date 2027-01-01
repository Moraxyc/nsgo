package dev.oneo.nsgo;

import android.content.BroadcastReceiver;
import android.content.Context;
import android.content.Intent;
import android.util.Log;
import java.nio.charset.StandardCharsets;

/**
 * Hears the UnifiedPush distributors the app is registered with (Push), and passes what they say to the app through BackgroundRefreshService, which starts it without a view if it does not run.
 *
 * Only apps with android.push: unifiedpush in nsgo.yaml declare it. It is exported, as distributors are other apps; what does not carry a registration's token, which only its distributor knows, is dropped.
 */
public final class PushReceiver extends BroadcastReceiver {
    private static final String TAG = "nsgo";

    @Override
    public void onReceive(Context context, Intent intent) {
        if (intent == null) return;
        String action = intent.getAction(), token = intent.getStringExtra("token");
        if (action == null) return;
        Push.Registration r = token == null ? null : Push.find(context, token);
        if (r == null) {
            Log.w(TAG, "push receiver: ignoring " + action + " with unknown token");
            return;
        }
        Intent event = new Intent().putExtra("instance", r.instance);
        switch (action) {
            case "org.unifiedpush.android.connector.NEW_ENDPOINT": {
                String endpoint = intent.getStringExtra("endpoint");
                if (endpoint == null) {
                    Log.w(TAG, "push receiver: NEW_ENDPOINT without endpoint for " + r.instance);
                    return;
                }
                Push.activate(context, r);
                event.putExtra("kind", "registered").putExtra("endpoint", endpoint);
                Log.d(TAG, "push receiver: NEW_ENDPOINT for " + r.instance + " via " + r.distributor);
                break;
            }
            case "org.unifiedpush.android.connector.MESSAGE": {
                byte[] message = intent.getByteArrayExtra("bytesMessage");
                if (message == null) {
                    // A distributor that follows AND_2 may send only text.
                    String text = intent.getStringExtra("message");
                    if (text == null) {
                        Log.w(TAG, "push receiver: MESSAGE without payload for " + r.instance);
                        return;
                    }
                    message = text.getBytes(StandardCharsets.UTF_8);
                }
                event.putExtra("kind", "message").putExtra("message", message);
                Log.d(TAG, "push receiver: MESSAGE (" + message.length + " bytes) for " + r.instance);
                break;
            }
            case "org.unifiedpush.android.connector.UNREGISTERED":
                Push.forget(context, r);
                event.putExtra("kind", "unregistered");
                Log.w(TAG, "push receiver: UNREGISTERED for " + r.instance + " via " + r.distributor);
                break;
            case "org.unifiedpush.android.connector.REGISTRATION_FAILED": {
                String reason = intent.getStringExtra("reason");
                if (r.active) {
                    Log.d(TAG, "push receiver: ignoring late REGISTRATION_FAILED (" + reason + ") for active " + r.instance);
                    return;
                }
                // The next request takes a new token, as the specification asks.
                Push.forget(context, r);
                event.putExtra("kind", "failed").putExtra("reason", reason);
                Log.w(TAG, "push receiver: REGISTRATION_FAILED (" + reason + ") for " + r.instance + " via " + r.distributor);
                break;
            }
            default:
                return;
        }
        // A distributor may send again what is not acknowledged, such as a message the system did not take.
        String id = intent.getStringExtra("id");
        if (BackgroundRefreshService.push(context, event)) {
            if (id != null) Push.acknowledge(context, r, id);
        } else {
            Log.w(TAG, "push receiver: failed to enqueue " + action + " for " + r.instance);
        }
    }
}
