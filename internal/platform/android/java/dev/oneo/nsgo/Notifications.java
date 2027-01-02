package dev.oneo.nsgo;

import android.app.Activity;
import android.app.AlarmManager;
import android.app.Notification;
import android.app.NotificationChannel;
import android.app.NotificationManager;
import android.app.PendingIntent;
import android.app.RemoteInput;
import android.content.Context;
import android.content.Intent;
import android.content.SharedPreferences;
import android.content.pm.PackageManager;
import android.graphics.Bitmap;
import android.graphics.BitmapFactory;
import android.graphics.drawable.Icon;
import android.media.AudioAttributes;
import android.media.RingtoneManager;
import android.net.Uri;
import android.os.Build;
import android.os.Bundle;
import android.provider.Settings;
import android.service.notification.StatusBarNotification;
import android.webkit.MimeTypeMap;
import java.io.File;
import java.io.FileOutputStream;
import java.io.IOException;
import java.io.InputStream;
import java.io.OutputStream;
import java.lang.ref.WeakReference;
import java.nio.charset.StandardCharsets;
import java.security.MessageDigest;
import java.security.NoSuchAlgorithmException;
import java.util.Calendar;
import java.util.Map;
import org.json.JSONArray;
import org.json.JSONException;
import org.json.JSONObject;

/**
 * System notifications through NotificationManager, as core's
 * ShowNotification: a channel for those with the system's sound and one
 * for silent ones, POST_NOTIFICATIONS asked from API 33 where the app's
 * manifest asks for it, and a press that brings the app's activity back
 * with the notification's ID. Android has no badge count of its own:
 * launchers mark an app with notifications showing, and the count goes
 * with those shown after it is set.
 *
 * A notification's actions are its buttons, whose presses are broadcasts to NotificationReceiver, a reply's with a RemoteInput: they reach the running Go process without bringing the app's activity back, and while the app does not run they wait in its preferences until it next starts.
 *
 * A notification with a sound of the app's, a file in its assets, goes to a channel of that sound's, as a channel's sound is the system's to keep: the file is copied out of the APK into the app's files and handed to the system UI, which plays it, through FileProvider.
 *
 * A notification scheduled for later is kept in the app's preferences and shown by an AlarmManager alarm, which NotificationReceiver hears without starting the app's Go: inexact by default, as setAndAllowWhileIdle may defer it within Doze's windows, and exact where the app's manifest asks for SCHEDULE_EXACT_ALARM or USE_EXACT_ALARM and the system lets it. A repeated one sets its next alarm as it shows. Android forgets alarms on a reboot and a force stop, so the receiver sets them again after a boot and the runtime as the app starts.
 */
final class Notifications {
    private Notifications() {}

    static final String PERMISSION = "android.permission.POST_NOTIFICATIONS";
    static final int PERMISSION_REQUEST = 0x6e79;
    /** The extra of the intent a press starts the activity with: the notification's ID. */
    static final String EXTRA = "dev.oneo.nsgo.notification";
    private static final String CHANNEL = "nsgo", SILENT = "nsgo.silent", SOUND = "nsgo.sound.", CUSTOM = "nsgo.ch.";
    private static final String PREFS = "nsgo.notifications", ASKED = "asked", CUSTOM_CHANNELS = "custom_channels";
    /** The preferences the scheduled notifications are kept in, by ID, and the action of their alarms' broadcasts. */
    private static final String PENDING = "nsgo.notifications.pending";
    static final String ALARM = "dev.oneo.nsgo.NOTIFICATION_ALARM";
    /** The broadcast of an action's press, the extra naming the action and the key of a reply's text. */
    static final String ACTION = "dev.oneo.nsgo.NOTIFICATION_ACTION";
    private static final String EXTRA_ACTION = "dev.oneo.nsgo.notification.action", REPLY = "dev.oneo.nsgo.notification.reply";
    /** The preferences the actions chosen while the app did not run wait in. */
    private static final String RESPONSES = "nsgo.notifications.responses", KEPT = "kept";
    /** The view whose engine hears the actions chosen: the activity's, once it mounts. */
    static WeakReference<NsgoView> listener;
    /** How a scheduled notification repeats, as the driver's NotificationRepeat. */
    private static final int ONCE = 0, DAILY = 1, WEEKLY = 2;

