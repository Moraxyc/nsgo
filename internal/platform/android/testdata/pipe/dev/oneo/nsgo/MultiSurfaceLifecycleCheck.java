package dev.oneo.nsgo;

import android.app.Activity;
import android.app.Application;
import android.content.Context;
import android.media.AudioDeviceInfo;
import android.os.Handler;
import java.io.ByteArrayInputStream;
import java.io.ByteArrayOutputStream;
import java.io.DataInputStream;
import java.io.DataOutputStream;
import java.io.IOException;
import java.io.InputStream;
import java.io.OutputStream;
import java.io.PipedInputStream;
import java.io.PipedOutputStream;
import java.lang.ref.WeakReference;
import java.nio.ByteBuffer;
import java.util.ArrayList;
import java.util.Arrays;
import java.util.Collections;
import java.util.List;
import java.util.concurrent.CountDownLatch;
import java.util.concurrent.TimeUnit;
import java.util.concurrent.atomic.AtomicInteger;
import java.util.concurrent.atomic.AtomicReference;

/**
 * Verifies the real NsgoEngine, Protocol, ViewAttachment, TextCache, and NativeStateStore
 * across:
 * 1. Global engine protocol handshake compatibility matrix (matching, older peer degradation,
 *    strict minimum rejection, rejected status, unknown message kinds, mid-stream disconnect).
 * 2. WeakReference GC proof that detached NsgoView / Activity listeners are collectable while
 *    NsgoEngine and its ProcessHandler keep running.
 * 3. Multi-surface attach/detach/reattach with replacement views, surface-tagged frame routing
 *    (including paired PIXEL_FRAME + BATCH), surface destruction isolation, and 64-bit generation fencing.
 * 4. The real ProcessServices and PermissionPrompts over stand-ins for the system's services: each request
 *    without a surface, prompts while views and activities come and go, and the engine's end.
 */
public final class MultiSurfaceLifecycleCheck {
    public static void main(String[] args) throws Exception {
        handshakeAcceptedAndFeatureBitmap();
        handshakeLegacyDegradation();
        handshakeStrictMinRejectsLegacyPeer();
        handshakeRejectedByPeer();
        handshakeUnknownKindAndDisconnect();
        detachedViewAndActivityCollectableWhileEngineLives();
        detachedPrimaryFallbackAndProcessHandlerRouting();
        unroutedRequestsAnswerWithErrorWhenNoRecipient();
        multiSurfaceRoutingIsolationAndReplacement();
        replacementViewGenerationFencing();
        servicesAnswerWithoutASurface();
        oneTimeRequestsAndDiscoveryWithoutASurface();
        promptsAnswerOnceWhateverTheViewsDo();
        servicesEndWithTheEngine();
        // For TestAndroidHandshakeAndMultiSurfaceLifecycle, which reads it as Go does.
        System.out.println("answer " + java.util.HexFormat.of().formatHex(Protocol.notificationAnswer(7, 8, 2, true)));
    }

    /** Matching v2 handshake exchanges engineID, negotiates v2, intersects features, and enables bulk. */
    private static void handshakeAcceptedAndFeatureBitmap() throws Exception {
        PipedOutputStream toEngine = new PipedOutputStream();
        PipedInputStream engineIn = new PipedInputStream(toEngine, 64 * 1024);
        PipedOutputStream engineOutRaw = new PipedOutputStream();
        PipedInputStream fromEngine = new PipedInputStream(engineOutRaw, 64 * 1024);

        NsgoEngine engine = new NsgoEngine(new Context());
        attachFakeRunningProcess(engine, engineIn, engineOutRaw, new ByteArrayInputStream(new byte[0]));
        // Write initial handshake as start() does.
        engine.write(Protocol.ENGINE_HANDSHAKE, Protocol.encodeHandshakeRequest(
                Protocol.PROTOCOL_VERSION, Protocol.PROTOCOL_MIN_VERSION, engine.engineId(), Protocol.SUPPORTED_FEATURES));

        CountDownLatch gotBatch = new CountDownLatch(1);
        CountDownLatch ended = new CountDownLatch(1);
        AtomicReference<IOException> endErr = new AtomicReference<>();
        engine.attachSurface(0, new NsgoEngine.Listener() {
            public void onMessage(int kind, byte[] payload) {
                if (kind == Protocol.BATCH) gotBatch.countDown();
            }
            public void onProcessEnded(IOException error) { endErr.set(error); ended.countDown(); }
            public void onLog(String line) {}
        });

        // Read ENGINE_HANDSHAKE frame sent by NsgoEngine.
        DataInputStream wireIn = new DataInputStream(fromEngine);
        int reqKind = wireIn.readUnsignedByte();
        int reqLen = wireIn.readInt();
        byte[] reqPayload = new byte[reqLen];
        wireIn.readFully(reqPayload);
        check(reqKind == Protocol.ENGINE_HANDSHAKE, "expected ENGINE_HANDSHAKE, got " + reqKind);
        DataInputStream req = new DataInputStream(new ByteArrayInputStream(reqPayload));
        int ver = req.readInt();
        int minVer = req.readInt();
        String id = Protocol.readString(req);
        long feats = req.readLong();
        check(ver == Protocol.PROTOCOL_VERSION && minVer == Protocol.PROTOCOL_MIN_VERSION, "handshake version mismatch");
        check(id.equals(engine.engineId()) && !id.isEmpty(), "engineId mismatch");
        check(feats == Protocol.SUPPORTED_FEATURES, "features mismatch");

        // Send accepted handshake reply with a subset of features + an unknown future bit.
        long peerFeatures = Protocol.FEAT_EXTENDED_MESSAGES | Protocol.FEAT_BULK_TRANSFER
                | Protocol.FEAT_MULTI_SURFACE | Protocol.FEAT_GENERATION_FENCING | (1L << 50);
        DataOutputStream wireOut = new DataOutputStream(toEngine);
        writeHandshakeReply(wireOut, Protocol.HANDSHAKE_ACCEPTED, 2, 1, 2, id, peerFeatures, "");
        writeFrame(wireOut, Protocol.BATCH, ByteBuffer.allocate(8).putInt(0).putInt(1).array());
        wireOut.flush();

        check(gotBatch.await(5, TimeUnit.SECONDS), "batch after handshake not delivered");
        check(engine.isHandshakeComplete(), "handshake not marked complete");
        check(engine.negotiatedProtocolVersion() == 2, "negotiated version != 2");
        check(engine.hasFeature(Protocol.FEAT_MULTI_SURFACE), "missing FEAT_MULTI_SURFACE");
        check(engine.hasFeature(Protocol.FEAT_GENERATION_FENCING), "missing FEAT_GENERATION_FENCING");
        check(!engine.hasFeature(Protocol.FEAT_NATIVE_CHECKPOINT), "unadvertised feature enabled");
        check(!engine.hasFeature(1L << 50), "unknown peer bit leaked into negotiated features");

        toEngine.close();
        check(ended.await(5, TimeUnit.SECONDS), "engine did not finish cleanly");
        check(endErr.get() == null, "unexpected error on clean close: " + endErr.get());
        engine.destroy();
    }

    /** Old Go peer (never replies to ENGINE_HANDSHAKE) degrades gracefully to v1 when minVersion <= 1. */
    private static void handshakeLegacyDegradation() throws Exception {
        ByteArrayOutputStream incoming = new ByteArrayOutputStream();
        DataOutputStream wire = new DataOutputStream(incoming);
        writeFrame(wire, Protocol.WANT_FRAME, new byte[0]);
        NsgoEngine engine = new NsgoEngine(new Context());
        attachFakeRunningProcess(engine, new ByteArrayInputStream(incoming.toByteArray()),
                new ByteArrayOutputStream(), new ByteArrayInputStream(new byte[0]));
        CountDownLatch ended = new CountDownLatch(1);
        AtomicInteger frames = new AtomicInteger();
        AtomicReference<IOException> endErr = new AtomicReference<>();
        engine.attachSurface(0, new NsgoEngine.Listener() {
            public void onMessage(int kind, byte[] payload) {
                if (kind == Protocol.WANT_FRAME) frames.incrementAndGet();
            }
            public void onProcessEnded(IOException error) { endErr.set(error); ended.countDown(); }
            public void onLog(String line) {}
        });
        check(ended.await(5, TimeUnit.SECONDS), "legacy degradation hung");
        check(endErr.get() == null, "legacy v1 peer rejected: " + endErr.get());
        check(frames.get() == 1, "legacy WANT_FRAME lost");
        check(!engine.isHandshakeComplete() && engine.negotiatedProtocolVersion() == 1,
                "expected degraded v1, got ver=" + engine.negotiatedProtocolVersion());
        engine.destroy();
    }

