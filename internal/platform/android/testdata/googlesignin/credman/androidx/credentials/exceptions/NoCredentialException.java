package androidx.credentials.exceptions;

public class NoCredentialException extends GetCredentialException {
    public NoCredentialException(CharSequence errorMessage) {
        super(errorMessage);
    }
}
