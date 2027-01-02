package dev.nsgo.bench.ipc;

import java.io.IOException;

/** Carries messages, a kind and its payload, between Java and Go. */
interface Transport {
    void write(int kind, byte[] payload) throws IOException;

    /** Waits for Go's next message. */
    Message read() throws IOException;

    void close() throws IOException;

    /** Whether Go has a process, with CPU time and memory, of its own. */
    boolean separate();

    final class Message {
        final int kind;
        final byte[] bytes;
        /** Where the payload starts in bytes. */
        final int start;

        Message(int kind, byte[] bytes, int start) {
            this.kind = kind;
            this.bytes = bytes;
            this.start = start;
        }
    }
}
