package dev.oneo.nsgo;

import android.app.Activity;
import android.content.BroadcastReceiver;
import android.content.Context;
import android.content.Intent;
import android.content.IntentFilter;
import android.media.AudioAttributes;
import android.media.AudioDeviceCallback;
import android.media.AudioDeviceInfo;
import android.media.AudioFocusRequest;
import android.media.AudioFormat;
import android.media.AudioManager;
import android.media.AudioRecord;
import android.media.AudioRecordingConfiguration;
import android.media.AudioTrack;
import android.media.MediaRecorder;
import android.media.audiofx.AcousticEchoCanceler;
import android.media.audiofx.AutomaticGainControl;
import android.media.audiofx.NoiseSuppressor;
import android.os.Build;
import android.os.Handler;
import android.os.Looper;
import android.os.Process;
import android.util.Log;

import org.json.JSONException;
import org.json.JSONObject;

import java.nio.ByteBuffer;
import java.nio.ByteOrder;
import java.nio.charset.StandardCharsets;
import java.util.ArrayDeque;
import java.util.ArrayList;
import java.util.List;

/**
 * Full-duplex voice I/O engine for package audio/voice (voice_androidruntime.go).
 *
 * Owns one synchronized AudioRecord (VOICE_COMMUNICATION) and AudioTrack
 * (USAGE_VOICE_COMMUNICATION) pair with platform AcousticEchoCanceler,
 * NoiseSuppressor, and AutomaticGainControl effects attached to the AudioRecord
 * session ID, AudioManager.MODE_IN_COMMUNICATION routing, bounded head-drop
 * capture and render queues over Protocol.EXT_VOICE / Protocol.VOICE_REPORT,
 * and optional RecordingService microphone foreground-service persistence
 * when android.recording is declared in the manifest.
 */
final class VoiceSession {
    private static final String TAG = "nsgo";
    /** Permission request code for RECORD_AUDIO initiated by audio/voice (distinct from RecordingService and camera). */
    static final int PERMISSION_REQUEST = 0x6e81;

    static final byte TAG_CONTROL = 0x00;
    static final byte TAG_CAPTURE = 0x01;
    static final byte TAG_RENDER = 0x02;

    private static final int MAX_CAPTURE_QUEUE = 8;
    private static final int MAX_RENDER_QUEUE = 8;

    private static final Object LOCK = new Object();
    private static Duplex activeSession;
    private static final ArrayList<PendingOpen> pendingOpens = new ArrayList<>();
    private static boolean askingPermission;

    private static final class PendingOpen {
        final Context context;
        final NsgoEngine owner;
        final JSONObject cmd;

        PendingOpen(Context context, NsgoEngine owner, JSONObject cmd) {
            this.context = context;
            this.owner = owner;
            this.cmd = cmd;
        }
    }

    static boolean active(NsgoEngine owner) {
        synchronized (LOCK) {
            return activeSession != null && activeSession.owner == owner && activeSession.running;
        }
    }

    /** Handles an EXT_VOICE payload on NsgoEngine's reader thread without blocking. */
    static void message(Context context, NsgoEngine owner, byte[] payload) {
        if (payload == null || payload.length == 0) return;
        byte tag = payload[0];
        if (tag == TAG_RENDER) {
            if (payload.length < 13) return;
            long id = readLongBE(payload, 1);
            int frames = readIntBE(payload, 9);
            byte[] pcm = new byte[payload.length - 13];
            System.arraycopy(payload, 13, pcm, 0, pcm.length);
            Duplex d;
            synchronized (LOCK) {
                d = activeSession;
            }
            if (d != null && d.owner == owner && d.id == id) {
                d.offerRender(frames, pcm);
            }
            return;
        }
        int off = (tag == TAG_CONTROL) ? 1 : 0;
        JSONObject cmd;
        try {
            cmd = new JSONObject(new String(payload, off, payload.length - off, StandardCharsets.UTF_8));
        } catch (JSONException e) {
            Log.w(TAG, "voice: invalid control payload");
            return;
        }
        String op = cmd.optString("op");
        long id = cmd.optLong("id");
        switch (op) {
            case "open":
                open(context.getApplicationContext(), owner, cmd);
                break;
            case "start":
                start(owner, id);
                break;
            case "pause":
                pause(owner, id);
                break;
            case "close":
                close(owner, id);
                break;
            case "mute":
                setMuted(owner, id, cmd.optBoolean("muted"));
                break;
            case "route":
                setRoute(owner, id, cmd.optLong("req"), cmd.optInt("route"));
                break;
            default:
        }
    }

