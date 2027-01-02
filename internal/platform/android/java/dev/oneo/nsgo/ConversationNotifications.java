package dev.oneo.nsgo;

import android.app.Notification;
import android.app.Notification.MessagingStyle;
import android.app.Notification.MessagingStyle.Message;
import android.app.NotificationChannel;
import android.app.NotificationManager;
import android.app.PendingIntent;
import android.app.Person;
import android.content.Context;
import android.content.Intent;
import android.net.Uri;
import android.service.notification.StatusBarNotification;
import java.util.HashSet;
import java.util.LinkedHashMap;
import org.json.JSONArray;
import org.json.JSONObject;

/** History belongs to the visible notification, not to the lifetime of the app process. */
final class ConversationNotifications {
    private ConversationNotifications() {}

    static final String DISMISSED = "dev.oneo.nsgo.CONVERSATION_DISMISSED";
    private static final String MESSAGE_ID = "dev.oneo.nsgo.messageID";
    private static final String PREFIX = "nsgo.chat:";
    private static final int SUMMARY = 1;

    static void show(Context context, NotificationManager manager, Notification.Builder child,
                     String id, JSONObject chat, int icon, String channel) {
        String groupID = chat.optString("GroupID");
        String group = PREFIX + groupID;
        Notification previous = null;
        boolean sibling = false, summary = false;
        String summaryChannel = channel;
        int summaryImportance = channelImportance(manager, channel);
        for (StatusBarNotification item : manager.getActiveNotifications()) {
            Notification n = item.getNotification();
            if (item.getId() == 0 && id.equals(item.getTag())) previous = n;
            else if (group.equals(n.getGroup())) {
                if (item.getId() == SUMMARY) summary = true;
                else {
                    sibling = true;
                    String otherChannel = n.getChannelId();
                    int otherImportance = channelImportance(manager, otherChannel);
                    if (otherImportance > summaryImportance) {
                        summaryImportance = otherImportance;
                        summaryChannel = otherChannel;
                    }
                }
            }
        }
        child.setCategory(Notification.CATEGORY_MESSAGE);
        JSONArray messages = chat.optJSONArray("Messages");
        if (messages != null && messages.length() > 0) {
            messagingStyle(context, child, chat, messages, previous);
        }
        if (!groupID.isEmpty()) {
            Intent dismissed = new Intent(DISMISSED, Uri.fromParts("nsgo-dismissed", id, null),
                    context, NotificationReceiver.class);
            child.setGroup(group).setGroupAlertBehavior(Notification.GROUP_ALERT_CHILDREN)
                    .setDeleteIntent(PendingIntent.getBroadcast(context, 0, dismissed, PendingIntent.FLAG_IMMUTABLE));
        }
        manager.notify(id, 0, child.build());
        // Cancelling a summary cancels its children too. Keep it until the last child leaves.
        if (!groupID.isEmpty() && (sibling || summary)) {
            Notification header = new Notification.Builder(context, summaryChannel)
                    .setSmallIcon(icon).setContentTitle(chat.optString("GroupTitle"))
                    .setContentIntent(Notifications.pressIntent(context, null, groupID))
                    .setGroup(group).setGroupSummary(true).setOnlyAlertOnce(true)
                    .setGroupAlertBehavior(Notification.GROUP_ALERT_CHILDREN).build();
            manager.notify(group, SUMMARY, header);
        }
    }

    private static int channelImportance(NotificationManager manager, String channel) {
        if (channel == null) return -1;
        NotificationChannel c = manager.getNotificationChannel(channel);
        return c == null ? -1 : c.getImportance();
    }

    private static void messagingStyle(Context context, Notification.Builder child, JSONObject chat,
                                       JSONArray messages, Notification previous) {
        LinkedHashMap<String, Message> history = new LinkedHashMap<>();
        if (previous != null && previous.extras.containsKey(Notification.EXTRA_MESSAGES)) {
            Notification.Style style = Notification.Builder.recoverBuilder(context, previous).getStyle();
            if (style instanceof MessagingStyle) {
                for (Message m : ((MessagingStyle) style).getMessages()) {
                    String key = m.getExtras().getString(MESSAGE_ID);
                    if (key != null) history.put(key, m);
                }
            }
        }
        String title = chat.optString("Title");
        String user = chat.optString("User");
        if (user.isEmpty()) user = context.getApplicationInfo().loadLabel(context.getPackageManager()).toString();
        MessagingStyle style = new MessagingStyle(new Person.Builder().setName(user).build())
                .setGroupConversation(!title.isEmpty());
        if (!title.isEmpty()) style.setConversationTitle(title);
        boolean fresh = false;
        for (int i = 0; i < messages.length(); i++) {
            JSONObject m = messages.optJSONObject(i);
            String key = m.optString("ID");
            Person sender = new Person.Builder().setName(m.optString("Sender")).setKey(m.optString("SenderID")).build();
            long time = m.optLong("UnixMilli");
            Message message = new Message(m.optString("Text"), time > 0 ? time : System.currentTimeMillis(), sender);
            message.getExtras().putString(MESSAGE_ID, key);
            if (history.put(key, message) == null) fresh = true;
        }
        for (Message m : history.values()) style.addMessage(m);
        child.setStyle(style).setOnlyAlertOnce(!fresh);
    }

    static void cleanSummaries(Context context, String removed) {
        NotificationManager manager = context.getSystemService(NotificationManager.class);
        if (manager == null) return;
        StatusBarNotification[] active = manager.getActiveNotifications();
        HashSet<String> groups = new HashSet<>();
        for (StatusBarNotification item : active) {
            if (item.getId() == 0 && !removed.equals(item.getTag())) groups.add(item.getNotification().getGroup());
        }
        for (StatusBarNotification item : active) {
            String group = item.getTag();
            if (item.getId() != SUMMARY || group == null || !group.startsWith(PREFIX)) continue;
            if (!groups.contains(group)) manager.cancel(group, SUMMARY);
        }
    }
}
