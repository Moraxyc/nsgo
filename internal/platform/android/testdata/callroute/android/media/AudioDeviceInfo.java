package android.media;

/** The types have Android's values. */
public class AudioDeviceInfo {
    public static final int TYPE_BUILTIN_EARPIECE = 1, TYPE_BUILTIN_SPEAKER = 2, TYPE_WIRED_HEADSET = 3, TYPE_WIRED_HEADPHONES = 4;
    public static final int TYPE_BLUETOOTH_SCO = 7, TYPE_BLUETOOTH_A2DP = 8, TYPE_USB_DEVICE = 11, TYPE_USB_HEADSET = 22, TYPE_HEARING_AID = 23, TYPE_BLE_HEADSET = 26;

    private final int type;

    public AudioDeviceInfo(int type) { this.type = type; }

    public int getType() { return type; }
}
