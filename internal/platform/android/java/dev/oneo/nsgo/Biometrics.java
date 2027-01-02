package dev.oneo.nsgo;

import android.app.Activity;
import android.content.Context;
import android.content.pm.PackageManager;
import android.hardware.biometrics.BiometricManager;
import android.hardware.biometrics.BiometricPrompt;
import android.os.Build;
import android.os.CancellationSignal;
import java.util.concurrent.Executor;
import java.util.concurrent.atomic.AtomicBoolean;
import java.util.function.IntConsumer;

/**
 * Biometric availability, device-credential availability and system authentication prompts on Android. Availability queries need only the application context; authentication needs a usable Activity and answers BIOMETRIC_UNAVAILABLE without one.
 */
final class Biometrics {
    private Biometrics() {}

    /** Returns the enrolled biometric kind, without showing a prompt. */
    static int availability(Context context) {
        if (Build.VERSION.SDK_INT < 28
                || context.checkSelfPermission("android.permission.USE_BIOMETRIC") != PackageManager.PERMISSION_GRANTED) {
            return Protocol.BIOMETRIC_NONE;
        }
        PackageManager pm = context.getPackageManager();
        if (Build.VERSION.SDK_INT >= 29) {
            BiometricManager manager = (BiometricManager) context.getSystemService(Context.BIOMETRIC_SERVICE);
            if (manager == null) return Protocol.BIOMETRIC_NONE;
            int state = Build.VERSION.SDK_INT >= 30
                    ? manager.canAuthenticate(BiometricManager.Authenticators.BIOMETRIC_STRONG)
                    : manager.canAuthenticate();
            if (state != BiometricManager.BIOMETRIC_SUCCESS) return Protocol.BIOMETRIC_NONE;
            // canAuthenticate does not say which kind is enrolled and FEATURE_FACE only says the hardware is there, so an enrolled fingerprint answers first; face is the best guess for a device with face hardware and no fingerprint enrolled.
            boolean fingerprint = pm.hasSystemFeature(PackageManager.FEATURE_FINGERPRINT);
            if (fingerprint && hasEnrolledFingerprints(context)) return Protocol.BIOMETRIC_FINGERPRINT;
            if (pm.hasSystemFeature(PackageManager.FEATURE_FACE)) return Protocol.BIOMETRIC_FACE;
            return fingerprint ? Protocol.BIOMETRIC_FINGERPRINT : Protocol.BIOMETRIC_NONE;
        }
        if (!pm.hasSystemFeature(PackageManager.FEATURE_FINGERPRINT)) return Protocol.BIOMETRIC_NONE;
        return hasEnrolledFingerprints(context) ? Protocol.BIOMETRIC_FINGERPRINT : Protocol.BIOMETRIC_NONE;
    }

    /** Says whether the device has a fingerprint enrolled, which FingerprintManager answers for USE_BIOMETRIC too. */
    @SuppressWarnings("deprecation")
    private static boolean hasEnrolledFingerprints(Context context) {
        android.hardware.fingerprint.FingerprintManager manager =
                (android.hardware.fingerprint.FingerprintManager) context.getSystemService(Context.FINGERPRINT_SERVICE);
        try {
            return manager != null && manager.isHardwareDetected() && manager.hasEnrolledFingerprints();
        } catch (SecurityException e) {
            return false;
        }
    }

    /** Returns whether a device credential (PIN, pattern, or password) is configured and usable with BiometricPrompt. */
    static boolean deviceCredentialAvailable(Context context) {
        if (Build.VERSION.SDK_INT < 29
                || context.checkSelfPermission("android.permission.USE_BIOMETRIC") != PackageManager.PERMISSION_GRANTED) {
            return false;
        }
        android.app.KeyguardManager km =
                (android.app.KeyguardManager) context.getSystemService(Context.KEYGUARD_SERVICE);
        return km != null && km.isDeviceSecure();
    }