    /** Strict minVersion > 1 rejects a legacy Go peer that skips EXT_ENGINE_HANDSHAKE. */
    private static void handshakeStrictMinRejectsLegacyPeer() throws Exception {
        ByteArrayOutputStream incoming = new ByteArrayOutputStream();
        DataOutputStream wire = new DataOutputStream(incoming);
        writeFrame(wire, Protocol.WANT_FRAME, new byte[0]);
        NsgoEngine engine = new NsgoEngine(new Context());
        engine.configureProtocolForTest(2, 2, Protocol.SUPPORTED_FEATURES);
        attachFakeRunningProcess(engine, new ByteArrayInputStream(incoming.toByteArray()),
                new ByteArrayOutputStream(), new ByteArrayInputStream(new byte[0]));
        CountDownLatch ended = new CountDownLatch(1);
        AtomicReference<IOException> endErr = new AtomicReference<>();
        AtomicInteger messages = new AtomicInteger();
        engine.attachSurface(0, new NsgoEngine.Listener() {
            public void onMessage(int kind, byte[] payload) { messages.incrementAndGet(); }
            public void onProcessEnded(IOException error) { endErr.set(error); ended.countDown(); }
            public void onLog(String line) {}
        });
        check(ended.await(5, TimeUnit.SECONDS), "strict handshake rejection hung");
        check(messages.get() == 0, "legacy message delivered before required handshake");
        check(endErr.get() != null && endErr.get().getMessage().contains("handshake required"),
                "expected actionable handshake diagnostic, got: " + endErr.get());
        check(!engine.isAlive(), "engine stayed alive after strict handshake rejection");
    }

    /** Peer sending HANDSHAKE_REJECTED closes the engine with the peer's diagnostic reason. */
    private static void handshakeRejectedByPeer() throws Exception {
        ByteArrayOutputStream incoming = new ByteArrayOutputStream();
        DataOutputStream wire = new DataOutputStream(incoming);
        writeHandshakeReply(wire, Protocol.HANDSHAKE_REJECTED, 5, 4, 0, "eng-1", 0L,
                "Go supports protocol v4..v5, but Java runtime supports v1..v2");
        NsgoEngine engine = new NsgoEngine(new Context());
        attachFakeRunningProcess(engine, new ByteArrayInputStream(incoming.toByteArray()),
                new ByteArrayOutputStream(), new ByteArrayInputStream(new byte[0]));
        CountDownLatch ended = new CountDownLatch(1);
        AtomicReference<IOException> endErr = new AtomicReference<>();
        engine.attachSurface(0, new NsgoEngine.Listener() {
            public void onMessage(int kind, byte[] payload) { throw new AssertionError("no message after rejection"); }
            public void onProcessEnded(IOException error) { endErr.set(error); ended.countDown(); }
            public void onLog(String line) {}
        });
        check(ended.await(5, TimeUnit.SECONDS), "rejected handshake hung");
        check(endErr.get() != null && endErr.get().getMessage().contains("v4..v5"),
                "missing rejection diagnostic: " + endErr.get());
        check(!engine.isAlive(), "engine remained alive after handshake rejection");
    }

    /** Unknown extended message kind and mid-frame disconnect fail cleanly. */
    private static void handshakeUnknownKindAndDisconnect() throws Exception {
        // Unknown extended subkind 250.
        ByteArrayOutputStream unknownExt = new ByteArrayOutputStream();
        DataOutputStream wire = new DataOutputStream(unknownExt);
        writeFrame(wire, Protocol.EXTENDED, new byte[]{(byte) 250, 1, 2});
        NsgoEngine engine1 = new NsgoEngine(new Context());
        attachFakeRunningProcess(engine1, new ByteArrayInputStream(unknownExt.toByteArray()),
                new ByteArrayOutputStream(), new ByteArrayInputStream(new byte[0]));
        CountDownLatch end1 = new CountDownLatch(1);
        AtomicReference<IOException> err1 = new AtomicReference<>();
        engine1.attachSurface(0, new NsgoEngine.Listener() {
            public void onMessage(int kind, byte[] payload) {}
            public void onProcessEnded(IOException error) { err1.set(error); end1.countDown(); }
            public void onLog(String line) {}
        });
        check(end1.await(5, TimeUnit.SECONDS), "unknown extended kind hung");
        check(err1.get() != null && err1.get().getMessage().contains("unexpected extended message kind 250"),
                "bad diagnostic for unknown ext kind: " + err1.get());

        // Truncated handshake reply (mid-stream disconnect).
        ByteArrayOutputStream truncated = new ByteArrayOutputStream();
        DataOutputStream wire2 = new DataOutputStream(truncated);
        wire2.writeByte(Protocol.EXTENDED);
        wire2.writeInt(40);
        wire2.writeByte(Protocol.EXT_ENGINE_HANDSHAKE);
        wire2.writeByte(Protocol.HANDSHAKE_ACCEPTED);
        NsgoEngine engine2 = new NsgoEngine(new Context());
        attachFakeRunningProcess(engine2, new ByteArrayInputStream(truncated.toByteArray()),
                new ByteArrayOutputStream(), new ByteArrayInputStream(new byte[0]));
        CountDownLatch end2 = new CountDownLatch(1);
        AtomicReference<IOException> err2 = new AtomicReference<>();
        engine2.attachSurface(0, new NsgoEngine.Listener() {
            public void onMessage(int kind, byte[] payload) {}
            public void onProcessEnded(IOException error) { err2.set(error); end2.countDown(); }
            public void onLog(String line) {}
        });
        check(end2.await(5, TimeUnit.SECONDS), "disconnect mid-handshake hung");
        check(err2.get() != null && err2.get().getMessage().contains("incomplete message payload"),
                "bad diagnostic for truncated handshake: " + err2.get());
    }

    /**
     * Issue #3807: proves NsgoEngine (including its reader and stderr logger threads)
     * releases every strong reference to a detached NsgoView / Activity so GC collects it
     * while the engine process and its ProcessHandler keep running.
     */
    private static void detachedViewAndActivityCollectableWhileEngineLives() throws Exception {
        PipedOutputStream toEngine = new PipedOutputStream();
        PipedInputStream engineIn = new PipedInputStream(toEngine, 64 * 1024);
        PipedOutputStream stderrOut = new PipedOutputStream();
        PipedInputStream stderrIn = new PipedInputStream(stderrOut, 64 * 1024);

        NsgoEngine engine = new NsgoEngine(new Context());
        attachFakeRunningProcess(engine, engineIn, new ByteArrayOutputStream(), stderrIn);

        AtomicInteger processMessages = new AtomicInteger();
        CountDownLatch gotProcessMsg = new CountDownLatch(1);
        engine.setProcessHandler(new NsgoEngine.ProcessHandler() {
            public boolean onProcessMessage(int kind, byte[] payload) {
                if (kind == Protocol.SECRET) {
                    processMessages.incrementAndGet();
                    gotProcessMsg.countDown();
                    return true;
                }
                return false;
            }
        });

        // Create and attach an Activity-retaining view listener inside a helper scope so no local slot pins it.
        WeakReference<Object> weakActivity = attachThenDetachDisposableActivity(engine);

        // Drive a stderr line while detached so the logger thread runs with zero retained view references.
        stderrOut.write("background log line\n".getBytes("UTF-8"));
        stderrOut.flush();

        // Trigger GC until the detached Activity + Listener are collected.
        boolean collected = false;
        for (int attempt = 0; attempt < 30; attempt++) {
            System.gc();
            if (weakActivity.get() == null) {
                collected = true;
                break;
            }
            byte[] pressure = new byte[256 * 1024];
            if (pressure[0] == 1) throw new AssertionError("unreachable");
            Thread.sleep(25);
        }
        check(collected, "detached Activity/NsgoView was still strongly retained by NsgoEngine after detachSurface");
        check(engine.isAlive(), "engine stopped when initial surface detached");
        check(engine.attachedSurfaceCount() == 0, "expected 0 attached surfaces after detach");

        // Process-wide messages must still be serviced with 0 surfaces attached.
        DataOutputStream wire = new DataOutputStream(toEngine);
        writeHandshakeReply(wire, Protocol.HANDSHAKE_ACCEPTED, 2, 1, 2, engine.engineId(), Protocol.SUPPORTED_FEATURES, "");
        writeFrame(wire, Protocol.SECRET, new byte[]{1, 2, 3});
        wire.flush();
        check(gotProcessMsg.await(5, TimeUnit.SECONDS), "process handler did not service message while detached");
        check(processMessages.get() == 1, "unexpected process message count");

        toEngine.close();
        stderrOut.close();
        engine.destroy();
    }

    private static WeakReference<Object> attachThenDetachDisposableActivity(NsgoEngine engine) {
        final class FakeActivity {
            final byte[] backing = new byte[64 * 1024];
        }
        final class ActivityBoundListener implements NsgoEngine.Listener {
            final FakeActivity activity = new FakeActivity();
            public void onMessage(int kind, byte[] payload) {}
            public void onProcessEnded(IOException error) {}
            public void onLog(String line) {}
        }
        ActivityBoundListener view = new ActivityBoundListener();
        WeakReference<Object> ref = new WeakReference<>(view.activity);
        long g1 = engine.attachSurface(0, view);
        check(g1 == 1, "first generation should be 1");
        long g2 = engine.detachSurface(0, view);
        check(g2 == 2, "detach generation should advance to 2");
        return ref;
    }