    /** Called by NsgoView when the RECORD_AUDIO prompt for PERMISSION_REQUEST finishes. */
    static void permissionResult(boolean granted) {
        ArrayList<PendingOpen> waiting;
        synchronized (LOCK) {
            askingPermission = false;
            waiting = new ArrayList<>(pendingOpens);
            pendingOpens.clear();
        }
        for (PendingOpen p : waiting) {
            if (!granted) {
                sendControl(p.owner, controlJson("opened", p.cmd.optLong("id")).put("error", "denied"));
            } else {
                openWithPermission(p.context, p.owner, p.cmd);
            }
        }
    }

    /** Releases any voice session owned by an ending Go process. */
    static void ownerEnded(NsgoEngine owner) {
        Duplex toClose = null;
        synchronized (LOCK) {
            pendingOpens.removeIf(p -> p.owner == owner);
            if (activeSession != null && activeSession.owner == owner) {
                toClose = activeSession;
                activeSession = null;
            }
        }
        if (toClose != null) {
            toClose.destroy();
        }
    }

    private static void open(Context appContext, NsgoEngine owner, JSONObject cmd) {
        long id = cmd.optLong("id");
        if (RecordingService.granted(appContext)) {
            openWithPermission(appContext, owner, cmd);
            return;
        }
        new Handler(Looper.getMainLooper()).post(() -> {
            Activity act = owner.currentActivityFor(0);
            if (act == null || act.isFinishing() || act.isDestroyed()) {
                sendControl(owner, controlJson("opened", id)
                        .put("error", "unavailable")
                        .put("detail", "no visible activity to request microphone permission"));
                return;
            }
            boolean shouldAsk = false;
            synchronized (LOCK) {
                pendingOpens.add(new PendingOpen(appContext, owner, cmd));
                if (!askingPermission) {
                    askingPermission = true;
                    shouldAsk = true;
                }
            }
            if (shouldAsk) {
                act.requestPermissions(new String[]{RecordingService.PERMISSION}, PERMISSION_REQUEST);
            }
        });
    }

    private static void openWithPermission(Context appContext, NsgoEngine owner, JSONObject cmd) {
        long id = cmd.optLong("id");
        synchronized (LOCK) {
            if (activeSession != null) {
                sendControl(owner, controlJson("opened", id).put("error", "busy"));
                return;
            }
        }
        String inputDevId = cmd.optString("inputDevice", "");
        String outputDevId = cmd.optString("outputDevice", "");
        AudioDeviceInfo inputDev = null;
        AudioDeviceInfo outputDev = null;
        if (!inputDevId.isEmpty()) {
            inputDev = RecordingService.findInputDevice(appContext, inputDevId);
            if (inputDev == null) {
                sendControl(owner, controlJson("opened", id).put("error", "nodevice").put("detail", "unknown input device"));
                return;
            }
        }
        if (!outputDevId.isEmpty()) {
            outputDev = Audio.findOutputDevice(appContext, outputDevId);
            if (outputDev == null) {
                sendControl(owner, controlJson("opened", id).put("error", "nodevice").put("detail", "unknown output device"));
                return;
            }
        }

        int rate = cmd.optInt("rate", 48000);
        int channels = cmd.optInt("channels", 1);
        int frameSize = cmd.optInt("frameSize", Math.max(64, rate / 50));
        int route = cmd.optInt("route", Audio.ROUTE_DEFAULT);
        boolean wantAEC = cmd.optBoolean("aec", true);
        boolean wantNS = cmd.optBoolean("ns", true);
        boolean wantAGC = cmd.optBoolean("agc", true);

        Duplex duplex = new Duplex(appContext, owner, id, rate, channels, frameSize,
                inputDev, outputDev, route, wantAEC, wantNS, wantAGC);
        try {
            duplex.initialize();
        } catch (Throwable t) {
            duplex.destroy();
            String msg = t.getMessage();
            sendControl(owner, controlJson("opened", id)
                    .put("error", "unavailable")
                    .put("detail", msg == null ? t.getClass().getSimpleName() : msg));
            return;
        }
        synchronized (LOCK) {
            if (activeSession != null) {
                duplex.destroy();
                sendControl(owner, controlJson("opened", id).put("error", "busy"));
                return;
            }
            activeSession = duplex;
        }
        sendControl(owner, controlJson("opened", id)
                .put("rate", duplex.sampleRate)
                .put("channels", duplex.channels)
                .put("frameSize", duplex.frameSize)
                .put("aec", duplex.aecActive)
                .put("ns", duplex.nsActive)
                .put("agc", duplex.agcActive)
                .put("latencyMs", duplex.latencyMs));
    }

