package androidx.credentials.exceptions;

public class GetCredentialUnsupportedException extends GetCredentialException {
    public GetCredentialUnsupportedException(CharSequence errorMessage) {
        super(errorMessage);
    }
}
