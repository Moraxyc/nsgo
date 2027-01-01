package dev.oneo.nsgo;

import android.view.DragEvent;

/**
 * Checks ViewDrag's ACTION_DROP return value against Go's EXT_VIEW_DRAG_REPLY
 * proposals, exit invalidation, timeout fallback, teardown wake-up, and legacy
 * Go compatibility.
 */
public final class ViewDragCheck {
    private static void check(String name, Object got, Object want) {
        if (got == null ? want != null : !got.equals(want)) {
            throw new AssertionError(name + ": got " + got + ", want " + want);
        }
    }

    public static void main(String[] args) throws Exception {
        // 1. Accepting drop returns true; forbidden and cancel return false.
        int[] replyProposal = {Protocol.VIEW_DRAG_ACCEPT};
        ViewDrag[] ref = new ViewDrag[1];
        ViewDrag drag = new ViewDrag(new ViewDrag.Host() {
            @Override public void send(int sourceId, int request, float x, float y, int index, int phase) {
                if (request != 0) {
                    int p = replyProposal[0];
                    new Thread(() -> ref[0].onReply(request, p)).start();
                }
            }
            @Override public boolean supportsReply() { return true; }
        }, 500);
        ref[0] = drag;

        drag.begin(7);
        check("started returns true", drag.onDrag(DragEvent.ACTION_DRAG_STARTED, 0, 0, 10, 20), true);
        check("location returns true", drag.onDrag(DragEvent.ACTION_DRAG_LOCATION, 30, 40, 10, 20), true);
        check("accepted drop returns true", drag.onDrag(DragEvent.ACTION_DROP, 30, 40, 10, 20), true);

        replyProposal[0] = Protocol.VIEW_DRAG_FORBIDDEN;
        drag.begin(7);
        drag.onDrag(DragEvent.ACTION_DRAG_STARTED, 0, 0, 10, 20);
        drag.onDrag(DragEvent.ACTION_DRAG_LOCATION, 30, 80, 10, 20);
        check("forbidden drop returns false", drag.onDrag(DragEvent.ACTION_DROP, 30, 80, 10, 20), false);

        replyProposal[0] = Protocol.VIEW_DRAG_CANCEL;
        drag.begin(7);
        drag.onDrag(DragEvent.ACTION_DRAG_STARTED, 0, 0, 10, 20);
        drag.onDrag(DragEvent.ACTION_DRAG_LOCATION, 30, 120, 10, 20);
        check("blank drop returns false", drag.onDrag(DragEvent.ACTION_DROP, 30, 120, 10, 20), false);

        // 2. Exit clears cached acceptance so a subsequent timed-out drop returns false.
        int[] lastReq = {0};
        boolean[] autoReply = {true};
        ViewDrag[] ref2 = new ViewDrag[1];
        ViewDrag drag2 = new ViewDrag(new ViewDrag.Host() {
            @Override public void send(int sourceId, int request, float x, float y, int index, int phase) {
                lastReq[0] = request;
                if (autoReply[0] && request != 0) {
                    ref2[0].onReply(request, Protocol.VIEW_DRAG_ACCEPT);
                }
            }
            @Override public boolean supportsReply() { return true; }
        }, 40);
        ref2[0] = drag2;

        drag2.begin(9);
        drag2.onDrag(DragEvent.ACTION_DRAG_STARTED, 0, 0, 10, 20);
        drag2.onDrag(DragEvent.ACTION_DRAG_LOCATION, 30, 40, 10, 20);
        int preExitReq = lastReq[0];
        drag2.onDrag(DragEvent.ACTION_DRAG_EXITED, 0, 0, 10, 20);
        // A late reply from before the exit must not restore acceptance.
        drag2.onReply(preExitReq, Protocol.VIEW_DRAG_ACCEPT);
        autoReply[0] = false;
        check("timed-out drop after exit returns false", drag2.onDrag(DragEvent.ACTION_DROP, 30, 40, 10, 20), false);

        // 3. When ACTION_DROP times out while still over an accepting target, fallback uses latest location reply.
        autoReply[0] = true;
        drag2.begin(9);
        drag2.onDrag(DragEvent.ACTION_DRAG_STARTED, 0, 0, 10, 20);
        drag2.onDrag(DragEvent.ACTION_DRAG_LOCATION, 30, 40, 10, 20);
        autoReply[0] = false;
        check("timed-out drop falls back to latest accepted", drag2.onDrag(DragEvent.ACTION_DROP, 30, 40, 10, 20), true);

        // 4. Teardown cancel wakes a waiting ACTION_DROP promptly and returns false.
        ViewDrag[] ref3 = new ViewDrag[1];
        ViewDrag drag3 = new ViewDrag(new ViewDrag.Host() {
            @Override public void send(int sourceId, int request, float x, float y, int index, int phase) {
                if (phase == 3) {
                    new Thread(() -> {
                        try { Thread.sleep(15); } catch (InterruptedException ignored) {}
                        ref3[0].cancel();
                    }).start();
                }
            }
            @Override public boolean supportsReply() { return true; }
        }, 2000);
        ref3[0] = drag3;
        drag3.begin(11);
        long t0 = System.nanoTime();
        check("cancelled drop returns false", drag3.onDrag(DragEvent.ACTION_DROP, 10, 10, 10, 10), false);
        long elapsedMs = (System.nanoTime() - t0) / 1_000_000L;
        if (elapsedMs >= 500) {
            throw new AssertionError("cancel did not wake ACTION_DROP promptly: " + elapsedMs + " ms");
        }

        // 5. Legacy Go (supportsReply == false) sends request 0 and returns true without waiting.
        int[] legacyReq = {-1};
        ViewDrag legacy = new ViewDrag(new ViewDrag.Host() {
            @Override public void send(int sourceId, int request, float x, float y, int index, int phase) {
                legacyReq[0] = request;
            }
            @Override public boolean supportsReply() { return false; }
        }, 2000);
        legacy.begin(12);
        check("legacy drop returns true", legacy.onDrag(DragEvent.ACTION_DROP, 10, 10, 10, 10), true);
        check("legacy drop sent request 0", legacyReq[0], 0);
    }
}