    private static void start(NsgoEngine owner, long id) {
        Duplex d;
        synchronized (LOCK) {
            d = activeSession;
        }
        if (d == null || d.owner != owner || d.id != id) {
            sendControl(owner, controlJson("started", id).put("error", "unavailable"));
            return;
        }
        try {
            d.start();
            sendControl(owner, controlJson("started", id));
        } catch (Throwable t) {
            d.pause();
            String msg = t.getMessage();
            sendControl(owner, controlJson("started", id)
                    .put("error", "unavailable")
                    .put("detail", msg == null ? t.getClass().getSimpleName() : msg));
        }
    }

    private static void pause(NsgoEngine owner, long id) {
        Duplex d;
        synchronized (LOCK) {
            d = activeSession;
        }
        if (d != null && d.owner == owner && d.id == id) {
            d.pause();
        }
    }

    private static void close(NsgoEngine owner, long id) {
        Duplex d = null;
        synchronized (LOCK) {
            if (activeSession != null && activeSession.owner == owner && activeSession.id == id) {
                d = activeSession;
                activeSession = null;
            }
        }
        if (d != null) {
            d.destroy();
        }
    }

    private static void setMuted(NsgoEngine owner, long id, boolean muted) {
        Duplex d;
        synchronized (LOCK) {
            d = activeSession;
        }
        if (d != null && d.owner == owner && d.id == id) {
            d.muted = muted;
        }
    }

    private static void setRoute(NsgoEngine owner, long id, long req, int route) {
        Duplex d;
        synchronized (LOCK) {
            d = activeSession;
        }
        if (d == null || d.owner != owner || d.id != id) {
            sendControl(owner, controlJson("route_reply", id).put("req", req).put("error", "unavailable"));
            return;
        }
        String err = d.applyRoute(route);
        Json reply = controlJson("route_reply", id).put("req", req);
        if (err != null && !err.isEmpty()) {
            reply.put("error", "unavailable").put("detail", err);
        }
        sendControl(owner, reply);
    }

    private static final class Duplex {
        final Context context;
        final NsgoEngine owner;
        final long id;
        final AudioDeviceInfo inputDevice;
        final AudioDeviceInfo outputDevice;
        final boolean wantAEC;
        final boolean wantNS;
        final boolean wantAGC;

        int sampleRate;
        int channels;
        int frameSize;
        int route;
        int latencyMs;
        boolean recordFloat;
        boolean aecActive;
        boolean nsActive;
        boolean agcActive;

        AudioRecord record;
        AudioTrack track;
        AcousticEchoCanceler aec;
        NoiseSuppressor ns;
        AutomaticGainControl agc;

        volatile boolean running;
        volatile boolean muted;
        volatile boolean destroyed;

        private final Object stateLock = new Object();
        private final ArrayDeque<byte[]> captureQueue = new ArrayDeque<>(MAX_CAPTURE_QUEUE);
        private final ArrayDeque<byte[]> renderQueue = new ArrayDeque<>(MAX_RENDER_QUEUE);
        private Thread captureThread;
        private Thread senderThread;
        private Thread renderThread;
        private boolean holdsCommMode;
        private boolean holdsForeground;
        private AudioFocusRequest focusRequest;
        private AudioDeviceCallback deviceCallback;
        private BroadcastReceiver noisyReceiver;
        private AudioManager.AudioRecordingCallback recordingCallback;

