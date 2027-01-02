package dev.nsgo.bench.ipc;

import android.os.Process;
import java.io.BufferedReader;
import java.io.FileReader;
import java.io.IOException;
import java.nio.ByteBuffer;
import java.util.Arrays;
import java.util.Locale;

/**
 * Measures one transport in one fresh process and prints "transport,case,metric,value" lines. run.sh starts it with app_process, which gives it ART without an app around it:
 * Main pipe|inprocess PATH
 */
public final class Main {
    // As peer.go names them.
    private static final int ECHO = 1, RPC = 2, RPC_ASK = 3, RPC_RESULT = 4, STREAM = 5, STREAM_END = 7, STATS = 8;

    private static String transport;

    public static void main(String[] args) throws Exception {
        transport = args[0];
        // Before Go is there, for what it adds.
        long[] alone = self();
        long started = System.nanoTime();
        Transport t = transport.equals("pipe") ? new Pipe(args[1]) : new InProcess(args[1]);
        t.write(ECHO, new byte[1]);
        t.read();
        print("start", "ms", (System.nanoTime() - started) / 1e6);

        // ART compiles the loops' code while they run unmeasured.
        echo(t, 256, 20_000, false);
        ask(t, 256, 5_000, false);

        long[] before = self(), peer = peer(t);
        print("memory", "added_pss_mib", (before[1] - alone[1] + (t.separate() ? peer[1] : 0)) / 1024.0);
        print("memory", "added_rss_mib", (before[2] - alone[2] + (t.separate() ? peer[2] : 0)) / 1024.0);

        // An event and the batch that answers it, by the batch's size.
        for (int[] c : new int[][] {{16, 20_000}, {1 << 10, 20_000}, {16 << 10, 10_000}, {256 << 10, 1_000}, {4 << 20, 100}}) {
            echo(t, c[0], c[1], true);
        }
        // Go waits for Java, as for text it measures.
        ask(t, 256, 20_000, true);
        // Ten seconds of an app that animates.
        frames(t, 60, 600, 16 << 10);
        frames(t, 120, 1200, 16 << 10);
        // As fast as it goes.
        frames(t, 0, 500, 1 << 20);
        t.close();
        System.exit(0);
    }

    private static void echo(Transport t, int size, int n, boolean report) throws IOException {
        byte[] payload = new byte[size];
        long[] times = new long[n];
        long cpu = cpu(t);
        for (int i = 0; i < n; i++) {
            long start = System.nanoTime();
            t.write(ECHO, payload);
            t.read();
            times[i] = System.nanoTime() - start;
        }
        cpu = cpu(t) - cpu;
        if (report) latency("echo " + size, times, cpu);
    }

    private static void ask(Transport t, int size, int n, boolean report) throws IOException {
        byte[] answer = new byte[size];
        long cpu = cpu(t);
        t.write(RPC, ByteBuffer.allocate(8).putInt(n).putInt(size).array());
        Transport.Message m;
        while ((m = t.read()).kind == RPC_ASK) t.write(RPC, answer);
        if (m.kind != RPC_RESULT) throw new IOException("unexpected message " + m.kind);
        cpu = cpu(t) - cpu;
        long[] times = new long[n];
        ByteBuffer.wrap(m.bytes, m.start, 8 * n).asLongBuffer().get(times);
        if (report) latency("rpc " + size, times, cpu);
    }

    private static void frames(Transport t, int hz, int n, int size) throws IOException {
        long cpu = cpu(t), start = System.nanoTime();
        t.write(STREAM, ByteBuffer.allocate(12).putInt(n).putInt(hz).putInt(size).array());
        while (t.read().kind != STREAM_END) {}
        double seconds = (System.nanoTime() - start) / 1e9;
        cpu = cpu(t) - cpu;
        String name = (hz > 0 ? "frames " + hz + "hz " : "flood ") + size;
        if (hz > 0) print(name, "cpu_percent", cpu / 1e9 / seconds * 100);
        else print(name, "mib_per_s", (double) n * size / (1 << 20) / seconds);
        print(name, "cpu_us", cpu / 1e3 / n);
    }

    private static void latency(String name, long[] times, long cpu) {
        Arrays.sort(times);
        print(name, "p50_us", times[times.length / 2] / 1e3);
        print(name, "p95_us", times[times.length * 95 / 100] / 1e3);
        print(name, "p99_us", times[times.length * 99 / 100] / 1e3);
        print(name, "cpu_us", cpu / 1e3 / times.length);
    }

    private static void print(String name, String metric, double value) {
        System.out.println(transport + "," + name + "," + metric + "," + String.format(Locale.ROOT, "%.2f", value));
    }

    /** The CPU time of both sides in nanoseconds. */
    private static long cpu(Transport t) throws IOException {
        long go = t.separate() ? peer(t)[0] : 0;
        return go + Process.getElapsedCpuTime() * 1_000_000;
    }

    /** Go's CPU time in nanoseconds, and its process's PSS and RSS in KiB. */
    private static long[] peer(Transport t) throws IOException {
        t.write(STATS, new byte[0]);
        Transport.Message m = t.read();
        if (m.kind != STATS) throw new IOException("unexpected message " + m.kind);
        ByteBuffer b = ByteBuffer.wrap(m.bytes, m.start, 24);
        return new long[] {b.getLong(), b.getLong(), b.getLong()};
    }

    /** This process's, collected first. */
    private static long[] self() throws IOException {
        Runtime.getRuntime().gc();
        long pss = 0, rss = 0;
        try (BufferedReader r = new BufferedReader(new FileReader("/proc/self/smaps_rollup"))) {
            for (String line; (line = r.readLine()) != null; ) {
                String[] f = line.trim().split("\\s+");
                if (f[0].equals("Pss:")) pss = Long.parseLong(f[1]);
                if (f[0].equals("Rss:")) rss = Long.parseLong(f[1]);
            }
        }
        return new long[] {Process.getElapsedCpuTime() * 1_000_000, pss, rss};
    }
}
