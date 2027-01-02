package dev.oneo.nsgo;

import android.content.Context;
import android.media.AudioDeviceInfo;
import android.os.Build;

/** Runs the runtime's CallRoute on a fake AudioManager, on Android 12 and later and before it. */
public final class CallRouteCheck {
    private static final int EARPIECE = AudioDeviceInfo.TYPE_BUILTIN_EARPIECE, SPEAKER = AudioDeviceInfo.TYPE_BUILTIN_SPEAKER;
    private static final int SYSTEM = 0;
    private static final int[] HEADSETS = {
            AudioDeviceInfo.TYPE_WIRED_HEADSET, AudioDeviceInfo.TYPE_WIRED_HEADPHONES, AudioDeviceInfo.TYPE_USB_HEADSET,
            AudioDeviceInfo.TYPE_USB_DEVICE, AudioDeviceInfo.TYPE_HEARING_AID, AudioDeviceInfo.TYPE_BLE_HEADSET, AudioDeviceInfo.TYPE_BLUETOOTH_SCO,
    };

    public static void main(String[] args) {
        for (int headset : HEADSETS) speakerYields(headset);
        wiredBeforeBluetooth();
        routeEndsWithItsCall();
        laterCallKeepsItsRoute();
        otherRoutes();
        beforeAndroid12();
        System.out.println("ok");
    }

    private static Context phone(int... more) {
        Context c = new Context();
        c.audio.connect(EARPIECE);
        c.audio.connect(SPEAKER);
        for (int type : more) c.audio.connect(type);
        return c;
    }

    private static void speakerYields(int headset) {
        Context c = phone(headset);
        Object call = new Object();
        CallRoute.setCall(c, call, Audio.ROUTE_SPEAKER);
        selected(c, headset, "speaker with headset " + headset + " connected");
        c.audio.disconnect(headset);
        selected(c, SPEAKER, "after headset " + headset + " was removed");
        c.audio.connect(headset);
        selected(c, headset, "after headset " + headset + " was connected");
        CallRoute.endCall(c, call);
        ended(c, "after the call with headset " + headset);
    }

    private static void wiredBeforeBluetooth() {
        Context c = phone(AudioDeviceInfo.TYPE_BLUETOOTH_SCO, AudioDeviceInfo.TYPE_WIRED_HEADSET);
        Object call = new Object();
        CallRoute.setCall(c, call, Audio.ROUTE_SPEAKER);
        selected(c, AudioDeviceInfo.TYPE_WIRED_HEADSET, "speaker with two headsets");
        c.audio.disconnect(AudioDeviceInfo.TYPE_WIRED_HEADSET);
        selected(c, AudioDeviceInfo.TYPE_BLUETOOTH_SCO, "after the wired one was removed");
        CallRoute.endCall(c, call);
    }

    private static void routeEndsWithItsCall() {
        Context c = phone();
        Object call = new Object();
        CallRoute.setCall(c, call, Audio.ROUTE_SPEAKER);
        selected(c, SPEAKER, "speaker");
        CallRoute.endCall(c, call);
        ended(c, "after the call");

        CallRoute.setApp(c, Audio.ROUTE_SPEAKER);
        CallRoute.setCall(c, call, Audio.ROUTE_EARPIECE);
        selected(c, EARPIECE, "a call over the app's route");
        CallRoute.endCall(c, call);
        selected(c, SPEAKER, "the app's route after the call");
        CallRoute.setCall(c, call, Audio.ROUTE_EARPIECE);
        CallRoute.setApp(c, Audio.ROUTE_DEFAULT);
        ended(c, "the app's route set during a call");
        CallRoute.endCall(c, call);
        ended(c, "after that call");
    }

    private static void laterCallKeepsItsRoute() {
        Context c = phone();
        Object first = new Object(), second = new Object();
        CallRoute.setCall(c, first, Audio.ROUTE_EARPIECE);
        CallRoute.setCall(c, second, Audio.ROUTE_SPEAKER);
        CallRoute.endCall(c, first);
        selected(c, SPEAKER, "after the call before it ended");
        CallRoute.endCall(c, second);
        ended(c, "after both calls");
    }

    private static void otherRoutes() {
        Context c = phone(AudioDeviceInfo.TYPE_WIRED_HEADSET);
        Object call = new Object();
        CallRoute.setCall(c, call, Audio.ROUTE_EARPIECE);
        selected(c, EARPIECE, "earpiece");
        CallRoute.setCall(c, call, Audio.ROUTE_BLUETOOTH);
        selected(c, SYSTEM, "Bluetooth without a headset");
        c.audio.connect(AudioDeviceInfo.TYPE_BLUETOOTH_SCO);
        CallRoute.setCall(c, call, Audio.ROUTE_BLUETOOTH);
        selected(c, AudioDeviceInfo.TYPE_BLUETOOTH_SCO, "Bluetooth");
        CallRoute.setCall(c, call, Audio.ROUTE_DEFAULT);
        ended(c, "default");
        CallRoute.endCall(c, call);
    }

    private static void beforeAndroid12() {
        Build.VERSION.SDK_INT = 30;
        Context c = phone();
        Object call = new Object();
        CallRoute.setCall(c, call, Audio.ROUTE_SPEAKER);
        switches(c, true, false, "speaker");
        c.audio.connect(AudioDeviceInfo.TYPE_WIRED_HEADPHONES);
        switches(c, false, false, "speaker with headphones");
        c.audio.disconnect(AudioDeviceInfo.TYPE_WIRED_HEADPHONES);
        switches(c, true, false, "after they were removed");
        c.audio.connect(AudioDeviceInfo.TYPE_BLUETOOTH_SCO);
        switches(c, false, true, "speaker with a Bluetooth headset");
        CallRoute.endCall(c, call);
        switches(c, false, false, "after the call");
    }

    private static void selected(Context c, int want, String when) {
        int got = c.audio.selected == null ? SYSTEM : c.audio.selected.getType();
        if (got != want) throw new AssertionError(when + ": device type " + got + ", want " + want);
    }

    private static void ended(Context c, String when) {
        selected(c, SYSTEM, when);
        if (!c.audio.callbacks.isEmpty()) throw new AssertionError(when + ": still watches the devices");
    }

    private static void switches(Context c, boolean speakerphone, boolean sco, String when) {
        if (c.audio.speakerphone != speakerphone || c.audio.sco != sco) {
            throw new AssertionError(when + " before Android 12: speakerphone " + c.audio.speakerphone + ", Bluetooth " + c.audio.sco);
        }
    }
}
