package androidx.credentials;

import android.content.Context;
import android.os.CancellationSignal;
import androidx.credentials.exceptions.GetCredentialException;
import java.util.concurrent.Executor;

public interface CredentialManager {
    interface Handler {
        void handle(
                Context context,
                GetCredentialRequest request,
                CancellationSignal cancellationSignal,
                Executor executor,
                CredentialManagerCallback<GetCredentialResponse, GetCredentialException> callback);
    }

    final class FakeRegistry {
        public static volatile Handler handler;
        private FakeRegistry() {}
    }

    static CredentialManager create(Context context) {
        return (ctx, request, cancellationSignal, executor, callback) -> {
            Handler h = FakeRegistry.handler;
            if (h == null) {
                throw new IllegalStateException("FakeRegistry.handler not configured");
            }
            h.handle(ctx, request, cancellationSignal, executor, callback);
        };
    }

    void getCredentialAsync(
            Context context,
            GetCredentialRequest request,
            CancellationSignal cancellationSignal,
            Executor executor,
            CredentialManagerCallback<GetCredentialResponse, GetCredentialException> callback);
}
