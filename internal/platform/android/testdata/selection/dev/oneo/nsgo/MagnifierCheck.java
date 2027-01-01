package dev.oneo.nsgo;

import android.content.Context;
import android.os.Build;
import android.view.ActionMode;
import android.view.MotionEvent;
import android.view.View;
import android.view.ViewGroup;
import android.widget.Magnifier;

/** Checks when the system's magnifier shows over a selection, where it goes, and that it leaves with everything that ends the drag. */
public final class MagnifierCheck {
    private final Context context = new Context();
    private final ViewGroup window = new ViewGroup(context), area = new ViewGroup(context);
    private final ViewGroup host = new ViewGroup(context, 0, 30) {
        @Override public ActionMode startActionMode(ActionMode.Callback2 callback, int type) { return null; }
    };
    private final TextNode text = new TextNode(context, "alpha beta gamma", 0, 0, 160, 20);
    private final TextMagnifier magnifier = new TextMagnifier(host);
    private final WindowPlaces places = new WindowPlaces(host);
    private final Selection selection = new Selection(host, area, null, places, magnifier);
    private final View handle;

    private MagnifierCheck() {
        window.addView(host);
        host.addView(area);
        area.setLocation(0, 30); // the window's, as the stub's views have no other
        text.setLocation(0, 30);
        area.addView(text);
        selection.selectWordAt(62, 5); // "beta", 6 to 10, from 60 to 100
        handle = host.getChildAt(2);
    }

    private static void check(String name, Object got, Object want) {
        if (!got.equals(want)) throw new AssertionError(name + ": got " + got + ", want " + want);
    }

    /** Sends the end's handle a touch at x, 10 in the host. */
    private void touch(int action, float x) {
        handle.touchListener.onTouch(handle, new MotionEvent() {
            @Override public float getRawX() { return x; }
            @Override public float getRawY() { return 40; }
            @Override public int getActionMasked() { return action; }
        });
    }

    private void ends(String name) {
        check(name, Magnifier.said(), "dismiss");
        check(name + " leaves a listener", host.getViewTreeObserver().draws.size(), 0);
        check(name + " leaves a copy waiting", host.posted.size(), 0);
    }

    /** A drag under way, with what it logged taken. */
    private static MagnifierCheck dragging() {
        MagnifierCheck c = new MagnifierCheck();
        c.touch(MotionEvent.ACTION_DOWN, 100);
        check("a handle taken", Magnifier.said(), "100,40"); // in the window, 30 below which the host starts
        return c;
    }

    public static void main(String[] args) {
        // Without a finger down a selection shows none.
        new MagnifierCheck();
        check("a selection at rest", Magnifier.said(), "");

        MagnifierCheck c = dragging();
        c.touch(MotionEvent.ACTION_MOVE, 118); // the caret goes to 120, the magnifier with the finger
        check("moved", Magnifier.said(), "118,40");
        c.touch(MotionEvent.ACTION_MOVE, 400); // past the text's end, at 160, it stays by the caret
        check("past the line", Magnifier.said(), "170,40");
        // The highlight's frame comes after the move, and is copied once.
        c.host.getViewTreeObserver().draws.get(0).onDraw();
        c.host.getViewTreeObserver().draws.get(0).onDraw();
        check("copies waiting", c.host.posted.size(), 1);
        c.host.posted.remove(0).run();
        check("redrawn", Magnifier.said(), "update");
        c.host.getViewTreeObserver().draws.get(0).onDraw();
        c.touch(MotionEvent.ACTION_UP, 400);
        c.ends("lifted");
        c.selection.refresh();
        check("a batch after the drag", Magnifier.said(), "");

        c = dragging();
        c.touch(MotionEvent.ACTION_CANCEL, 100);
        c.ends("cancelled");

        c = dragging();
        c.selection.clear();
        c.ends("cleared");
        c.touch(MotionEvent.ACTION_MOVE, 90); // the finger still on the handle that went
        check("a finger after the clear", Magnifier.said(), "");

        c = dragging();
        c.host.shown = false;
        c.magnifier.prune();
        c.ends("hidden");

        c = dragging();
        c.area.setAttached(false);
        c.magnifier.prune();
        c.ends("removed");

        // A paused window's stays away until the next touch.
        c = dragging();
        c.magnifier.suspend();
        c.ends("paused");
        c.touch(MotionEvent.ACTION_MOVE, 80);
        check("moved while paused", Magnifier.said(), "");
        c.magnifier.resume();
        c.touch(MotionEvent.ACTION_MOVE, 80);
        check("resumed", Magnifier.said(), "80,40");
        c.touch(MotionEvent.ACTION_UP, 80);
        c.ends("lifted after resuming");

        // The handles of two views never show two, and only the one that shows ends it.
        c = new MagnifierCheck();
        c.magnifier.show(c.area, 5, 5, 0, 0, 0, 0);
        check("no caret", Magnifier.said(), "5,35");
        c.magnifier.show(c.text, 5, 5, 0, 0, 0, 0);
        check("another view", Magnifier.said(), "dismiss 5,35");
        c.magnifier.hide(c.area);
        check("hidden by another view", Magnifier.said(), "");
        c.magnifier.hide(c.text);
        c.ends("hidden by its view");

        // The host scaled by an app around it.
        c = new MagnifierCheck();
        c.host.matrix.scale = 2;
        c.magnifier.show(c.area, 5, 5, 0, 0, 0, 0);
        check("in a scaled host", Magnifier.said(), "10,40");
        c.magnifier.hide(null);
        Magnifier.said();

        // The text scaled where the area draws it: the caret stands at 200, from 0 to 40.
        c = new MagnifierCheck();
        c.places.scale = 2;
        c.touch(MotionEvent.ACTION_DOWN, 210);
        check("in a scaled area", Magnifier.said(), "200,50");
        c.touch(MotionEvent.ACTION_UP, 210);
        Magnifier.said();

        // Beside a caret turned a quarter, along its line, which goes down.
        float[] at = TextMagnifier.center(70, 55, 60, 50, 40, 50);
        check("turned", at[0] + "," + at[1], "50.0,55.0");
        at = TextMagnifier.center(70, 500, 60, 50, 40, 50);
        check("turned, past the line", at[0] + "," + at[1], "50.0,60.0");

        Build.VERSION.SDK_INT = 28;
        dragging28();
    }

    private static void dragging28() {
        MagnifierCheck c = new MagnifierCheck();
        c.touch(MotionEvent.ACTION_DOWN, 100);
        check("Android 9", Magnifier.said(), "old 100,40");
    }
}
