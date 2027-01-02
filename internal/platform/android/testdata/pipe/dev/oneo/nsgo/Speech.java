package dev.oneo.nsgo;

import android.content.Context;
import android.content.pm.PackageManager;
import java.util.concurrent.atomic.AtomicInteger;
import java.util.function.Consumer;

/** Stand-in speech recognizer: runs with app context when granted, prompts when ungranted, ends not-allowed without an Activity. */
final class Speech {
    static final int PERMISSION_REQUEST = 0x6e7f;
    static final String PERMISSION = "android.permission.RECORD_AUDIO";
    static final int START = 0, STOP = 1, ABORT = 2;
    static final int STARTED = 0, RESULT = 1, ENDED = 2;
    static final AtomicInteger open = new AtomicInteger();

    interface Host {
        Context context();
        boolean askPermission(Consumer<Boolean> answered);
        void answer(int surface, long count, int phase, String text, boolean finalResult, String error);
    }

    private final Host host;
    private boolean closed;

    Speech(Host host) {
        this.host = host;
        open.incrementAndGet();
    }

    void handle(int surface, long count, int command, String lang, boolean interim) {
        if (command != START) return;
        if (host.context().checkSelfPermission(PERMISSION) == PackageManager.PERMISSION_GRANTED) {
            host.answer(surface, count, STARTED, "", false, "");
            return;
        }
        boolean asked = host.askPermission(answered -> {
            if (answered && host.context().checkSelfPermission(PERMISSION) == PackageManager.PERMISSION_GRANTED) {
                host.answer(surface, count, STARTED, "", false, "");
            } else {
                host.answer(surface, count, ENDED, "", false, "not-allowed");
            }
        });
        if (!asked) {
            host.answer(surface, count, ENDED, "", false, "not-allowed");
        }
    }

    void close() {
        if (!closed) {
            closed = true;
            open.decrementAndGet();
        }
    }
}
