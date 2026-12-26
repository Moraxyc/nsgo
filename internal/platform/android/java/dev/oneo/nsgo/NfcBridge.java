package dev.oneo.nsgo;

import android.app.Activity;
import android.app.PendingIntent;
import android.content.ComponentName;
import android.content.Context;
import android.content.Intent;
import android.content.pm.PackageManager;
import android.nfc.NfcAdapter;
import android.nfc.Tag;
import android.nfc.cardemulation.CardEmulation;
import android.nfc.cardemulation.HostApduService;
import android.nfc.tech.IsoDep;
import android.os.Build;
import android.os.Bundle;
import android.os.Handler;
import android.os.HandlerThread;
import android.os.Looper;
import android.provider.Settings;
import android.util.Log;

import java.io.ByteArrayOutputStream;
import java.io.DataInputStream;
import java.io.DataOutputStream;
import java.io.IOException;
import java.nio.charset.StandardCharsets;
import java.util.ArrayList;
import java.util.List;
import java.util.Map;
import java.util.concurrent.ConcurrentHashMap;
import java.util.concurrent.atomic.AtomicInteger;
import java.util.function.Supplier;

/**
 * Android NFC Reader Mode (ISO-DEP) and Host Card Emulation (HCE) bridge for
 * package nfc (nfc/android_wire.go, nfc/nfc_androidruntime.go).
 */
final class NfcBridge {
    private static final String TAG = "NsgoNFC";

    // Commands (Go -> Java over Protocol.EXT_NFC).
    private static final int CMD_QUERY_STATE = 1;
    private static final int CMD_OPEN_SETTINGS = 2;
    private static final int CMD_START_READER = 3;
    private static final int CMD_STOP_READER = 4;
    private static final int CMD_TRANSCEIVE = 5;
    private static final int CMD_CLOSE_TAG = 6;
    private static final int CMD_START_HCE = 7;
    private static final int CMD_STOP_HCE = 8;
    private static final int CMD_HCE_REPLY = 9;

    // Reports (Java -> Go over Protocol.NFC_REPORT).
    private static final int REP_STATE = 1;
    private static final int REP_SETTINGS_OPENED = 2;
    private static final int REP_TAG_DISCOVERED = 3;
    private static final int REP_TRANSCEIVE = 4;
    private static final int REP_HCE_COMMAND = 5;
    private static final int REP_HCE_DEACTIVATED = 6;
    private static final int REP_READER_ERROR = 7;
    private static final int REP_HCE_ERROR = 8;

    // Adapter states.
    private static final int STATE_UNSUPPORTED = 0;
    private static final int STATE_DISABLED = 1;
    private static final int STATE_READY = 2;

    // Error codes.
    private static final int ERR_OK = 0;
    private static final int ERR_UNSUPPORTED = 1;
    private static final int ERR_DISABLED = 2;
    private static final int ERR_TAG_LOST = 3;
    private static final int ERR_FAILED = 4;

    private static final int DEFAULT_READER_FLAGS =
            NfcAdapter.FLAG_READER_NFC_A
                    | NfcAdapter.FLAG_READER_NFC_B
                    | NfcAdapter.FLAG_READER_SKIP_NDEF_CHECK
                    | NfcAdapter.FLAG_READER_NO_PLATFORM_SOUNDS;

    private static final byte[] SW_CONDITIONS_NOT_SATISFIED = new byte[] {(byte) 0x69, (byte) 0x85};

    interface Writer {
        void write(int kind, byte[] payload);
    }

    private final Context appContext;
    private final Supplier<Activity> activitySupplier;
    private final Writer out;
    private final Handler mainHandler;
    private final HandlerThread ioThread;
    private final Handler ioHandler;

    private final AtomicInteger nextTagID = new AtomicInteger(1);
    private final AtomicInteger nextHceCmdID = new AtomicInteger(1);
    private final ConcurrentHashMap<Integer, IsoDep> openTags = new ConcurrentHashMap<>();
    private final ConcurrentHashMap<Integer, HostApduService> pendingHceReplies = new ConcurrentHashMap<>();

