package android.app;

import android.os.Bundle;

public class BroadcastOptions {
    public static BroadcastOptions makeBasic() { return new BroadcastOptions(); }
    public BroadcastOptions setShareIdentityEnabled(boolean on) { return this; }
    public Bundle toBundle() { return new Bundle(); }
}
