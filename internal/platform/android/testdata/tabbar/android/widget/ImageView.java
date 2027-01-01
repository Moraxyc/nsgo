package android.widget;

import android.content.Context;
import android.content.res.ColorStateList;
import android.graphics.drawable.Drawable;
import android.view.View;

public class ImageView extends View {
    private Drawable drawable;
    private ColorStateList tint;

    public ImageView(Context context) { super(context); }
    public void setImageDrawable(Drawable d) { drawable = d; }
    public Drawable getDrawable() { return drawable; }
    public void setImageTintList(ColorStateList list) { tint = list; }
    public ColorStateList getImageTintList() { return tint; }
}
