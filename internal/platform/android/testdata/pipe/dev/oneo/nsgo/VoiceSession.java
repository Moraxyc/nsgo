package dev.oneo.nsgo;

import android.content.Context;

/** The JVM pipe tests exercise framing without Android voice services. */
final class VoiceSession {
    static final int PERMISSION_REQUEST = 2;
    static void message(Context context, NsgoEngine owner, byte[] payload) {}
    static void ownerEnded(NsgoEngine owner) {}
}
