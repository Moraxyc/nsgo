package android.view;

import android.content.Context;
import java.util.ArrayList;
import java.util.List;

public class ViewGroup extends View implements ViewParent {
    public static class LayoutParams {
        public static final int MATCH_PARENT = -1;
        public final int width, height;

        public LayoutParams(int width, int height) {
            this.width = width;
            this.height = height;
        }
    }

    public final List<View> children = new ArrayList<>();

    public ViewGroup(Context context) {
        super(context);
    }

    public void addView(View view, LayoutParams params) {
        addView(view, children.size(), params);
    }

    public void addView(View view, int index, LayoutParams params) {
        children.add(index < 0 ? children.size() : index, view);
        view.parent = this;
        view.setLayoutParams(params);
    }

    @Override
    void visibilityChanged(View changed, int visibility) {
        super.visibilityChanged(changed, visibility);
        for (View child : children) child.visibilityChanged(changed, visibility);
    }

    public int indexOfChild(View view) {
        return children.indexOf(view);
    }

    public void removeView(View view) {
        if (children.remove(view)) view.parent = null;
    }

    @Override
    public void requestDisallowInterceptTouchEvent(boolean disallowIntercept) {}
}