    private final Object stateLock = new Object();
    private int activeReaderSessionID = 0;
    private int activeReaderFlags = DEFAULT_READER_FLAGS;
    private int activeHceSessionID = 0;
    private List<String> activeHceAIDs = null;
    private boolean discoveryTechOverridden = false;
    private boolean foregroundDispatchActive = false;
    private boolean closed = false;

    NfcBridge(Context context, Supplier<Activity> activitySupplier, Writer out) {
        this.appContext = context.getApplicationContext();
        this.activitySupplier = activitySupplier;
        this.out = out;
        this.mainHandler = new Handler(Looper.getMainLooper());
        this.ioThread = new HandlerThread("nsgo-nfc-io");
        this.ioThread.start();
        this.ioHandler = new Handler(ioThread.getLooper());
        NfcHceService.activeBridge = this;
    }

    /** Dispatches one Protocol.EXT_NFC command without blocking the pipe reader thread. */
    void message(DataInputStream in) throws IOException {
        int op = in.readUnsignedByte();
        switch (op) {
            case CMD_QUERY_STATE: {
                int reqID = in.readInt();
                handleQueryState(reqID);
                break;
            }
            case CMD_OPEN_SETTINGS: {
                int reqID = in.readInt();
                handleOpenSettings(reqID);
                break;
            }
            case CMD_START_READER: {
                int sessionID = in.readInt();
                int flags = in.readInt();
                handleStartReader(sessionID, flags);
                break;
            }
            case CMD_STOP_READER: {
                int sessionID = in.readInt();
                handleStopReader(sessionID);
                break;
            }
            case CMD_TRANSCEIVE: {
                int tagID = in.readInt();
                int reqID = in.readInt();
                int len = in.readInt();
                if (len < 0 || len > 65536) {
                    sendTransceiveReply(tagID, reqID, ERR_FAILED, "invalid APDU length", null);
                    return;
                }
                byte[] apdu = new byte[len];
                in.readFully(apdu);
                handleTransceive(tagID, reqID, apdu);
                break;
            }
            case CMD_CLOSE_TAG: {
                int tagID = in.readInt();
                handleCloseTag(tagID);
                break;
            }
            case CMD_START_HCE: {
                int sessionID = in.readInt();
                int aidCount = in.readUnsignedShort();
                List<String> aids = new ArrayList<>(aidCount);
                for (int i = 0; i < aidCount; i++) {
                    int len = in.readUnsignedShort();
                    byte[] raw = new byte[len];
                    in.readFully(raw);
                    aids.add(new String(raw, StandardCharsets.UTF_8));
                }
                handleStartHCE(sessionID, aids);
                break;
            }
            case CMD_STOP_HCE: {
                int sessionID = in.readInt();
                handleStopHCE(sessionID);
                break;
            }
            case CMD_HCE_REPLY: {
                int cmdID = in.readInt();
                int len = in.readInt();
                if (len < 0 || len > 65536) return;
                byte[] resp = new byte[len];
                in.readFully(resp);
                handleHCEReply(cmdID, resp);
                break;
            }
            default:
                Log.w(TAG, "Unknown EXT_NFC op: " + op);
                break;
        }
    }

    private void handleQueryState(int reqID) {
        NfcAdapter adapter = NfcAdapter.getDefaultAdapter(appContext);
        boolean hce = appContext.getPackageManager().hasSystemFeature(PackageManager.FEATURE_NFC_HOST_CARD_EMULATION);
        int state;
        if (adapter == null) {
            state = STATE_UNSUPPORTED;
        } else if (!adapter.isEnabled()) {
            state = STATE_DISABLED;
        } else {
            state = STATE_READY;
        }
        ByteArrayOutputStream bos = new ByteArrayOutputStream(8);
        DataOutputStream dos = new DataOutputStream(bos);
        try {
            dos.writeByte(REP_STATE);
            dos.writeInt(reqID);
            dos.writeByte(state);
            dos.writeByte(hce ? 1 : 0);
        } catch (IOException ignored) {
        }
        out.write(Protocol.NFC_REPORT, bos.toByteArray());
    }

