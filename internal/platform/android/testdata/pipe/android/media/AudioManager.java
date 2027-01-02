package android.media;

import android.os.Handler;

public class AudioManager {
    /** What hears of the devices, null for none. */
    public volatile AudioDeviceCallback callback;
    public void registerAudioDeviceCallback(AudioDeviceCallback next, Handler handler) { callback = next; }
    public void unregisterAudioDeviceCallback(AudioDeviceCallback old) { if (callback == old) callback = null; }
}
