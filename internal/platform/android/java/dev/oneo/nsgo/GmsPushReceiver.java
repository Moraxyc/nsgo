package dev.oneo.nsgo;

import android.content.BroadcastReceiver;
import android.content.Context;
import android.content.Intent;
import android.content.pm.PackageManager;
import android.os.Bundle;
import android.util.Log;

/**
 * Hears Google Play services or microG (GMS) for the registrations GmsPush made, and passes what they say to the app through BackgroundRefreshService, as PushReceiver does for UnifiedPush distributors.
 *
 * Only apps with android.fcm in nsgo.yaml declare it, exported with the permission only GMS holds. A message that does not carry a GMS registration's token is dropped.
 */
public final class GmsPushReceiver extends BroadcastReceiver {
    private static final String TAG = "nsgo";

    private static final int MESSAGE_ACK_VERSION = 233700000;

    @Override
    public void onReceive(Context context, Intent intent) {
        if (intent == null || intent.getAction() == null) return;
        switch (intent.getAction()) {
            case "com.google.android.c2dm.intent.RECEIVE":
                boolean queued = message(context, intent);
                String id = intent.getStringExtra("google.message_id");
                if (id != null) acknowledge(context, intent, id, queued);
                break;
            case "com.google.android.c2dm.intent.REGISTRATION":
                GmsPush.registration(context, intent.getStringExtra("registration_id"), null);
                break;
            default:
        }
    }

    private static boolean message(Context context, Intent intent) {
        String type = intent.getStringExtra("message_type");
        if (type != null && !type.equals("gcm")) return false;
        String subtype = intent.getStringExtra("subtype");
        if (subtype == null || !subtype.startsWith("wp:")) return false;
        String token = subtype.substring(3);
        byte[] message = intent.getByteArrayExtra("rawData");
        Push.Registration r = Push.find(context, token);
        if (r == null || !r.distributor.equals(GmsPush.PACKAGE) || message == null) return false;
        Intent event = new Intent().putExtra("instance", r.instance).putExtra("kind", "message").putExtra("message", message);
        if (BackgroundRefreshService.push(context, event)) return true;
        Log.w(TAG, "gms push receiver: failed to enqueue a message for " + r.instance);
        return false;
    }

    private void acknowledge(Context context, Intent intent, String id, boolean queued) {
        Bundle message = new Bundle();
        message.putString("google.message_id", id);
        if (intent.hasExtra("google.product_id")) message.putInt("google.product_id", intent.getIntExtra("google.product_id", 0));
        Bundle broadcast = new Bundle(message);
        broadcast.putBoolean("supports_message_handled", true);
        PendingResult pending = goAsync();
        new GmsRequest(context, GmsRequest.BROADCAST_ACK, broadcast, (reply, failure) -> {
            if (queued && supportsMessageAck(context)) {
                new GmsRequest(context, GmsRequest.RPC_ACK, message, (result, error) -> pending.finish()).start();
            } else {
                pending.finish();
            }
        }).start();
    }

    private static boolean supportsMessageAck(Context context) {
        try {
            return context.getPackageManager().getPackageInfo(GmsPush.PACKAGE, 0).getLongVersionCode() >= MESSAGE_ACK_VERSION;
        } catch (PackageManager.NameNotFoundException gone) {
            return false;
        }
    }
}
