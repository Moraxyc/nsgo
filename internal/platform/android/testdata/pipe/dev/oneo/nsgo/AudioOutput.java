package dev.oneo.nsgo;

import android.content.Context;
import java.io.DataInputStream;
import java.util.concurrent.atomic.AtomicInteger;

/** An output that reports each message it takes. */
final class AudioOutput {
    interface Writer { void write(int kind, byte[] payload); }
    static final AtomicInteger open = new AtomicInteger();
    private final Writer out;

    AudioOutput(Context context, Writer out) {
        this.out = out;
        open.incrementAndGet();
    }

    void message(DataInputStream in) { out.write(Protocol.AUDIO_OUTPUT_REPORT, new byte[] {1}); }
    void closeAll() { open.decrementAndGet(); }
}