    /**
     * Issue #4175: detaching the only view while the view object is still alive keeps routing non-surface messages (TEST, HOST_CALL) and surface 0's control batches (a keep-awake taken while detached) through the WeakReference fallback, and routes process-level DISK_SPACE through ProcessHandler even when no surface is attached.
     */
    private static void detachedPrimaryFallbackAndProcessHandlerRouting() throws Exception {
        PipedOutputStream toEngine = new PipedOutputStream();
        PipedInputStream engineIn = new PipedInputStream(toEngine, 64 * 1024);

        NsgoEngine engine = new NsgoEngine(new Context());
        attachFakeRunningProcess(engine, engineIn, new ByteArrayOutputStream(), new ByteArrayInputStream(new byte[0]));

        CountDownLatch gotDiskSpace = new CountDownLatch(1);
        engine.setProcessHandler((kind, payload) -> {
            if (kind == Protocol.DISK_SPACE) {
                gotDiskSpace.countDown();
                return true;
            }
            return false;
        });

        List<Integer> received = Collections.synchronizedList(new ArrayList<>());
        CountDownLatch gotFallback = new CountDownLatch(2);
        List<byte[]> controls = Collections.synchronizedList(new ArrayList<>());
        CountDownLatch released = new CountDownLatch(2);
        NsgoEngine.Listener view = new NsgoEngine.Listener() {
            public void onMessage(int kind, byte[] payload) {
                received.add(kind);
                if (kind == Protocol.BATCH) {
                    controls.add(payload);
                    released.countDown();
                }
                if (kind == Protocol.TEST || kind == Protocol.HOST_CALL) {
                    gotFallback.countDown();
                }
            }
            public void onProcessEnded(IOException error) {}
            public void onLog(String line) {}
        };
        engine.attachSurface(0, view);
        engine.detachSurface(0, view);
        check(engine.attachedSurfaceCount() == 0, "expected 0 attached surfaces after detach");

        DataOutputStream wire = new DataOutputStream(toEngine);
        writeHandshakeReply(wire, Protocol.HANDSHAKE_ACCEPTED, 2, 1, 2, engine.engineId(), Protocol.SUPPORTED_FEATURES, "");
        // Only root-zero controls for the detached primary may pass. Drop the last widget batch with its paired pixels, an overlay's control, and any pixels paired with a control batch.
        writeFrame(wire, Protocol.PIXEL_FRAME, new byte[]{0, 0, 0, 1});
        writeFrame(wire, Protocol.BATCH, ByteBuffer.allocate(8).putInt(0).putInt(1).array());
        writeFrame(wire, Protocol.BATCH, ByteBuffer.allocate(8).putInt(1).putInt(0).array());
        writeFrame(wire, Protocol.PIXEL_FRAME, new byte[]{0, 0, 0, 2});
        byte[] hold = ByteBuffer.allocate(24).putInt(0).putInt(0).putShort((short) 0).putInt(1)
                .put((byte) Protocol.ITEM_KEEP_AWAKE).putInt(0).putInt(42).put((byte) 1).array();
        writeFrame(wire, Protocol.BATCH, hold);
        // TEST step while detached (e.g. reattach-view).
        ByteArrayOutputStream testStep = new ByteArrayOutputStream();
        DataOutputStream td = new DataOutputStream(testStep);
        td.writeInt(7);
        Protocol.writeString(td, "{\"op\":\"reattach-view\"}");
        writeFrame(wire, Protocol.TEST, testStep.toByteArray());
        // HOST_CALL while detached.
        ByteArrayOutputStream hostCall = new ByteArrayOutputStream();
        DataOutputStream hd = new DataOutputStream(hostCall);
        hd.writeByte(Protocol.CALL_CALL);
        hd.writeInt(9);
        Protocol.writeString(hd, "ping");
        Protocol.writeString(hd, "null");
        hd.writeByte(0);
        writeFrame(wire, Protocol.HOST_CALL, hostCall.toByteArray());
        // DISK_SPACE while detached must reach ProcessHandler.
        ByteArrayOutputStream diskReq = new ByteArrayOutputStream();
        DataOutputStream dd = new DataOutputStream(diskReq);
        dd.writeInt(0);
        dd.writeInt(11);
        Protocol.writeString(dd, "/data");
        writeFrame(wire, Protocol.DISK_SPACE, diskReq.toByteArray());
        wire.flush();

        check(gotFallback.await(5, TimeUnit.SECONDS), "detached live view did not receive TEST/HOST_CALL");
        check(gotDiskSpace.await(5, TimeUnit.SECONDS), "ProcessHandler did not receive DISK_SPACE while detached");
        check(received.equals(Arrays.asList(Protocol.BATCH, Protocol.TEST, Protocol.HOST_CALL)),
                "unexpected fallback messages: " + received);
        check(Arrays.equals(controls.get(0), hold), "detached primary missed the display hold");

        // An attached secondary must not take the primary's release.
        List<Integer> secondary = Collections.synchronizedList(new ArrayList<>());
        engine.attachSurface(engine.allocateSurfaceId(), new NsgoEngine.Listener() {
            public void onMessage(int kind, byte[] payload) { secondary.add(kind); }
            public void onProcessEnded(IOException error) {}
            public void onLog(String line) {}
        });
        byte[] release = ByteBuffer.allocate(23).putInt(0).putInt(0).putShort((short) 0).putInt(1)
                .put((byte) Protocol.ITEM_RELEASE_AWAKE).putInt(0).putInt(42).array();
        writeFrame(wire, Protocol.BATCH, release);
        wire.flush();
        check(released.await(5, TimeUnit.SECONDS) && Arrays.equals(controls.get(1), release),
                "detached primary missed the display release");
        check(secondary.isEmpty(), "secondary received primary controls: " + secondary);
        java.lang.ref.Reference.reachabilityFence(view);

        toEngine.close();
        engine.destroy();
    }

