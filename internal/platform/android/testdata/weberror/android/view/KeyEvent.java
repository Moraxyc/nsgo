package android.view;

public class KeyEvent {
    public static final int ACTION_DOWN = 0, ACTION_UP = 1;
    public static final int KEYCODE_BACK = 4, KEYCODE_A = 29, KEYCODE_ESCAPE = 111;

    private final int action, code;
    public boolean canceled, ctrl;

    public KeyEvent(int action, int code) {
        this.action = action;
        this.code = code;
    }

    public int getAction() { return action; }

    public int getKeyCode() { return code; }

    public boolean isCanceled() { return canceled; }

    public boolean isCtrlPressed() { return ctrl; }

    public boolean isAltPressed() { return false; }

    public boolean isMetaPressed() { return false; }
}
