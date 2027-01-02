package dev.oneo.nsgo;

import android.content.Context;
import java.io.File;
import java.io.IOException;
import java.io.RandomAccessFile;
import java.nio.channels.FileChannel;
import java.nio.channels.FileLock;
import java.nio.file.Files;
import java.util.concurrent.CountDownLatch;
import java.util.concurrent.TimeUnit;
import java.util.concurrent.atomic.AtomicBoolean;

/**
 * Verifies NsgoEngine process exit waiting, destroyForcibly escalation, exclusive per-data-directory serialization for standalone engines, and concurrent embedded engines across separate or shared contexts.
 */
public final class EngineLifecycleCheck {
    public static void main(String[] args) throws Exception {
        if (args.length >= 2) {
            child(args[0], args[1]);
            return;
        }
        destroyWaitsForGracefulExit();
        destroyEscalatesToForcibleKill();
        concurrentDestroyWaitsUntilExit();
        startExclusiveReplacesAndWaitsOnSameDataDir();
        startExclusiveAllowsDifferentDataDirs();
        followsNetworkWithoutViews();
        System.out.println("ok");
    }

    private static void child(String mode, String lockPath) throws Exception {
        if ("record".equals(mode)) {
            Files.copy(System.in, new File(lockPath).toPath(), java.nio.file.StandardCopyOption.REPLACE_EXISTING);
            return;
        }
        RandomAccessFile raf = new RandomAccessFile(lockPath, "rw");
        FileChannel ch = raf.getChannel();
        FileLock lock = ch.tryLock();
        if (lock == null) {
            System.err.println("LOCK_CONTENDED");
            System.err.flush();
            System.exit(42);
        }
        if ("graceful".equals(mode)) {
            Runtime.getRuntime().addShutdownHook(new Thread(() -> {
                try {
                    Thread.sleep(150);
                } catch (InterruptedException ignored) {
                }
                try {
                    lock.release();
                    ch.close();
                    raf.close();
                } catch (IOException ignored) {
                }
            }));
        } else if ("stubborn".equals(mode)) {
            Runtime.getRuntime().addShutdownHook(new Thread(() -> {
                // Simulate a process that stalls on SIGTERM until SIGKILL arrives.
                try {
                    Thread.sleep(60_000);
                } catch (InterruptedException ignored) {
                }
            }));
        }
        System.err.println("READY");
        System.err.flush();
        try {
            Thread.sleep(60_000);
        } catch (InterruptedException ignored) {
        }
    }

    /** The engine, not the view that started it, follows the network: attached views hear of a change, the process hears of new DNS servers with none attached, and the end stops it (https://github.com/nsgo-dev/nsgo/issues/5561). */
    private static void followsNetworkWithoutViews() throws Exception {
        File dir = Files.createTempDirectory("nsgo-network").toFile();
        File sent = new File(dir, "sent");
        NsgoEngine engine = new NsgoEngine(new Context());
        int[] changes = new int[1];
        NsgoEngine.Listener view = new NsgoEngine.Listener() {
            public void onMessage(int kind, byte[] payload) {}
            public void onProcessEnded(IOException error) {}
            public void onLog(String line) {}
            public void onNetworkChanged() { changes[0]++; }
        };
        try {
            check(engine.networkFlags() == 0, "network flags before the process");
            engine.start(childBuilder("record", dir, sent));
            NetworkWatch network = NetworkWatch.last;
            engine.attachSurface(0, view);
            network.flags = 24;
            network.changed.run();
            check(changes[0] == 1 && engine.networkFlags() == 24, "the attached view did not hear of the network");
            engine.detachSurface(0, view);
            network.changed.run();
            check(changes[0] == 1, "a detached view heard of the network");
            network.dns.accept(java.util.Arrays.asList("192.0.2.53"));
            boolean told = false;
            for (int i = 0; i < 200 && !told; i++) {
                Thread.sleep(50);
                told = sent.exists() && new String(Files.readAllBytes(sent.toPath()), "ISO-8859-1").contains("192.0.2.53");
            }
            check(told, "the process did not hear of the DNS servers with no view attached");
            check(network.stops == 0, "the engine stopped following the network while its process ran");
            engine.destroy();
            check(network.stops == 1, "destroy stopped following the network " + network.stops + " times, want once");
        } finally {
            engine.destroy();
            sent.delete();
            dir.delete();
        }
    }

