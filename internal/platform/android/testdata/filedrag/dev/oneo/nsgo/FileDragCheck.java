package dev.oneo.nsgo;

import java.io.ByteArrayInputStream;
import java.io.ByteArrayOutputStream;
import java.io.DataInputStream;
import java.io.DataOutputStream;
import java.io.IOException;
import java.util.concurrent.BlockingQueue;
import java.util.concurrent.LinkedBlockingQueue;
import java.util.concurrent.TimeUnit;

/** Checks what Go hears of a drag whose files the app writes as they are read, and what the reads waiting for them get. */
public final class FileDragCheck {
    private static final BlockingQueue<byte[]> SENT = new LinkedBlockingQueue<>();

    private static void check(String name, Object got, Object want) {
        if (!got.equals(want)) throw new AssertionError(name + ": got " + got + ", want " + want);
    }

    private static DataInputStream sent(int command) throws Exception {
        byte[] payload = SENT.poll(20, TimeUnit.SECONDS);
        if (payload == null) throw new AssertionError("command " + command + " was never sent");
        DataInputStream in = new DataInputStream(new ByteArrayInputStream(payload));
        check("the command", in.readUnsignedByte(), command);
        return in;
    }

    private static void reply(int request, String error) throws Exception {
        ByteArrayOutputStream bytes = new ByteArrayOutputStream();
        DataOutputStream out = new DataOutputStream(bytes);
        out.writeInt(request);
        Protocol.writeString(out, error);
        FileDrag.reply(new DataInputStream(new ByteArrayInputStream(bytes.toByteArray())));
    }

    /** What waiting for load on a thread of its own ends with: "" or the failure. */
    private static BlockingQueue<String> wait(FileDrag.Load load) {
        BlockingQueue<String> end = new LinkedBlockingQueue<>();
        new Thread(() -> {
            try {
                load.await();
                end.add("");
            } catch (IOException e) {
                end.add(e.getMessage());
            }
        }).start();
        return end;
    }

    private static void ended(String name, BlockingQueue<String> end, String want) throws Exception {
        String got = end.poll(20, TimeUnit.SECONDS);
        if (got == null) throw new AssertionError(name + ": still waiting");
        check(name, got, want);
    }

    public static void main(String[] args) throws Exception {
        Object owner = new Object(), other = new Object();
        FileDrag drag = new FileDrag(owner, SENT::add, 3, 7, new String[] {"/data/a.txt", "/data/b.txt"});
        DataInputStream in = sent(Protocol.DRAG_FILE_BEGIN);
        String token = Protocol.readString(in);
        check("the surface", in.readInt(), 3);
        check("the view", in.readInt(), 7);

        check("a file that is there", FileDrag.load(null) == null, true);
        check("another process's drag", FileDrag.load("gone.0") == null, true);
        check("a file past the last", FileDrag.load(token + ".2") == null, true);
        check("no number", FileDrag.load(token + ".x") == null, true);
        check("messages for none of them", SENT.size(), 0);

        // Two reads at once wait for their own file.
        FileDrag.Load first = FileDrag.load(drag.key(0)), second = FileDrag.load(drag.key(1));
        BlockingQueue<String> firstEnd = wait(first), secondEnd = wait(second);
        in = sent(Protocol.DRAG_FILE_LOAD);
        int firstRequest = in.readInt();
        check("the drag", Protocol.readString(in), token);
        check("the file", Protocol.readString(in), "/data/a.txt");
        int secondRequest = sent(Protocol.DRAG_FILE_LOAD).readInt();
        reply(secondRequest, "asleep");
        ended("a file the app failed to write", secondEnd, "asleep");
        check("the other still waits", firstEnd.size(), 0);
        reply(firstRequest, "");
        ended("a written file", firstEnd, "");
        reply(firstRequest, "late");

        FileDrag.Load load = FileDrag.load(drag.key(0));
        BlockingQueue<String> end = wait(load);
        int request = sent(Protocol.DRAG_FILE_LOAD).readInt();
        load.cancel();
        ended("a read given up", end, "cancelled");
        check("cancelled", load.cancelled(), true);
        check("the request cancelled", sent(Protocol.DRAG_FILE_CANCEL).readInt(), request);

        end = wait(FileDrag.load(drag.key(0)));
        sent(Protocol.DRAG_FILE_LOAD);
        FileDrag.ownerEnded(other);
        check("another app's end", end.size(), 0);
        FileDrag.ownerEnded(owner);
        ended("the app's end", end, "the app ended");
        check("a file of an app that ended", FileDrag.load(drag.key(0)) == null, true);

        drag = new FileDrag(owner, SENT::add, 3, 7, new String[] {"/data/a.txt"});
        token = Protocol.readString(sent(Protocol.DRAG_FILE_BEGIN));
        drag.forget();
        check("the drag forgotten", Protocol.readString(sent(Protocol.DRAG_FILE_FORGET)), token);
        check("a file of a forgotten drag", FileDrag.load(drag.key(0)) == null, true);
    }
}
