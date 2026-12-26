package dev.oneo.nsgo;

import android.nfc.cardemulation.HostApduService;
import android.os.Bundle;

/**
 * Android Host-based Card Emulation (HCE) service for package nfc.
 *
 * Runs in the same process as NsgoView and hands incoming ISO 7816-4 APDUs
 * directly to the active NfcBridge. When no Go HCE session is active, returns
 * SW_CONDITIONS_NOT_SATISFIED (0x6985) immediately so stray taps are ignored.
 */
public final class NfcHceService extends HostApduService {
    private static final byte[] SW_CONDITIONS_NOT_SATISFIED = new byte[] {(byte) 0x69, (byte) 0x85};

    static volatile NfcBridge activeBridge;

    @Override
    public byte[] processCommandApdu(byte[] commandApdu, Bundle extras) {
        NfcBridge bridge = activeBridge;
        if (bridge == null || commandApdu == null) {
            return SW_CONDITIONS_NOT_SATISFIED;
        }
        return bridge.onHceCommand(this, commandApdu);
    }

    @Override
    public void onDeactivated(int reason) {
        NfcBridge bridge = activeBridge;
        if (bridge != null) {
            bridge.onHceDeactivated(reason);
        }
    }
}
