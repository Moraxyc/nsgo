package android.hardware.input;

import android.FakeSystem;

public class InputManager {
    public float getMaximumObscuringOpacityForTouch() {
        FakeSystem.need(31);
        return 0.8f;
    }
}
