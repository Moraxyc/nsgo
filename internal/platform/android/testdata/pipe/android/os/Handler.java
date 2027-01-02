package android.os;

import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import java.util.concurrent.Future;

/** Every handler posts to one thread, the UI thread of the checks. */
public class Handler {
    private static final ExecutorService MAIN = Executors.newSingleThreadExecutor(r -> {
        Thread t = new Thread(r, "main");
        t.setDaemon(true);
        return t;
    });

    public Handler(Looper looper) {}

    public boolean post(Runnable work) {
        MAIN.execute(work);
        return true;
    }

    /** Runs work on the UI thread after what was posted before it, and waits for it. */
    public static void run(Runnable work) throws Exception {
        Future<?> done = MAIN.submit(work);
        done.get();
    }
}