    /** The count ITEM_BADGE set, which the notifications shown after it carry. */
    static int badge;

    /** Whether the app may show notifications, as core.NotificationPermission. */
    static int permission(Context context) {
        NotificationManager manager = context.getSystemService(NotificationManager.class);
        if (manager == null) return Protocol.NOTIFICATIONS_UNAVAILABLE;
        if (Build.VERSION.SDK_INT >= 33
                && context.checkSelfPermission(PERMISSION) != PackageManager.PERMISSION_GRANTED) {
            return asked(context) ? Protocol.NOTIFICATIONS_DENIED : Protocol.NOTIFICATIONS_NOT_ASKED;
        }
        return manager.areNotificationsEnabled() ? Protocol.NOTIFICATIONS_GRANTED : Protocol.NOTIFICATIONS_DENIED;
    }

    /**
     * Whether a request for the permission needs the system's prompt: from
     * API 33, not asked yet, with the permission in the app's manifest.
     * Without it in the manifest the system refuses at once.
     */
    static boolean needsPrompt(Context context) {
        if (permission(context) != Protocol.NOTIFICATIONS_NOT_ASKED) return false;
        if (!declares(context)) {
            markAsked(context);
            return false;
        }
        return true;
    }

    static void markAsked(Context context) {
        context.getSharedPreferences(PREFS, Context.MODE_PRIVATE).edit().putBoolean(ASKED, true).apply();
    }

    private static boolean asked(Context context) {
        SharedPreferences prefs = context.getSharedPreferences(PREFS, Context.MODE_PRIVATE);
        return prefs.getBoolean(ASKED, false);
    }

    private static boolean declares(Context context) {
        return declares(context, PERMISSION);
    }

    /** Whether the app's manifest asks for permission. */
    private static boolean declares(Context context, String permission) {
        try {
            String[] asked = context.getPackageManager()
                    .getPackageInfo(context.getPackageName(), PackageManager.GET_PERMISSIONS).requestedPermissions;
            return asked != null && java.util.Arrays.asList(asked).contains(permission);
        } catch (PackageManager.NameNotFoundException e) {
            return false;
        }
    }

    /** Shows a notification now, replacing one of its ID, shown or scheduled; whether the system took it. */
    static boolean showNow(Context context, Activity activity, String id, String title, String body, boolean silent, String actions, String sound) {
        return showNow(context, activity, id, title, body, silent, actions, sound, null, null);
    }

    /** Shows a notification now with an optional encoded icon and image, replacing one of its ID, shown or scheduled; whether the system took it. */
    static boolean showNow(Context context, Activity activity, String id, String title, String body, boolean silent, String actions, String sound, byte[] icon, byte[] image) {
        unschedule(context, id);
        return show(context, activity, id, title, body, silent, actions, sound, decodeBitmap(icon, LARGE_ICON_MAX_SIDE), decodeBitmap(image, PICTURE_MAX_SIDE));
    }

    /** Shows a notification, replacing one of its ID; whether the system took it. */
    static boolean show(Context context, Activity activity, String id, String title, String body, boolean silent, String actions, String sound) {
        return show(context, activity, id, title, body, silent, actions, sound, null, null);
    }

