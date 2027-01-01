package android.content;

import android.media.AudioManager;

public class Context {
    public final AudioManager audio = new AudioManager();

    public <T> T getSystemService(Class<T> type) { return type.cast(audio); }
}