    private static ProcessBuilder childBuilder(String mode, File dataDir, File lockFile) {
        String java = new File(System.getProperty("java.home"), "bin/java").getPath();
        ProcessBuilder pb = new ProcessBuilder(
                java, "-Xmx32m", "-cp", System.getProperty("java.class.path"),
                EngineLifecycleCheck.class.getName(), mode, lockFile.getAbsolutePath());
        pb.environment().put("NSGO_DATA_DIR", dataDir.getAbsolutePath());
        return pb;
    }

    private static CountDownLatch attachReady(NsgoEngine engine, AtomicBoolean contended) {
        CountDownLatch ready = new CountDownLatch(1);
        engine.attach(new NsgoEngine.Listener() {
            public void onMessage(int kind, byte[] payload) {}
            public void onProcessEnded(IOException error) {}
            public void onLog(String line) {
                if ("READY".equals(line)) ready.countDown();
                if ("LOCK_CONTENDED".equals(line)) contended.set(true);
            }
        });
        return ready;
    }

    private static boolean canLock(File lockFile) throws IOException {
        try (RandomAccessFile raf = new RandomAccessFile(lockFile, "rw");
             FileChannel ch = raf.getChannel()) {
            FileLock lock = ch.tryLock();
            if (lock == null) return false;
            lock.release();
            return true;
        }
    }

    private static void destroyWaitsForGracefulExit() throws Exception {
        File dir = Files.createTempDirectory("nsgo-graceful-").toFile();
        File lock = new File(dir, "app.lock");
        long prevGrace = NsgoEngine.destroyGraceMs;
        long prevForce = NsgoEngine.destroyForceMs;
        NsgoEngine.destroyGraceMs = 2_000;
        NsgoEngine.destroyForceMs = 1_000;
        NsgoEngine engine = new NsgoEngine(new Context());
        try {
            AtomicBoolean contended = new AtomicBoolean();
            engine.start(childBuilder("graceful", dir, lock));
            CountDownLatch ready = attachReady(engine, contended);
            check(ready.await(5, TimeUnit.SECONDS), "graceful child never became ready");
            check(!canLock(lock), "graceful child did not hold lock");
            engine.destroy();
            check(!engine.isAlive(), "engine still alive after destroy");
            check(canLock(lock), "destroy returned while graceful child still held lock");
        } finally {
            engine.destroy();
            NsgoEngine.destroyGraceMs = prevGrace;
            NsgoEngine.destroyForceMs = prevForce;
        }
    }

    private static void destroyEscalatesToForcibleKill() throws Exception {
        File dir = Files.createTempDirectory("nsgo-stubborn-").toFile();
        File lock = new File(dir, "app.lock");
        long prevGrace = NsgoEngine.destroyGraceMs;
        long prevForce = NsgoEngine.destroyForceMs;
        NsgoEngine.destroyGraceMs = 200;
        NsgoEngine.destroyForceMs = 2_000;
        NsgoEngine engine = new NsgoEngine(new Context());
        try {
            AtomicBoolean contended = new AtomicBoolean();
            engine.start(childBuilder("stubborn", dir, lock));
            CountDownLatch ready = attachReady(engine, contended);
            check(ready.await(5, TimeUnit.SECONDS), "stubborn child never became ready");
            check(!canLock(lock), "stubborn child did not hold lock");
            long startMs = System.currentTimeMillis();
            engine.destroy();
            long elapsedMs = System.currentTimeMillis() - startMs;
            check(!engine.isAlive(), "stubborn engine still alive after destroy");
            check(canLock(lock), "destroy did not forcibly kill stubborn child");
            check(elapsedMs < 3_000, "destroy waited too long on stubborn child: " + elapsedMs + "ms");
        } finally {
            engine.destroy();
            NsgoEngine.destroyGraceMs = prevGrace;
            NsgoEngine.destroyForceMs = prevForce;
        }
    }