    /** Shows a notification with an optional large icon and big picture, replacing one of its ID; whether the system took it. */
    static boolean show(Context context, Activity activity, String id, String title, String body, boolean silent, String actions, String sound, Bitmap largeIcon, Bitmap picture) {
        NotificationManager manager = context.getSystemService(NotificationManager.class);
        if (manager == null || permission(context) != Protocol.NOTIFICATIONS_GRANTED) return false;
        try {
            JSONObject options = actions != null && actions.startsWith("{") ? new JSONObject(actions) : null;
            JSONObject channelSpec = options == null ? null : options.optJSONObject("channel");
            String channel = resolveChannel(context, manager, silent, sound, channelSpec);
            int icon = context.getApplicationInfo().icon;
            if (icon == 0) icon = android.R.drawable.ic_dialog_info;
            Notification.Builder b = new Notification.Builder(context, channel)
                    .setSmallIcon(icon)
                    .setContentTitle(title)
                    .setAutoCancel(true)
                    .setContentIntent(pressIntent(context, activity, id));
            if (!body.isEmpty()) b.setContentText(body);
            if (largeIcon != null) b.setLargeIcon(largeIcon);
            // Expanded, the picture takes the large icon's place.
            if (picture != null) b.setStyle(new Notification.BigPictureStyle().bigPicture(picture).bigLargeIcon((Bitmap) null));
            if (badge > 0) b.setNumber(badge);
            if (options != null) addActions(context, b, id, options.getJSONArray("actions"), icon);
            else if (actions != null && !actions.isEmpty()) addActions(context, b, id, new JSONArray(actions), icon);
            JSONObject conversation = options == null ? null : options.optJSONObject("conversation");
            if (conversation == null) manager.notify(id, 0, b.build());
            else ConversationNotifications.show(context, manager, b, id, conversation, icon, channel);
        } catch (JSONException | RuntimeException e) {
            return false;
        }
        return true;
    }

    private static String resolveChannel(Context context, NotificationManager manager, boolean silent, String sound, JSONObject spec) {
        String channel;
        if (silent) {
            channel = SILENT;
        } else {
            channel = soundChannel(context, manager, sound);
            if (channel == null) channel = customChannel(context, manager, spec);
            if (channel == null) channel = CHANNEL;
        }
        if (manager.getNotificationChannel(channel) == null) {
            NotificationChannel c = new NotificationChannel(channel, silent ? "Silent notifications" : "Notifications",
                    silent ? NotificationManager.IMPORTANCE_LOW : NotificationManager.IMPORTANCE_DEFAULT);
            manager.createNotificationChannel(c);
        }
        return channel;
    }

    /**
     * Resolves or creates an app-defined channel under nsgo.ch.<ID>.
     * For upgraded installs whose legacy default channel was disabled, lowered,
     * silenced, or assigned a custom sound before custom channels were enabled,
     * returns null so those system settings stay in effect.
     */
    private static String customChannel(Context context, NotificationManager manager, JSONObject spec) {
        if (spec == null) return null;
        String id = spec.optString("ID");
        if (id.isEmpty()) return null;
        String name = spec.optString("Name");
        if (name.isEmpty()) name = id;
        String channelId = CUSTOM + id;
        NotificationChannel existing = manager.getNotificationChannel(channelId);
        if (existing != null) {
            CharSequence current = existing.getName();
            if (current == null || !name.contentEquals(current)) {
                manager.createNotificationChannel(new NotificationChannel(channelId, name, existing.getImportance()));
            }
            return channelId;
        }
        if (!allowCustomChannels(context, manager)) return null;
        boolean high = spec.optBoolean("High");
        NotificationChannel c = new NotificationChannel(channelId, name,
                high ? NotificationManager.IMPORTANCE_HIGH : NotificationManager.IMPORTANCE_DEFAULT);
        if (high) c.enableVibration(true);
        manager.createNotificationChannel(c);
        return channelId;
    }

