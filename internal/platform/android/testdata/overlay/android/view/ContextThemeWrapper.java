package android.view;

import android.content.Context;
import android.content.ContextWrapper;
import android.content.res.Resources;

public class ContextThemeWrapper extends ContextWrapper {
    private final Resources.Theme theme = new Resources.Theme();
    public ContextThemeWrapper(Context base, int theme) { super(base); }
    public void setTheme(int theme) {}
    public Resources.Theme getTheme() { return theme; }
}
