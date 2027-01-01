package android.view;

import java.util.ArrayList;
import java.util.List;

public class ViewTreeObserver {
    public interface OnDrawListener {
        void onDraw();
    }

    /** The draw listeners there are, for checks. */
    public final List<OnDrawListener> draws = new ArrayList<>();

    public boolean isAlive() { return true; }

    public void addOnDrawListener(OnDrawListener listener) { draws.add(listener); }

    public void removeOnDrawListener(OnDrawListener listener) { draws.remove(listener); }
}