    private static boolean allowCustomChannels(Context context, NotificationManager manager) {
        SharedPreferences prefs = context.getSharedPreferences(PREFS, Context.MODE_PRIVATE);
        if (prefs.getBoolean(CUSTOM_CHANNELS, false)) return true;
        java.util.List<NotificationChannel> all = manager.getNotificationChannels();
        if (all != null) {
            for (NotificationChannel c : all) {
                if (c.getId() != null && c.getId().startsWith(CUSTOM)) {
                    prefs.edit().putBoolean(CUSTOM_CHANNELS, true).apply();
                    return true;
                }
            }
        }
        NotificationChannel legacy = manager.getNotificationChannel(CHANNEL);
        if (legacy != null && (legacy.getImportance() < NotificationManager.IMPORTANCE_DEFAULT
                || !isDefaultSound(context, legacy.getSound()))) {
            return false;
        }
        prefs.edit().putBoolean(CUSTOM_CHANNELS, true).apply();
        return true;
    }

    private static boolean isDefaultSound(Context context, Uri sound) {
        if (sound == null || Uri.EMPTY.equals(sound)) return false;
        if (Settings.System.DEFAULT_NOTIFICATION_URI.equals(sound)) return true;
        try {
            Uri actual = RingtoneManager.getActualDefaultRingtoneUri(context, RingtoneManager.TYPE_NOTIFICATION);
            return actual != null && actual.equals(sound);
        } catch (RuntimeException e) {
            return false;
        }
    }

    /**
     * Removes the notification called id, if it still shows, keeps it from showing if it is scheduled, and with an empty id every one show posted or scheduled, those of earlier runs included. It leaves the app's other notifications, such as Live Updates' and foreground services', which cancelAll would end.
     */
    static void close(Context context, String id) {
        if (id.isEmpty()) {
            for (String scheduled : pending(context).getAll().keySet()) unschedule(context, scheduled);
        } else {
            unschedule(context, id);
        }
        NotificationManager manager = context.getSystemService(NotificationManager.class);
        if (manager == null) return;
        if (!id.isEmpty()) {
            manager.cancel(id, 0);
            ConversationNotifications.cleanSummaries(context, id);
            return;
        }
        for (StatusBarNotification shown : manager.getActiveNotifications()) {
            String channel = shown.getNotification().getChannelId();
            if (CHANNEL.equals(channel) || SILENT.equals(channel)
                    || (channel != null && (channel.startsWith(SOUND) || channel.startsWith(CUSTOM)))) {
                manager.cancel(shown.getTag(), shown.getId());
            }
        }
    }

    /**
     * Schedules a notification to show at at, in Unix milliseconds, and again each day or week after as repeat says, replacing a scheduled one of its ID; whether the system took it, which needs the permission now.
     */
    static boolean schedule(Context context, String id, String title, String body, boolean silent, String actions, String sound, long at, int repeat) {
        return schedule(context, id, title, body, silent, actions, sound, at, repeat, null, null);
    }

    /** Schedules a notification with an optional encoded icon and image. */
    static boolean schedule(Context context, String id, String title, String body, boolean silent, String actions, String sound, long at, int repeat, byte[] icon, byte[] image) {
        if (permission(context) != Protocol.NOTIFICATIONS_GRANTED) return false;
        String iconFile = saveScheduledImage(context, id, ICON_FILE, icon);
        String imageFile = saveScheduledImage(context, id, IMAGE_FILE, image);
        JSONObject n = new JSONObject();
        try {
            n.put("title", title).put("body", body).put("silent", silent).put("actions", actions).put("sound", sound).put("at", at).put("repeat", repeat);
            if (iconFile != null) n.put("iconFile", iconFile);
            if (imageFile != null) n.put("imageFile", imageFile);
        } catch (JSONException e) {
            deleteScheduledImages(context, id);
            return false;
        }
        pending(context).edit().putString(id, n.toString()).commit();
        return arm(context, id, at);
    }

    /** Takes the notification called id off the schedule, if it is on it. */
    private static void unschedule(Context context, String id) {
        deleteScheduledImages(context, id);
        SharedPreferences prefs = pending(context);
        if (!prefs.contains(id)) return;
        prefs.edit().remove(id).commit();
        AlarmManager alarms = context.getSystemService(AlarmManager.class);
        PendingIntent alarm = PendingIntent.getBroadcast(context, 0, alarmIntent(context, id),
                PendingIntent.FLAG_NO_CREATE | PendingIntent.FLAG_IMMUTABLE);
        if (alarms != null && alarm != null) {
            alarms.cancel(alarm);
            alarm.cancel();
        }
    }

