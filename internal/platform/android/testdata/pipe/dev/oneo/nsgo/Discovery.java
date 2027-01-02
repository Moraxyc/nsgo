package dev.oneo.nsgo;

import android.content.Context;
import android.os.Handler;
import java.io.ByteArrayOutputStream;
import java.io.DataInputStream;
import java.io.DataOutputStream;
import java.io.IOException;
import java.util.concurrent.atomic.AtomicInteger;
import java.util.function.BiConsumer;

/** Stand-in DNS-SD that replies once for each browse/advertise request and tracks lifecycle. */
final class Discovery {
    static final AtomicInteger open = new AtomicInteger();
    private final BiConsumer<Integer, byte[]> send;
    private boolean closed;

    Discovery(Context app, Handler ui, BiConsumer<Integer, byte[]> send) {
        this.send = send;
        open.incrementAndGet();
    }

    void request(int surface, DataInputStream in) {
        try {
            int count = in.readInt();
            int op = in.readUnsignedByte();
            if (op == Protocol.DISCOVERY_STOP) return;
            String type = Protocol.readString(in);
            ByteArrayOutputStream bytes = new ByteArrayOutputStream();
            DataOutputStream out = new DataOutputStream(bytes);
            out.writeInt(surface);
            out.writeInt(count);
            Protocol.writeString(out, "");
            out.writeBoolean(false);
            Protocol.writeString(out, "svc");
            Protocol.writeString(out, type);
            Protocol.writeString(out, "127.0.0.1");
            out.writeInt(8080);
            out.writeInt(0);
            send.accept(Protocol.DISCOVERY_REPLY, bytes.toByteArray());
        } catch (IOException e) {
            throw new AssertionError(e);
        }
    }

    void closeSurface(int surface) {}

    void close() {
        if (!closed) {
            closed = true;
            open.decrementAndGet();
        }
    }
}
