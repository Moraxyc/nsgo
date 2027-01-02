package android.view;

import java.util.ArrayList;
import java.util.List;

public class ViewTreeObserver {
    public interface OnGlobalLayoutListener {
        void onGlobalLayout();
    }

    private final List<OnGlobalLayoutListener> listeners = new ArrayList<>();

    public void addOnGlobalLayoutListener(OnGlobalLayoutListener l) {
        listeners.add(l);
    }

    public void removeOnGlobalLayoutListener(OnGlobalLayoutListener l) {
        listeners.remove(l);
    }

    public void dispatchGlobalLayout() {
        for (OnGlobalLayoutListener l : new ArrayList<>(listeners)) {
            l.onGlobalLayout();
        }
    }
}