    /** Shows the scheduled notification called id, whose alarm went off, and sets its next alarm if it repeats. */
    static void fire(Context context, String id) {
        JSONObject n = scheduled(context, id);
        if (n == null) return;
        Bitmap largeIcon = decodeBitmapFile(n.optString("iconFile"), LARGE_ICON_MAX_SIDE);
        Bitmap picture = decodeBitmapFile(n.optString("imageFile"), PICTURE_MAX_SIDE);
        show(context, null, id, n.optString("title"), n.optString("body"), n.optBoolean("silent"), n.optString("actions"), n.optString("sound"), largeIcon, picture);
        next(context, id, n, System.currentTimeMillis());
    }

    /**
     * Sets the alarms of every scheduled notification again, as after a reboot or a force stop: one whose time passed meanwhile shows now, and a repeated one goes on from its next time.
     */
    static void rearm(Context context) {
        long now = System.currentTimeMillis();
        for (Map.Entry<String, ?> e : pending(context).getAll().entrySet()) {
            JSONObject n = scheduled(context, e.getKey());
            if (n == null) continue;
            long at = n.optLong("at");
            if (at > now) {
                arm(context, e.getKey(), at);
            } else if (n.optInt("repeat") == ONCE) {
                fire(context, e.getKey());
            } else {
                next(context, e.getKey(), n, now);
            }
        }
    }

    /** Moves a notification that showed to its next time after now, or off the schedule if it shows once. */
    private static void next(Context context, String id, JSONObject n, long now) {
        int repeat = n.optInt("repeat");
        if (repeat == ONCE) {
            pending(context).edit().remove(id).commit();
            deleteScheduledImages(context, id);
            return;
        }
        // The calendar keeps the time of day across daylight saving's changes.
        Calendar at = Calendar.getInstance();
        at.setTimeInMillis(n.optLong("at"));
        while (at.getTimeInMillis() <= now) at.add(repeat == WEEKLY ? Calendar.WEEK_OF_YEAR : Calendar.DAY_OF_YEAR, 1);
        try {
            n.put("at", at.getTimeInMillis());
        } catch (JSONException e) {
            return;
        }
        pending(context).edit().putString(id, n.toString()).commit();
        arm(context, id, at.getTimeInMillis());
    }

    /** Sets the alarm of the notification called id for at: exact where the app may, else inexact. */
    private static boolean arm(Context context, String id, long at) {
        AlarmManager alarms = context.getSystemService(AlarmManager.class);
        if (alarms == null) return false;
        PendingIntent alarm = PendingIntent.getBroadcast(context, 0, alarmIntent(context, id),
                PendingIntent.FLAG_UPDATE_CURRENT | PendingIntent.FLAG_IMMUTABLE);
        try {
            if (exact(context, alarms)) {
                alarms.setExactAndAllowWhileIdle(AlarmManager.RTC_WAKEUP, at, alarm);
                return true;
            }
        } catch (SecurityException e) {
            // The user took the exact alarms' access away meanwhile.
        }
        alarms.setAndAllowWhileIdle(AlarmManager.RTC_WAKEUP, at, alarm);
        return true;
    }

    /** Whether the app may set exact alarms: it asks for them in its manifest and, from Android 12, the system grants them. */
    private static boolean exact(Context context, AlarmManager alarms) {
        if (!declares(context, "android.permission.SCHEDULE_EXACT_ALARM") && !declares(context, "android.permission.USE_EXACT_ALARM")) {
            return false;
        }
        return Build.VERSION.SDK_INT < 31 || alarms.canScheduleExactAlarms();
    }

    /** The broadcast an alarm sends NotificationReceiver: the notification's ID in its data, so each ID has an alarm of its own. */
    private static Intent alarmIntent(Context context, String id) {
        return new Intent(ALARM, Uri.fromParts("nsgo-notification", id, null), context, NotificationReceiver.class);
    }

