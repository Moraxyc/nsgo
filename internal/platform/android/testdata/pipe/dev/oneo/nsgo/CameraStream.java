package dev.oneo.nsgo;

import android.app.Activity;
import android.content.Context;
import android.os.Handler;
import android.os.Looper;
import java.io.DataInputStream;
import java.util.function.Consumer;
import java.util.function.Supplier;

/** A camera that only asks for its permission and answers 1 once the user answered, or 0 without an activity to ask from or to answer. */
final class CameraStream {
    static final int PERMISSION_REQUEST = 3;
    interface Writer { void write(int kind, byte[] payload); }
    interface Prompt { boolean ask(Consumer<Boolean> answered); }

    private final Prompt prompt;
    private final Writer out;
    volatile boolean closed;

    CameraStream(Context context, Supplier<Activity> activity, Prompt prompt, Writer out) {
        this.prompt = prompt;
        this.out = out;
    }

    void message(DataInputStream in) {
        Consumer<Boolean> answer = answered -> out.write(Protocol.CAMERA_REPORT, new byte[] {(byte) (answered ? 1 : 0)});
        new Handler(Looper.getMainLooper()).post(() -> {
            if (!prompt.ask(answer)) answer.accept(false);
        });
    }

    void closeAll() {}
}
