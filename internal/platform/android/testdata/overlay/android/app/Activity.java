package android.app;

import android.FakeSystem;
import android.content.ComponentName;
import android.content.Intent;
import android.content.res.Configuration;
import android.os.Bundle;
import android.view.ContextThemeWrapper;
import android.view.KeyEvent;
import android.view.MotionEvent;
import android.view.View;
import android.view.Window;
import android.view.WindowManager;

public class Activity extends ContextThemeWrapper {
    private final Window window = new Window();
    public View content;
    public boolean changingConfigurations, finishing;

    public Activity() {
        super(FakeSystem.app, 0);
    }

    protected void onCreate(Bundle state) {}
    protected void onDestroy() {}
    protected void onNewIntent(Intent intent) {}
    protected void onUserLeaveHint() {}
    protected void onActivityResult(int request, int result, Intent data) {}
    public void onRequestPermissionsResult(int request, String[] permissions, int[] results) {}
    public void onPictureInPictureModeChanged(boolean active, Configuration config) {}
    public void onPictureInPictureUiStateChanged(PictureInPictureUiState state) {}
    public void onBackPressed() {}
    public boolean dispatchTouchEvent(MotionEvent e) { return false; }
    public boolean dispatchKeyEvent(KeyEvent e) { return false; }
    public boolean dispatchKeyShortcutEvent(KeyEvent e) { return false; }
    public boolean dispatchGenericMotionEvent(MotionEvent e) { return false; }
    public boolean dispatchTrackballEvent(MotionEvent e) { return false; }
    public Window getWindow() { return window; }
    public WindowManager getWindowManager() { return getSystemService(WindowManager.class); }
    public Intent getIntent() { return new Intent(Intent.ACTION_MAIN); }
    public ComponentName getComponentName() { return new ComponentName(getClass().getName()); }
    public void setContentView(View view) { content = view; }
    public boolean isChangingConfigurations() { return changingConfigurations; }
    public boolean isFinishing() { return finishing; }
    public void finish() { finishing = true; }
    public int getRequestedOrientation() { return 0; }
    public void setRequestedOrientation(int orientation) {}
}
