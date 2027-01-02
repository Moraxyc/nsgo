package androidx.credentials;

import java.util.ArrayList;
import java.util.Collections;
import java.util.List;

public final class GetCredentialRequest {
    private final List<CredentialOption> credentialOptions;

    private GetCredentialRequest(List<CredentialOption> credentialOptions) {
        this.credentialOptions = Collections.unmodifiableList(new ArrayList<>(credentialOptions));
    }

    public List<CredentialOption> getCredentialOptions() {
        return credentialOptions;
    }

    public static final class Builder {
        private final List<CredentialOption> options = new ArrayList<>();

        public Builder addCredentialOption(CredentialOption credentialOption) {
            options.add(credentialOption);
            return this;
        }

        public GetCredentialRequest build() {
            return new GetCredentialRequest(options);
        }
    }
}
