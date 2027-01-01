package android.view;

import android.content.Context;
import android.content.res.Configuration;
import java.util.ArrayList;
import java.util.List;

public class ViewGroup extends View {
    public static class LayoutParams {
        public static final int MATCH_PARENT = -1;
        public static final int WRAP_CONTENT = -2;
        public int width, height;

        public LayoutParams(int w, int h) {
            this.width = w;
            this.height = h;
        }
    }

    public static class MarginLayoutParams extends LayoutParams {
        public int topMargin, marginEnd;

        public MarginLayoutParams(int w, int h) {
            super(w, h);
        }

        public void setMarginEnd(int end) { marginEnd = end; }
    }

    private final List<View> children = new ArrayList<>();

    public ViewGroup(Context context) { super(context); }

    public void addView(View child, LayoutParams lp) {
        child.parent = this;
        child.layoutParams = lp;
        children.add(child);
    }

    public void removeAllViews() {
        for (View c : children) c.parent = null;
        children.clear();
    }

    public int getChildCount() { return children.size(); }
    public View getChildAt(int index) { return children.get(index); }

    @Override
    public void dispatchConfigurationChanged(Configuration newConfig) {
        super.dispatchConfigurationChanged(newConfig);
        for (View c : children) {
            c.dispatchConfigurationChanged(newConfig);
        }
    }
}
