package dev.nsgo.bench.ipc;

/** The prototype: Go in this process, which Java's threads call through JNI (peer/inprocess.go). */
final class InProcess implements Transport {
    InProcess(String library) {
        System.load(library);
        start();
    }

    @Override
    public void write(int kind, byte[] payload) {
        send(kind, payload);
    }

    @Override
    public Message read() {
        byte[] m = receive();
        return new Message(m[0], m, 1);
    }

    @Override
    public void close() {
        // A Go runtime cannot leave its process: it ends with this one.
    }

    @Override
    public boolean separate() {
        return false;
    }

    private static native void start();

    private static native void send(int kind, byte[] payload);

    /** Waits for Go's next message, its kind in the first byte. */
    private static native byte[] receive();
}
