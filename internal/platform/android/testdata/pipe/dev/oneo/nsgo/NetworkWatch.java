package dev.oneo.nsgo;

import android.content.Context;
import java.util.List;
import java.util.function.Consumer;

/** The network an engine follows, which a check changes. */
final class NetworkWatch {
    /** The last watch started. */
    static volatile NetworkWatch last;

    final Runnable changed;
    final Consumer<List<String>> dns;
    volatile int flags;
    volatile int stops;

    private NetworkWatch(Runnable changed, Consumer<List<String>> dns) {
        this.changed = changed;
        this.dns = dns;
    }

    static NetworkWatch start(Context application, Runnable changed, Consumer<List<String>> dns) {
        return last = new NetworkWatch(changed, dns);
    }

    void stop() { stops++; }

    int flags() { return flags; }
}
