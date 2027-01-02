package dev.oneo.nsgo;

import android.content.Context;
import java.util.concurrent.atomic.AtomicInteger;

/** Stand-in TTS speaker answering VOICES and START without a view. */
final class Speaker {
    static final int START = 0, STOP = 1, VOICES = 2;
    static final AtomicInteger released = new AtomicInteger();

    @FunctionalInterface
    interface Answer {
        void accept(int surface, long count, boolean stopped, String error, String voices);
    }

    static void handle(Context context, Object owner, int surface, long count, int command,
            String text, String lang, String voice, float rate, float pitch, Answer answer) {
        if (command == STOP) return;
        if (command == VOICES) {
            answer.accept(surface, count, false, "", "[]");
        } else {
            answer.accept(surface, count, false, "", "");
        }
    }

    static void releaseOwner(Object owner) {
        released.incrementAndGet();
    }
}
