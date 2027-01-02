package dev.oneo.nsgo;

import java.util.function.Supplier;

/**
 * Isolates Android test hosts ({@code nsgo test -target android}) from physical
 * user input: ordinary apps and live automation leave isolation off and accept
 * all input; isolated test hosts ignore physical touch, key, hover, scroll,
 * trackball and back input outside a scripted {@link TestAgent} step, and the
 * software keyboard's edits during one too.
 * Accessed only on the UI thread.
 */
final class TestInputGate {
    private boolean isolated;
    private int scriptedDepth;
    private boolean connecting;

    void setIsolated(boolean isolated) {
        this.isolated = isolated;
    }

    boolean isIsolated() {
        return isolated;
    }

    void enterScripted() {
        scriptedDepth++;
    }

    void leaveScripted() {
        if (scriptedDepth > 0) scriptedDepth--;
    }

    /** Reports whether an input event may be delivered right now. */
    boolean allowInput() {
        return !isolated || scriptedDepth > 0;
    }

    /** The input connection create makes for a {@link TestAgent} step, the one that edits the field's text in a test. */
    <T> T connect(Supplier<T> create) {
        connecting = true;
        try {
            return create.get();
        } finally {
            connecting = false;
        }
    }

    /** Reports whether an input connection made right now may edit the field's text. A scripted step does not allow it by itself: its press focuses a field, which the device's keyboard connects to in the same call. */
    boolean allowConnection() {
        return !isolated || connecting;
    }
}
