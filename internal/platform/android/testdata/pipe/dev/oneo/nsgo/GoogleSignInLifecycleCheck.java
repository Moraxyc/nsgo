package dev.oneo.nsgo;

import android.app.Activity;
import android.content.Context;
import java.io.IOException;
import java.util.concurrent.atomic.AtomicInteger;

/**
 * Verifies NsgoEngine.setGoogleSignInBridge lifecycle on the JVM:
 * - Pre-start registration sets hasGoogleSignInBridge and getGoogleSignInBridge.
 * - Post-start replacement/removal notifies attached Listeners via onGoogleSignInBridgeChanged().
 * - Idempotent set of the same bridge does not fire redundant notifications.
 * - Destroying the engine clears the bridge and ignores subsequent registrations.
 */
public final class GoogleSignInLifecycleCheck {
    private static final class FakeBridge implements NsgoGoogleSignInBridge {
        @Override
        public void signIn(Activity activity, Request request, Callback callback) {}
    }

    public static void main(String[] args) {
        NsgoEngine engine = new NsgoEngine(new Context());
        check(!engine.hasGoogleSignInBridge(), "fresh engine must not report Google Sign-In bridge");
        check(engine.getGoogleSignInBridge() == null, "fresh engine bridge must be null");

        FakeBridge first = new FakeBridge();
        engine.setGoogleSignInBridge(first);
        check(engine.hasGoogleSignInBridge(), "engine must report Google Sign-In bridge after registration");
        check(engine.getGoogleSignInBridge() == first, "getGoogleSignInBridge must return registered bridge");

        AtomicInteger changed = new AtomicInteger();
        Activity hostActivity = new Activity();
        engine.attachSurface(0, new NsgoEngine.Listener() {
            @Override public void onMessage(int kind, byte[] payload) {}
            @Override public void onProcessEnded(IOException error) {}
            @Override public void onLog(String line) {}
            @Override public Activity currentActivity() { return hostActivity; }
            @Override public void onGoogleSignInBridgeChanged() { changed.incrementAndGet(); }
        });

        // Re-registering the same bridge must not notify again.
        engine.setGoogleSignInBridge(first);
        check(changed.get() == 0, "idempotent setGoogleSignInBridge must not notify");

        // Replacing with a second bridge notifies attached Listeners.
        FakeBridge second = new FakeBridge();
        engine.setGoogleSignInBridge(second);
        check(engine.getGoogleSignInBridge() == second, "bridge must update to second");
        check(changed.get() == 1, "replacing bridge must notify attached Listener");

        // Removing the bridge notifies attached Listeners and clears hasGoogleSignInBridge.
        engine.setGoogleSignInBridge(null);
        check(!engine.hasGoogleSignInBridge(), "setGoogleSignInBridge(null) must clear bridge");
        check(changed.get() == 2, "clearing bridge must notify attached Listener");

        // Destroying the engine clears any installed bridge and refuses new ones.
        FakeBridge third = new FakeBridge();
        engine.setGoogleSignInBridge(third);
        engine.destroy();
        check(!engine.hasGoogleSignInBridge(), "destroyed engine must have no Google Sign-In bridge");
        engine.setGoogleSignInBridge(new FakeBridge());
        check(!engine.hasGoogleSignInBridge(), "destroyed engine must ignore setGoogleSignInBridge");
    }

    private static void check(boolean cond, String message) {
        if (!cond) throw new AssertionError(message);
    }
}