        Duplex(Context context, NsgoEngine owner, long id, int rate, int channels, int frameSize,
                AudioDeviceInfo inputDevice, AudioDeviceInfo outputDevice, int route,
                boolean wantAEC, boolean wantNS, boolean wantAGC) {
            this.context = context;
            this.owner = owner;
            this.id = id;
            this.sampleRate = rate;
            this.channels = channels == 2 ? 2 : 1;
            this.frameSize = Math.max(64, frameSize);
            this.inputDevice = inputDevice;
            this.outputDevice = outputDevice;
            this.route = route;
            this.wantAEC = wantAEC;
            this.wantNS = wantNS;
            this.wantAGC = wantAGC;
        }

        void initialize() {
            int inMask = channels == 2 ? AudioFormat.CHANNEL_IN_STEREO : AudioFormat.CHANNEL_IN_MONO;
            int outMask = channels == 2 ? AudioFormat.CHANNEL_OUT_STEREO : AudioFormat.CHANNEL_OUT_MONO;
            int[] candidateRates = sampleRate == 48000
                    ? new int[]{48000, 44100, 16000}
                    : new int[]{sampleRate, 48000, 44100, 16000};

            AudioRecord rec = null;
            boolean useFloat = true;
            int chosenRate = sampleRate;
            for (int r : candidateRates) {
                rec = tryBuildRecord(r, inMask, true);
                if (rec != null) {
                    chosenRate = r;
                    useFloat = true;
                    break;
                }
                rec = tryBuildRecord(r, inMask, false);
                if (rec != null) {
                    chosenRate = r;
                    useFloat = false;
                    break;
                }
            }
            if (rec == null) {
                throw new IllegalStateException("AudioRecord initialization failed");
            }
            int requestedRate = this.sampleRate;
            this.record = rec;
            this.recordFloat = useFloat;
            this.sampleRate = chosenRate;
            this.frameSize = Math.max(64, Math.round(chosenRate * (frameSize / (float) Math.max(1, requestedRate))));

            if (inputDevice != null) {
                record.setPreferredDevice(inputDevice);
            }

            // Attach OS 3A AudioEffects to the AudioRecord session ID and report actual enabled status.
            int sessionId = record.getAudioSessionId();
            if (wantAEC && AcousticEchoCanceler.isAvailable()) {
                try {
                    aec = AcousticEchoCanceler.create(sessionId);
                    if (aec != null) {
                        aec.setEnabled(true);
                        aecActive = aec.getEnabled();
                    }
                } catch (Throwable ignored) {
                    aecActive = false;
                }
            }
            if (wantNS && NoiseSuppressor.isAvailable()) {
                try {
                    ns = NoiseSuppressor.create(sessionId);
                    if (ns != null) {
                        ns.setEnabled(true);
                        nsActive = ns.getEnabled();
                    }
                } catch (Throwable ignored) {
                    nsActive = false;
                }
            }
            if (wantAGC && AutomaticGainControl.isAvailable()) {
                try {
                    agc = AutomaticGainControl.create(sessionId);
                    if (agc != null) {
                        agc.setEnabled(true);
                        agcActive = agc.getEnabled();
                    }
                } catch (Throwable ignored) {
                    agcActive = false;
                }
            }

            // Build paired low-latency VOICE_COMMUNICATION Float32 AudioTrack.
            int bytesPerFrame = channels * 4;
            int minOut = AudioTrack.getMinBufferSize(chosenRate, outMask, AudioFormat.ENCODING_PCM_FLOAT);
            if (minOut <= 0) {
                minOut = frameSize * bytesPerFrame * 2;
            }
            int outBuf = Math.max(minOut, frameSize * bytesPerFrame * 2);
            AudioAttributes attrs = new AudioAttributes.Builder()
                    .setUsage(AudioAttributes.USAGE_VOICE_COMMUNICATION)
                    .setContentType(AudioAttributes.CONTENT_TYPE_SPEECH)
                    .build();
            AudioFormat outFmt = new AudioFormat.Builder()
                    .setSampleRate(chosenRate)
                    .setChannelMask(outMask)
                    .setEncoding(AudioFormat.ENCODING_PCM_FLOAT)
                    .build();
            AudioTrack t = tryBuildTrack(attrs, outFmt, outBuf, true);
            if (t == null) {
                t = tryBuildTrack(attrs, outFmt, outBuf, false);
            }
            if (t == null) {
                throw new IllegalStateException("AudioTrack initialization failed");
            }
            this.track = t;
            if (outputDevice != null) {
                track.setPreferredDevice(outputDevice);
            }
            this.latencyMs = Math.max(20, (int) ((outBuf / (float) bytesPerFrame) * 1000f / chosenRate));
        }