    /**
     * Issue #4175: when truly no view or process handler can receive a request
     * (for instance, a headless engine or after a detached view is collected),
     * NsgoEngine answers request messages with an error rather than dropping them silently.
     */
    private static void unroutedRequestsAnswerWithErrorWhenNoRecipient() throws Exception {
        PipedOutputStream toEngine = new PipedOutputStream();
        PipedInputStream engineIn = new PipedInputStream(toEngine, 64 * 1024);
        PipedOutputStream engineOutRaw = new PipedOutputStream();
        PipedInputStream fromEngine = new PipedInputStream(engineOutRaw, 64 * 1024);

        NsgoEngine engine = new NsgoEngine(new Context());
        attachFakeRunningProcess(engine, engineIn, engineOutRaw, new ByteArrayInputStream(new byte[0]));
        engine.serveWithoutSurface();

        DataOutputStream wireOut = new DataOutputStream(toEngine);
        DataInputStream wireIn = new DataInputStream(fromEngine);
        writeHandshakeReply(wireOut, Protocol.HANDSHAKE_ACCEPTED, 2, 1, 2, engine.engineId(), Protocol.SUPPORTED_FEATURES, "");

        // 1. TEST -> TEST_REPLY with error
        ByteArrayOutputStream testReq = new ByteArrayOutputStream();
        DataOutputStream td = new DataOutputStream(testReq);
        td.writeInt(101);
        Protocol.writeString(td, "{\"op\":\"reattach-view\"}");
        writeFrame(wireOut, Protocol.TEST, testReq.toByteArray());

        // 2. DISK_SPACE -> DISK_SPACE_REPLY with error
        ByteArrayOutputStream diskReq = new ByteArrayOutputStream();
        DataOutputStream dd = new DataOutputStream(diskReq);
        dd.writeInt(0);
        dd.writeInt(102);
        Protocol.writeString(dd, "/data");
        writeFrame(wireOut, Protocol.DISK_SPACE, diskReq.toByteArray());

        // 3. HOST_CALL CALL_CALL -> HOST(HOST_REPLY) with ok=0
        ByteArrayOutputStream hostReq = new ByteArrayOutputStream();
        DataOutputStream hd = new DataOutputStream(hostReq);
        hd.writeByte(Protocol.CALL_CALL);
        hd.writeInt(103);
        Protocol.writeString(hd, "ping");
        Protocol.writeString(hd, "{}");
        hd.writeByte(0);
        writeFrame(wireOut, Protocol.HOST_CALL, hostReq.toByteArray());

        // 4. FOLDER -> FOLDER_REPLY with error
        ByteArrayOutputStream folderReq = new ByteArrayOutputStream();
        DataOutputStream fd = new DataOutputStream(folderReq);
        fd.writeInt(104);
        fd.writeByte(Protocol.FOLDER_LIST);
        writeFrame(wireOut, Protocol.FOLDER, folderReq.toByteArray());

        // 5. FETCH -> FETCHED(FETCHED_DONE) with error
        ByteArrayOutputStream fetchReq = new ByteArrayOutputStream();
        DataOutputStream fed = new DataOutputStream(fetchReq);
        fed.writeInt(105);
        fed.writeByte(Protocol.FETCH_START);
        writeFrame(wireOut, Protocol.FETCH, fetchReq.toByteArray());

        // 6. EXT_GPU_FRAME with a done token -> GPU_FRAME_DONE; one without a token is not answered.
        for (long token : new long[] {0, 0x8102030485060708L}) {
            ByteArrayOutputStream gpuReq = new ByteArrayOutputStream();
            DataOutputStream gd = new DataOutputStream(gpuReq);
            gd.writeByte(Protocol.EXT_GPU_FRAME);
            gd.writeInt(1); // surface
            gd.writeInt(7); // view
            gd.writeInt(1); // generation
            gd.writeByte(token != 0 ? 3 : 1);
            if (token != 0) gd.writeLong(token);
            gd.writeInt(0); // ops
            gd.writeInt(0); // copies
            gd.writeInt(0); // passes
            writeFrame(wireOut, Protocol.EXTENDED, gpuReq.toByteArray());
        }

        // 7. EXT_CLIPBOARD without reply flag -> not answered; with reply flag (bit 2) -> CLIPBOARD_REPLY.
        for (int count : new int[] {0, 106}) {
            ByteArrayOutputStream clipReq = new ByteArrayOutputStream();
            DataOutputStream cd = new DataOutputStream(clipReq);
            cd.writeByte(Protocol.EXT_CLIPBOARD);
            cd.writeByte(Protocol.CLIPBOARD_SET);
            cd.writeByte(count != 0 ? 4 : 0);
            Protocol.writeString(cd, "hello");
            if (count != 0) {
                cd.writeInt(2); // surface
                cd.writeInt(count);
            }
            writeFrame(wireOut, Protocol.EXTENDED, clipReq.toByteArray());
        }
        wireOut.flush();

        // Read TEST_REPLY
        int kind = wireIn.readUnsignedByte();
        byte[] payload = new byte[wireIn.readInt()];
        wireIn.readFully(payload);
        check(kind == Protocol.TEST_REPLY, "expected TEST_REPLY, got " + kind);
        DataInputStream r1 = new DataInputStream(new ByteArrayInputStream(payload));
        check(r1.readInt() == 101 && !Protocol.readString(r1).isEmpty(), "bad TEST_REPLY error");

        // Read DISK_SPACE_REPLY
        kind = wireIn.readUnsignedByte();
        payload = new byte[wireIn.readInt()];
        wireIn.readFully(payload);
        check(kind == Protocol.DISK_SPACE_REPLY, "expected DISK_SPACE_REPLY, got " + kind);
        DataInputStream r2 = new DataInputStream(new ByteArrayInputStream(payload));
        check(r2.readInt() == 0 && r2.readInt() == 102 && !Protocol.readString(r2).isEmpty(), "bad DISK_SPACE_REPLY error");

        // Read HOST(HOST_REPLY)
        kind = wireIn.readUnsignedByte();
        payload = new byte[wireIn.readInt()];
        wireIn.readFully(payload);
        check(kind == Protocol.HOST, "expected HOST, got " + kind);
        DataInputStream r3 = new DataInputStream(new ByteArrayInputStream(payload));
        check(r3.readUnsignedByte() == Protocol.HOST_REPLY && r3.readInt() == 103 && r3.readUnsignedByte() == 0 && !Protocol.readString(r3).isEmpty(), "bad HOST_REPLY error");

        // Read FOLDER_REPLY
        kind = wireIn.readUnsignedByte();
        payload = new byte[wireIn.readInt()];
        wireIn.readFully(payload);
        check(kind == Protocol.FOLDER_REPLY, "expected FOLDER_REPLY, got " + kind);
        DataInputStream r4 = new DataInputStream(new ByteArrayInputStream(payload));
        check(r4.readInt() == 104 && !Protocol.readString(r4).isEmpty(), "bad FOLDER_REPLY error");

        // Read FETCHED
        kind = wireIn.readUnsignedByte();
        payload = new byte[wireIn.readInt()];
        wireIn.readFully(payload);
        check(kind == Protocol.FETCHED, "expected FETCHED, got " + kind);
        DataInputStream r5 = new DataInputStream(new ByteArrayInputStream(payload));
        check(r5.readInt() == 105 && r5.readUnsignedByte() == Protocol.FETCHED_DONE && !Protocol.readString(r5).isEmpty(), "bad FETCHED error");

        // Read GPU_FRAME_DONE
        kind = wireIn.readUnsignedByte();
        payload = new byte[wireIn.readInt()];
        wireIn.readFully(payload);
        check(kind == Protocol.GPU_FRAME_DONE, "expected GPU_FRAME_DONE, got " + kind);
        DataInputStream r6 = new DataInputStream(new ByteArrayInputStream(payload));
        check(payload.length == 8 && r6.readLong() == 0x8102030485060708L, "bad GPU_FRAME_DONE token");

        // Read CLIPBOARD_REPLY
        kind = wireIn.readUnsignedByte();
        payload = new byte[wireIn.readInt()];
        wireIn.readFully(payload);
        check(kind == Protocol.CLIPBOARD_REPLY, "expected CLIPBOARD_REPLY, got " + kind);
        DataInputStream r7 = new DataInputStream(new ByteArrayInputStream(payload));
        check(r7.readInt() == 2 && r7.readInt() == 106 && !Protocol.readString(r7).isEmpty(), "bad CLIPBOARD_REPLY error");

        toEngine.close();
        engine.destroy();
    }