    private void handleOpenSettings(int reqID) {
        mainHandler.post(() -> {
            boolean opened = false;
            try {
                Intent intent = new Intent(Settings.ACTION_NFC_SETTINGS);
                Activity act = activitySupplier.get();
                if (act != null) {
                    act.startActivity(intent);
                    opened = true;
                } else {
                    intent.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK);
                    appContext.startActivity(intent);
                    opened = true;
                }
            } catch (Throwable t) {
                Log.w(TAG, "Failed to open NFC settings", t);
            }
            ByteArrayOutputStream bos = new ByteArrayOutputStream(8);
            DataOutputStream dos = new DataOutputStream(bos);
            try {
                dos.writeByte(REP_SETTINGS_OPENED);
                dos.writeInt(reqID);
                dos.writeByte(opened ? 1 : 0);
            } catch (IOException ignored) {
            }
            out.write(Protocol.NFC_REPORT, bos.toByteArray());
        });
    }

    private void handleStartReader(int sessionID, int flags) {
        int effectiveFlags = flags != 0 ? flags : DEFAULT_READER_FLAGS;
        synchronized (stateLock) {
            if (closed) return;
            activeReaderSessionID = sessionID;
            activeReaderFlags = effectiveFlags;
        }
        mainHandler.post(() -> applyReaderMode(sessionID, effectiveFlags));
    }

    private void applyReaderMode(int sessionID, int flags) {
        NfcAdapter adapter = NfcAdapter.getDefaultAdapter(appContext);
        if (adapter == null) {
            sendError(REP_READER_ERROR, sessionID, ERR_UNSUPPORTED, "NFC is not supported on this device");
            return;
        }
        if (!adapter.isEnabled()) {
            sendError(REP_READER_ERROR, sessionID, ERR_DISABLED, "NFC is disabled");
            return;
        }
        Activity act = activitySupplier.get();
        if (act == null || act.isFinishing() || act.isDestroyed()) {
            sendError(REP_READER_ERROR, sessionID, ERR_FAILED, "no active Android activity for NFC reader mode");
            return;
        }
        Bundle extras = new Bundle();
        extras.putInt(NfcAdapter.EXTRA_READER_PRESENCE_CHECK_DELAY, 250);
        try {
            clearHceDispatchSuppressionOnUI(adapter, act);
            adapter.enableReaderMode(act, tag -> onTagDiscovered(sessionID, tag), flags, extras);
            Log.d(TAG, "enableReaderMode session=" + sessionID + " flags=0x" + Integer.toHexString(flags));
        } catch (Throwable t) {
            Log.w(TAG, "enableReaderMode failed", t);
            sendError(REP_READER_ERROR, sessionID, ERR_FAILED, t.getMessage() != null ? t.getMessage() : t.toString());
        }
    }

    private void onTagDiscovered(int sessionID, Tag tag) {
        synchronized (stateLock) {
            if (closed || activeReaderSessionID != sessionID) {
                return;
            }
        }
        IsoDep isoDep = IsoDep.get(tag);
        if (isoDep == null) {
            Log.d(TAG, "Discovered non-IsoDep tag, ignoring");
            return;
        }
        ioHandler.post(() -> {
            try {
                isoDep.connect();
                isoDep.setTimeout(3000);
                int maxLen = isoDep.getMaxTransceiveLength();
                int tagID = nextTagID.getAndIncrement();
                openTags.put(tagID, isoDep);
                Log.d(TAG, "IsoDep connected session=" + sessionID + " tag=" + tagID + " maxLen=" + maxLen);
                ByteArrayOutputStream bos = new ByteArrayOutputStream(16);
                DataOutputStream dos = new DataOutputStream(bos);
                dos.writeByte(REP_TAG_DISCOVERED);
                dos.writeInt(sessionID);
                dos.writeInt(tagID);
                dos.writeInt(maxLen);
                out.write(Protocol.NFC_REPORT, bos.toByteArray());
            } catch (Throwable t) {
                Log.w(TAG, "IsoDep connect failed", t);
                try {
                    isoDep.close();
                } catch (Throwable ignored) {
                }
            }
        });
    }

    private void handleStopReader(int sessionID) {
        boolean shouldDisable = false;
        synchronized (stateLock) {
            if (sessionID == 0 || activeReaderSessionID == sessionID) {
                activeReaderSessionID = 0;
                shouldDisable = true;
            }
        }
        if (shouldDisable) {
            mainHandler.post(this::disableReaderModeOnUI);
        }
    }

    private void disableReaderModeOnUI() {
        NfcAdapter adapter = NfcAdapter.getDefaultAdapter(appContext);
        Activity act = activitySupplier.get();
        if (adapter != null && act != null && !act.isDestroyed()) {
            try {
                adapter.disableReaderMode(act);
                Log.d(TAG, "disableReaderMode");
            } catch (Throwable t) {
                Log.w(TAG, "disableReaderMode failed", t);
            }
        }
    }

    private void handleTransceive(int tagID, int reqID, byte[] apdu) {
        ioHandler.post(() -> {
            IsoDep isoDep = openTags.get(tagID);
            if (isoDep == null) {
                sendTransceiveReply(tagID, reqID, ERR_TAG_LOST, "NFC tag is closed", null);
                return;
            }
            try {
                byte[] resp = isoDep.transceive(apdu);
                sendTransceiveReply(tagID, reqID, ERR_OK, "", resp);
            } catch (Throwable t) {
                Log.w(TAG, "IsoDep transceive failed tag=" + tagID, t);
                openTags.remove(tagID, isoDep);
                try {
                    isoDep.close();
                } catch (Throwable ignored) {
                }
                sendTransceiveReply(tagID, reqID, ERR_TAG_LOST, t.getMessage() != null ? t.getMessage() : t.toString(), null);
            }
        });
    }

    private void handleCloseTag(int tagID) {
        ioHandler.post(() -> {
            IsoDep isoDep = openTags.remove(tagID);
            if (isoDep != null) {
                try {
                    isoDep.close();
                } catch (Throwable ignored) {
                }
            }
        });
    }

    private void handleStartHCE(int sessionID, List<String> aids) {
        synchronized (stateLock) {
            if (closed) return;
            activeHceSessionID = sessionID;
            activeHceAIDs = aids;
        }
        mainHandler.post(() -> applyHcePreferred(sessionID, aids));
    }

    private void applyHcePreferred(int sessionID, List<String> aids) {
        NfcAdapter adapter = NfcAdapter.getDefaultAdapter(appContext);
        if (adapter == null || !appContext.getPackageManager().hasSystemFeature(PackageManager.FEATURE_NFC_HOST_CARD_EMULATION)) {
            sendError(REP_HCE_ERROR, sessionID, ERR_UNSUPPORTED, "NFC HCE is not supported on this device");
            return;
        }
        if (!adapter.isEnabled()) {
            sendError(REP_HCE_ERROR, sessionID, ERR_DISABLED, "NFC is disabled");
            return;
        }
        Activity act = activitySupplier.get();
        if (act == null || act.isFinishing() || act.isDestroyed()) {
            sendError(REP_HCE_ERROR, sessionID, ERR_FAILED, "no active Android activity for HCE");
            return;
        }
        try {
            CardEmulation ce = CardEmulation.getInstance(adapter);
            ComponentName svc = new ComponentName(appContext, NfcHceService.class);
            if (aids != null && !aids.isEmpty()) {
                try {
                    ce.registerAidsForService(svc, CardEmulation.CATEGORY_OTHER, aids);
                } catch (Throwable t) {
                    Log.d(TAG, "registerAidsForService skipped (static manifest AIDs remain active): " + t);
                }
            }
            boolean ok = ce.setPreferredService(act, svc);
            suppressTagDispatchForHceOnUI(adapter, act);
            Log.d(TAG, "HCE setPreferredService session=" + sessionID + " ok=" + ok);
        } catch (Throwable t) {
            Log.w(TAG, "HCE activation failed", t);
            sendError(REP_HCE_ERROR, sessionID, ERR_FAILED, t.getMessage() != null ? t.getMessage() : t.toString());
        }
    }

    private void suppressTagDispatchForHceOnUI(NfcAdapter adapter, Activity act) {
        // Prevent the OS from firing "Open with..." tag choosers while we are
        // actively listening as an HCE card.
        if (Build.VERSION.SDK_INT >= 35) {
            try {
                adapter.setDiscoveryTechnology(act, NfcAdapter.FLAG_READER_DISABLE, NfcAdapter.FLAG_LISTEN_KEEP);
                discoveryTechOverridden = true;
                return;
            } catch (Throwable t) {
                Log.d(TAG, "setDiscoveryTechnology unavailable, falling back to foreground dispatch: " + t);
            }
        }
        try {
            Intent intent = new Intent(act, act.getClass()).addFlags(Intent.FLAG_ACTIVITY_SINGLE_TOP);
            int piFlags = Build.VERSION.SDK_INT >= 31 ? PendingIntent.FLAG_MUTABLE : 0;
            PendingIntent pi = PendingIntent.getActivity(act, 0, intent, piFlags);
            adapter.enableForegroundDispatch(act, pi, null, null);
            foregroundDispatchActive = true;
        } catch (Throwable t) {
            Log.d(TAG, "enableForegroundDispatch skipped: " + t);
        }
    }

    private void clearHceDispatchSuppressionOnUI(NfcAdapter adapter, Activity act) {
        if (discoveryTechOverridden && Build.VERSION.SDK_INT >= 35) {
            discoveryTechOverridden = false;
            try {
                adapter.resetDiscoveryTechnology(act);
            } catch (Throwable t) {
                Log.d(TAG, "resetDiscoveryTechnology failed: " + t);
            }
        }
        if (foregroundDispatchActive) {
            foregroundDispatchActive = false;
            try {
                adapter.disableForegroundDispatch(act);
            } catch (Throwable t) {
                Log.d(TAG, "disableForegroundDispatch failed: " + t);
            }
        }
    }

    private void handleStopHCE(int sessionID) {
        boolean shouldUnset = false;
        synchronized (stateLock) {
            if (sessionID == 0 || activeHceSessionID == sessionID) {
                activeHceSessionID = 0;
                activeHceAIDs = null;
                shouldUnset = true;
            }
        }
        if (shouldUnset) {
            // Do not clear pendingHceReplies here: an in-flight 90 00 reply for
            // the final APDU may still be arriving on the pipe right behind StopHCE.
            mainHandler.post(this::unsetHcePreferredOnUI);
        }
    }

    private void unsetHcePreferredOnUI() {
        NfcAdapter adapter = NfcAdapter.getDefaultAdapter(appContext);
        Activity act = activitySupplier.get();
        if (adapter != null && act != null && !act.isDestroyed()) {
            clearHceDispatchSuppressionOnUI(adapter, act);
            try {
                CardEmulation ce = CardEmulation.getInstance(adapter);
                ce.unsetPreferredService(act);
                Log.d(TAG, "HCE unsetPreferredService");
            } catch (Throwable t) {
                Log.w(TAG, "unsetPreferredService failed", t);
            }
        }
    }

    /** Called on the main thread by NfcHceService.processCommandApdu. */
    byte[] onHceCommand(HostApduService service, byte[] commandApdu) {
        int sessionID;
        synchronized (stateLock) {
            if (closed || activeHceSessionID == 0) {
                return SW_CONDITIONS_NOT_SATISFIED;
            }
            sessionID = activeHceSessionID;
        }
        int cmdID = nextHceCmdID.getAndIncrement();
        pendingHceReplies.put(cmdID, service);
        Log.d(TAG, "HCE recv APDU session=" + sessionID + " cmdID=" + cmdID + " len=" + commandApdu.length);
        ByteArrayOutputStream bos = new ByteArrayOutputStream(16 + commandApdu.length);
        DataOutputStream dos = new DataOutputStream(bos);
        try {
            dos.writeByte(REP_HCE_COMMAND);
            dos.writeInt(sessionID);
            dos.writeInt(cmdID);
            dos.writeInt(commandApdu.length);
            dos.write(commandApdu);
        } catch (IOException ignored) {
        }
        out.write(Protocol.NFC_REPORT, bos.toByteArray());
        // Returning null tells Android we will answer asynchronously via sendResponseApdu.
        return null;
    }

    private void handleHCEReply(int cmdID, byte[] responseApdu) {
        HostApduService service = pendingHceReplies.remove(cmdID);
        if (service == null) {
            Log.d(TAG, "HCE reply for unknown/expired cmdID=" + cmdID);
            return;
        }
        try {
            service.sendResponseApdu(responseApdu);
            Log.d(TAG, "HCE sent reply cmdID=" + cmdID + " len=" + responseApdu.length);
        } catch (Throwable t) {
            Log.w(TAG, "sendResponseApdu failed cmdID=" + cmdID, t);
        }
    }

    void onHceDeactivated(int reason) {
        int sessionID;
        synchronized (stateLock) {
            sessionID = activeHceSessionID;
        }
        pendingHceReplies.clear();
        if (sessionID == 0) return;
        Log.d(TAG, "HCE deactivated session=" + sessionID + " reason=" + reason);
        ByteArrayOutputStream bos = new ByteArrayOutputStream(8);
        DataOutputStream dos = new DataOutputStream(bos);
        try {
            dos.writeByte(REP_HCE_DEACTIVATED);
            dos.writeInt(sessionID);
            dos.writeByte(reason);
        } catch (IOException ignored) {
        }
        out.write(Protocol.NFC_REPORT, bos.toByteArray());
    }

    void onActivityResume() {
        int readerID, readerFlags, hceID;
        List<String> hceAIDs;
        synchronized (stateLock) {
            if (closed) return;
            readerID = activeReaderSessionID;
            readerFlags = activeReaderFlags;
            hceID = activeHceSessionID;
            hceAIDs = activeHceAIDs;
        }
        if (hceID != 0) {
            applyHcePreferred(hceID, hceAIDs);
        }
        if (readerID != 0) {
            applyReaderMode(readerID, readerFlags);
        }
    }

    void onActivityPause() {
        disableReaderModeOnUI();
        unsetHcePreferredOnUI();
    }

    void closeAll() {
        synchronized (stateLock) {
            if (closed) return;
            closed = true;
            activeReaderSessionID = 0;
            activeHceSessionID = 0;
            activeHceAIDs = null;
        }
        if (NfcHceService.activeBridge == this) {
            NfcHceService.activeBridge = null;
        }
        pendingHceReplies.clear();
        mainHandler.post(() -> {
            disableReaderModeOnUI();
            unsetHcePreferredOnUI();
        });
        ioHandler.post(() -> {
            for (Map.Entry<Integer, IsoDep> entry : openTags.entrySet()) {
                try {
                    entry.getValue().close();
                } catch (Throwable ignored) {
                }
            }
            openTags.clear();
            ioThread.quitSafely();
        });
    }

    private void sendTransceiveReply(int tagID, int reqID, int errCode, String errMsg, byte[] resp) {
        byte[] msgBytes = errMsg != null ? errMsg.getBytes(StandardCharsets.UTF_8) : new byte[0];
        byte[] respBytes = resp != null ? resp : new byte[0];
        ByteArrayOutputStream bos = new ByteArrayOutputStream(18 + msgBytes.length + respBytes.length);
        DataOutputStream dos = new DataOutputStream(bos);
        try {
            dos.writeByte(REP_TRANSCEIVE);
            dos.writeInt(tagID);
            dos.writeInt(reqID);
            dos.writeByte(errCode);
            dos.writeInt(msgBytes.length);
            dos.write(msgBytes);
            dos.writeInt(respBytes.length);
            dos.write(respBytes);
        } catch (IOException ignored) {
        }
        out.write(Protocol.NFC_REPORT, bos.toByteArray());
    }

    private void sendError(int reportKind, int sessionID, int errCode, String errMsg) {
        byte[] msgBytes = errMsg != null ? errMsg.getBytes(StandardCharsets.UTF_8) : new byte[0];
        ByteArrayOutputStream bos = new ByteArrayOutputStream(10 + msgBytes.length);
        DataOutputStream dos = new DataOutputStream(bos);
        try {
            dos.writeByte(reportKind);
            dos.writeInt(sessionID);
            dos.writeByte(errCode);
            dos.writeInt(msgBytes.length);
            dos.write(msgBytes);
        } catch (IOException ignored) {
        }
        out.write(Protocol.NFC_REPORT, bos.toByteArray());
    }
}