    private static void concurrentDestroyWaitsUntilExit() throws Exception {
        File dir = Files.createTempDirectory("nsgo-concurrent-destroy-").toFile();
        File lock = new File(dir, "app.lock");
        long prevGrace = NsgoEngine.destroyGraceMs;
        long prevForce = NsgoEngine.destroyForceMs;
        NsgoEngine.destroyGraceMs = 2_000;
        NsgoEngine.destroyForceMs = 1_000;
        NsgoEngine engine = new NsgoEngine(new Context());
        try {
            AtomicBoolean contended = new AtomicBoolean();
            engine.start(childBuilder("graceful", dir, lock));
            CountDownLatch ready = attachReady(engine, contended);
            check(ready.await(5, TimeUnit.SECONDS), "concurrent child never became ready");
            AtomicBoolean secondSawUnlocked = new AtomicBoolean();
            Thread first = new Thread(engine::destroy, "destroy-1");
            Thread second = new Thread(() -> {
                engine.destroy();
                try {
                    secondSawUnlocked.set(canLock(lock));
                } catch (IOException e) {
                    throw new RuntimeException(e);
                }
            }, "destroy-2");
            first.start();
            Thread.sleep(30);
            second.start();
            first.join(5_000);
            second.join(5_000);
            check(!first.isAlive() && !second.isAlive(), "destroy threads did not finish");
            check(secondSawUnlocked.get(), "second concurrent destroy returned before child exited");
        } finally {
            engine.destroy();
            NsgoEngine.destroyGraceMs = prevGrace;
            NsgoEngine.destroyForceMs = prevForce;
        }
    }

    private static void startExclusiveReplacesAndWaitsOnSameDataDir() throws Exception {
        File dir = Files.createTempDirectory("nsgo-exclusive-same-").toFile();
        File lock = new File(dir, "app.lock");
        long prevGrace = NsgoEngine.destroyGraceMs;
        long prevForce = NsgoEngine.destroyForceMs;
        NsgoEngine.destroyGraceMs = 2_000;
        NsgoEngine.destroyForceMs = 1_000;
        NsgoEngine first = new NsgoEngine(new Context());
        NsgoEngine second = new NsgoEngine(new Context());
        try {
            AtomicBoolean contended1 = new AtomicBoolean();
            first.startExclusive(childBuilder("graceful", dir, lock));
            check(attachReady(first, contended1).await(5, TimeUnit.SECONDS), "first exclusive child not ready");
            check(!contended1.get(), "first child saw lock contention");

            AtomicBoolean contended2 = new AtomicBoolean();
            second.startExclusive(childBuilder("graceful", dir, lock));
            check(!first.isAlive(), "first exclusive engine still alive after replacement");
            check(attachReady(second, contended2).await(5, TimeUnit.SECONDS), "second exclusive child not ready");
            check(!contended2.get(), "second exclusive child overlapped with first child on same data dir");
            check(second.isAlive(), "second exclusive engine not alive");
        } finally {
            first.destroy();
            second.destroy();
            NsgoEngine.destroyGraceMs = prevGrace;
            NsgoEngine.destroyForceMs = prevForce;
        }
    }

    private static void startExclusiveAllowsDifferentDataDirs() throws Exception {
        File dirA = Files.createTempDirectory("nsgo-exclusive-a-").toFile();
        File dirB = Files.createTempDirectory("nsgo-exclusive-b-").toFile();
        NsgoEngine a = new NsgoEngine(new Context());
        NsgoEngine b = new NsgoEngine(new Context());
        try {
            AtomicBoolean contendedA = new AtomicBoolean();
            AtomicBoolean contendedB = new AtomicBoolean();
            a.startExclusive(childBuilder("graceful", dirA, new File(dirA, "app.lock")));
            b.startExclusive(childBuilder("graceful", dirB, new File(dirB, "app.lock")));
            check(attachReady(a, contendedA).await(5, TimeUnit.SECONDS), "engine A not ready");
            check(attachReady(b, contendedB).await(5, TimeUnit.SECONDS), "engine B not ready");
            check(a.isAlive() && b.isAlive(), "engines with distinct data dirs did not stay alive concurrently");
        } finally {
            a.destroy();
            b.destroy();
        }
    }

    private static void check(boolean ok, String why) {
        if (!ok) throw new AssertionError(why);
    }
}
