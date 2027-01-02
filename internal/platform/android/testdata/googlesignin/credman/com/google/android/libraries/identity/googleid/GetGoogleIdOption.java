package com.google.android.libraries.identity.googleid;

import androidx.credentials.CredentialOption;

public final class GetGoogleIdOption extends CredentialOption {
    public final String serverClientId;
    public final String nonce;
    public final boolean filterByAuthorizedAccounts;
    public final boolean autoSelectEnabled;
    public final String hostedDomainFilter;

    private GetGoogleIdOption(Builder b) {
        super(GoogleIdTokenCredential.TYPE_GOOGLE_ID_TOKEN_CREDENTIAL);
        this.serverClientId = b.serverClientId;
        this.nonce = b.nonce;
        this.filterByAuthorizedAccounts = b.filterByAuthorizedAccounts;
        this.autoSelectEnabled = b.autoSelectEnabled;
        this.hostedDomainFilter = b.hostedDomainFilter;
    }

    public static final class Builder {
        private String serverClientId = "";
        private String nonce;
        private boolean filterByAuthorizedAccounts = true;
        private boolean autoSelectEnabled;
        private String hostedDomainFilter;

        public Builder setServerClientId(String serverClientId) {
            this.serverClientId = serverClientId;
            return this;
        }

        public Builder setNonce(String nonce) {
            this.nonce = nonce;
            return this;
        }

        public Builder setFilterByAuthorizedAccounts(boolean filterByAuthorizedAccounts) {
            this.filterByAuthorizedAccounts = filterByAuthorizedAccounts;
            return this;
        }

        public Builder setAutoSelectEnabled(boolean autoSelectEnabled) {
            this.autoSelectEnabled = autoSelectEnabled;
            return this;
        }

        public Builder setHostedDomainFilter(String hostedDomainFilter) {
            this.hostedDomainFilter = hostedDomainFilter;
            return this;
        }

        public GetGoogleIdOption build() {
            if (serverClientId == null || serverClientId.isEmpty()) {
                throw new IllegalArgumentException("serverClientId should not be empty");
            }
            return new GetGoogleIdOption(this);
        }
    }
}
