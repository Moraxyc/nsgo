package dev.oneo.nsgo;

import android.app.BroadcastOptions;
import android.app.PendingIntent;
import android.content.Context;
import android.content.Intent;
import android.content.SharedPreferences;
import android.content.pm.ActivityInfo;
import android.content.pm.PackageManager;
import android.content.pm.ResolveInfo;
import android.os.Build;
import java.util.ArrayList;
import java.util.Collections;
import java.util.HashSet;
import java.util.List;
import java.util.UUID;
import org.json.JSONArray;
import org.json.JSONException;
import org.json.JSONObject;

/**
 * Registers the app with UnifiedPush distributors (mobile.RegisterPush), apps such as ntfy that receive push messages for others, as the specification AND_3 says (https://unifiedpush.org/developers/spec/android/). PushReceiver hears their answers and messages. With android.fcm, GMS is one more distributor, which GmsPush registers with.
 *
 * A registration is an instance, the app's own name for it, and a random token the distributor knows it by. Registrations outlive the process, so that a message that starts the app finds its instance.
 */
final class Push {
    private static final String REGISTER = "org.unifiedpush.android.distributor.REGISTER";
    private static final String UNREGISTER = "org.unifiedpush.android.distributor.UNREGISTER";
    private static final String MESSAGE_ACK = "org.unifiedpush.android.distributor.MESSAGE_ACK";
    private static final String STORE = "dev.oneo.nsgo.push";

    private Push() {}

    /** A registration, which the store keeps under its instance. */
    static final class Registration {
        final String instance, token, distributor;
        /** Whether the distributor gave it an endpoint, after which a failure it reports is an earlier request's. */
        final boolean active;

        Registration(String instance, String token, String distributor, boolean active) {
            this.instance = instance;
            this.token = token;
            this.distributor = distributor;
            this.active = active;
        }
    }

    /** The installed distributors, each with its package name and label. */
    static JSONArray distributors(Context context) throws JSONException {
        PackageManager packages = context.getPackageManager();
        JSONArray found = new JSONArray();
        HashSet<String> seen = new HashSet<>();
        for (ResolveInfo info : packages.queryBroadcastReceivers(new Intent(REGISTER), 0)) {
            ActivityInfo receiver = info.activityInfo;
            if (!receiver.exported || !seen.add(receiver.packageName)) continue;
            found.put(new JSONObject().put("id", receiver.packageName).put("name", String.valueOf(receiver.applicationInfo.loadLabel(packages))));
        }
        if (GmsPush.available(context) && seen.add(GmsPush.PACKAGE)) found.put(GmsPush.distributor(context));
        return found;
    }

    /** Asks distributor for instance's endpoint, a new one or the one it has, which it answers PushReceiver. A registration of instance with another distributor ends first. */
    static synchronized void register(Context context, String distributor, String instance, String description) {
        Registration r = parse(instance, store(context).getString(instance, null));
        if (r == null || !r.distributor.equals(distributor)) {
            unregister(context, instance);
            r = new Registration(instance, UUID.randomUUID().toString(), distributor, false);
            save(context, r);
        }
        if (distributor.equals(GmsPush.PACKAGE)) {
            GmsPush.register(context, r);
            return;
        }
        Intent intent = new Intent(REGISTER);
        // What distributors that follow AND_2 read.
        intent.putExtra("application", context.getPackageName());
        intent.putExtra("features", new String[] {"org.unifiedpush.android.distributor.feature.BYTES_MESSAGE"});
        if (!description.isEmpty()) intent.putExtra("message", description);
        send(context, r, intent);
    }

    /** Ends instance's registration, if it has one. */
    static synchronized void unregister(Context context, String instance) {
        Registration r = parse(instance, store(context).getString(instance, null));
        if (r == null) return;
        forget(context, r);
        if (r.distributor.equals(GmsPush.PACKAGE)) GmsPush.unregister(context, r);
        else send(context, r, new Intent(UNREGISTER));
    }

    /** Tells r's distributor that its message id arrived. */
    static void acknowledge(Context context, Registration r, String id) {
        send(context, r, new Intent(MESSAGE_ACK).putExtra("id", id));
    }

    /** The stored registrations without their secret tokens, sorted by instance. */
    static synchronized JSONArray registrations(Context context) throws JSONException {
        SharedPreferences store = store(context);
        List<String> instances = new ArrayList<>(store.getAll().keySet());
        Collections.sort(instances);
        JSONArray found = new JSONArray();
        for (String instance : instances) {
            Registration r = parse(instance, store.getString(instance, null));
            if (r == null) continue;
            found.put(new JSONObject()
                    .put("instance", r.instance)
                    .put("distributor", r.distributor)
                    .put("active", r.active));
        }
        return found;
    }

    /** The registration token belongs to, null for none. */
    static synchronized Registration find(Context context, String token) {
        SharedPreferences store = store(context);
        for (String instance : store.getAll().keySet()) {
            Registration r = parse(instance, store.getString(instance, null));
            if (r != null && r.token.equals(token)) return r;
        }
        return null;
    }

    /** Records that r's distributor gave it an endpoint. */
    static synchronized void activate(Context context, Registration r) {
        if (!r.active) save(context, new Registration(r.instance, r.token, r.distributor, true));
    }

    /** Removes r, whose token is not used again. */
    static synchronized void forget(Context context, Registration r) {
        store(context).edit().remove(r.instance).apply();
    }

    private static void send(Context context, Registration r, Intent intent) {
        intent.setPackage(r.distributor);
        intent.putExtra("token", r.token);
        // The distributor reads who asks from the identity shared with it, and before Android 14 from this intent's creator.
        intent.putExtra("pi", PendingIntent.getBroadcast(context, 0, new Intent("org.unifiedpush.dummy_app"), PendingIntent.FLAG_IMMUTABLE));
        if (Build.VERSION.SDK_INT >= 34) {
            context.sendBroadcast(intent, null, BroadcastOptions.makeBasic().setShareIdentityEnabled(true).toBundle());
        } else {
            context.sendBroadcast(intent);
        }
    }

    private static SharedPreferences store(Context context) {
        return context.getSharedPreferences(STORE, Context.MODE_PRIVATE);
    }

    private static void save(Context context, Registration r) {
        try {
            JSONObject o = new JSONObject().put("token", r.token).put("distributor", r.distributor).put("active", r.active);
            store(context).edit().putString(r.instance, o.toString()).apply();
        } catch (JSONException impossible) {
            throw new AssertionError(impossible);
        }
    }

    private static Registration parse(String instance, String saved) {
        if (saved == null) return null;
        try {
            JSONObject o = new JSONObject(saved);
            return new Registration(instance, o.optString("token"), o.optString("distributor"), o.optBoolean("active"));
        } catch (JSONException e) {
            return null;
        }
    }
}