    private static SharedPreferences pending(Context context) {
        return context.getSharedPreferences(PENDING, Context.MODE_PRIVATE);
    }

    /** The scheduled notification called id, null if none is. */
    private static JSONObject scheduled(Context context, String id) {
        String kept = pending(context).getString(id, null);
        if (kept == null) return null;
        try {
            return new JSONObject(kept);
        } catch (JSONException e) {
            return null;
        }
    }

    /**
     * Adds a notification's actions, the JSON array the engine sends, as its buttons: each a broadcast to NotificationReceiver with the notification's ID and its own, whose data keeps every pair's intent apart, and a reply's with a RemoteInput, whose intent the system must be able to fill in.
     */
    private static void addActions(Context context, Notification.Builder b, String id, JSONArray list, int icon) {
        for (int i = 0; i < list.length(); i++) {
            JSONObject a = list.optJSONObject(i);
            if (a == null) continue;
            String action = a.optString("id"), title = a.optString("title");
            boolean reply = a.optBoolean("reply");
            Intent intent = new Intent(ACTION, new Uri.Builder().scheme("nsgo-notification-action").appendPath(id).appendPath(action).build(),
                    context, NotificationReceiver.class);
            intent.putExtra(EXTRA, id).putExtra(EXTRA_ACTION, action);
            int flags = PendingIntent.FLAG_UPDATE_CURRENT;
            if (!reply) {
                flags |= PendingIntent.FLAG_IMMUTABLE;
            } else if (Build.VERSION.SDK_INT >= 31) {
                flags |= PendingIntent.FLAG_MUTABLE;
            }
            Notification.Action.Builder ab = new Notification.Action.Builder(Icon.createWithResource(context, icon), title,
                    PendingIntent.getBroadcast(context, 0, intent, flags));
            if (reply) {
                String hint = a.optString("placeholder");
                ab.addRemoteInput(new RemoteInput.Builder(REPLY).setLabel(hint.isEmpty() ? title : hint).build());
            }
            b.addAction(ab.build());
        }
    }

    /**
     * Hears the press of a notification's action, NotificationReceiver's broadcast: takes the notification away, as the press answered it, and hands the action and the reply typed to the activity's view while its engine runs, or keeps them for the next start.
     */
    static void acted(Context context, Intent intent) {
        String id = intent.getStringExtra(EXTRA), action = intent.getStringExtra(EXTRA_ACTION);
        if (id == null || action == null) return;
        String text = "";
        Bundle input = RemoteInput.getResultsFromIntent(intent);
        CharSequence typed = input == null ? null : input.getCharSequence(REPLY);
        if (typed != null) text = typed.toString();
        NotificationManager manager = context.getSystemService(NotificationManager.class);
        if (manager != null) {
            manager.cancel(id, 0);
            ConversationNotifications.cleanSummaries(context, id);
        }
        NsgoView view = listener == null ? null : listener.get();
        if (view != null && view.notificationAction(id, action, text)) return;
        SharedPreferences prefs = context.getSharedPreferences(RESPONSES, Context.MODE_PRIVATE);
        try {
            JSONArray kept = new JSONArray(prefs.getString(KEPT, "[]"));
            kept.put(new JSONObject().put("id", id).put("action", action).put("text", text));
            prefs.edit().putString(KEPT, kept.toString()).commit();
        } catch (JSONException e) {
            // A response that cannot be kept is lost, as one of a stopped app would be.
        }
    }

    /** Makes view the one that hears actions chosen, handing it those chosen while the app did not run. */
    static void listen(Context context, NsgoView view) {
        listener = new WeakReference<>(view);
        SharedPreferences prefs = context.getSharedPreferences(RESPONSES, Context.MODE_PRIVATE);
        String kept = prefs.getString(KEPT, null);
        if (kept == null) return;
        prefs.edit().remove(KEPT).commit();
        try {
            JSONArray list = new JSONArray(kept);
            for (int i = 0; i < list.length(); i++) {
                JSONObject r = list.getJSONObject(i);
                view.notificationAction(r.optString("id"), r.optString("action"), r.optString("text"));
            }
        } catch (JSONException e) {
            // Unreadable responses are dropped.
        }
    }

