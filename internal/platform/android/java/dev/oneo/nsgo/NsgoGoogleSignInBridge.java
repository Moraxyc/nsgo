package dev.oneo.nsgo;

import android.app.Activity;

/**
 * Optional embedded-host bridge between Google ID / Credential Manager sign-in
 * and NSGo's core.Scope.SignInWithGoogle API.
 *
 * Standalone APKs do not bundle AndroidX Credentials or Google Identity bytecode.
 * Embedding Gradle hosts supplying {@code androidx.credentials:credentials},
 * {@code androidx.credentials:credentials-play-services-auth}, and
 * {@code com.google.android.libraries.identity.googleid:googleid} work
 * automatically through NSGo's reflection bridge without implementing this
 * interface. Implement and register it with
 * {@link NsgoEngine#setGoogleSignInBridge(NsgoGoogleSignInBridge)} or
 * {@link NsgoView#setGoogleSignInBridge(NsgoGoogleSignInBridge)} when a host
 * wants custom Credential Manager handling or test injection.
 *
 * {@link #signIn(Activity, Request, Callback)} is invoked on the main (UI)
 * thread. Callbacks may be invoked from any thread; only the first completion
 * per request is delivered to Go.
 */
public interface NsgoGoogleSignInBridge {
    /** The user dismissed the Credential Manager sheet (core.GoogleSignInCancelled). */
    String ERROR_CANCELLED = "cancelled";
    /** No eligible Google credential was found on the device (core.GoogleSignInNoCredentials). */
    String ERROR_NO_CREDENTIALS = "noCredentials";
    /** Credential Manager or the sign-in flow failed (core.GoogleSignInFailed). */
    String ERROR_FAILED = "failed";
    /** Native Google ID sign-in is unavailable on this device or build (core.GoogleSignInUnavailable). */
    String ERROR_UNAVAILABLE = "unavailable";

    /**
     * Starts a Google ID sign-in request for {@code request}. {@code activity} is
     * the currently attached Activity for the requesting surface, or null if none.
     */
    void signIn(Activity activity, Request request, Callback callback);

    /** Callback for {@link #signIn(Activity, Request, Callback)}. */
    interface Callback {
        void onSuccess(Credential credential);
        void onError(String errorCode, String message);
    }

    /** Parameters from core.GoogleSignInOptions (with Nonce already SHA-256 hex hashed by Go). */
    final class Request {
        /** OAuth 2.0 Web client ID for the app's backend server (GetGoogleIdOption.setServerClientId). */
        public final String serverClientId;
        /** Lowercase hex SHA-256 of the caller's nonce, or empty for none (GetGoogleIdOption.setNonce). */
        public final String nonce;
        /** Restrict prompt to previously authorized Google accounts (GetGoogleIdOption.setFilterByAuthorizedAccounts). */
        public final boolean filterByAuthorizedAccounts;
        /** Allow automatic sign-in when one eligible account exists (GetGoogleIdOption.setAutoSelectEnabled). */
        public final boolean autoSelectEnabled;
        /** Optional Google Workspace hosted domain filter, or empty for any domain (GetGoogleIdOption.setHostedDomainFilter). */
        public final String hostedDomainFilter;

        public Request(
                String serverClientId,
                String nonce,
                boolean filterByAuthorizedAccounts,
                boolean autoSelectEnabled,
                String hostedDomainFilter) {
            this.serverClientId = serverClientId == null ? "" : serverClientId;
            this.nonce = nonce == null ? "" : nonce;
            this.filterByAuthorizedAccounts = filterByAuthorizedAccounts;
            this.autoSelectEnabled = autoSelectEnabled;
            this.hostedDomainFilter = hostedDomainFilter == null ? "" : hostedDomainFilter;
        }
    }

    /** Google ID token credential returned to Go as core.GoogleCredential. */
    final class Credential {
        public final String id;
        public final String idToken;
        public final String displayName;
        public final String givenName;
        public final String familyName;
        public final String profilePictureUri;
        public final String phoneNumber;

        private Credential(Builder b) {
            this.id = b.id;
            this.idToken = b.idToken;
            this.displayName = b.displayName;
            this.givenName = b.givenName;
            this.familyName = b.familyName;
            this.profilePictureUri = b.profilePictureUri;
            this.phoneNumber = b.phoneNumber;
        }

        public static final class Builder {
            private final String id;
            private final String idToken;
            private String displayName = "";
            private String givenName = "";
            private String familyName = "";
            private String profilePictureUri = "";
            private String phoneNumber = "";

            public Builder(String id, String idToken) {
                this.id = id == null ? "" : id;
                this.idToken = idToken == null ? "" : idToken;
            }

            public Builder displayName(String displayName) {
                this.displayName = displayName == null ? "" : displayName;
                return this;
            }

            public Builder givenName(String givenName) {
                this.givenName = givenName == null ? "" : givenName;
                return this;
            }

            public Builder familyName(String familyName) {
                this.familyName = familyName == null ? "" : familyName;
                return this;
            }

            public Builder profilePictureUri(String profilePictureUri) {
                this.profilePictureUri = profilePictureUri == null ? "" : profilePictureUri;
                return this;
            }

            public Builder phoneNumber(String phoneNumber) {
                this.phoneNumber = phoneNumber == null ? "" : phoneNumber;
                return this;
            }

            public Credential build() {
                return new Credential(this);
            }
        }
    }
}