        private AudioRecord tryBuildRecord(int rate, int inMask, boolean useFloat) {
            int enc = useFloat ? AudioFormat.ENCODING_PCM_FLOAT : AudioFormat.ENCODING_PCM_16BIT;
            int minBuf = AudioRecord.getMinBufferSize(rate, inMask, enc);
            if (minBuf <= 0) return null;
            int sampleBytes = useFloat ? 4 : 2;
            int bufSize = Math.max(minBuf, frameSize * channels * sampleBytes * 3);
            try {
                AudioRecord rec = new AudioRecord.Builder()
                        .setAudioSource(MediaRecorder.AudioSource.VOICE_COMMUNICATION)
                        .setAudioFormat(new AudioFormat.Builder()
                                .setSampleRate(rate)
                                .setChannelMask(inMask)
                                .setEncoding(enc)
                                .build())
                        .setBufferSizeInBytes(bufSize)
                        .build();
                if (rec.getState() == AudioRecord.STATE_INITIALIZED) {
                    return rec;
                }
                rec.release();
            } catch (Throwable ignored) {
            }
            return null;
        }

        private AudioTrack tryBuildTrack(AudioAttributes attrs, AudioFormat fmt, int bufBytes, boolean lowLatency) {
            try {
                AudioTrack.Builder b = new AudioTrack.Builder()
                        .setAudioAttributes(attrs)
                        .setAudioFormat(fmt)
                        .setBufferSizeInBytes(bufBytes)
                        .setTransferMode(AudioTrack.MODE_STREAM);
                if (lowLatency) {
                    b.setPerformanceMode(AudioTrack.PERFORMANCE_MODE_LOW_LATENCY);
                }
                AudioTrack t = b.build();
                if (t.getState() == AudioTrack.STATE_INITIALIZED) {
                    return t;
                }
                t.release();
            } catch (Throwable ignored) {
            }
            return null;
        }

        void start() {
            synchronized (stateLock) {
                if (destroyed || running) return;
                if (RecordingService.declared(context)) {
                    RecordingService.acquireVoiceForeground(context);
                    holdsForeground = true;
                }
                Audio.acquireCommunicationMode(context);
                holdsCommMode = true;
                CallRoute.setCall(context, this, route);
                requestFocus();
                registerObservers();
                running = true;
                record.startRecording();
                track.play();

                captureThread = new Thread(this::captureLoop, "nsgo-voice-cap");
                senderThread = new Thread(this::senderLoop, "nsgo-voice-tx");
                renderThread = new Thread(this::renderLoop, "nsgo-voice-ren");
                captureThread.setDaemon(true);
                senderThread.setDaemon(true);
                renderThread.setDaemon(true);
                captureThread.start();
                senderThread.start();
                renderThread.start();
            }
        }

        void pause() {
            Thread cap, tx, ren;
            synchronized (stateLock) {
                boolean wasRunning = running;
                running = false;
                cap = captureThread;
                tx = senderThread;
                ren = renderThread;
                captureThread = null;
                senderThread = null;
                renderThread = null;
                if (wasRunning) {
                    try {
                        if (record != null) record.stop();
                    } catch (RuntimeException ignored) {
                    }
                    try {
                        if (track != null) {
                            track.pause();
                            track.flush();
                        }
                    } catch (RuntimeException ignored) {
                    }
                }
                synchronized (captureQueue) {
                    captureQueue.clear();
                    captureQueue.notifyAll();
                }
                synchronized (renderQueue) {
                    renderQueue.clear();
                    renderQueue.notifyAll();
                }
                unregisterObservers();
                abandonFocus();
                CallRoute.endCall(context, this);
                if (holdsCommMode) {
                    Audio.releaseCommunicationMode(context);
                    holdsCommMode = false;
                }
                if (holdsForeground) {
                    RecordingService.releaseVoiceForeground();
                    holdsForeground = false;
                }
            }
            joinQuietly(cap);
            joinQuietly(tx);
            joinQuietly(ren);
        }