    /**
     * The channel of the sound file in the app's assets, made the first time with the file's sound and named after the file, or null for no file or one the app does not ship, which plays the default. The system UI plays the file, which FileProvider serves it from a copy in the app's files, written again after the app's updates.
     */
    private static String soundChannel(Context context, NotificationManager manager, String sound) {
        if (sound == null || sound.isEmpty()) return null;
        String channel;
        try {
            byte[] hash = MessageDigest.getInstance("SHA-256").digest(sound.getBytes(StandardCharsets.UTF_8));
            StringBuilder b = new StringBuilder(SOUND);
            for (int i = 0; i < 8; i++) b.append(String.format("%02x", hash[i]));
            channel = b.toString();
        } catch (NoSuchAlgorithmException e) {
            return null;
        }
        Uri uri;
        try {
            uri = soundUri(context, sound);
        } catch (IOException | PackageManager.NameNotFoundException e) {
            return null;
        }
        if (manager.getNotificationChannel(channel) == null) {
            String name = sound.substring(sound.lastIndexOf('/') + 1);
            if (name.lastIndexOf('.') > 0) name = name.substring(0, name.lastIndexOf('.'));
            NotificationChannel c = new NotificationChannel(channel, name, NotificationManager.IMPORTANCE_DEFAULT);
            c.setSound(uri, new AudioAttributes.Builder().setUsage(AudioAttributes.USAGE_NOTIFICATION)
                    .setContentType(AudioAttributes.CONTENT_TYPE_SONIFICATION).build());
            manager.createNotificationChannel(c);
        }
        return channel;
    }

    /** The URI the system UI reads the sound file path of the app's assets through. */
    private static Uri soundUri(Context context, String path) throws IOException, PackageManager.NameNotFoundException {
        File copy = new File(context.getFilesDir(), "nsgo-sounds/" + path);
        long updated = context.getPackageManager().getPackageInfo(context.getPackageName(), 0).lastUpdateTime;
        if (!copy.exists() || copy.lastModified() < updated) {
            copy.getParentFile().mkdirs();
            File tmp = new File(copy.getPath() + ".tmp");
            try (InputStream in = context.getAssets().open(path); OutputStream out = new FileOutputStream(tmp)) {
                byte[] buf = new byte[64 * 1024];
                for (int n; (n = in.read(buf)) > 0; ) out.write(buf, 0, n);
            }
            if (!tmp.renameTo(copy)) throw new IOException("cannot keep " + copy);
        }
        String ext = MimeTypeMap.getFileExtensionFromUrl(copy.getName());
        String mime = ext == null ? null : MimeTypeMap.getSingleton().getMimeTypeFromExtension(ext.toLowerCase(java.util.Locale.ROOT));
        Uri uri = FileProvider.uri(context, copy, copy.getName(), mime != null ? mime : "audio/*");
        context.grantUriPermission("com.android.systemui", uri, Intent.FLAG_GRANT_READ_URI_PERMISSION);
        return uri;
    }

