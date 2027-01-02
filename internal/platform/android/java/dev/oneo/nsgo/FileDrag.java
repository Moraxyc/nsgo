package dev.oneo.nsgo;

import java.io.ByteArrayOutputStream;
import java.io.DataInputStream;
import java.io.DataOutputStream;
import java.io.IOException;
import java.util.Map;
import java.util.UUID;
import java.util.concurrent.ConcurrentHashMap;
import java.util.concurrent.atomic.AtomicInteger;

/**
 * A drag of a view's files out of the app (View.Desktop.DragFiles) whose files the app may write only once another
 * app reads them (LoadDragFile). Go keeps the view's function from the lift on, as the other app may read a dropped
 * file when the view is long gone: FileProvider waits here, on the binder thread the other app's read came in on,
 * for Go to have written the file (DRAG_FILE, EXT_DRAG_FILE_REPLY, filedrag.go).
 */
final class FileDrag {
    /** Sends Go a DRAG_FILE message. */
    interface Pipe {
        void send(byte[] payload);
    }

    /** The drags whose files the app writes, by their tokens, which outlive no process, as a URI may. */
    private static final Map<String, FileDrag> DRAGS = new ConcurrentHashMap<>();
    private static final Map<Integer, Load> LOADS = new ConcurrentHashMap<>();
    private static final AtomicInteger REQUESTS = new AtomicInteger();

    private final String token = UUID.randomUUID().toString();
    /** The engine whose app drags them. */
    private final Object owner;
    private final Pipe pipe;
    private final String[] paths;

    /** A drag of the files at paths, as the app named them, from view node of surface. */
    FileDrag(Object owner, Pipe pipe, int surface, int node, String[] paths) {
        this.owner = owner;
        this.pipe = pipe;
        this.paths = paths;
        DRAGS.put(token, this);
        send(out -> {
            out.writeByte(Protocol.DRAG_FILE_BEGIN);
            Protocol.writeString(out, token);
            out.writeInt(surface);
            out.writeInt(node);
        });
    }

    /** What names file i of the drag in its URI, for load. */
    String key(int i) {
        return token + "." + i;
    }

    /** Lets the drag go, whose files nothing took. */
    void forget() {
        DRAGS.remove(token);
        send(out -> {
            out.writeByte(Protocol.DRAG_FILE_FORGET);
            Protocol.writeString(out, token);
        });
    }

    /** A file being written, which the thread reading it waits for. */
    static final class Load {
        private final FileDrag drag;
        private final int request;
        private boolean done, cancelled;
        private String error = "";

        private Load(FileDrag drag, int request) {
            this.drag = drag;
            this.request = request;
        }

        private synchronized void finish(String error) {
            if (done) return;
            done = true;
            this.error = error;
            notifyAll();
        }

        /** Stops the wait, and the app's work, as the other app wants the file no more. */
        void cancel() {
            synchronized (this) {
                if (done) return;
                cancelled = true;
            }
            finish("cancelled");
            drag.send(out -> {
                out.writeByte(Protocol.DRAG_FILE_CANCEL);
                out.writeInt(request);
            });
        }

        /** Waits for the file to be there, and fails with what kept the app from writing it. */
        void await() throws IOException {
            try {
                synchronized (this) {
                    while (!done) wait();
                }
            } catch (InterruptedException e) {
                cancel();
                Thread.currentThread().interrupt();
            } finally {
                LOADS.remove(request);
            }
            if (!error.isEmpty()) throw new IOException(error);
        }

        synchronized boolean cancelled() {
            return cancelled;
        }
    }

    /** Asks for the file key names to be written; null where no drag of this process has it, whose file is there or is not. */
    static Load load(String key) {
        if (key == null) return null;
        int dot = key.lastIndexOf('.');
        FileDrag drag = dot < 0 ? null : DRAGS.get(key.substring(0, dot));
        if (drag == null) return null;
        String path;
        try {
            path = drag.paths[Integer.parseInt(key.substring(dot + 1))];
        } catch (RuntimeException e) {
            return null;
        }
        Load load = new Load(drag, REQUESTS.incrementAndGet());
        LOADS.put(load.request, load);
        drag.send(out -> {
            out.writeByte(Protocol.DRAG_FILE_LOAD);
            out.writeInt(load.request);
            Protocol.writeString(out, drag.token);
            Protocol.writeString(out, path);
        });
        // The app may have ended since, after ownerEnded looked.
        if (!DRAGS.containsKey(drag.token)) load.finish("the app ended");
        return load;
    }

    /** Takes an EXT_DRAG_FILE_REPLY: its request, then what failed, "" once the file is there. */
    static void reply(DataInputStream in) throws IOException {
        Load load = LOADS.get(in.readInt());
        String error = Protocol.readString(in);
        if (load != null) load.finish(error);
    }

    /** The app of owner ended, which writes no more files. */
    static void ownerEnded(Object owner) {
        DRAGS.values().removeIf(drag -> drag.owner == owner);
        for (Load load : LOADS.values()) {
            if (load.drag.owner == owner) load.finish("the app ended");
        }
    }

    private interface Body {
        void write(DataOutputStream out) throws IOException;
    }

    private void send(Body body) {
        ByteArrayOutputStream bytes = new ByteArrayOutputStream();
        try {
            body.write(new DataOutputStream(bytes));
        } catch (IOException impossible) {
            throw new AssertionError(impossible);
        }
        pipe.send(bytes.toByteArray());
    }
}