    /**
     * Issue #3808: attaches two independent surfaces simultaneously to one live NsgoEngine,
     * verifies surface-tagged routing (including paired PIXEL_FRAME + BATCH), destroys surface B
     * leaving surface A running, and replaces surface A with a brand-new view on a higher generation.
     */
    private static void multiSurfaceRoutingIsolationAndReplacement() throws Exception {
        PipedOutputStream toEngine = new PipedOutputStream();
        PipedInputStream engineIn = new PipedInputStream(toEngine, 64 * 1024);

        NsgoEngine engine = new NsgoEngine(new Context());
        attachFakeRunningProcess(engine, engineIn, new ByteArrayOutputStream(), new ByteArrayInputStream(new byte[0]));

        List<String> surfaceAEvents = Collections.synchronizedList(new ArrayList<>());
        List<String> surfaceBEvents = Collections.synchronizedList(new ArrayList<>());
        List<String> surfaceAReplacementEvents = Collections.synchronizedList(new ArrayList<>());
        CountDownLatch surfaceAGotBatch = new CountDownLatch(1);
        CountDownLatch surfaceBGotPixelAndBatch = new CountDownLatch(2);
        CountDownLatch surfaceAGotPostDestroy = new CountDownLatch(1);
        CountDownLatch replacementGotResetAndBatch = new CountDownLatch(2);

        NsgoEngine.Listener viewA = new NsgoEngine.Listener() {
            public void onMessage(int kind, byte[] payload) {
                surfaceAEvents.add("k=" + kind);
                if (kind == Protocol.BATCH) {
                    if (surfaceAGotBatch.getCount() > 0) surfaceAGotBatch.countDown();
                    else surfaceAGotPostDestroy.countDown();
                }
            }
            public void onProcessEnded(IOException error) {}
            public void onLog(String line) {}
        };
        NsgoEngine.Listener viewB = new NsgoEngine.Listener() {
            public void onMessage(int kind, byte[] payload) {
                surfaceBEvents.add("k=" + kind);
                if (kind == Protocol.PIXEL_FRAME || kind == Protocol.BATCH) {
                    surfaceBGotPixelAndBatch.countDown();
                }
            }
            public void onProcessEnded(IOException error) {}
            public void onLog(String line) {}
        };

        long genA = engine.attachSurface(0, viewA);
        int surfaceB = engine.allocateSurfaceId();
        check(surfaceB >= Protocol.SURFACE_CLIENT_BASE, "allocated surface ID below client base: " + surfaceB);
        long genB = engine.attachSurface(surfaceB, viewB);
        check(engine.attachedSurfaceCount() == 2, "expected 2 attached surfaces");
        engine.text.registerSurface(surfaceB, 2.0f);
        engine.stateStore.putVideo(surfaceB, 7, new NativeStateStore.VideoCheckpoint("clip.mp4", 1000, true, 1f, false));
        engine.stateStore.putVideo(0, 7, new NativeStateStore.VideoCheckpoint("main.mp4", 2000, true, 1f, false));

        // Attaching another live view to occupied surface 0 without detaching must throw.
        boolean threw = false;
        try {
            engine.attachSurface(0, viewB);
        } catch (IllegalStateException expected) {
            threw = true;
        }
        check(threw, "attaching a second view to an occupied surface did not throw");

        DataOutputStream wire = new DataOutputStream(toEngine);
        writeHandshakeReply(wire, Protocol.HANDSHAKE_ACCEPTED, 2, 1, 2, engine.engineId(), Protocol.SUPPORTED_FEATURES, "");
        // Send BATCH to surface 0.
        writeFrame(wire, Protocol.BATCH, ByteBuffer.allocate(8).putInt(0).putInt(1).array());
        // Send paired PIXEL_FRAME + BATCH to surface B.
        writeFrame(wire, Protocol.PIXEL_FRAME, new byte[]{0, 0, 0, 1});
        writeFrame(wire, Protocol.BATCH, ByteBuffer.allocate(8).putInt(surfaceB).putInt(2).array());
        wire.flush();

        check(surfaceAGotBatch.await(5, TimeUnit.SECONDS), "surface A did not receive its batch");
        check(surfaceBGotPixelAndBatch.await(5, TimeUnit.SECONDS), "surface B did not receive paired pixel + batch");
        check(surfaceAEvents.equals(Arrays.asList("k=" + Protocol.BATCH)), "surface A saw unexpected frames: " + surfaceAEvents);
        check(surfaceBEvents.equals(Arrays.asList("k=" + Protocol.PIXEL_FRAME, "k=" + Protocol.BATCH)),
                "surface B saw unexpected frames: " + surfaceBEvents);

        // Destroy surface B: cleans up surface B's text cache & checkpoints, leaves surface A healthy.
        engine.endSurface(surfaceB, viewB);
        check(!engine.hasSurface(surfaceB) && engine.hasSurface(0), "surface B end corrupted surface registry");
        check(engine.stateStore.takeVideo(surfaceB, 7) == null, "surface B checkpoint survived endSurface");
        check(engine.stateStore.takeVideo(0, 7) != null, "surface A checkpoint was wiped by surface B end");

        // Frames sent to destroyed surface B are dropped; frames sent to surface A still deliver.
        writeFrame(wire, Protocol.BATCH, ByteBuffer.allocate(8).putInt(surfaceB).putInt(9).array());
        writeFrame(wire, Protocol.BATCH, ByteBuffer.allocate(8).putInt(0).putInt(3).array());
        wire.flush();
        check(surfaceAGotPostDestroy.await(5, TimeUnit.SECONDS), "surface A stopped working after surface B destroyed");
        check(surfaceBEvents.size() == 2, "destroyed surface B still received a frame");

        // Detach viewA from surface 0 and attach a brand-new replacement viewA2 on surface 0!
        long detachGenA = engine.detachSurface(0, viewA);
        NsgoEngine.Listener viewA2 = new NsgoEngine.Listener() {
            public void onMessage(int kind, byte[] payload) {
                surfaceAReplacementEvents.add("k=" + kind);
                if (kind == Protocol.EXTENDED || kind == Protocol.BATCH) {
                    replacementGotResetAndBatch.countDown();
                }
            }
            public void onProcessEnded(IOException error) {}
            public void onLog(String line) {}
        };
        long genA2 = engine.attachSurface(0, viewA2);
        check(genA2 > detachGenA && detachGenA > genA, "generations did not advance monotonically: " + genA + ", " + detachGenA + ", " + genA2);

        ByteArrayOutputStream reset = new ByteArrayOutputStream();
        DataOutputStream rd = new DataOutputStream(reset);
        rd.writeByte(Protocol.EXT_SURFACE_RESET);
        rd.writeInt(0);
        rd.writeLong(genA2);
        writeFrame(wire, Protocol.EXTENDED, reset.toByteArray());
        writeFrame(wire, Protocol.BATCH, ByteBuffer.allocate(8).putInt(0).putInt(4).array());
        wire.flush();
        check(replacementGotResetAndBatch.await(5, TimeUnit.SECONDS), "replacement view did not receive reset + batch");
        check(surfaceAReplacementEvents.equals(Arrays.asList("k=" + Protocol.EXTENDED, "k=" + Protocol.BATCH)),
                "unexpected replacement view events: " + surfaceAReplacementEvents);

        toEngine.close();
        engine.destroy();
    }

    /** Verifies ViewAttachment rejects deltas on a brand-new replacement view until matching EXT_SURFACE_RESET. */
    private static void replacementViewGenerationFencing() {
        ViewAttachment oldView = new ViewAttachment();
        long g1 = oldView.attach(1, false);
        check(oldView.permits(g1), "initial view should permit g1");
        long g2 = oldView.detach(2);
        check(!oldView.permits(g1) && !oldView.permits(g2), "detached view permitted work");

        // Brand-new NsgoView instance attaching to running engine starts waiting for gen 3 reset.
        ViewAttachment newView = new ViewAttachment();
        long g3 = newView.attach(3, true);
        check(g3 == 3 && newView.waiting() && newView.token() == -1, "replacement view accepted delta before reset");
        check(!newView.reset(g1) && !newView.reset(g2), "stale reset unlocked replacement view");
        check(newView.reset(g3) && newView.permits(g3), "matching reset did not unlock replacement view");
        check(!newView.permits(g1) && !newView.permits(g2), "stale generations permitted after reset");
    }

    /** An engine on pipes, the requests it reads and the answers it writes. */
    private static final class Wire implements AutoCloseable {
        final Context context = new Context();
        final NsgoEngine engine = new NsgoEngine(context);
        private final DataOutputStream out;
        private final DataInputStream in;
        private final PipedOutputStream toEngine = new PipedOutputStream();
        private int marks;

        Wire() throws Exception {
            RecordingService.granted = Notifications.granted = Notifications.asked = false;
            PipedOutputStream fromEngine = new PipedOutputStream();
            in = new DataInputStream(new PipedInputStream(fromEngine, 64 * 1024));
            attachFakeRunningProcess(engine, new PipedInputStream(toEngine, 64 * 1024), fromEngine, new ByteArrayInputStream(new byte[0]));
            out = new DataOutputStream(toEngine);
            engine.serveWithoutSurface();
            writeHandshakeReply(out, Protocol.HANDSHAKE_ACCEPTED, 2, 1, 2, engine.engineId(), Protocol.SUPPORTED_FEATURES, "");
        }

        void send(int kind, byte[] payload) throws IOException {
            writeFrame(out, kind, payload);
            out.flush();
        }

        void extended(int ext, Protocol.Body body) throws IOException {
            ByteArrayOutputStream bytes = new ByteArrayOutputStream();
            DataOutputStream d = new DataOutputStream(bytes);
            d.writeByte(ext);
            body.write(d);
            send(Protocol.EXTENDED, bytes.toByteArray());
        }

        void recording(String op, int id) throws IOException {
            send(Protocol.RECORDING, ("{\"op\":\"" + op + "\",\"id\":" + id + "}").getBytes("UTF-8"));
        }

        void askNotifications(int surface, int count) throws IOException {
            extended(Protocol.EXT_NOTIFICATION_COMMAND, d -> {
                d.writeByte(Protocol.NOTIFICATION_ASK);
                d.writeInt(surface);
                d.writeInt(count);
            });
        }

        void serviceItem(int surface, int item, Protocol.Body body) throws IOException {
            extended(Protocol.EXT_SERVICE_ITEM, d -> {
                d.writeInt(surface);
                d.writeByte(item);
                body.write(d);
            });
        }

        /** Sends what the reader thread answers at once, after all it read before. */
        private void mark() throws IOException {
            extended(Protocol.EXT_VIDEO_FRAME, d -> d.writeInt(++marks));
        }

        /** Every answer since the last call, each "kind text": the app's requests until now are done and answered. */
        List<String> answers() throws Exception {
            mark();
            List<String> answers = new ArrayList<>();
            boolean posted = false;
            while (true) {
                int kind = in.readUnsignedByte();
                byte[] payload = new byte[in.readInt()];
                in.readFully(payload);
                DataInputStream d = new DataInputStream(new ByteArrayInputStream(payload));
                switch (kind) {
                    case Protocol.VIDEO_FRAME_REPLY:
                        if (payload.length != 4) {
                            answers.add(kind + " " + payload[0]);
                            break;
                        }
                        check(d.readInt() == marks, "a mark came out of order");
                        if (posted) return answers;
                        // The reader took everything; the UI thread may still hold what it posted.
                        posted = true;
                        Handler.run(() -> {});
                        mark();
                        break;
                    case Protocol.EVENT: {
                        int surface = d.readInt();
                        int evKind = d.readUnsignedByte();
                        check(d.readInt() == 0, "an answer names a node");
                        int count = d.readInt();
                        d.readFully(new byte[8]);
                        String text = Protocol.readString(d);
                        d.readFully(new byte[8]);
                        int index = d.readInt();
                        d.readFully(new byte[1 + 12 + 1 + 17]);
                        String data = Protocol.readString(d);
                        boolean finished = d.readBoolean();
                        d.readFully(new byte[18]);
                        check(d.read() < 0, "an answer names an attachment, which a later one would fence out");
                        if (evKind == Protocol.EVENT_NOTIFICATION) {
                            answers.add("notification " + surface + ":" + count + " " + index + " " + finished);
                        } else {
                            answers.add("event " + evKind + " " + surface + ":" + count + " " + index + " " + finished
                                    + (text.isEmpty() ? "" : " text=" + text)
                                    + (data.isEmpty() ? "" : " data=" + data));
                        }
                        break;
                    }
                    case Protocol.DISCOVERY_REPLY: {
                        int surface = d.readInt();
                        int count = d.readInt();
                        String err = Protocol.readString(d);
                        boolean removed = err.isEmpty() && d.readBoolean();
                        String name = err.isEmpty() ? Protocol.readString(d) : "";
                        answers.add("discovery " + surface + ":" + count + " " + (err.isEmpty() ? name + ":" + removed : err));
                        break;
                    }
                    case Protocol.AUDIO_REPORT:
                        answers.add("audio " + new String(payload, "UTF-8"));
                        break;
                    case Protocol.SENSOR_REPORT:
                        answers.add("sensor " + new String(payload, "UTF-8"));
                        break;
                    case Protocol.RECORDING_REPORT:
                        answers.add(new String(payload, "UTF-8"));
                        break;
                    case Protocol.LIVE_REPORT:
                        break;
                    default:
                        answers.add(kind + " " + payload[0]);
                }
            }
        }

