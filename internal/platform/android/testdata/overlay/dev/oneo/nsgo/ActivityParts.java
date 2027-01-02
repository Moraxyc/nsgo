package dev.oneo.nsgo;

import android.app.Activity;
import android.content.Context;
import android.content.Intent;

/** What NsgoActivity names beside its view, doing nothing. */
final class AndroidHostDev {
    static AndroidHostDev open(NsgoActivity activity) { return null; }
    void close() {}
}

final class ConversationNotifications {
    static void cleanSummaries(Context context, String removed) {}
}

final class CrashReports {
    static void install(Context context) {}
}

final class IncomingShare {
    static void receive(Context context, NsgoView view, Intent intent, String mime) {}
}

final class Notifications {
    static final String EXTRA = "notification";
}

final class OpenedFiles {
    static boolean opens(Intent intent) { return false; }
    static void receive(Context context, NsgoView view, Intent intent, java.util.function.Predicate<Intent> declared) {}
}

final class Shortcuts {
    static final String ACTION = "shortcut";
    static String resolveLink(Activity activity, Intent intent) { return null; }
}

final class TestAgent {
    static final String EXTRA = "test", AUTOMATION_EXTRA = "automation";
}
