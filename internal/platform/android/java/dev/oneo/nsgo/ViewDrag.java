package dev.oneo.nsgo;

import android.view.DragEvent;

/**
 * Coordinates an in-app view drag (View.DragValue) between Android's UI thread
 * and Go's drop proposal replies (EXT_VIEW_DRAG_REPLY), so ACTION_DROP returns
 * whether an accepting target actually took the drop instead of unconditionally
 * reporting success to the system.
 */
final class ViewDrag {
    /** Bounds how long ACTION_DROP waits for Go's drop proposal on the UI thread. */
    static final long DEFAULT_DROP_WAIT_MS = 250;

    interface Host {
        /** Sends EVENT_VIEW_DRAG to Go with request count (0 when no reply is expected). */
        void send(int sourceId, int request, float x, float y, int index, int phase);

        /** Whether Go negotiated FEAT_VIEW_DRAG_REPLY and answers requests with EXT_VIEW_DRAG_REPLY. */
        boolean supportsReply();
    }

    private final Host host;
    private final long dropWaitMs;
    private final Object lock = new Object();

    private int activeSourceId;
    private int nextRequest;
    private int latestReplySeq;
    private boolean latestAccepted;
    private int waitingDropSeq;
    private boolean dropReplied;
    private boolean dropAccepted;
    private boolean cancelled;

    ViewDrag(Host host) {
        this(host, DEFAULT_DROP_WAIT_MS);
    }

    ViewDrag(Host host, long dropWaitMs) {
        this.host = host;
        this.dropWaitMs = dropWaitMs;
    }

    /** Starts tracking a native drag session lifted from sourceId. */
    void begin(int sourceId) {
        synchronized (lock) {
            activeSourceId = sourceId;
            latestReplySeq = nextRequest;
            latestAccepted = false;
            waitingDropSeq = 0;
            dropReplied = false;
            dropAccepted = false;
            cancelled = false;
        }
    }

    /** Cancels any active session and wakes a waiting ACTION_DROP (teardown/detach). */
    void cancel() {
        synchronized (lock) {
            activeSourceId = 0;
            latestAccepted = false;
            waitingDropSeq = 0;
            cancelled = true;
            lock.notifyAll();
        }
    }

    /**
     * Handles a DragEvent belonging to the active local view drag.
     * Coordinates are in surface pixels; startX/startY are the lift coordinates.
     * Returns true when the event is handled (for ACTION_DROP, whether an accepting target took the drop).
     */
    boolean onDrag(int action, float x, float y, float startX, float startY) {
        int sourceId;
        synchronized (lock) {
            sourceId = activeSourceId;
        }
        if (sourceId == 0) return false;
        boolean ask = host.supportsReply();
        switch (action) {
            case DragEvent.ACTION_DRAG_STARTED: {
                int req;
                synchronized (lock) {
                    latestReplySeq = nextRequest;
                    latestAccepted = false;
                    waitingDropSeq = 0;
                    dropReplied = false;
                    dropAccepted = false;
                    cancelled = false;
                    req = ask ? nextSeqLocked() : 0;
                }
                host.send(sourceId, req, startX, startY, 0, 1);
                return true;
            }
            case DragEvent.ACTION_DRAG_EXITED: {
                synchronized (lock) {
                    latestAccepted = false;
                    latestReplySeq = nextSeqLocked();
                }
                host.send(sourceId, 0, 0, 0, Protocol.VIEW_DRAG_EXIT, 2);
                return true;
            }
            case DragEvent.ACTION_DRAG_LOCATION: {
                int req = ask ? nextSeq() : 0;
                host.send(sourceId, req, x, y, 0, 2);
                return true;
            }
            case DragEvent.ACTION_DROP: {
                if (!ask) {
                    host.send(sourceId, 0, x, y, 0, 3);
                    synchronized (lock) {
                        activeSourceId = 0;
                    }
                    return true;
                }
                int req;
                synchronized (lock) {
                    req = nextSeqLocked();
                    waitingDropSeq = req;
                    dropReplied = false;
                    dropAccepted = false;
                    cancelled = false;
                }
                host.send(sourceId, req, x, y, 0, 3);
                boolean accepted;
                long deadline = System.nanoTime() + dropWaitMs * 1_000_000L;
                synchronized (lock) {
                    while (!dropReplied && !cancelled) {
                        long remNs = deadline - System.nanoTime();
                        if (remNs <= 0) break;
                        long ms = remNs / 1_000_000L;
                        int ns = (int) (remNs % 1_000_000L);
                        try {
                            lock.wait(ms, ns);
                        } catch (InterruptedException e) {
                            Thread.currentThread().interrupt();
                            break;
                        }
                    }
                    accepted = dropReplied ? dropAccepted : (!cancelled && latestAccepted);
                    waitingDropSeq = 0;
                    activeSourceId = 0;
                }
                return accepted;
            }
            case DragEvent.ACTION_DRAG_ENDED: {
                host.send(sourceId, 0, x, y, 0, 4);
                cancel();
                return true;
            }
            default:
                return true;
        }
    }

    /** Records a proposal from Go's EXT_VIEW_DRAG_REPLY on the pipe reader thread. */
    void onReply(int request, int proposal) {
        if (request == 0) return;
        boolean accepted = proposal == Protocol.VIEW_DRAG_ACCEPT;
        synchronized (lock) {
            if (request == waitingDropSeq && waitingDropSeq != 0) {
                dropAccepted = accepted;
                dropReplied = true;
                lock.notifyAll();
            }
            if (isNewer(request, latestReplySeq)) {
                latestReplySeq = request;
                latestAccepted = accepted;
            }
        }
    }

    private int nextSeq() {
        synchronized (lock) {
            return nextSeqLocked();
        }
    }

    private int nextSeqLocked() {
        nextRequest++;
        if (nextRequest == 0) nextRequest = 1;
        return nextRequest;
    }

    private static boolean isNewer(int a, int b) {
        return b == 0 || (a - b) > 0;
    }
}
