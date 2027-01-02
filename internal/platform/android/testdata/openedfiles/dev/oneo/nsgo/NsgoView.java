package dev.oneo.nsgo;

import java.util.concurrent.BlockingQueue;
import java.util.concurrent.LinkedBlockingQueue;

class NsgoView {
    final BlockingQueue<String> opened = new LinkedBlockingQueue<>();

    boolean post(Runnable r) {
        r.run();
        return true;
    }

    void openFile(String path) { opened.add(path.replace('\\', '/')); }
}