        void destroy() {
            destroyed = true;
            pause();
            synchronized (stateLock) {
                if (aec != null) {
                    try { aec.release(); } catch (RuntimeException ignored) {}
                    aec = null;
                }
                if (ns != null) {
                    try { ns.release(); } catch (RuntimeException ignored) {}
                    ns = null;
                }
                if (agc != null) {
                    try { agc.release(); } catch (RuntimeException ignored) {}
                    agc = null;
                }
                if (record != null) {
                    try { record.release(); } catch (RuntimeException ignored) {}
                    record = null;
                }
                if (track != null) {
                    try { track.release(); } catch (RuntimeException ignored) {}
                    track = null;
                }
            }
        }

        void offerRender(int frames, byte[] pcmBytes) {
            if (!running || pcmBytes == null || pcmBytes.length == 0) return;
            synchronized (renderQueue) {
                while (renderQueue.size() >= MAX_RENDER_QUEUE) {
                    renderQueue.pollFirst();
                }
                renderQueue.addLast(pcmBytes);
                renderQueue.notifyAll();
            }
        }

        private void captureLoop() {
            try {
                Process.setThreadPriority(Process.THREAD_PRIORITY_URGENT_AUDIO);
            } catch (Throwable ignored) {
            }
            int sampleCount = frameSize * channels;
            float[] fbuf = new float[sampleCount];
            short[] sbuf = recordFloat ? null : new short[sampleCount];
            while (running) {
                int read;
                if (recordFloat) {
                    read = record.read(fbuf, 0, sampleCount, AudioRecord.READ_BLOCKING);
                } else {
                    read = record.read(sbuf, 0, sampleCount, AudioRecord.READ_BLOCKING);
                    if (read > 0) {
                        for (int i = 0; i < read; i++) {
                            fbuf[i] = sbuf[i] / 32768f;
                        }
                    }
                }
                if (read <= 0) {
                    if (read < 0 && running) {
                        interrupt("interrupted", "AudioRecord read error " + read);
                    }
                    break;
                }
                int frames = read / channels;
                if (frames <= 0) continue;
                int actualSamples = frames * channels;
                byte[] frame = new byte[13 + actualSamples * 4];
                frame[0] = TAG_CAPTURE;
                writeLongBE(frame, 1, id);
                writeIntBE(frame, 9, frames);
                ByteBuffer bb = ByteBuffer.wrap(frame, 13, actualSamples * 4).order(ByteOrder.LITTLE_ENDIAN);
                boolean m = muted;
                for (int i = 0; i < actualSamples; i++) {
                    bb.putFloat(m ? 0f : fbuf[i]);
                }
                synchronized (captureQueue) {
                    while (captureQueue.size() >= MAX_CAPTURE_QUEUE) {
                        captureQueue.pollFirst();
                    }
                    captureQueue.addLast(frame);
                    captureQueue.notifyAll();
                }
            }
        }

        private void senderLoop() {
            while (true) {
                byte[] frame;
                synchronized (captureQueue) {
                    while (captureQueue.isEmpty() && running) {
                        try {
                            captureQueue.wait(100);
                        } catch (InterruptedException e) {
                            return;
                        }
                    }
                    if (!running) return;
                    frame = captureQueue.pollFirst();
                }
                if (frame != null) {
                    owner.write(Protocol.VOICE_REPORT, frame);
                }
            }
        }