        void expect(String when, String... want) throws Exception {
            List<String> got = answers();
            check(got.equals(Arrays.asList(want)), when + ": answers " + got + ", want " + Arrays.asList(want));
        }

        /** The user answers the prompt of request, in the activity view shows. */
        void answered(int request, String... permissions) throws Exception {
            Handler.run(() -> check(engine.services.permissionResult(request, permissions), "no prompt of the services under " + request));
        }

        @Override
        public void close() throws Exception {
            toEngine.close();
            engine.destroy();
        }
    }

    private static NsgoEngine.Listener viewIn(Activity activity) {
        return new NsgoEngine.Listener() {
            public void onMessage(int kind, byte[] payload) { throw new AssertionError("a view got the process's message " + kind); }
            public void onProcessEnded(IOException error) {}
            public void onLog(String line) {}
            public Activity currentActivity() { return activity; }
        };
    }

    private static Activity activityOf(Application application) {
        Activity activity = new Activity();
        activity.application = application;
        return activity;
    }

    private static void showNotification(Wire w, int surface, int count, long at) throws IOException {
        w.extended(Protocol.EXT_NOTIFICATION, d -> {
            d.writeInt(surface);
            d.writeInt(count);
            for (String s : new String[] {"id", "title", "body"}) Protocol.writeString(d, s);
            d.writeByte(0);
            d.writeLong(at);
            d.writeByte(0);
            Protocol.writeString(d, "");
            Protocol.writeString(d, "");
            d.writeInt(0);
            d.writeInt(0);
        });
    }

    /** #7754: each service's request, sent while no surface is attached, is answered once; those that need an activity fail at once. */
    private static void servicesAnswerWithoutASurface() throws Exception {
        try (Wire w = new Wire()) {
            w.extended(Protocol.EXT_VIDEO_FRAME, d -> d.writeByte(7));
            w.expect("a video frame", Protocol.VIDEO_FRAME_REPLY + " 7");
            w.extended(Protocol.EXT_NOW_PLAYING, d -> d.writeByte(8));
            w.expect("Now Playing", Protocol.NOW_PLAYING_COMMAND + " 8");
            w.extended(Protocol.EXT_AUDIO_OUTPUT, d -> d.writeByte(9));
            w.expect("PCM output", Protocol.AUDIO_OUTPUT_REPORT + " 1");
            w.extended(Protocol.EXT_GAME_SERVICES, d -> d.writeByte(0));
            w.expect("Play Games", Protocol.GAME_SERVICES_REPORT + " 0");
            w.extended(Protocol.EXT_CLOUD_STORAGE, d -> d.writeByte(0));
            w.expect("cloud storage", Protocol.CLOUD_STORAGE_REPORT + " 0");

            // Without an activity nothing can ask for a permission.
            w.extended(Protocol.EXT_CAMERA, d -> d.writeByte(0));
            w.expect("a camera not granted", Protocol.CAMERA_REPORT + " 0");
            w.recording("authorize", 1);
            w.recording("start", 2);
            w.recording("capture_start", 3);
            w.expect("a microphone not granted", "authorized 1 unavailable", "ended 2 unavailable", "capture_ended 3 unavailable");
            w.askNotifications(5, 4);
            showNotification(w, 5, 6, 0);
            w.expect("notifications not granted", "notification 5:4 " + Protocol.NOTIFICATIONS_NOT_ASKED + " false", "notification 5:6 0 false");

            // What is granted works, but for a recording's service, which Android starts only from a visible app.
            RecordingService.granted = Notifications.granted = true;
            w.recording("authorize", 7);
            w.recording("capture_start", 8);
            w.recording("capture_stop", 8);
            w.recording("start", 9);
            w.recording("stop", 9);
            // A stop takes no turn on the UI thread, so it may pass a start.
            List<String> microphone = w.answers();
            Collections.sort(microphone);
            check(microphone.equals(Arrays.asList("authorized 7", "capture stopped 8", "capturing 8", "ended 9 unavailable", "stopped 9")), "a granted microphone: answers " + microphone);
            w.askNotifications(0, 10);
            showNotification(w, 0, 11, 0);
            showNotification(w, 0, 12, 1L << 40);
            w.expect("granted notifications", "notification 0:10 " + Protocol.NOTIFICATIONS_GRANTED + " false", "notification 0:11 0 true", "notification 0:12 0 true");
            w.extended(Protocol.EXT_NOTIFICATION_COMMAND, d -> { d.writeByte(Protocol.NOTIFICATION_CLOSE); Protocol.writeString(d, "id"); });
            w.extended(Protocol.EXT_NOTIFICATION_COMMAND, d -> { d.writeByte(Protocol.NOTIFICATION_BADGE); d.writeInt(3); });
            w.expect("a close and a badge");
            check("id".equals(Notifications.closed) && Notifications.badge == 3, "the notification stays or has no badge");

            // The microphones, which a change reports and an equal state does not.
            w.engine.services.start();
            w.expect("the microphones at the start", "state true 0");
            RecordingService.devices = 1;
            Handler.run(() -> w.context.audio.callback.onAudioDevicesAdded(new AudioDeviceInfo[] {new AudioDeviceInfo()}));
            Handler.run(() -> w.context.audio.callback.onAudioDevicesAdded(new AudioDeviceInfo[] {new AudioDeviceInfo()}));
            w.expect("a plugged microphone", "state true 1");
        }
    }

