package androidx.credentials.exceptions;

public class GetCredentialCancellationException extends GetCredentialException {
    public GetCredentialCancellationException(CharSequence errorMessage) {
        super(errorMessage);
    }
}
