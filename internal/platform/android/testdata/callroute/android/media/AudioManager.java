package android.media;

import android.os.Handler;

import java.util.ArrayList;
import java.util.List;

/** Keeps the connected devices and what was selected, and lets a selection go when its device disconnects, as Android documents for setCommunicationDevice. */
public class AudioManager {
    public static final int GET_DEVICES_OUTPUTS = 2;

    public final List<AudioDeviceInfo> connected = new ArrayList<>();
    public final List<AudioDeviceCallback> callbacks = new ArrayList<>();
    public AudioDeviceInfo selected;
    public boolean speakerphone, sco;

    public void connect(int type) {
        AudioDeviceInfo device = new AudioDeviceInfo(type);
        connected.add(device);
        for (AudioDeviceCallback c : new ArrayList<>(callbacks)) c.onAudioDevicesAdded(new AudioDeviceInfo[] {device});
    }

    public void disconnect(int type) {
        for (AudioDeviceInfo device : new ArrayList<>(connected)) {
            if (device.getType() != type) continue;
            connected.remove(device);
            if (selected == device) selected = null;
            for (AudioDeviceCallback c : new ArrayList<>(callbacks)) c.onAudioDevicesRemoved(new AudioDeviceInfo[] {device});
        }
    }

    public List<AudioDeviceInfo> getAvailableCommunicationDevices() { return new ArrayList<>(connected); }
    public AudioDeviceInfo[] getDevices(int flags) { return connected.toArray(new AudioDeviceInfo[0]); }
    public boolean setCommunicationDevice(AudioDeviceInfo device) { selected = device; return true; }
    public void clearCommunicationDevice() { selected = null; }
    public void registerAudioDeviceCallback(AudioDeviceCallback c, Handler h) { callbacks.add(c); }
    public void unregisterAudioDeviceCallback(AudioDeviceCallback c) { callbacks.remove(c); }
    public void setSpeakerphoneOn(boolean on) { speakerphone = on; }
    public void startBluetoothSco() { sco = true; }
    public void stopBluetoothSco() { sco = false; }
    public void setBluetoothScoOn(boolean on) {}
}
