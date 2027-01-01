package android.widget;

import android.content.Context;
import android.graphics.Canvas;
import android.view.View;

public class ScrollView extends View {
    public ScrollView(Context context) { super(context); }
    public void setFillViewport(boolean fillViewport) {}
    public void setClipToPadding(boolean clipToPadding) {}
    protected void dispatchDraw(Canvas canvas) {}
}
