package androidx.credentials.exceptions;

public class GetCredentialException extends Exception {
    private final CharSequence errorMessage;

    public GetCredentialException(CharSequence errorMessage) {
        super(errorMessage != null ? errorMessage.toString() : null);
        this.errorMessage = errorMessage;
    }

    public CharSequence getErrorMessage() {
        return errorMessage;
    }
}
