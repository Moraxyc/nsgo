package dev.oneo.nsgo;

import android.content.Context;

final class Overlays {
    static volatile int state = Protocol.OVERLAY_DENIED;

    static int permission(Context context) {
        return state;
    }
}
