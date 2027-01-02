package dev.oneo.nsgo;

import android.content.Context;
import android.os.Handler;
import java.util.concurrent.Executor;
import java.util.concurrent.atomic.AtomicInteger;

/** A media session that sends a command for each message it takes. */
final class NowPlaying {
    interface Writer { void write(int kind, byte[] payload); }
    static final AtomicInteger open = new AtomicInteger();
    private final Writer out;

    NowPlaying(Context context, NsgoEngine owner, Handler ui, Executor decoder, Writer out) {
        this.out = out;
        open.incrementAndGet();
    }

    void handle(byte[] payload) { out.write(Protocol.NOW_PLAYING_COMMAND, payload); }
    void release() { open.decrementAndGet(); }
}