    /**
     * The intent a press sends: the app's activity, brought back if it
     * runs, with the notification's ID.
     */
    static PendingIntent pressIntent(Context context, Activity activity, String id) {
        Intent intent = activity != null ? new Intent(context, activity.getClass())
                : context.getPackageManager().getLaunchIntentForPackage(context.getPackageName());
        if (intent == null) intent = new Intent();
        intent.setPackage(context.getPackageName());
        // PendingIntent ignores extras when matching an earlier intent. The
        // complete ID keeps Java hash collisions from redirecting a press.
        intent.setData(Uri.fromParts("nsgo-notification", id, null));
        intent.putExtra(EXTRA, id);
        intent.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK | Intent.FLAG_ACTIVITY_SINGLE_TOP | Intent.FLAG_ACTIVITY_CLEAR_TOP);
        return PendingIntent.getActivity(context, id.hashCode(), intent,
                PendingIntent.FLAG_UPDATE_CURRENT | PendingIntent.FLAG_IMMUTABLE);
    }

    private static final int LARGE_ICON_MAX_SIDE = 512;
    /** Bounds a big picture, which Android shows at most the notification's width and about half as high. */
    private static final int PICTURE_MAX_SIDE = 1024;

    private static int sampleSize(int width, int height, int maxSide) {
        int sample = 1;
        while (width / (sample * 2) >= maxSide || height / (sample * 2) >= maxSide) {
            sample *= 2;
        }
        return sample;
    }

    static Bitmap decodeBitmap(byte[] data, int maxSide) {
        if (data == null || data.length == 0) return null;
        try {
            BitmapFactory.Options bounds = new BitmapFactory.Options();
            bounds.inJustDecodeBounds = true;
            BitmapFactory.decodeByteArray(data, 0, data.length, bounds);
            if (bounds.outWidth <= 0 || bounds.outHeight <= 0) return null;
            BitmapFactory.Options opts = new BitmapFactory.Options();
            opts.inSampleSize = sampleSize(bounds.outWidth, bounds.outHeight, maxSide);
            return Upright.turn(BitmapFactory.decodeByteArray(data, 0, data.length, opts), data);
        } catch (RuntimeException e) {
            return null;
        }
    }

    private static Bitmap decodeBitmapFile(String path, int maxSide) {
        if (path == null || path.isEmpty()) return null;
        File f = new File(path);
        if (!f.isFile()) return null;
        try {
            BitmapFactory.Options bounds = new BitmapFactory.Options();
            bounds.inJustDecodeBounds = true;
            BitmapFactory.decodeFile(path, bounds);
            if (bounds.outWidth <= 0 || bounds.outHeight <= 0) return null;
            BitmapFactory.Options opts = new BitmapFactory.Options();
            opts.inSampleSize = sampleSize(bounds.outWidth, bounds.outHeight, maxSide);
            return Upright.turn(BitmapFactory.decodeFile(path, opts), f);
        } catch (RuntimeException e) {
            return null;
        }
    }

    /** The extensions of a scheduled notification's staged icon and image. */
    private static final String ICON_FILE = ".icon", IMAGE_FILE = ".img";

    private static File scheduledImageFile(Context context, String id, String kind) {
        try {
            byte[] hash = MessageDigest.getInstance("SHA-256").digest(id.getBytes(StandardCharsets.UTF_8));
            StringBuilder name = new StringBuilder();
            for (int i = 0; i < 16; i++) name.append(String.format("%02x", hash[i]));
            name.append(kind);
            return new File(new File(context.getFilesDir(), "nsgo-notification-images"), name.toString());
        } catch (NoSuchAlgorithmException e) {
            return null;
        }
    }

    private static String saveScheduledImage(Context context, String id, String kind, byte[] image) {
        File dst = scheduledImageFile(context, id, kind);
        if (dst == null) return null;
        if (image == null || image.length == 0) {
            dst.delete();
            return null;
        }
        File dir = dst.getParentFile();
        if (dir != null) dir.mkdirs();
        File tmp = new File(dst.getPath() + ".tmp");
        try (FileOutputStream out = new FileOutputStream(tmp)) {
            out.write(image);
        } catch (IOException e) {
            tmp.delete();
            return null;
        }
        if (!tmp.renameTo(dst)) {
            tmp.delete();
            return null;
        }
        return dst.getPath();
    }

    private static void deleteScheduledImages(Context context, String id) {
        for (String kind : new String[] {ICON_FILE, IMAGE_FILE}) {
            File dst = scheduledImageFile(context, id, kind);
            if (dst != null) dst.delete();
        }
    }
}
