package androidx.credentials;

public abstract class CredentialOption {
    private final String type;

    protected CredentialOption(String type) {
        this.type = type;
    }

    public String getType() {
        return type;
    }
}