        private void renderLoop() {
            try {
                Process.setThreadPriority(Process.THREAD_PRIORITY_URGENT_AUDIO);
            } catch (Throwable ignored) {
            }
            int sampleCount = frameSize * channels;
            float[] silence = new float[sampleCount];
            float[] scratch = new float[sampleCount];
            while (running) {
                byte[] chunk;
                synchronized (renderQueue) {
                    if (renderQueue.isEmpty() && running) {
                        try {
                            renderQueue.wait(15);
                        } catch (InterruptedException e) {
                            return;
                        }
                    }
                    if (!running) return;
                    chunk = renderQueue.pollFirst();
                }
                int written;
                if (chunk == null) {
                    written = track.write(silence, 0, silence.length, AudioTrack.WRITE_BLOCKING);
                } else {
                    int n = chunk.length / 4;
                    if (scratch.length < n) scratch = new float[n];
                    ByteBuffer.wrap(chunk).order(ByteOrder.LITTLE_ENDIAN).asFloatBuffer().get(scratch, 0, n);
                    written = track.write(scratch, 0, n, AudioTrack.WRITE_BLOCKING);
                }
                if (written < 0 && running) {
                    interrupt("interrupted", "AudioTrack write error " + written);
                    return;
                }
            }
        }

        private void interrupt(String code, String detail) {
            if (!running) return;
            new Thread(() -> {
                pause();
                sendControl(owner, controlJson("interrupted", id).put("error", code).put("detail", detail));
            }, "nsgo-voice-int").start();
        }

        private void requestFocus() {
            AudioManager am = context.getSystemService(AudioManager.class);
            if (am == null) return;
            AudioAttributes attrs = new AudioAttributes.Builder()
                    .setUsage(AudioAttributes.USAGE_VOICE_COMMUNICATION)
                    .setContentType(AudioAttributes.CONTENT_TYPE_SPEECH)
                    .build();
            focusRequest = new AudioFocusRequest.Builder(AudioManager.AUDIOFOCUS_GAIN_TRANSIENT)
                    .setAudioAttributes(attrs)
                    .setOnAudioFocusChangeListener(change -> {
                        if (change == AudioManager.AUDIOFOCUS_LOSS || change == AudioManager.AUDIOFOCUS_LOSS_TRANSIENT) {
                            interrupt("interrupted", "audio focus lost");
                        }
                    })
                    .build();
            am.requestAudioFocus(focusRequest);
        }

        private void abandonFocus() {
            if (focusRequest == null) return;
            AudioManager am = context.getSystemService(AudioManager.class);
            if (am != null) {
                try {
                    am.abandonAudioFocusRequest(focusRequest);
                } catch (RuntimeException ignored) {
                }
            }
            focusRequest = null;
        }

        private void registerObservers() {
            AudioManager am = context.getSystemService(AudioManager.class);
            if (am != null) {
                deviceCallback = new AudioDeviceCallback() {
                    @Override
                    public void onAudioDevicesAdded(AudioDeviceInfo[] added) {
                        sendControl(owner, controlJson("route_changed", id).put("change", Audio.ROUTE_NEW_DEVICE));
                    }

                    @Override
                    public void onAudioDevicesRemoved(AudioDeviceInfo[] removed) {
                        sendControl(owner, controlJson("route_changed", id).put("change", Audio.ROUTE_DEVICE_UNAVAILABLE));
                    }
                };
                am.registerAudioDeviceCallback(deviceCallback, new Handler(Looper.getMainLooper()));
            }
            noisyReceiver = new BroadcastReceiver() {
                @Override
                public void onReceive(Context c, Intent intent) {
                    sendControl(owner, controlJson("route_changed", id).put("change", Audio.ROUTE_DEVICE_UNAVAILABLE));
                }
            };
            try {
                IntentFilter noisyFilter = new IntentFilter(AudioManager.ACTION_AUDIO_BECOMING_NOISY);
                if (Build.VERSION.SDK_INT >= 33) {
                    context.registerReceiver(noisyReceiver, noisyFilter, Context.RECEIVER_NOT_EXPORTED);
                } else {
                    context.registerReceiver(noisyReceiver, noisyFilter);
                }
            } catch (RuntimeException ignored) {
                noisyReceiver = null;
            }
            if (Build.VERSION.SDK_INT >= 29 && record != null) {
                recordingCallback = new AudioManager.AudioRecordingCallback() {
                    @Override
                    public void onRecordingConfigChanged(List<AudioRecordingConfiguration> configs) {
                        if (configs == null || !running) return;
                        int sid = record != null ? record.getAudioSessionId() : -1;
                        for (AudioRecordingConfiguration c : configs) {
                            if (c != null && c.getClientAudioSessionId() == sid && c.isClientSilenced()) {
                                interrupt("interrupted", "microphone silenced by system");
                                return;
                            }
                        }
                    }
                };
                try {
                    record.registerAudioRecordingCallback(r -> r.run(), recordingCallback);
                } catch (RuntimeException ignored) {
                    recordingCallback = null;
                }
            }
        }

