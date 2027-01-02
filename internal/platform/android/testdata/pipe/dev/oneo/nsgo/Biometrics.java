package dev.oneo.nsgo;

import android.app.Activity;
import android.content.Context;
import java.util.function.IntConsumer;

/** Stand-in biometrics answering availability without an Activity and BIOMETRIC_UNAVAILABLE on authenticate without one. */
final class Biometrics {
    static volatile int enrolledKind = Protocol.BIOMETRIC_FINGERPRINT;
    static volatile boolean credentialAvailable = true;

    static int availability(Context context) {
        return enrolledKind;
    }

    static boolean deviceCredentialAvailable(Context context) {
        return credentialAvailable;
    }

    static void authenticate(Context context, Activity activity, String reason, boolean allowDeviceCredential, IntConsumer onResult) {
        if (!PermissionPrompts.usable(activity)) {
            onResult.accept(Protocol.BIOMETRIC_UNAVAILABLE);
            return;
        }
        onResult.accept(Protocol.BIOMETRIC_SUCCESS);
    }
}
