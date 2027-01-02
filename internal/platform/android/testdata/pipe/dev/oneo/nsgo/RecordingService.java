package dev.oneo.nsgo;

import android.content.Context;
import java.nio.charset.StandardCharsets;
import org.json.JSONObject;

/** A recorder that answers at once, and the microphone's permission, which a check grants. */
final class RecordingService {
    static final String PERMISSION = "microphone";
    static final int PERMISSION_REQUEST = 1;
    static volatile boolean granted;
    static volatile int devices;

    static void ownerEnded(NsgoEngine engine) {}
    static boolean granted(Context context) { return granted; }
    static boolean declared(Context context) { return true; }
    static byte[] state(Context context) { return ("state " + granted + " " + devices).getBytes(StandardCharsets.UTF_8); }
    static byte[] refusal(String type, long id, String code, String detail) {
        return (type + " " + id + " " + code).trim().getBytes(StandardCharsets.UTF_8);
    }
    static void start(Context context, NsgoEngine owner, JSONObject m) { answer(owner, "started " + m.optLong("id")); }
    static void startCapture(Context context, NsgoEngine owner, JSONObject m) { answer(owner, "capturing " + m.optLong("id")); }
    static void stop(NsgoEngine owner, long id) { answer(owner, "stopped " + id); }
    static void stopCapture(NsgoEngine owner, long id) { answer(owner, "capture stopped " + id); }
    static void taken(String path) {}

    private static void answer(NsgoEngine owner, String report) {
        owner.write(Protocol.RECORDING_REPORT, report.getBytes(StandardCharsets.UTF_8));
    }
}