        private void unregisterObservers() {
            AudioManager am = context.getSystemService(AudioManager.class);
            if (am != null && deviceCallback != null) {
                try { am.unregisterAudioDeviceCallback(deviceCallback); } catch (RuntimeException ignored) {}
                deviceCallback = null;
            }
            if (noisyReceiver != null) {
                try { context.unregisterReceiver(noisyReceiver); } catch (RuntimeException ignored) {}
                noisyReceiver = null;
            }
            if (Build.VERSION.SDK_INT >= 29 && record != null && recordingCallback != null) {
                try { record.unregisterAudioRecordingCallback(recordingCallback); } catch (RuntimeException ignored) {}
                recordingCallback = null;
            }
        }

        /** Before the call starts, and while it is paused, the route only waits for start. */
        String applyRoute(int newRoute) {
            synchronized (stateLock) {
                route = newRoute;
                return running ? CallRoute.setCall(context, this, newRoute) : "";
            }
        }

        private static void joinQuietly(Thread t) {
            if (t == null || t == Thread.currentThread()) return;
            try {
                t.join(1000);
            } catch (InterruptedException ignored) {
                Thread.currentThread().interrupt();
            }
        }
    }

    private static final class Json {
        final JSONObject o = new JSONObject();

        Json put(String k, Object v) {
            try {
                o.put(k, v);
            } catch (JSONException impossible) {
                throw new AssertionError(impossible);
            }
            return this;
        }
    }

    private static Json controlJson(String type, long id) {
        return new Json().put("type", type).put("id", id);
    }

    private static void sendControl(NsgoEngine owner, Json body) {
        if (owner == null) return;
        byte[] json = body.o.toString().getBytes(StandardCharsets.UTF_8);
        byte[] framed = new byte[1 + json.length];
        framed[0] = TAG_CONTROL;
        System.arraycopy(json, 0, framed, 1, json.length);
        owner.write(Protocol.VOICE_REPORT, framed);
    }

    private static long readLongBE(byte[] b, int off) {
        return ((long) (b[off] & 0xff) << 56)
                | ((long) (b[off + 1] & 0xff) << 48)
                | ((long) (b[off + 2] & 0xff) << 40)
                | ((long) (b[off + 3] & 0xff) << 32)
                | ((long) (b[off + 4] & 0xff) << 24)
                | ((long) (b[off + 5] & 0xff) << 16)
                | ((long) (b[off + 6] & 0xff) << 8)
                | (long) (b[off + 7] & 0xff);
    }

    private static int readIntBE(byte[] b, int off) {
        return ((b[off] & 0xff) << 24)
                | ((b[off + 1] & 0xff) << 16)
                | ((b[off + 2] & 0xff) << 8)
                | (b[off + 3] & 0xff);
    }

    private static void writeLongBE(byte[] b, int off, long v) {
        b[off] = (byte) (v >>> 56);
        b[off + 1] = (byte) (v >>> 48);
        b[off + 2] = (byte) (v >>> 40);
        b[off + 3] = (byte) (v >>> 32);
        b[off + 4] = (byte) (v >>> 24);
        b[off + 5] = (byte) (v >>> 16);
        b[off + 6] = (byte) (v >>> 8);
        b[off + 7] = (byte) v;
    }

    private static void writeIntBE(byte[] b, int off, int v) {
        b[off] = (byte) (v >>> 24);
        b[off + 1] = (byte) (v >>> 16);
        b[off + 2] = (byte) (v >>> 8);
        b[off + 3] = (byte) v;
    }
}
