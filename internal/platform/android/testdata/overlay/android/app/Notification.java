package android.app;

import android.FakeSystem;
import android.content.Context;

public class Notification {
    public static final int FOREGROUND_SERVICE_IMMEDIATE = 1;
    public CharSequence title;
    public boolean ongoing;

    public static class Builder {
        private final Notification n = new Notification();
        public Builder(Context context, String channel) {}
        public Builder setSmallIcon(int icon) { return this; }
        public Builder setContentTitle(CharSequence title) { n.title = title; return this; }
        public Builder setOngoing(boolean ongoing) { n.ongoing = ongoing; return this; }
        public Builder setContentIntent(PendingIntent intent) { return this; }
        public Builder setForegroundServiceBehavior(int behavior) { FakeSystem.need(31); return this; }
        public Notification build() { return n; }
    }
}
