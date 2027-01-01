package dev.oneo.nsgo;

import android.app.Service;
import android.content.Intent;
import android.os.Binder;
import android.os.IBinder;

/** What a UnifiedPush distributor binds to for a few seconds as it sends a message, which raises the app to the foreground so that it may use the network while the device is idle. */
public final class PushRaiseService extends Service {
    @Override
    public IBinder onBind(Intent intent) {
        return new Binder();
    }
}
