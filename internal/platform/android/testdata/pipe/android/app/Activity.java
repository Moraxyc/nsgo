package android.app;

import android.content.Context;
import android.view.Window;
import java.util.ArrayList;
import java.util.List;

public class Activity extends Context {
    private final Window window = new Window();
    public Application application;
    public boolean finishing, destroyed, changingConfigurations;
    /** The request codes of the prompts shown. */
    public final List<Integer> prompts = new ArrayList<>();

    public Application getApplication() { return application; }
    public Window getWindow() { return window; }
    public boolean isFinishing() { return finishing; }
    public boolean isDestroyed() { return destroyed; }
    public boolean isChangingConfigurations() { return changingConfigurations; }
    public void requestPermissions(String[] permissions, int request) { prompts.add(request); }
}
