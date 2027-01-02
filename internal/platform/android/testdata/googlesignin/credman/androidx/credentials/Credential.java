package androidx.credentials;

import android.os.Bundle;

public abstract class Credential {
    private final String type;
    private final Bundle data;

    protected Credential(String type, Bundle data) {
        this.type = type;
        this.data = data;
    }

    public String getType() {
        return type;
    }

    public Bundle getData() {
        return data;
    }
}
