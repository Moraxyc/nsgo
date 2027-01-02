package android.widget;

import android.view.View;

/** Records what the magnifier is told, for checks. */
public class Magnifier {
    public static final StringBuilder log = new StringBuilder();
    /** Whether one shows. */
    public static boolean showing;

    public Magnifier(View view) { log.append("old "); }

    private Magnifier() {}

    public void show(float x, float y) {
        showing = true;
        log.append(Math.round(x)).append(',').append(Math.round(y)).append(' ');
    }

    public void update() { log.append("update "); }

    public void dismiss() {
        showing = false;
        log.append("dismiss ");
    }

    public static final class Builder {
        public Builder(View view) {}

        public Magnifier build() { return new Magnifier(); }
    }

    /** What was logged since the last call. */
    public static String said() {
        String s = log.toString().trim();
        log.setLength(0);
        return s;
    }
}