    /**
     * Shows Android's biometric prompt on activity and reports its result once: success, a cancel by the user, the system or the prompt's button, locked out after too many failed attempts, unavailable when no usable activity is present or hardware/enrolment stops it, else a failure. When allowDeviceCredential is true on API 30+, BIOMETRIC_STRONG | DEVICE_CREDENTIAL is enabled (omitting the negative button as required by BiometricPrompt); on API 29, setDeviceCredentialAllowed(true) is used. The framework calls only the button's listener when the user presses it, not onAuthenticationError, so the listener answers too.
     */
    @SuppressWarnings("deprecation")
    static void authenticate(Context context, Activity activity, String reason, boolean allowDeviceCredential, IntConsumer onResult) {
        boolean canUseCredential = allowDeviceCredential && deviceCredentialAvailable(context);
        boolean canUseBiometric = availability(context) != Protocol.BIOMETRIC_NONE;
        if (!PermissionPrompts.usable(activity) || (!canUseBiometric && !canUseCredential)) {
            onResult.accept(Protocol.BIOMETRIC_UNAVAILABLE);
            return;
        }
        Executor main = context.getMainExecutor();
        AtomicBoolean answered = new AtomicBoolean();
        IntConsumer answer = result -> {
            if (answered.compareAndSet(false, true)) onResult.accept(result);
        };
        BiometricPrompt.AuthenticationCallback callback = new BiometricPrompt.AuthenticationCallback() {
            @Override public void onAuthenticationSucceeded(BiometricPrompt.AuthenticationResult result) {
                answer.accept(Protocol.BIOMETRIC_SUCCESS);
            }

            @Override public void onAuthenticationError(int errorCode, CharSequence message) {
                switch (errorCode) {
                    case BiometricPrompt.BIOMETRIC_ERROR_USER_CANCELED:
                    case BiometricPrompt.BIOMETRIC_ERROR_CANCELED:
                    case 13: // ERROR_NEGATIVE_BUTTON, as androidx numbers it
                        answer.accept(Protocol.BIOMETRIC_CANCELLED);
                        break;
                    case BiometricPrompt.BIOMETRIC_ERROR_LOCKOUT:
                    case BiometricPrompt.BIOMETRIC_ERROR_LOCKOUT_PERMANENT:
                        answer.accept(Protocol.BIOMETRIC_LOCKED_OUT);
                        break;
                    case BiometricPrompt.BIOMETRIC_ERROR_HW_UNAVAILABLE:
                    case BiometricPrompt.BIOMETRIC_ERROR_NO_BIOMETRICS:
                    case BiometricPrompt.BIOMETRIC_ERROR_HW_NOT_PRESENT:
                    case BiometricPrompt.BIOMETRIC_ERROR_NO_DEVICE_CREDENTIAL:
                        answer.accept(Protocol.BIOMETRIC_UNAVAILABLE);
                        break;
                    default:
                        answer.accept(Protocol.BIOMETRIC_FAILURE);
                }
            }
        };
        BiometricPrompt.Builder builder = new BiometricPrompt.Builder(activity)
                .setTitle(context.getApplicationInfo().loadLabel(context.getPackageManager()))
                .setDescription(reason);
        if (canUseCredential && Build.VERSION.SDK_INT >= 30) {
            builder.setAllowedAuthenticators(
                    BiometricManager.Authenticators.BIOMETRIC_STRONG
                    | BiometricManager.Authenticators.DEVICE_CREDENTIAL);
        } else if (canUseCredential && Build.VERSION.SDK_INT >= 29) {
            builder.setDeviceCredentialAllowed(true);
        } else {
            builder.setNegativeButton(context.getString(android.R.string.cancel), main,
                    (dialog, which) -> answer.accept(Protocol.BIOMETRIC_CANCELLED));
        }
        builder.build().authenticate(new CancellationSignal(), main, callback);
    }
}
