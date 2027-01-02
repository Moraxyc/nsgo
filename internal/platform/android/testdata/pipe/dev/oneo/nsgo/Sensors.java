package dev.oneo.nsgo;

import android.app.Activity;
import android.content.Context;
import java.io.DataInputStream;
import java.io.IOException;
import java.nio.charset.StandardCharsets;
import java.util.concurrent.atomic.AtomicInteger;
import java.util.function.Consumer;
import java.util.function.Supplier;

/** Stand-in sensors engine answering READ immediately and ASK via Prompt (or immediately without an Activity). */
final class Sensors {
    static final int PERMISSION_REQUEST = 0x6e7c;
    static final AtomicInteger open = new AtomicInteger();

    @FunctionalInterface
    interface Prompt {
        boolean ask(String[] permissions, Consumer<Boolean> answered);
    }

    private final Prompt prompt;
    private final NsgoEngine engine;
    private boolean closed;

    Sensors(Context context, Supplier<Activity> activity, Prompt prompt, NsgoEngine engine, Runnable backgroundEnded) {
        this.prompt = prompt;
        this.engine = engine;
        open.incrementAndGet();
    }

    void handle(DataInputStream in) throws IOException {
        long id = in.readInt() & 0xffffffffL;
        int command = in.readUnsignedByte();
        int kind = in.readUnsignedByte();
        if (command == 1) { // ASK
            if (!prompt.ask(new String[] {"location"}, answered ->
                    engine.write(Protocol.SENSOR_REPORT, ("sensor " + id + " ask " + answered).getBytes(StandardCharsets.UTF_8)))) {
                engine.write(Protocol.SENSOR_REPORT, ("sensor " + id + " ask false").getBytes(StandardCharsets.UTF_8));
            }
            return;
        }
        engine.write(Protocol.SENSOR_REPORT, ("sensor " + id + " cmd " + command + " kind " + kind).getBytes(StandardCharsets.UTF_8));
    }

    boolean hasBackground() { return false; }

    void close() {
        if (!closed) {
            closed = true;
            open.decrementAndGet();
        }
    }
}
