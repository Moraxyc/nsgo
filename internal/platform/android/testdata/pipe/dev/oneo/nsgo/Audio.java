package dev.oneo.nsgo;

import android.content.Context;
import java.io.DataInputStream;
import java.io.IOException;
import java.util.concurrent.atomic.AtomicInteger;

/** Stand-in audio engine reporting commands, observations and staged files on AUDIO_REPORT. */
final class Audio {
    static final AtomicInteger open = new AtomicInteger();
    interface Writer { void write(int kind, byte[] payload); }

    private final Writer out;
    private boolean closed;

    Audio(Context context, Writer out) {
        this.out = out;
        open.incrementAndGet();
    }

    void observe(int owner) {
        out.write(Protocol.AUDIO_REPORT, ("observe " + owner).getBytes(java.nio.charset.StandardCharsets.UTF_8));
    }

    void command(int owner, boolean playbackAllowed, boolean regions, boolean micros, DataInputStream in) throws IOException {
        int id = in.readInt();
        int cmd = in.readUnsignedByte();
        in.readInt(); // playback
        out.write(Protocol.AUDIO_REPORT, ("cmd " + owner + ":" + id + ":" + cmd + ":" + playbackAllowed).getBytes(java.nio.charset.StandardCharsets.UTF_8));
    }

    void file(int owner, int id, String path, String code, String message) {
        out.write(Protocol.AUDIO_REPORT, ("file " + owner + ":" + id + ":" + path).getBytes(java.nio.charset.StandardCharsets.UTF_8));
    }

    void pauseSurface(int owner) {}
    void refreshOtherAudio() {}
    void closeSurface(int owner) {}

    void close() {
        if (!closed) {
            closed = true;
            open.decrementAndGet();
        }
    }
}