    /** #7796: local discovery, audio players, sensors, speech, speaking, permission status, biometric availability and activity-requiring one-time requests each answer once with no surface attached. */
    private static void oneTimeRequestsAndDiscoveryWithoutASurface() throws Exception {
        try (Wire w = new Wire()) {
            w.context.pm.info.requestedPermissions = new String[] {Permissions.CAMERA, Speech.PERMISSION};
            w.context.pm.canInstallPackages = true;
            Biometrics.enrolledKind = Protocol.BIOMETRIC_FINGERPRINT;
            Biometrics.credentialAvailable = true;
            Overlays.state = Protocol.OVERLAY_GRANTED;

            // Local discovery (EXT_DISCOVERY) works with no view attached.
            w.extended(Protocol.EXT_DISCOVERY, d -> {
                d.writeInt(5);
                d.writeInt(1);
                d.writeByte(Protocol.DISCOVERY_BROWSE);
                Protocol.writeString(d, "_http._tcp.");
            });
            w.expect("discovery without a view", "discovery 5:1 svc:false");

            // Audio players & observation (EXT_AUDIO_OBSERVE, ITEM_AUDIO via EXT_SERVICE_ITEM, EXT_AUDIO_FILE).
            w.extended(Protocol.EXT_AUDIO_OBSERVE, d -> d.writeInt(5));
            w.serviceItem(5, Protocol.ITEM_AUDIO, d -> {
                d.writeInt(10); // id
                d.writeByte(4); // OPEN
                d.writeInt(0); // playback
            });
            w.extended(Protocol.EXT_AUDIO_FILE, d -> {
                d.writeInt(5);
                d.writeInt(10);
                Protocol.writeString(d, "/cache/track.ogg");
                Protocol.writeString(d, "");
                Protocol.writeString(d, "");
            });
            w.expect("audio without a view",
                    "audio observe 5",
                    "audio cmd 5:10:4:true",
                    "audio file 5:10:/cache/track.ogg");

            // Sensors: READ works without a view; ASK settles immediately without an Activity.
            w.serviceItem(0, Protocol.ITEM_SENSOR, d -> {
                d.writeInt(20);
                d.writeByte(0); // READ
                d.writeByte(2); // MOTION
            });
            w.serviceItem(0, Protocol.ITEM_SENSOR, d -> {
                d.writeInt(21);
                d.writeByte(1); // ASK
                d.writeByte(0); // LOCATION
            });
            w.expect("sensors without a view",
                    "sensor sensor 20 cmd 0 kind 2",
                    "sensor sensor 21 ask false");

            // Speech: ungranted without an Activity fails immediately with not-allowed; granted starts without a view.
            w.serviceItem(0, Protocol.ITEM_SPEECH, d -> {
                d.writeInt(30);
                d.writeByte(Speech.START);
                Protocol.writeString(d, "en-US");
                d.writeByte(0);
            });
            w.expect("speech ungranted without a view",
                    "event " + Protocol.EVENT_SPEECH + " 0:30 " + Speech.ENDED + " false data=not-allowed");
            w.context.granted.add(Speech.PERMISSION);
            w.serviceItem(0, Protocol.ITEM_SPEECH, d -> {
                d.writeInt(31);
                d.writeByte(Speech.START);
                Protocol.writeString(d, "en-US");
                d.writeByte(0);
            });
            w.expect("speech granted without a view",
                    "event " + Protocol.EVENT_SPEECH + " 0:31 " + Speech.STARTED + " false");

            // Speaking (TTS): VOICES and START both work without a view.
            w.serviceItem(0, Protocol.ITEM_SPEAK, d -> {
                d.writeInt(40);
                d.writeByte(Speaker.VOICES);
                Protocol.writeString(d, "");
                Protocol.writeString(d, "");
                Protocol.writeString(d, "");
                d.writeFloat(1);
                d.writeFloat(1);
            });
            w.serviceItem(0, Protocol.ITEM_SPEAK, d -> {
                d.writeInt(41);
                d.writeByte(Speaker.START);
                Protocol.writeString(d, "hello");
                Protocol.writeString(d, "en-US");
                Protocol.writeString(d, "");
                d.writeFloat(1);
                d.writeFloat(1);
            });
            w.expect("speaking without a view",
                    "event " + Protocol.EVENT_SPEAK + " 0:40 0 false data=[]",
                    "event " + Protocol.EVENT_SPEAK + " 0:41 0 false");

            // Permission status, overlay permission check, install-package status, biometric & device-credential availability work without a view.
            w.serviceItem(0, Protocol.ITEM_PERMISSION, d -> {
                d.writeInt(50);
                d.writeByte(Protocol.PERMISSION_CHECK);
                Protocol.writeString(d, "camera");
            });
            w.serviceItem(0, Protocol.ITEM_PERMISSION, d -> {
                d.writeInt(51);
                d.writeByte(Protocol.PERMISSION_ASK);
                Protocol.writeString(d, "camera");
            });
            w.serviceItem(0, Protocol.ITEM_PERMISSION, d -> {
                d.writeInt(52);
                d.writeByte(Protocol.PERMISSION_OPEN_SETTINGS);
                Protocol.writeString(d, "camera");
            });
            w.serviceItem(0, Protocol.ITEM_OVERLAY_PERMISSION, d -> {
                d.writeInt(53);
                d.writeByte(0); // check
            });
            w.serviceItem(0, Protocol.ITEM_OVERLAY_PERMISSION, d -> {
                d.writeInt(54);
                d.writeByte(1); // ask without an Activity answers immediately
            });
            w.serviceItem(0, Protocol.ITEM_CAN_INSTALL_PACKAGES, d -> d.writeInt(55));
            w.serviceItem(0, Protocol.ITEM_BIOMETRIC_AVAILABILITY, d -> {
                d.writeInt(56);
                d.writeByte(0);
            });
            w.serviceItem(0, Protocol.ITEM_BIOMETRIC_AVAILABILITY, d -> {
                d.writeInt(57);
                d.writeByte(1); // device credential
            });
            w.expect("permissions and biometric availability without a view",
                    "event " + Protocol.EVENT_PERMISSION + " 0:50 " + Protocol.PERMISSION_NOT_ASKED + " false",
                    "event " + Protocol.EVENT_PERMISSION + " 0:51 " + Protocol.PERMISSION_NOT_ASKED + " false",
                    "event " + Protocol.EVENT_PERMISSION + " 0:52 0 false",
                    "event " + Protocol.EVENT_OVERLAY_PERMISSION + " 0:53 " + Protocol.OVERLAY_GRANTED + " false",
                    "event " + Protocol.EVENT_OVERLAY_PERMISSION + " 0:54 " + Protocol.OVERLAY_GRANTED + " false",
                    "event " + Protocol.EVENT_FILES + " 0:55 0 true",
                    "event " + Protocol.EVENT_BIOMETRIC + " 0:56 " + Protocol.BIOMETRIC_FINGERPRINT + " false",
                    "event " + Protocol.EVENT_BIOMETRIC + " 0:57 1 false");

            // Activity-requiring one-time requests fail at once with an error/answer when no view is attached.
            w.serviceItem(0, Protocol.ITEM_BIOMETRIC_AUTHENTICATE, d -> {
                d.writeInt(60);
                Protocol.writeString(d, "Unlock");
                d.writeByte(0);
            });
            w.serviceItem(0, Protocol.ITEM_PICK_IMAGES, d -> {
                d.writeInt(61);
                d.writeInt(1);
                d.writeInt(0);
                d.writeFloat(0);
                d.writeByte(0);
            });
            w.serviceItem(0, Protocol.ITEM_TAKE_PHOTO, d -> {
                d.writeInt(62);
                d.writeInt(1);
                d.writeInt(0);
                d.writeFloat(0);
                d.writeByte(0);
            });
            w.serviceItem(0, Protocol.ITEM_PICK_FILES, d -> {
                d.writeInt(63);
                d.writeInt(1);
                d.writeInt(0);
            });
            w.serviceItem(0, Protocol.ITEM_PICK_DIRECTORIES, d -> {
                d.writeInt(64);
                d.writeInt(1);
            });
            w.serviceItem(0, Protocol.ITEM_SAVE_FILE, d -> {
                d.writeInt(65);
                Protocol.writeString(d, "/tmp/doc.txt");
                Protocol.writeString(d, "doc.txt");
                Protocol.writeString(d, "text/plain");
            });
            w.serviceItem(0, Protocol.ITEM_SAVE_FILE_PREFLIGHT, d -> {
                d.writeInt(66);
                Protocol.writeString(d, "/tmp/doc2.txt");
                Protocol.writeString(d, "doc2.txt");
                Protocol.writeString(d, "text/plain");
            });
            w.serviceItem(0, Protocol.ITEM_SHARE, d -> {
                d.writeInt(67);
                Protocol.writeString(d, "hello");
                d.writeInt(0);
            });
            w.serviceItem(0, Protocol.ITEM_OPEN_URL, d -> {
                d.writeInt(68);
                Protocol.writeString(d, "https://example.com");
            });
            w.serviceItem(0, Protocol.ITEM_OPEN_FILE, d -> {
                d.writeInt(69);
                Protocol.writeString(d, "/tmp/a.pdf");
                Protocol.writeString(d, "a.pdf");
                Protocol.writeString(d, "application/pdf");
            });
            w.serviceItem(0, Protocol.ITEM_INSTALL_PACKAGE, d -> {
                d.writeInt(70);
                Protocol.writeString(d, "/tmp/a.apk");
                Protocol.writeString(d, "a.apk");
            });
            w.serviceItem(0, Protocol.ITEM_INSTALL_SETTINGS, d -> d.writeInt(71));
            w.serviceItem(0, Protocol.ITEM_AUTH_SESSION, d -> {
                d.writeInt(72);
                d.writeByte(Protocol.AUTH_START);
                Protocol.writeString(d, "myapp");
                Protocol.writeString(d, "");
                Protocol.writeString(d, "/cb");
                d.writeByte(0);
                Protocol.writeString(d, "");
            });
            w.expect("activity-dependent requests fail at once without a view",
                    "event " + Protocol.EVENT_BIOMETRIC + " 0:60 " + Protocol.BIOMETRIC_UNAVAILABLE + " false",
                    "event " + Protocol.EVENT_PICK + " 0:61 0 false text=no activity shows the photo picker",
                    "event " + Protocol.EVENT_PICK + " 0:62 0 false text=no activity shows the camera",
                    "event " + Protocol.EVENT_FILES + " 0:63 0 false text=no activity shows documents",
                    "event " + Protocol.EVENT_FILES + " 0:64 0 false text=no activity shows documents",
                    "event " + Protocol.EVENT_FILES + " 0:65 0 false text=no activity shows documents",
                    "event " + Protocol.EVENT_FILES + " 0:66 0 false text=no activity shows documents",
                    "event " + Protocol.EVENT_FILES + " 0:67 0 false text=no activity shows the share sheet",
                    "event " + Protocol.EVENT_OPEN_URL + " 0:68 0 false",
                    "event " + Protocol.EVENT_FILES + " 0:69 0 false text=no activity opens files",
                    "event " + Protocol.EVENT_FILES + " 0:70 0 false text=no activity installs packages",
                    "event " + Protocol.EVENT_FILES + " 0:71 0 false",
                    "event " + Protocol.EVENT_AUTH_SESSION + " 0:72 " + Protocol.AUTH_ENDED + " false text=unavailable data=authentication needs a live Activity");

            // SavePhoto / SaveVideo on API 29+ save directly to MediaStore with no view attached.
            android.os.Build.VERSION.SDK_INT = 34;
            w.serviceItem(0, Protocol.ITEM_SAVE_PHOTO, d -> {
                d.writeInt(73);
                Protocol.writeString(d, "/tmp/pic.jpg");
                Protocol.writeString(d, "pic.jpg");
                Protocol.writeString(d, "image/jpeg");
            });
            // mediaIO posts back to UI thread asynchronously; wait until the answer arrives.
            List<String> photoAnswers = new ArrayList<>();
            for (int i = 0; i < 40 && photoAnswers.isEmpty(); i++) {
                photoAnswers.addAll(w.answers());
                if (photoAnswers.isEmpty()) Thread.sleep(25);
            }
            check(photoAnswers.equals(Arrays.asList("event " + Protocol.EVENT_FILES + " 0:73 0 true data=content://media/photos/pic.jpg")),
                    "save photo without a view: " + photoAnswers);
        }
    }

