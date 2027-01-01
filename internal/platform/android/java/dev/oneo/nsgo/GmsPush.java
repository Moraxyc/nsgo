package dev.oneo.nsgo;

import android.content.Context;
import android.content.Intent;
import android.content.pm.ApplicationInfo;
import android.content.pm.PackageManager;
import android.net.Uri;
import android.os.Bundle;
import android.os.Handler;
import android.os.Looper;
import android.util.Log;
import java.util.HashMap;
import org.json.JSONException;
import org.json.JSONObject;

/** One Web Push subscription per instance, addressed by GMS as wp:<registration token>. */
final class GmsPush {
    static final String PACKAGE = "com.google.android.gms";
    private static final String TAG = "nsgo";
    private static final String VAPID = "dev.oneo.nsgo.push.fcm_vapid", ENDPOINT = "dev.oneo.nsgo.push.fcm_endpoint";
    private static final Handler main = new Handler(Looper.getMainLooper());
    private static final HashMap<String, GmsRequest> pending = new HashMap<>();

    private GmsPush() {}

    static boolean available(Context context) {
        return meta(context, VAPID) != null && meta(context, ENDPOINT) != null
                && context.getPackageManager().resolveService(GmsRequest.service(), 0) != null;
    }

    /** GMS as a distributor, by the name the system gives it, such as microG Services. */
    static JSONObject distributor(Context context) throws JSONException {
        PackageManager packages = context.getPackageManager();
        String name = PACKAGE;
        try {
            name = String.valueOf(packages.getApplicationInfo(PACKAGE, 0).loadLabel(packages));
        } catch (PackageManager.NameNotFoundException gone) {
            // The query found it a moment ago.
        }
        return new JSONObject().put("id", PACKAGE).put("name", name);
    }

    // The engine calls from its reader thread. Serialize with broadcasts and Messenger replies.
    static void register(Context context, Push.Registration r) {
        main.post(() -> {
            if (pending.containsKey(r.token) || Push.find(context, r.token) == null) return;
            String key = meta(context, VAPID);
            if (key == null || meta(context, ENDPOINT) == null) {
                fail(context, r.token, "INTERNAL_ERROR");
                return;
            }
            GmsRequest request = new GmsRequest(context, GmsRequest.SEND, subscription(key, r.token, false), (reply, failure) -> {
                pending.remove(r.token);
                if (failure != null) {
                    fail(context, r.token, failure);
                } else if (!registration(context, reply.getString("registration_id"), r.token)) {
                    boolean unavailable = "SERVICE_NOT_AVAILABLE".equals(reply.getString("error"));
                    fail(context, r.token, unavailable ? "NETWORK" : "INTERNAL_ERROR");
                }
            });
            pending.put(r.token, request);
            request.start();
        });
    }

    static void unregister(Context context, Push.Registration r) {
        main.post(() -> {
            cancel(r.token);
            String key = meta(context, VAPID);
            if (key == null) return;
            new GmsRequest(context, GmsRequest.SEND, subscription(key, r.token, true), (reply, failure) -> {
                if (reply != null && reply.containsKey("error")) Log.w(TAG, "gms push: unsubscribe refused");
            }).start();
        });
    }

    private static Bundle subscription(String key, String channel, boolean delete) {
        Bundle data = new Bundle();
        data.putString("scope", "GCM");
        data.putString("sender", key);
        data.putString("subscription", key);
        data.putString("X-subscription", key);
        data.putString("subtype", "wp:" + channel);
        data.putString("X-subtype", "wp:" + channel);
        // GMS echoes the gateway (1) or unsubscribe (2) prefix and channel in registration_id.
        data.putString("kid", (delete ? "2:" : "1:") + channel);
        if (delete) data.putString("delete", "1");
        return data;
    }

    private static void cancel(String channel) {
        GmsRequest request = pending.remove(channel);
        if (request != null) request.cancel();
    }

    /** A Messenger reply must name its own channel. A broadcast can also refresh one after process death. */
    static boolean registration(Context context, String id, String expected) {
        if (id == null) return false;
        String[] parts = id.split(":", 3);
        if (parts.length != 3 || !parts[0].equals("1") || parts[2].isEmpty()) return false;
        String channel = parts[1], token = parts[2];
        if (expected != null && !expected.equals(channel)) return false;
        String endpoint = meta(context, ENDPOINT);
        if (endpoint == null) return false;
        synchronized (Push.class) {
            Push.Registration r = Push.find(context, channel);
            if (r == null || !PACKAGE.equals(r.distributor)) return false;
            cancel(channel);
            if (token.equals(context.getPackageName())) {
                Push.forget(context, r);
                emit(context, r, new Intent().putExtra("kind", "unregistered"));
            } else {
                Push.activate(context, r);
                emit(context, r, new Intent().putExtra("kind", "registered").putExtra("endpoint", endpoint + Uri.encode(token)));
            }
        }
        return true;
    }

    private static void fail(Context context, String channel, String reason) {
        synchronized (Push.class) {
            Push.Registration r = Push.find(context, channel);
            if (r == null) return;
            Log.w(TAG, "gms push: registration failed: " + reason);
            // A failed refresh does not invalidate a working subscription.
            if (r.active) return;
            Push.forget(context, r);
            emit(context, r, new Intent().putExtra("kind", "failed").putExtra("reason", reason));
        }
    }

    private static void emit(Context context, Push.Registration r, Intent event) {
        if (!BackgroundRefreshService.push(context, event.putExtra("instance", r.instance))) {
            Log.w(TAG, "gms push: failed to enqueue " + event.getStringExtra("kind") + " for " + r.instance);
        }
    }

    private static String meta(Context context, String key) {
        try {
            ApplicationInfo info = context.getPackageManager().getApplicationInfo(context.getPackageName(), PackageManager.GET_META_DATA);
            Bundle meta = info == null ? null : info.metaData;
            return meta == null ? null : meta.getString(key);
        } catch (PackageManager.NameNotFoundException impossible) {
            return null;
        }
    }
}
