package android.view;

public class KeyEvent {
    public static final int ACTION_DOWN = 0;
    public static final int ACTION_UP = 1;
    public static final int KEYCODE_DPAD_UP = 19;
    public static final int KEYCODE_DPAD_DOWN = 20;
    public static final int KEYCODE_DPAD_LEFT = 21;
    public static final int KEYCODE_DPAD_RIGHT = 22;
    public static final int KEYCODE_A = 29;
    public static final int KEYCODE_TAB = 61;
    public static final int KEYCODE_ENTER = 66;
    public static final int KEYCODE_DEL = 67;
    public static final int KEYCODE_PAGE_UP = 92;
    public static final int KEYCODE_PAGE_DOWN = 93;
    public static final int KEYCODE_FORWARD_DEL = 112;
    public static final int KEYCODE_MOVE_HOME = 122;
    public static final int KEYCODE_MOVE_END = 123;
    public static final int KEYCODE_F5 = 135;
    public static final int KEYCODE_F13 = 326;
    public static final int META_SHIFT_ON = 0x1;
    public static final int META_ALT_ON = 0x2;
    public static final int META_CTRL_ON = 0x1000;
    public static final int META_META_ON = 0x10000;

    private final int action;
    private final int keyCode;
    private final int metaState;
    private final int deviceId;

    public KeyEvent() {
        this(ACTION_DOWN, 0, 0, 0);
    }

    public KeyEvent(int action, int keyCode) {
        this(action, keyCode, 0, 0);
    }

    public KeyEvent(int action, int keyCode, int metaState) {
        this(action, keyCode, metaState, 0);
    }

    public KeyEvent(int action, int keyCode, int metaState, int deviceId) {
        this.action = action;
        this.keyCode = keyCode;
        this.metaState = metaState;
        this.deviceId = deviceId;
    }

    public int getAction() { return action; }
    public int getKeyCode() { return keyCode; }
    public int getMetaState() { return metaState; }
    public int getDeviceId() { return deviceId; }
    public boolean isShiftPressed() { return (metaState & META_SHIFT_ON) != 0; }
    public boolean isAltPressed() { return (metaState & META_ALT_ON) != 0; }
    public boolean isCtrlPressed() { return (metaState & META_CTRL_ON) != 0; }
    public boolean hasNoModifiers() { return !isShiftPressed() && !isAltPressed() && !isCtrlPressed(); }
    public int getUnicodeChar() { return 0; }
}
