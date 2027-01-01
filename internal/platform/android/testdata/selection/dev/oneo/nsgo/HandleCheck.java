package dev.oneo.nsgo;

import android.R;
import android.content.Context;
import android.view.MotionEvent;
import android.view.View;
import android.view.ViewGroup;
import android.widget.FrameLayout;
import android.widget.ImageView;

/** Checks a selection's handles: dragged past the other end each keeps it, and each stands outside what it selects. */
public final class HandleCheck {
    private static MotionEvent event(int action, float x) {
        return new MotionEvent() {
            @Override public float getRawX() { return x; }
            @Override public float getRawY() { return 10; }
            @Override public int getActionMasked() { return action; }
        };
    }

    private static void check(String name, Object got, Object want) {
        if (!got.equals(want)) throw new AssertionError(name + ": got " + got + ", want " + want);
    }

    private static String handle(ViewGroup host, int h) {
        ImageView v = (ImageView) host.getChildAt(h);
        return (v.getDrawable().attribute == R.attr.textSelectHandleLeft ? "left" : "right") + " at " + ((FrameLayout.LayoutParams) v.layout).leftMargin;
    }

    public static void main(String[] args) {
        Context context = new Context();
        ViewGroup host = new ViewGroup(context), area = new ViewGroup(context);
        TextNode text = new TextNode(context, "alpha beta gamma", 0, 0, 160, 20);
        area.addView(text);
        for (int h : new int[] {0, 1}) {
            Selection s = new Selection(host, area, null, new WindowPlaces(host), new TextMagnifier(host));
            s.selectWordAt(62, 5); // "beta", 6 to 10, from 60 to 100
            check("start handle", handle(host, 0), "left at 53"); // its point three quarters of 10 across, rounded up
            check("end handle", handle(host, 1), "right at 98");
            View view = host.getChildAt(h);
            view.touchListener.onTouch(view, event(MotionEvent.ACTION_DOWN, h == 0 ? 60 : 100));
            StringBuilder got = new StringBuilder();
            for (int x : h == 0 ? new int[] {80, 120, 140, 70} : new int[] {80, 30, 10, 90}) {
                view.touchListener.onTouch(view, event(MotionEvent.ACTION_MOVE, x));
                got.append(text.from).append('-').append(text.to).append(' ');
            }
            check("dragging handle " + h, got.toString(), h == 0 ? "8-10 10-12 10-14 7-10 " : "6-8 3-6 1-6 6-9 ");
            s.clear();
        }

        ViewGroup hebrew = new ViewGroup(context);
        hebrew.addView(new TextNode(context, "\u05d0\u05d1\u05d2\u05d3", 0, 0, 100, 20));
        Selection s = new Selection(host, hebrew, null, new WindowPlaces(host), new TextMagnifier(host));
        s.selectWordAt(95, 5);
        check("right-to-left start handle", handle(host, 0), "right at 98");
        check("right-to-left end handle", handle(host, 1), "left at 53");
    }
}
