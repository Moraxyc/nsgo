package dev.oneo.nsgo;

import android.content.Context;
import android.media.AudioDeviceCallback;
import android.media.AudioDeviceInfo;
import android.media.AudioManager;
import android.os.Build;
import android.os.Handler;
import android.os.Looper;

import java.util.Arrays;
import java.util.List;

/**
 * The process's one choice of the device that call audio plays on: the app's own route, from audio.SetOutputRoute, and over it the route of a running voice call, which ends with the call.
 *
 * <p>The speaker replaces only the earpiece, as on iOS: a connected headset goes before it, and the choice is made again when a device comes or goes. AudioManager.setCommunicationDevice keeps a selection until it is cleared, the device disconnects or the process ends, so a call that ends must take its own back.
 */
final class CallRoute {
    /** Device types that go before the speaker, the first of them first. Android selects a Bluetooth headset for a call only when it is asked to, so clearing the selection would not reach it. */
    private static final int[] HEADSETS = {
            AudioDeviceInfo.TYPE_WIRED_HEADSET, AudioDeviceInfo.TYPE_WIRED_HEADPHONES,
            AudioDeviceInfo.TYPE_USB_HEADSET, AudioDeviceInfo.TYPE_USB_DEVICE,
            AudioDeviceInfo.TYPE_HEARING_AID, AudioDeviceInfo.TYPE_BLE_HEADSET, AudioDeviceInfo.TYPE_BLUETOOTH_SCO,
    };
    private static final int[] SPEAKER = {AudioDeviceInfo.TYPE_BUILTIN_SPEAKER};
    private static final int[] EARPIECE = {AudioDeviceInfo.TYPE_BUILTIN_EARPIECE};
    private static final int[] BLUETOOTH = {AudioDeviceInfo.TYPE_BLE_HEADSET, AudioDeviceInfo.TYPE_BLUETOOTH_SCO};

    private static int appRoute = Audio.ROUTE_DEFAULT;
    private static Object call;
    private static int callRoute = Audio.ROUTE_DEFAULT;
    private static AudioDeviceCallback devices;

    private CallRoute() {}

    /** Sets the app's own route. A running call takes it too. */
    static synchronized void setApp(Context context, int route) {
        appRoute = route;
        if (call != null) callRoute = route;
        update(context);
    }

    /** Sets the route of a running call, and returns why it could not, or "". */
    static synchronized String setCall(Context context, Object owner, int route) {
        call = owner;
        callRoute = route;
        return update(context);
    }

    /** Ends the route of owner's call and goes back to the app's own. A later call's route stays. */
    static synchronized void endCall(Context context, Object owner) {
        if (call != owner) return;
        call = null;
        update(context);
    }

    private static String update(Context context) {
        AudioManager am = context.getSystemService(AudioManager.class);
        if (am == null) return "AudioManager unavailable";
        int route = call != null ? callRoute : appRoute;
        try {
            watch(am, context, route == Audio.ROUTE_SPEAKER);
            apply(am, route);
            return "";
        } catch (RuntimeException e) {
            return String.valueOf(e.getMessage());
        }
    }

    /** Only the speaker depends on what else is connected. */
    private static void watch(AudioManager am, Context context, boolean on) {
        if (on == (devices != null)) return;
        if (!on) {
            AudioDeviceCallback old = devices;
            devices = null;
            am.unregisterAudioDeviceCallback(old);
            return;
        }
        devices = new AudioDeviceCallback() {
            @Override
            public void onAudioDevicesAdded(AudioDeviceInfo[] added) {
                changed(context, this);
            }

            @Override
            public void onAudioDevicesRemoved(AudioDeviceInfo[] removed) {
                changed(context, this);
            }
        };
        am.registerAudioDeviceCallback(devices, new Handler(Looper.getMainLooper()));
    }

    private static synchronized void changed(Context context, AudioDeviceCallback from) {
        if (devices == from) update(context);
    }

    @SuppressWarnings("deprecation")
    private static void apply(AudioManager am, int route) {
        if (Build.VERSION.SDK_INT >= 31) {
            AudioDeviceInfo device = choose(route, am.getAvailableCommunicationDevices());
            if (device != null) {
                am.setCommunicationDevice(device);
            } else {
                am.clearCommunicationDevice();
            }
            return;
        }
        // Before Android 12 there are only two switches. With both off a wired or USB headset goes before the earpiece by itself.
        boolean bluetooth = route == Audio.ROUTE_BLUETOOTH, speaker = false;
        if (route == Audio.ROUTE_SPEAKER) {
            AudioDeviceInfo device = choose(route, Arrays.asList(am.getDevices(AudioManager.GET_DEVICES_OUTPUTS)));
            speaker = device == null || device.getType() == AudioDeviceInfo.TYPE_BUILTIN_SPEAKER;
            bluetooth = device != null && device.getType() == AudioDeviceInfo.TYPE_BLUETOOTH_SCO;
        }
        if (bluetooth) {
            am.setSpeakerphoneOn(false);
            am.startBluetoothSco();
            am.setBluetoothScoOn(true);
        } else {
            am.stopBluetoothSco();
            am.setBluetoothScoOn(false);
            am.setSpeakerphoneOn(speaker);
        }
    }

    /** Returns the device for a route among those connected, or null to leave the choice to the system. */
    private static AudioDeviceInfo choose(int route, List<AudioDeviceInfo> connected) {
        switch (route) {
            case Audio.ROUTE_SPEAKER:
                AudioDeviceInfo headset = first(HEADSETS, connected);
                return headset != null ? headset : first(SPEAKER, connected);
            case Audio.ROUTE_EARPIECE:
                return first(EARPIECE, connected);
            case Audio.ROUTE_BLUETOOTH:
                return first(BLUETOOTH, connected);
            default:
                return null;
        }
    }

    private static AudioDeviceInfo first(int[] types, List<AudioDeviceInfo> connected) {
        for (int type : types) {
            for (AudioDeviceInfo device : connected) {
                if (device.getType() == type) return device;
            }
        }
        return null;
    }
}
