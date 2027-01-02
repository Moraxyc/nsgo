package android.widget;

import android.content.Context;
import android.graphics.Typeface;
import android.text.TextUtils;
import android.util.DisplayMetrics;
import android.util.TypedValue;
import android.view.View;

public class TextView extends View {
    private CharSequence text = "";
    private float textSizePx = 14f;
    private boolean includeFontPadding = true;
    private int textColor;
    private int gravity;
    private int minWidth;
    private int maxWidth;

    public TextView(Context context) { super(context); }

    public void setText(CharSequence text) {
        this.text = text == null ? "" : text;
        requestLayout();
    }

    public CharSequence getText() { return text; }

    public void setTextSize(int unit, float size) {
        DisplayMetrics dm = getContext().getResources().getDisplayMetrics();
        float px;
        if (unit == TypedValue.COMPLEX_UNIT_SP) {
            px = size * dm.scaledDensity;
        } else if (unit == TypedValue.COMPLEX_UNIT_DIP) {
            px = size * dm.density;
        } else {
            px = size;
        }
        if (px != textSizePx) {
            textSizePx = px;
            requestLayout();
        }
    }

    public float getTextSize() { return textSizePx; }

    public void setIncludeFontPadding(boolean include) {
        if (includeFontPadding != include) {
            includeFontPadding = include;
            requestLayout();
        }
    }

    public boolean getIncludeFontPadding() { return includeFontPadding; }
    public void setTypeface(Typeface tf) { requestLayout(); }
    public void setSingleLine(boolean single) {}
    public void setEllipsize(TextUtils.TruncateAt where) {}
    public void setGravity(int gravity) { this.gravity = gravity; }
    public int getGravity() { return gravity; }
    public void setTextColor(int color) { textColor = color; }
    public int getTextColor() { return textColor; }
    public void setMinWidth(int w) { minWidth = w; }
    public void setMaxWidth(int w) { maxWidth = w; }

    @Override
    protected void onMeasure(int widthSpec, int heightSpec) {
        // Matches Roboto metrics on Android: descent-ascent (~1.18x textSize)
        // without font padding vs bottom-top (~1.35x textSize) with font padding.
        float lineRatio = includeFontPadding ? 1.35f : 1.18f;
        int lineHeight = Math.round(textSizePx * lineRatio);
        int width = Math.round(text.length() * textSizePx * 0.6f);
        if (minWidth > width) width = minWidth;
        if (maxWidth > 0 && width > maxWidth) width = maxWidth;
        measuredWidth = MeasureSpec.getMode(widthSpec) == MeasureSpec.EXACTLY ? MeasureSpec.getSize(widthSpec) : width;
        measuredHeight = MeasureSpec.getMode(heightSpec) == MeasureSpec.EXACTLY ? MeasureSpec.getSize(heightSpec) : lineHeight;
    }
}