    /** #7754: a prompt is answered once, though its view detaches, its activity is recreated or goes, or another view attaches meanwhile. */
    private static void promptsAnswerOnceWhateverTheViewsDo() throws Exception {
        Application application = new Application();
        try (Wire w = new Wire()) {
            Activity first = activityOf(application);
            NsgoEngine.Listener view = viewIn(first);
            w.engine.attachSurface(0, view);

            // Two requests share a prompt. The view detaches, and another attaches, before the user answers.
            w.recording("authorize", 1);
            w.recording("capture_start", 2);
            w.expect("a prompt that shows");
            check(first.prompts.equals(Arrays.asList(RecordingService.PERMISSION_REQUEST)), "prompts " + first.prompts);
            w.engine.detachSurface(0, view);
            NsgoEngine.Listener next = viewIn(activityOf(application));
            w.engine.attachSurface(0, next);
            RecordingService.granted = true;
            w.answered(RecordingService.PERMISSION_REQUEST, RecordingService.PERMISSION);
            w.expect("the prompt answered", "state true 1", "authorized 1", "capturing 2");
            w.answered(RecordingService.PERMISSION_REQUEST, RecordingService.PERMISSION);
            w.expect("the prompt answered again");
            check(application.callbacks == null, "the services watch activities without a prompt");

            // The activity is recreated while the prompt shows, and the new one hears the answer.
            w.engine.detachSurface(0, next);
            w.engine.attachSurface(0, view);
            w.askNotifications(0, 3);
            w.askNotifications(9, 4);
            w.expect("a second prompt");
            first.changingConfigurations = first.destroyed = true;
            Handler.run(() -> application.callbacks.onActivityDestroyed(first));
            Activity second = activityOf(application);
            Handler.run(() -> application.callbacks.onActivityCreated(second, null));
            w.expect("a recreated activity");
            w.answered(Notifications.PERMISSION_REQUEST, Notifications.PERMISSION);
            w.expect("the recreated activity's answer", "notification 0:3 " + Protocol.NOTIFICATIONS_DENIED + " false", "notification 9:4 " + Protocol.NOTIFICATIONS_DENIED + " false");

            // The activity goes for good: nothing hears the user any more.
            w.engine.detachSurface(0, view);
            w.engine.attachSurface(0, viewIn(second));
            w.extended(Protocol.EXT_CAMERA, d -> d.writeByte(0));
            w.expect("a third prompt");
            second.finishing = second.destroyed = true;
            Handler.run(() -> application.callbacks.onActivityDestroyed(second));
            w.expect("an activity gone", Protocol.CAMERA_REPORT + " 0");
            w.answered(CameraStream.PERMISSION_REQUEST, Services.CAMERA_PERMISSION);
            w.extended(Protocol.EXT_CAMERA, d -> d.writeByte(0));
            w.expect("a finished activity", Protocol.CAMERA_REPORT + " 0");
            check(application.callbacks == null, "the services still watch the activities");
        }
    }

    /** #7754: the engine's end releases the services, and neither a late message nor a late answer starts one. */
    private static void servicesEndWithTheEngine() throws Exception {
        Application application = new Application();
        Wire w = new Wire();
        Activity activity = activityOf(application);
        NsgoEngine.Listener view = viewIn(activity);
        w.engine.attachSurface(0, view);
        w.engine.services.start();
        w.extended(Protocol.EXT_NOW_PLAYING, d -> d.writeByte(1));
        w.extended(Protocol.EXT_AUDIO_OUTPUT, d -> d.writeByte(1));
        w.extended(Protocol.EXT_CAMERA, d -> d.writeByte(0));
        w.extended(Protocol.EXT_DISCOVERY, d -> {
            d.writeInt(0);
            d.writeInt(1);
            d.writeByte(Protocol.DISCOVERY_BROWSE);
            Protocol.writeString(d, "_http._tcp.");
        });
        w.extended(Protocol.EXT_AUDIO_OBSERVE, d -> d.writeInt(0));
        w.serviceItem(0, Protocol.ITEM_SENSOR, d -> {
            d.writeInt(1);
            d.writeByte(0);
            d.writeByte(2);
        });
        w.serviceItem(0, Protocol.ITEM_SPEECH, d -> {
            d.writeInt(1);
            d.writeByte(Speech.STOP);
            Protocol.writeString(d, "");
            d.writeByte(0);
        });
        int speakerReleasedBefore = Speaker.released.get();
        w.answers();
        check(NowPlaying.open.get() == 1 && AudioOutput.open.get() == 1
                && Discovery.open.get() == 1 && Audio.open.get() == 1
                && Sensors.open.get() == 1 && Speech.open.get() == 1
                && w.context.audio.callback != null && application.callbacks != null, "the services did not start");
        // A view that leaves takes none of them along.
        w.engine.detachSurface(0, view);
        w.answers();
        check(NowPlaying.open.get() == 1 && AudioOutput.open.get() == 1
                && Discovery.open.get() == 1 && Audio.open.get() == 1
                && Sensors.open.get() == 1 && Speech.open.get() == 1, "a service ended with the view");
        w.close();
        w.engine.services.close();
        Handler.run(() -> {});
        check(NowPlaying.open.get() == 0 && AudioOutput.open.get() == 0
                && Discovery.open.get() == 0 && Audio.open.get() == 0
                && Sensors.open.get() == 0 && Speech.open.get() == 0
                && Speaker.released.get() > speakerReleasedBefore
                && w.context.audio.callback == null && application.callbacks == null, "a service outlived its engine");
        check(w.engine.services.message(Protocol.EXTENDED, new byte[] {Protocol.EXT_NOW_PLAYING, 1})
                && w.engine.services.message(Protocol.EXTENDED, new byte[] {Protocol.EXT_AUDIO_OUTPUT, 1}), "a late message went elsewhere");
        w.answered(CameraStream.PERMISSION_REQUEST, Services.CAMERA_PERMISSION);
        Handler.run(() -> {});
        check(NowPlaying.open.get() == 0 && AudioOutput.open.get() == 0, "a service started after the engine's end");
    }

    private static void attachFakeRunningProcess(NsgoEngine engine, InputStream stdout, OutputStream stdin, InputStream stderr) throws Exception {
        java.lang.reflect.Field outField = NsgoEngine.class.getDeclaredField("out");
        outField.setAccessible(true);
        outField.set(engine, new DataOutputStream(stdin));
        java.lang.reflect.Field procField = NsgoEngine.class.getDeclaredField("process");
        procField.setAccessible(true);
        procField.set(engine, new Process() {
            private volatile boolean alive = true;
            public InputStream getInputStream() { return stdout; }
            public InputStream getErrorStream() { return stderr; }
            public OutputStream getOutputStream() { return stdin; }
            public int waitFor() { alive = false; return 0; }
            public int exitValue() { return 0; }
            public boolean isAlive() { return alive; }
            public void destroy() { alive = false; }
        });
    }

    private static void writeHandshakeReply(DataOutputStream out, int status, int ver, int minVer, int negotiated,
            String engineId, long features, String reason) throws IOException {
        ByteArrayOutputStream body = new ByteArrayOutputStream();
        DataOutputStream d = new DataOutputStream(body);
        d.writeByte(Protocol.EXT_ENGINE_HANDSHAKE);
        d.writeByte(status);
        d.writeInt(ver);
        d.writeInt(minVer);
        d.writeInt(negotiated);
        Protocol.writeString(d, engineId);
        d.writeLong(features);
        Protocol.writeString(d, reason);
        writeFrame(out, Protocol.EXTENDED, body.toByteArray());
    }

    private static void writeFrame(DataOutputStream out, int kind, byte[] payload) throws IOException {
        out.writeByte(kind);
        out.writeInt(payload.length);
        out.write(payload);
    }

    private static void check(boolean condition, String message) {
        if (!condition) throw new AssertionError(message);
    }
}
