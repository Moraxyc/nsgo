package dev.nsgo.bench.ipc;

import java.io.BufferedInputStream;
import java.io.BufferedOutputStream;
import java.io.DataInputStream;
import java.io.DataOutputStream;
import java.io.IOException;

/** Go in a process of its own, over its standard input and output, read and written as NsgoEngine and Protocol.readMessage do. */
final class Pipe implements Transport {
    private final Process process;
    private final DataInputStream in;
    private final DataOutputStream out;

    Pipe(String executable) throws IOException {
        process = new ProcessBuilder(executable).redirectError(ProcessBuilder.Redirect.INHERIT).start();
        in = new DataInputStream(new BufferedInputStream(process.getInputStream()));
        out = new DataOutputStream(new BufferedOutputStream(process.getOutputStream()));
    }

    @Override
    public synchronized void write(int kind, byte[] payload) throws IOException {
        out.writeByte(kind);
        out.writeInt(payload.length);
        out.write(payload, 0, payload.length);
        out.flush();
    }

    @Override
    public Message read() throws IOException {
        int kind = in.readUnsignedByte();
        byte[] payload = new byte[in.readInt()];
        in.readFully(payload);
        return new Message(kind, payload, 0);
    }

    @Override
    public void close() throws IOException {
        out.close();
        try {
            process.waitFor();
        } catch (InterruptedException e) {
            Thread.currentThread().interrupt();
        }
    }

    @Override
    public boolean separate() {
        return true;
    }
}
