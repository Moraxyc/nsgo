package dev.oneo.nsgo;

import android.app.Activity;
import android.net.Uri;
import android.os.Bundle;
import androidx.credentials.CredentialManager;
import androidx.credentials.CustomCredential;
import androidx.credentials.GetCredentialResponse;
import androidx.credentials.exceptions.GetCredentialCancellationException;
import androidx.credentials.exceptions.GetCredentialProviderConfigurationException;
import androidx.credentials.exceptions.GetCredentialUnknownException;
import androidx.credentials.exceptions.GetCredentialUnsupportedException;
import androidx.credentials.exceptions.NoCredentialException;
import com.google.android.libraries.identity.googleid.GetGoogleIdOption;
import com.google.android.libraries.identity.googleid.GoogleIdTokenCredential;
import java.io.BufferedReader;
import java.io.InputStreamReader;
import java.nio.charset.StandardCharsets;

/**
 * JVM harness exercising GoogleSignIn's reflection path against fake
 * androidx.credentials + com.google.android.libraries.identity.googleid classes.
 */
public final class GoogleSignInCredManCheck {
    public static void main(String[] args) throws Exception {
        if (!GoogleSignIn.isSdkPresent()) {
            throw new AssertionError("isSdkPresent() must be true when Credential Manager + googleid are on classpath");
        }

        Activity mainActivity = new Activity("main");
        Activity overlayActivity = new Activity("overlay");
        GoogleSignIn.ActivityProvider activities = surfaceId -> {
            if (surfaceId == 99) return null;
            return surfaceId == 7 ? overlayActivity : mainActivity;
        };

        CredentialManager.FakeRegistry.handler = (ctx, req, signal, executor, cb) -> {
            if (req.getCredentialOptions().size() != 1) {
                throw new AssertionError("expected 1 credential option, got " + req.getCredentialOptions().size());
            }
            GetGoogleIdOption opt = (GetGoogleIdOption) req.getCredentialOptions().get(0);
            String actTag = ctx instanceof Activity ? ((Activity) ctx).tag : "non-activity";
            switch (opt.serverClientId) {
                case "credman-custom-bundle": {
                    if (!opt.filterByAuthorizedAccounts || !opt.autoSelectEnabled
                            || !"hash-abc".equals(opt.nonce)
                            || !"example.com".equals(opt.hostedDomainFilter)) {
                        throw new AssertionError("unexpected GetGoogleIdOption fields: "
                                + opt.filterByAuthorizedAccounts + "/" + opt.autoSelectEnabled
                                + "/" + opt.nonce + "/" + opt.hostedDomainFilter);
                    }
                    Bundle b = GoogleIdTokenCredential.toBundle(
                            "ada@example.com",
                            "jwt-custom-" + actTag,
                            "Ada Lovelace",
                            "Ada",
                            "Lovelace",
                            Uri.parse("https://lh3.googleusercontent.com/ada"),
                            "+15550199");
                    CustomCredential cred = new CustomCredential(
                            GoogleIdTokenCredential.TYPE_GOOGLE_ID_TOKEN_CREDENTIAL, b);
                    executor.execute(() -> {
                        cb.onResult(new GetCredentialResponse(cred));
                        // Duplicate callback must be ignored.
                        cb.onError(new GetCredentialUnknownException("duplicate ignored"));
                    });
                    break;
                }
                case "credman-direct-subclass": {
                    if (opt.filterByAuthorizedAccounts || opt.autoSelectEnabled
                            || opt.nonce != null || opt.hostedDomainFilter != null) {
                        throw new AssertionError("default GetGoogleIdOption fields were not preserved");
                    }
                    GoogleIdTokenCredential cred = new GoogleIdTokenCredential(
                            "grace@example.com",
                            "jwt-direct-" + actTag,
                            "Grace Hopper",
                            null,
                            null,
                            null,
                            null);
                    executor.execute(() -> cb.onResult(new GetCredentialResponse(cred)));
                    break;
                }
                case "credman-cancel":
                    executor.execute(() -> cb.onError(new GetCredentialCancellationException("user dismissed sheet")));
                    break;
                case "credman-no-creds":
                    executor.execute(() -> cb.onError(new NoCredentialException("no Google accounts available")));
                    break;
                case "credman-unsupported":
                    executor.execute(() -> cb.onError(new GetCredentialUnsupportedException("credential manager unsupported")));
                    break;
                case "credman-provider-missing":
                    executor.execute(() -> cb.onError(new GetCredentialProviderConfigurationException("missing credentials-play-services-auth")));
                    break;
                case "credman-unknown":
                    executor.execute(() -> cb.onError(new GetCredentialUnknownException("network timeout")));
                    break;
                case "credman-wrong-type":
                    executor.execute(() -> cb.onResult(new GetCredentialResponse(
                            new CustomCredential("androidx.credentials.TYPE_PASSWORD_CREDENTIAL", new Bundle()))));
                    break;
                case "credman-bad-bundle":
                    executor.execute(() -> cb.onResult(new GetCredentialResponse(
                            new CustomCredential(GoogleIdTokenCredential.TYPE_GOOGLE_ID_TOKEN_CREDENTIAL, new Bundle()))));
                    break;
                default:
                    throw new AssertionError("unexpected serverClientId: " + opt.serverClientId);
            }
        };

        NsgoGoogleSignInBridge overrideBridge = (activity, request, callback) ->
                callback.onSuccess(new NsgoGoogleSignInBridge.Credential.Builder(
                        "override@example.com", "jwt-override").build());

        GoogleSignIn.Reporter reporter = json ->
                System.out.println(new String(json, StandardCharsets.UTF_8));

        BufferedReader reader = new BufferedReader(new InputStreamReader(System.in, StandardCharsets.UTF_8));
        String line;
        while ((line = reader.readLine()) != null) {
            int tab = line.indexOf('\t');
            if (tab < 0) continue;
            String mode = line.substring(0, tab);
            byte[] payload = line.substring(tab + 1).getBytes(StandardCharsets.UTF_8);
            NsgoGoogleSignInBridge active = "override".equals(mode) ? overrideBridge : null;
            GoogleSignIn.handle(active, activities, payload, reporter);
        }
    }
}
