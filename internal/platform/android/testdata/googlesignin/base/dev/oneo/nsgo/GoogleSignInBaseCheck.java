package dev.oneo.nsgo;

import android.app.Activity;
import java.io.BufferedReader;
import java.io.InputStreamReader;
import java.nio.charset.StandardCharsets;

/**
 * JVM harness verifying GoogleSignIn without androidx.credentials or googleid on the classpath:
 * - isSdkPresent() is false.
 * - handle(null, ...) answers "unavailable" cleanly without throwing.
 * - A registered NsgoGoogleSignInBridge works without Credential Manager on the classpath,
 *   including success, duplicate callback suppression, cancellation, noCredentials, unavailable,
 *   error normalization, missing ID token rejection, and thrown exception handling.
 */
public final class GoogleSignInBaseCheck {
    public static void main(String[] args) throws Exception {
        if (GoogleSignIn.isSdkPresent()) {
            throw new AssertionError("isSdkPresent() must be false without Credential Manager classes");
        }

        Activity mainActivity = new Activity("main");
        Activity overlayActivity = new Activity("overlay");
        GoogleSignIn.ActivityProvider activities = surfaceId -> surfaceId == 7 ? overlayActivity : mainActivity;

        NsgoGoogleSignInBridge customBridge = (activity, request, callback) -> {
            switch (request.serverClientId) {
                case "bridge-ok": {
                    String tag = activity != null ? activity.tag : "null";
                    NsgoGoogleSignInBridge.Credential cred = new NsgoGoogleSignInBridge.Credential.Builder(
                            "ada@example.com", "jwt-bridge-" + tag + "-" + request.nonce)
                            .displayName("Ada Lovelace")
                            .givenName("Ada")
                            .familyName("Lovelace")
                            .profilePictureUri("https://example.com/ada.png")
                            .phoneNumber("+15550100")
                            .build();
                    callback.onSuccess(cred);
                    // Duplicate callback must be ignored.
                    callback.onError(NsgoGoogleSignInBridge.ERROR_FAILED, "duplicate ignored");
                    break;
                }
                case "bridge-cancel":
                    callback.onError(NsgoGoogleSignInBridge.ERROR_CANCELLED, "");
                    break;
                case "bridge-no-creds":
                    callback.onError(NsgoGoogleSignInBridge.ERROR_NO_CREDENTIALS, "no authorized accounts");
                    break;
                case "bridge-unavail":
                    callback.onError(NsgoGoogleSignInBridge.ERROR_UNAVAILABLE, "disabled by policy");
                    break;
                case "bridge-unknown-code":
                    callback.onError("weirdCode", "custom error");
                    break;
                case "bridge-empty-token":
                    callback.onSuccess(new NsgoGoogleSignInBridge.Credential.Builder("ada@example.com", "").build());
                    break;
                case "bridge-throw":
                    throw new RuntimeException("bridge exploded");
                default:
                    callback.onError(NsgoGoogleSignInBridge.ERROR_FAILED, "unexpected " + request.serverClientId);
            }
        };

        GoogleSignIn.Reporter reporter = json ->
                System.out.println(new String(json, StandardCharsets.UTF_8));

        BufferedReader reader = new BufferedReader(new InputStreamReader(System.in, StandardCharsets.UTF_8));
        String line;
        while ((line = reader.readLine()) != null) {
            int tab = line.indexOf('\t');
            if (tab < 0) continue;
            String mode = line.substring(0, tab);
            byte[] payload = line.substring(tab + 1).getBytes(StandardCharsets.UTF_8);
            NsgoGoogleSignInBridge active = "bridge".equals(mode) ? customBridge : null;
            GoogleSignIn.handle(active, activities, payload, reporter);
        }
    }
}
