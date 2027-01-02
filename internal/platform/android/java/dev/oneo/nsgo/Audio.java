package dev.oneo.nsgo;

import android.content.BroadcastReceiver;
import android.content.Context;
import android.content.Intent;
import android.content.IntentFilter;
import android.media.AudioAttributes;
import android.media.AudioDeviceCallback;
import android.media.AudioDeviceInfo;
import android.media.AudioFormat;
import android.media.AudioManager;
import android.media.AudioPlaybackConfiguration;
import android.media.AudioTrack;
import android.media.MediaCodec;
import android.media.MediaExtractor;
import android.media.MediaFormat;
import android.media.SoundPool;
import android.os.Build;
import android.os.Handler;
import android.os.HandlerThread;
import android.os.Looper;
import android.os.SystemClock;
import android.util.SparseArray;

import java.io.ByteArrayOutputStream;
import java.io.DataInputStream;
import java.io.DataOutputStream;
import java.io.File;
import java.io.IOException;
import java.io.InterruptedIOException;
import java.nio.ByteBuffer;
import java.util.ArrayList;
import java.util.Arrays;
import java.util.HashSet;
import java.util.List;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import java.util.concurrent.Future;
import java.util.concurrent.atomic.AtomicInteger;
import java.util.function.Consumer;

/** One engine's SoundPool, the static AudioTracks of the voices it cannot play, and players. Sound commands use the UI thread and players own a media looper. */
final class Audio {
    // The driver's AudioCommand.
    private static final int LOAD = 0, PLAY = 1, STOP = 2, UNLOAD = 3, OPEN = 4,
            PRELOAD = 5, RESUME = 6, PAUSE = 7, SEEK = 8, SET = 9, CLOSE = 10,
            PLAYBACK_SET = 12, PLAYBACK_STOP = 13, PLAYBACK_PAUSE = 14, PLAYBACK_RESUME = 15,
            SET_MONO = 16, SET_OUTPUT_DEVICE = 18, SET_ROUTE = 19;
    // The driver's AudioPhase.
    static final int LOADED = 0, OPENED = 1, PLAYING = 2, PAUSED = 3, PROGRESS = 4,
            BUFFER = 5, ENDED = 6, FAILURE = 7, PLAYBACK_ENDED = 9,
            INTERRUPTED = 10, ROUTE_CHANGED = 11, OTHER_AUDIO = 12, OUTPUT_DEVICES = 14;
    // The driver's AudioOutputRoute.
    static final int ROUTE_DEFAULT = 0, ROUTE_SPEAKER = 1, ROUTE_EARPIECE = 2, ROUTE_BLUETOOTH = 3;
    private static final Object commLock = new Object();
    private static int commHolders;
    // The driver's AudioPauseReason, AudioInterruptionKind and AudioRouteChange.
    static final int PAUSE_APP = 1, PAUSE_SYSTEM = 2;
    static final int INTERRUPTION_BEGAN = 1, INTERRUPTION_ENDED = 2;
    static final int ROUTE_DEVICE_UNAVAILABLE = 1, ROUTE_NEW_DEVICE = 2;
    private static final long NOISY_DEDUP_NANOS = 500_000_000L;
    private static final int MAX_VOICES = 32;
    /** SoundPool truncates decoded 16-bit PCM after 1 MiB. */
    private static final long MAX_SAMPLE_BYTES = 1L << 20;

    private static final class Sound {
        final int owner, id;
        final long limit, maxDuration;
        Future<?> inspecting, decoding;
        int sample;
        long duration, bytes;
        boolean loaded;
        /** The staged source, kept until the sound decodes it for a voice SoundPool cannot play. */
        File file;
        /** The sound decoded for those voices, once one needs it. */
        Pcm pcm;
        /** Decoding failed, so such voices end without playing. */
        boolean undecodable;

        Sound(int owner, int id, long limit, long maxDuration) {
            this.owner = owner;
            this.id = id;
            this.limit = limit;
            this.maxDuration = maxDuration;
        }
    }

    /** 16-bit PCM of at most two interleaved channels, decoded by the runtime for static AudioTracks. */
    private static final class Pcm {
        final short[] samples;
        final int rate, channels, frames;

        Pcm(short[] samples, int rate, int channels) {
            this.samples = samples;
            this.rate = rate;
            this.channels = channels;
            this.frames = samples.length / channels;
        }
    }

    private static final class Voice {
        final Sound sound;
        final int stream, playback;
        float volume, left, right;
        /** A looping voice repeats until stopped: it has no remaining time and no completion. */
        final boolean loop;
        /** Where it starts and the region it loops, in nanoseconds: AudioPlay's Position, LoopStart and LoopEnd. */
        final long offset, loopStart, loopEnd;
        /** A voice SoundPool cannot play has stream 0 and a static AudioTrack, and is pending until its sound decodes. */
        AudioTrack track;
        boolean pending;
        boolean paused;
        long changed;
        double remaining;
        float rate;
        Runnable completion;

        Voice(Sound sound, int playback, int stream, float volume, float left, float right, float rate, boolean loop,
                long offset, long loopStart, long loopEnd, long now) {
            this.sound = sound;
            this.loop = loop;
            this.playback = playback;
            this.stream = stream;
            this.volume = volume;
            this.left = left;
            this.right = right;
            this.rate = rate;
            this.offset = offset;
            this.loopStart = loopStart;
            this.loopEnd = loopEnd;
            this.changed = now;
            this.remaining = sound.duration * 1000.0;
        }

        void advance(long now) {
            if (!loop && !paused && !pending) remaining = Math.max(0, remaining - Math.max(0, now - changed) * (double) rate);
            changed = now;
        }
    }

    private final Context context;
    private final Downloads.Writer out;
    private final Handler ui = new Handler(Looper.getMainLooper());
    private final SparseArray<Sound> sounds = new SparseArray<>();
    private final SparseArray<Sound> loading = new SparseArray<>();
    private final ArrayList<Voice> voices = new ArrayList<>();
    private final SparseArray<AudioPlayer> players = new SparseArray<>(); // media looper only
    private SoundPool pool;
    private ExecutorService inspectors;
    private HandlerThread playerThread;
    private Handler media;
    private boolean mono;
    private final AtomicInteger playingPlayers = new AtomicInteger();
    private volatile boolean observing;
    private volatile int observerOwner = 0;
    private BroadcastReceiver noisyReceiver;
    private AudioDeviceCallback deviceCallback;
    private AudioManager.AudioPlaybackCallback playbackCallback;
    private final HashSet<Integer> outputDeviceIds = new HashSet<>();
    private long lastUnavailableNanos;
    private boolean lastOtherAudio;
    private int activeRoute = ROUTE_DEFAULT;
    private boolean routeHoldsCommMode;
    private volatile AudioDeviceInfo preferredOutputDevice;

    Audio(Context context, Downloads.Writer out) {
        this.context = context.getApplicationContext();
        this.out = out;
    }

    static boolean otherAudioPlaying(Context context) {
        AudioManager am = context.getSystemService(AudioManager.class);
        return am != null && am.isMusicActive();
    }

    static void acquireCommunicationMode(Context context) {
        synchronized (commLock) {
            if (commHolders++ == 0 && context != null) {
                AudioManager am = context.getSystemService(AudioManager.class);
                if (am != null) {
                    try {
                        am.setMode(AudioManager.MODE_IN_COMMUNICATION);
                    } catch (RuntimeException ignored) {
                    }
                }
            }
        }
    }

    static void releaseCommunicationMode(Context context) {
        synchronized (commLock) {
            if (commHolders <= 0) return;
            if (--commHolders == 0 && context != null) {
                AudioManager am = context.getSystemService(AudioManager.class);
                if (am != null) {
                    try {
                        am.setMode(AudioManager.MODE_NORMAL);
                    } catch (RuntimeException ignored) {
                    }
                }
            }
        }
    }

    static AudioDeviceInfo findOutputDevice(Context context, String id) {
        if (context == null || id == null || id.isEmpty()) return null;
        int want;
        try {
            want = Integer.parseInt(id);
        } catch (NumberFormatException e) {
            return null;
        }
        AudioManager am = context.getSystemService(AudioManager.class);
        if (am == null) return null;
        for (AudioDeviceInfo dev : am.getDevices(AudioManager.GET_DEVICES_OUTPUTS)) {
            if (dev != null && dev.isSink() && dev.getId() == want) return dev;
        }
        return null;
    }

    private static int outputPriority(int type) {
        switch (type) {
            case AudioDeviceInfo.TYPE_WIRED_HEADSET:
            case AudioDeviceInfo.TYPE_WIRED_HEADPHONES:
            case AudioDeviceInfo.TYPE_USB_HEADSET:
                return 4;
            case AudioDeviceInfo.TYPE_BLUETOOTH_A2DP:
            case AudioDeviceInfo.TYPE_BLUETOOTH_SCO:
            case AudioDeviceInfo.TYPE_BLE_HEADSET:
                return 3;
            case AudioDeviceInfo.TYPE_USB_DEVICE:
                return 2;
            case AudioDeviceInfo.TYPE_BUILTIN_SPEAKER:
                return 1;
            default:
                return 0;
        }
    }

    private static String outputDeviceName(AudioDeviceInfo dev) {
        CharSequence p = dev.getProductName();
        String name = p == null ? "" : p.toString().replace('\t', ' ').replace('\n', ' ').trim();
        if (!name.isEmpty()) return name;
        switch (dev.getType()) {
            case AudioDeviceInfo.TYPE_BUILTIN_SPEAKER:
                return "Speaker";
            case AudioDeviceInfo.TYPE_BUILTIN_EARPIECE:
                return "Earpiece";
            case AudioDeviceInfo.TYPE_WIRED_HEADSET:
            case AudioDeviceInfo.TYPE_WIRED_HEADPHONES:
                return "Wired Headphones";
            case AudioDeviceInfo.TYPE_BLUETOOTH_SCO:
            case AudioDeviceInfo.TYPE_BLUETOOTH_A2DP:
            case AudioDeviceInfo.TYPE_BLE_HEADSET:
                return "Bluetooth Audio";
            case AudioDeviceInfo.TYPE_USB_HEADSET:
            case AudioDeviceInfo.TYPE_USB_DEVICE:
                return "USB Audio";
            default:
                return "Output " + dev.getId();
        }
    }

    private void reportOutputDevices() {
        AudioManager am = context.getSystemService(AudioManager.class);
        if (am == null) return;
        ArrayList<AudioDeviceInfo> sinks = new ArrayList<>();
        for (AudioDeviceInfo dev : am.getDevices(AudioManager.GET_DEVICES_OUTPUTS)) {
            if (dev == null || !dev.isSink()) continue;
            int type = dev.getType();
            if (type == AudioDeviceInfo.TYPE_TELEPHONY
                    || type == AudioDeviceInfo.TYPE_BUS
                    || type == AudioDeviceInfo.TYPE_REMOTE_SUBMIX) {
                continue;
            }
            sinks.add(dev);
        }
        int defIdx = -1, bestPrio = -1;
        for (int i = 0; i < sinks.size(); i++) {
            int p = outputPriority(sinks.get(i).getType());
            if (p > bestPrio) {
                bestPrio = p;
                defIdx = i;
            }
        }
        StringBuilder sb = new StringBuilder();
        for (int i = 0; i < sinks.size(); i++) {
            AudioDeviceInfo dev = sinks.get(i);
            if (sb.length() > 0) sb.append('\n');
            sb.append(dev.getId()).append('\t').append(outputDeviceName(dev)).append('\t').append(i == defIdx ? '1' : '0');
        }
        report(observerOwner, 0, OUTPUT_DEVICES, 0, 0, 0, 0, 0, false, "", sb.toString(), 0, 0);
    }

    private void setRoute(int route) {
        activeRoute = route;
        boolean hold = route != ROUTE_DEFAULT;
        if (hold && !routeHoldsCommMode) acquireCommunicationMode(context);
        CallRoute.setApp(context, route);
        if (!hold && routeHoldsCommMode) releaseCommunicationMode(context);
        routeHoldsCommMode = hold;
    }

    void observe(int owner) {
        observerOwner = owner;
        if (observing) {
            refreshOtherAudio();
            return;
        }
        observing = true;
        AudioManager am = context.getSystemService(AudioManager.class);
        noisyReceiver = new BroadcastReceiver() {
            @Override
            public void onReceive(Context ignored, Intent intent) {
                if (AudioManager.ACTION_AUDIO_BECOMING_NOISY.equals(intent.getAction())) {
                    long now = SystemClock.elapsedRealtimeNanos();
                    if (now - lastUnavailableNanos > NOISY_DEDUP_NANOS) {
                        lastUnavailableNanos = now;
                        reportExtra(observerOwner, 0, ROUTE_CHANGED, ROUTE_DEVICE_UNAVAILABLE);
                    }
                }
            }
        };
        IntentFilter noisyFilter = new IntentFilter(AudioManager.ACTION_AUDIO_BECOMING_NOISY);
        if (Build.VERSION.SDK_INT >= 33) {
            context.registerReceiver(noisyReceiver, noisyFilter, Context.RECEIVER_NOT_EXPORTED);
        } else {
            context.registerReceiver(noisyReceiver, noisyFilter);
        }
        if (am != null) {
            outputDeviceIds.clear();
            for (AudioDeviceInfo dev : am.getDevices(AudioManager.GET_DEVICES_OUTPUTS)) {
                if (dev.isSink()) outputDeviceIds.add(dev.getId());
            }
            deviceCallback = new AudioDeviceCallback() {
                @Override
                public void onAudioDevicesAdded(AudioDeviceInfo[] added) {
                    boolean addedSink = false;
                    for (AudioDeviceInfo dev : added) {
                        if (dev.isSink() && outputDeviceIds.add(dev.getId())) addedSink = true;
                    }
                    if (addedSink) {
                        reportExtra(observerOwner, 0, ROUTE_CHANGED, ROUTE_NEW_DEVICE);
                        reportOutputDevices();
                    }
                }

                @Override
                public void onAudioDevicesRemoved(AudioDeviceInfo[] removed) {
                    boolean removedSink = false;
                    for (AudioDeviceInfo dev : removed) {
                        if (dev.isSink() && outputDeviceIds.remove(dev.getId())) removedSink = true;
                    }
                    if (removedSink) {
                        lastUnavailableNanos = SystemClock.elapsedRealtimeNanos();
                        reportExtra(observerOwner, 0, ROUTE_CHANGED, ROUTE_DEVICE_UNAVAILABLE);
                        reportOutputDevices();
                    }
                }
            };
            am.registerAudioDeviceCallback(deviceCallback, ui);
            playbackCallback = new AudioManager.AudioPlaybackCallback() {
                @Override
                public void onPlaybackConfigChanged(List<AudioPlaybackConfiguration> configs) {
                    refreshOtherAudio();
                }
            };
            am.registerAudioPlaybackCallback(playbackCallback, ui);
        }
        lastOtherAudio = otherAudioPlaying(context);
        reportExtra(observerOwner, 0, OTHER_AUDIO, lastOtherAudio ? 1 : 0);
        reportOutputDevices();
    }

    void refreshOtherAudio() {
        if (!observing) return;
        boolean active = otherAudioPlaying(context);
        if (active && playingPlayers.get() > 0 && !lastOtherAudio) return;
        if (active != lastOtherAudio) {
            lastOtherAudio = active;
            reportExtra(observerOwner, 0, OTHER_AUDIO, active ? 1 : 0);
        }
    }

    void playerPlayingChanged(int delta) {
        int count = playingPlayers.addAndGet(delta);
        if (count == 0 && observing) ui.post(this::refreshOtherAudio);
    }

    void reportInterruption(int owner, int kind, boolean shouldResume) {
        int target = observing ? observerOwner : owner;
        reportExtra(target, 0, INTERRUPTED, kind | (shouldResume ? 0x80 : 0));
    }

    void command(int owner, boolean playbackAllowed, boolean regions, boolean micros, DataInputStream in) throws IOException {
        int id = in.readInt(), command = in.readUnsignedByte();
        int playback = in.readInt();
        switch (command) {
            case LOAD: {
                String source = source(in);
                Sound sound = new Sound(owner, id, in.readLong(), in.readLong());
                sounds.put(id, sound);
                if (source != null) load(sound, source);
                break;
            }
            case PLAY: {
                float volume = in.readFloat(), left = in.readFloat(), right = in.readFloat(), rate = in.readFloat();
                boolean loop = in.readBoolean();
                long offset = regions ? in.readLong() : 0, loopStart = regions ? in.readLong() : 0, loopEnd = regions ? in.readLong() : 0;
                play(sounds.get(id), playback, volume, left, right, rate, loop, offset, loopStart, loopEnd);
                break;
            }
            case PLAYBACK_SET:
                setPlayback(id, playback, in.readFloat(), in.readFloat(), in.readFloat(), in.readFloat());
                break;
            case PLAYBACK_STOP:
                stopPlayback(id, playback);
                break;
            case PLAYBACK_PAUSE:
                pausePlayback(id, playback);
                break;
            case PLAYBACK_RESUME:
                resumePlayback(id, playback);
                break;
            case SET_MONO:
                setMono(in.readBoolean());
                break;
            case SET_OUTPUT_DEVICE: {
                String deviceId = Protocol.readString(in);
                AudioDeviceInfo preferred = deviceId.isEmpty() ? null : findOutputDevice(context, deviceId);
                preferredOutputDevice = preferred;
                if (media != null) {
                    media.post(() -> {
                        for (int i = 0; i < players.size(); i++) {
                            players.valueAt(i).setPreferredDevice(preferred);
                        }
                    });
                }
                break;
            }
            case SET_ROUTE:
                setRoute(in.readUnsignedByte());
                break;
            case STOP:
                stop(sounds.get(id));
                break;
            case UNLOAD:
                unload(id);
                break;
            case OPEN: {
                String source = source(in);
                float volume = in.readFloat(), rate = in.readFloat();
                boolean loop = in.readBoolean();
                int session = in.readUnsignedByte();
                long interval = in.readLong();
                long position = time(in, micros), loopStart = time(in, micros), loopEnd = time(in, micros);
                if (media == null) {
                    playerThread = new HandlerThread("nsgo-audio-player");
                    playerThread.start();
                    media = new Handler(playerThread.getLooper());
                }
                Handler handler = media;
                AudioDeviceInfo preferred = preferredOutputDevice;
                boolean mixDown = mono;
                handler.post(() -> {
                    AudioPlayer p = new AudioPlayer(this, context, handler, owner, id,
                            source, volume, rate, loop, loopStart, loopEnd, session, interval, position, mixDown);
                    if (preferred != null) p.setPreferredDevice(preferred);
                    players.put(id, p);
                });
                break;
            }
            case PRELOAD:
                player(id, AudioPlayer::preload);
                break;
            case RESUME:
                player(id, p -> p.play(playbackAllowed));
                break;
            case PAUSE:
                player(id, p -> p.pause(PAUSE_APP));
                break;
            case SEEK: {
                long position = time(in, micros);
                player(id, p -> p.seek(position));
                break;
            }
            case SET: {
                float volume = in.readFloat(), rate = in.readFloat();
                boolean loop = in.readBoolean();
                player(id, p -> p.set(volume, rate, loop));
                break;
            }
            case CLOSE:
                player(id, p -> { players.remove(id); p.close(); });
                break;
            default:
                throw new IOException("unknown audio command " + command);
        }
    }

    /** Reads a player's position or loop point into microseconds, from milliseconds unless Go negotiated FEAT_AUDIO_MICROS. */
    private static long time(DataInputStream in, boolean micros) throws IOException {
        return in.readLong() * (micros ? 1 : 1000);
    }

    private static String source(DataInputStream in) throws IOException {
        return in.readBoolean() ? null : Protocol.readString(in);
    }

    private void player(int id, Consumer<AudioPlayer> command) {
        if (media != null) media.post(() -> {
            AudioPlayer p = players.get(id);
            if (p != null) command.accept(p);
        });
    }

    void file(int owner, int id, String path, String code, String message) {
        Sound sound = sounds.get(id);
        if (sound != null) {
            if (sound.owner != owner) return;
            if (code.isEmpty()) load(sound, path);
            else soundFailed(sound, code, message);
            return;
        }
        player(id, p -> {
            if (p.owner == owner) p.file(path, code, message);
        });
    }

    private void load(Sound sound, String source) {
        if (inspectors == null) inspectors = Executors.newFixedThreadPool(2, work ->
                new Thread(work, "nsgo-sound-load"));
        sound.inspecting = inspectors.submit(() -> inspect(sound, source));
    }

    private void inspect(Sound sound, String source) {
        File file;
        try {
            file = AudioSource.soundFile(context, source, sound.limit);
        } catch (AudioSource.Limit e) {
            reportSoundFailure(sound, "quota-exceeded", e.getMessage());
            return;
        } catch (IOException | RuntimeException e) {
            reportSoundFailure(sound, AudioSource.remote(source) ? "network" : "not-supported", e.toString());
            return;
        }
        MediaExtractor extractor = new MediaExtractor();
        boolean handedOff = false;
        try {
            extractor.setDataSource(file.getPath());
            for (int i = 0; i < extractor.getTrackCount(); i++) {
                MediaFormat format = extractor.getTrackFormat(i);
                String mime = format.getString(MediaFormat.KEY_MIME);
                if (mime == null || !mime.startsWith("audio/")) continue;
                if (!format.containsKey(MediaFormat.KEY_DURATION) || !format.containsKey(MediaFormat.KEY_SAMPLE_RATE)
                        || !format.containsKey(MediaFormat.KEY_CHANNEL_COUNT)) break;
                long duration = format.getLong(MediaFormat.KEY_DURATION);
                int rate = format.getInteger(MediaFormat.KEY_SAMPLE_RATE);
                int channels = format.getInteger(MediaFormat.KEY_CHANNEL_COUNT);
                if (duration < 0 || rate <= 0 || channels <= 0) break;
                if (duration > sound.maxDuration) {
                    reportSoundFailure(sound, "quota-exceeded", "the sound is longer than its limit of " + sound.maxDuration / 1000 + " ms");
                    return;
                }
                double bytes = Math.ceil(duration * (double) rate / 1000000) * channels * 2;
                if (bytes > MAX_SAMPLE_BYTES) {
                    reportSoundFailure(sound, "quota-exceeded", "decoded audio exceeds Android's 1 MiB SoundPool limit");
                    return;
                }
                handedOff = ui.post(() -> loadSample(sound, file, duration, (long) bytes));
                return;
            }
            reportSoundFailure(sound, "decode", "the source has no audio track with a duration");
        } catch (IOException | RuntimeException e) {
            reportSoundFailure(sound, "decode", e.toString());
        } finally {
            extractor.release();
            if (!handedOff) file.delete();
        }
    }

    private static AudioAttributes soundAttributes() {
        return new AudioAttributes.Builder().setUsage(AudioAttributes.USAGE_GAME)
                .setContentType(AudioAttributes.CONTENT_TYPE_SONIFICATION).build();
    }

    private void loadSample(Sound sound, File file, long duration, long bytes) {
        boolean kept = false;
        try {
            if (sounds.get(sound.id) != sound) return;
            sound.inspecting = null;
            if (pool == null) {
                pool = new SoundPool.Builder().setMaxStreams(MAX_VOICES).setAudioAttributes(soundAttributes()).build();
                pool.setOnLoadCompleteListener((current, sample, status) -> {
                    Sound ready = loading.get(sample);
                    loading.remove(sample);
                    if (current != pool || ready == null) return;
                    if (status != 0) {
                        soundFailed(ready, "decode", "SoundPool load failed (" + status + ")");
                        return;
                    }
                    ready.loaded = true;
                    report(ready.owner, ready.id, LOADED, ready.duration, 0, ready.bytes, 0, 0, false, "", "", 0);
                });
            }
            sound.sample = pool.load(file.getPath(), 1);
            if (sound.sample == 0) {
                soundFailed(sound, "decode", "SoundPool could not load the source");
                return;
            }
            sound.duration = duration;
            sound.bytes = bytes;
            sound.file = file;
            kept = true;
            loading.put(sound.sample, sound);
        } catch (RuntimeException e) {
            soundFailed(sound, "failed", e.toString());
        } finally {
            if (!kept) file.delete();
        }
    }

    private void reportSoundFailure(Sound sound, String code, String message) {
        ui.post(() -> soundFailed(sound, code, message));
    }

    private void soundFailed(Sound sound, String code, String message) {
        if (sounds.get(sound.id) != sound) return;
        unload(sound.id);
        failure(sound.owner, sound.id, code, message);
    }

    private void play(Sound sound, int playback, float volume, float left, float right, float rate, boolean loop,
            long offset, long loopStart, long loopEnd) {
        if (sound == null || !sound.loaded) return;
        long now = SystemClock.elapsedRealtimeNanos();
        for (int i = voices.size() - 1; i >= 0; i--) {
            Voice voice = voices.get(i);
            voice.advance(now);
            if (!voice.paused && voice.remaining == 0) finishVoice(voice, false);
        }
        if (voices.size() == MAX_VOICES) {
            Voice victim = voices.get(0);
            for (Voice v : voices) {
                if (!v.paused) {
                    victim = v;
                    break;
                }
            }
            finishVoice(victim, true);
        }
        if (needsTrack(offset, loop, loopStart, loopEnd, sound.duration * 1000)) {
            Voice voice = new Voice(sound, playback, 0, volume, left, right, rate, loop, offset, loopStart, loopEnd, now);
            voice.completion = () -> finishVoice(voice, false);
            voice.pending = true;
            voices.add(voice);
            if (sound.pcm != null || sound.undecodable) startTrack(voice);
            else decode(sound);
            return;
        }
        // SoundPool's loop of -1 repeats the sample until the stream stops.
        float lv = mono ? volume : volume * left;
        float rv = mono ? volume : volume * right;
        int stream = pool.play(sound.sample, lv, rv, 1, loop ? -1 : 0, rate);
        if (stream != 0) {
            Voice voice = new Voice(sound, playback, stream, volume, left, right, rate, loop, offset, loopStart, loopEnd, now);
            voice.completion = () -> finishVoice(voice, false);
            voices.add(voice);
            scheduleVoice(voice);
        } else if (playback != 0) {
            report(sound.owner, sound.id, PLAYBACK_ENDED, 0, 0, 0, 0, 0, false, "", "", playback);
        }
    }

    /** Whether a playback needs a static AudioTrack, as SoundPool can neither start inside a sound nor loop part of it: one with an offset, or a loop whose region (driver.AudioLoopFrames) may not be the whole sound. Times are in nanoseconds. */
    static boolean needsTrack(long offset, boolean loop, long loopStart, long loopEnd, long duration) {
        return offset > 0 || loop && (loopStart > 0 || loopEnd > 0 && loopEnd < duration);
    }

    /** The frame d nanoseconds into audio of rate frames a second, rounded down, as driver's audioFrame. */
    static long frame(long d, int rate) {
        return d / 1_000_000_000L * rate + d % 1_000_000_000L * rate / 1_000_000_000L;
    }

    /** A looping playback's region in a buffer of total frames, {from, to}, as driver.AudioLoopFrames. */
    static int[] loopFrames(long start, long end, int total, int rate) {
        int from = 0;
        long f = frame(start, rate);
        if (start > 0 && f < total) from = (int) f;
        long t = frame(end, rate);
        if (end > 0 && t > from && t < total) return new int[] {from, (int) t};
        return new int[] {from, total};
    }

    /** The frame a playback offset nanoseconds into a buffer of total frames starts at, looping over from to to, as driver.AudioStartFrame; -1 for one that does not loop and starts at or past the end, which ends at once. */
    static int startFrame(long offset, boolean loop, int from, int to, int total, int rate) {
        if (offset <= 0) return 0;
        long f = frame(offset, rate);
        if (!loop) return f >= total ? -1 : (int) f;
        if (f < to) return (int) f;
        if (to <= from) return from;
        return from + (int) ((f - to) % (to - from));
    }

    /** Sets a static track's loop and head before it plays, reporting whether the track took both. */
    static boolean position(AudioTrack track, int from, int to, int frame, boolean loop) {
        if (loop && track.setLoopPoints(from, to, -1) != AudioTrack.SUCCESS) return false;
        return frame == 0 || track.setPlaybackHeadPosition(frame) == AudioTrack.SUCCESS;
    }

    /** Decodes the sound for its pending voices on a worker; they start, or end if it fails, on the UI thread. */
    private void decode(Sound sound) {
        if (sound.decoding != null) return;
        File file = sound.file;
        sound.decoding = inspectors.submit(() -> {
            Pcm pcm = null;
            try {
                if (file != null) pcm = decodePcm(file);
            } catch (IOException | RuntimeException ignored) {
            }
            Pcm decoded = pcm;
            ui.post(() -> decoded(sound, decoded));
        });
    }

    private void decoded(Sound sound, Pcm pcm) {
        if (sounds.get(sound.id) != sound) return;
        sound.decoding = null;
        sound.pcm = pcm;
        sound.undecodable = pcm == null;
        if (sound.file != null) {
            sound.file.delete();
            sound.file = null;
        }
        for (Voice voice : new ArrayList<>(voices)) {
            if (voice.sound == sound && voice.pending) startTrack(voice);
        }
    }

    /** Starts a pending voice on a static track over its sound's PCM, or ends it when it cannot play. */
    private void startTrack(Voice voice) {
        Pcm pcm = voice.sound.pcm;
        int frame = -1;
        int[] region = null;
        if (pcm != null) {
            region = voice.loop ? loopFrames(voice.loopStart, voice.loopEnd, pcm.frames, pcm.rate) : new int[] {0, pcm.frames};
            frame = startFrame(voice.offset, voice.loop, region[0], region[1], pcm.frames, pcm.rate);
        }
        AudioTrack track = frame < 0 ? null : newTrack(pcm);
        boolean placed = false;
        try {
            placed = track != null && position(track, region[0], region[1], frame, voice.loop);
        } catch (RuntimeException ignored) {
        }
        if (!placed) {
            if (track != null) track.release();
            finishVoice(voice, false);
            return;
        }
        voice.track = track;
        voice.pending = false;
        if (!voice.loop) voice.remaining = (pcm.frames - frame) * 1e9 / pcm.rate;
        applyVolume(voice);
        applyRate(voice);
        voice.changed = SystemClock.elapsedRealtimeNanos();
        if (!voice.paused) track.play();
        scheduleVoice(voice);
    }

    /** A static 16-bit track holding pcm, or null when the system refuses one, such as past its track limit. */
    private static AudioTrack newTrack(Pcm pcm) {
        AudioFormat format = new AudioFormat.Builder()
                .setEncoding(AudioFormat.ENCODING_PCM_16BIT)
                .setSampleRate(pcm.rate)
                .setChannelMask(pcm.channels == 1 ? AudioFormat.CHANNEL_OUT_MONO : AudioFormat.CHANNEL_OUT_STEREO)
                .build();
        AudioTrack track;
        try {
            track = new AudioTrack.Builder()
                    .setAudioAttributes(soundAttributes())
                    .setAudioFormat(format)
                    .setBufferSizeInBytes(pcm.samples.length * 2)
                    .setTransferMode(AudioTrack.MODE_STATIC)
                    .build();
        } catch (RuntimeException e) {
            return null;
        }
        try {
            // A static track initializes once its data is written.
            if (track.write(pcm.samples, 0, pcm.samples.length) == pcm.samples.length
                    && track.getState() == AudioTrack.STATE_INITIALIZED) return track;
        } catch (RuntimeException ignored) {
        }
        track.release();
        return null;
    }

    /** Decodes a sound's file into 16-bit PCM of at most two channels, as SoundPool decodes it, refusing more than twice SoundPool's limit, which the duration already passed. */
    private static Pcm decodePcm(File file) throws IOException {
        MediaExtractor extractor = new MediaExtractor();
        MediaCodec codec = null;
        try {
            extractor.setDataSource(file.getPath());
            MediaFormat format = null;
            for (int i = 0; i < extractor.getTrackCount() && format == null; i++) {
                MediaFormat candidate = extractor.getTrackFormat(i);
                String mime = candidate.getString(MediaFormat.KEY_MIME);
                if (mime != null && mime.startsWith("audio/")) {
                    extractor.selectTrack(i);
                    format = candidate;
                }
            }
            if (format == null) throw new IOException("the source has no audio track");
            codec = MediaCodec.createDecoderByType(format.getString(MediaFormat.KEY_MIME));
            codec.configure(format, null, null, 0);
            codec.start();
            int channels = format.getInteger(MediaFormat.KEY_CHANNEL_COUNT);
            int rate = format.getInteger(MediaFormat.KEY_SAMPLE_RATE);
            int encoding = AudioFormat.ENCODING_PCM_16BIT;
            MediaCodec.BufferInfo info = new MediaCodec.BufferInfo();
            float[] decoded = new float[0];
            short[] out = new short[8192];
            int n = 0;
            boolean inputDone = false;
            while (true) {
                if (Thread.interrupted()) throw new InterruptedIOException();
                if (!inputDone) {
                    int in = codec.dequeueInputBuffer(5000);
                    if (in >= 0) {
                        int size = extractor.readSampleData(codec.getInputBuffer(in), 0);
                        if (size < 0) {
                            codec.queueInputBuffer(in, 0, 0, 0, MediaCodec.BUFFER_FLAG_END_OF_STREAM);
                            inputDone = true;
                        } else {
                            codec.queueInputBuffer(in, 0, size, extractor.getSampleTime(), 0);
                            extractor.advance();
                        }
                    }
                }
                int index = codec.dequeueOutputBuffer(info, 5000);
                if (index == MediaCodec.INFO_OUTPUT_FORMAT_CHANGED) {
                    MediaFormat output = codec.getOutputFormat();
                    int newChannels = output.getInteger(MediaFormat.KEY_CHANNEL_COUNT);
                    int newRate = output.getInteger(MediaFormat.KEY_SAMPLE_RATE);
                    if (n > 0 && (newChannels != channels || newRate != rate)) {
                        throw new IOException("the decoded format changed");
                    }
                    channels = newChannels;
                    rate = newRate;
                    encoding = output.containsKey(MediaFormat.KEY_PCM_ENCODING)
                            ? output.getInteger(MediaFormat.KEY_PCM_ENCODING) : AudioFormat.ENCODING_PCM_16BIT;
                    continue;
                }
                if (index < 0) continue;
                if (channels <= 0 || rate <= 0) throw new IOException("the decoder gave no format");
                int outChannels = Math.min(channels, 2);
                ByteBuffer buffer = codec.getOutputBuffer(index);
                buffer.position(info.offset);
                buffer.limit(info.offset + info.size);
                if (decoded.length < info.size / 2) decoded = new float[info.size / 2];
                int frames = DecodedPlayer.samples(buffer, encoding, decoded) / channels;
                if (2L * (n + (long) frames * outChannels) > 2 * MAX_SAMPLE_BYTES) {
                    throw new IOException("decoded audio exceeds Android's sound limit");
                }
                if (out.length < n + frames * outChannels) {
                    out = Arrays.copyOf(out, Math.max(out.length * 2, n + frames * outChannels));
                }
                for (int f = 0; f < frames; f++) {
                    for (int c = 0; c < outChannels; c++) {
                        float s = decoded[f * channels + c] * 32768f;
                        out[n++] = (short) Math.max(-32768, Math.min(32767, Math.round(s)));
                    }
                }
                boolean end = (info.flags & MediaCodec.BUFFER_FLAG_END_OF_STREAM) != 0;
                codec.releaseOutputBuffer(index, false);
                if (end) {
                    if (n == 0) throw new IOException("the source decoded to no audio");
                    return new Pcm(Arrays.copyOf(out, n), rate, outChannels);
                }
            }
        } finally {
            if (codec != null) codec.release();
            extractor.release();
        }
    }

    @SuppressWarnings("deprecation")
    private void applyVolume(Voice voice) {
        float lv = mono ? voice.volume : voice.volume * voice.left;
        float rv = mono ? voice.volume : voice.volume * voice.right;
        if (voice.track != null) voice.track.setStereoVolume(lv, rv);
        else if (voice.stream != 0) pool.setVolume(voice.stream, lv, rv);
    }

    private void applyRate(Voice voice) {
        Pcm pcm = voice.sound.pcm;
        if (voice.track != null) voice.track.setPlaybackRate((int) Math.max(1, Math.round(pcm.rate * (double) voice.rate)));
        else if (voice.stream != 0) pool.setRate(voice.stream, voice.rate);
    }

    // SoundPool has no stream completion callback. Schedule one from the decoded duration, adjusting the remaining source time after rate changes. A static track's voice schedules its end the same way, from the frames after its start.
    private void scheduleVoice(Voice voice) {
        ui.removeCallbacks(voice.completion);
        if (voice.loop || voice.paused || voice.pending) return;
        long delay = (long) Math.ceil(voice.remaining / voice.rate / 1000000);
        ui.postDelayed(voice.completion, delay);
    }

    private void finishVoice(Voice voice, boolean stop) {
        if (!voices.remove(voice)) return;
        ui.removeCallbacks(voice.completion);
        if (voice.track != null) {
            voice.track.release();
            voice.track = null;
        } else if (stop && voice.stream != 0) {
            pool.stop(voice.stream);
        }
        if (voice.playback != 0) {
            report(voice.sound.owner, voice.sound.id, PLAYBACK_ENDED,
                    voice.sound.duration, 0, 0, 0, 0, false, "", "", voice.playback);
        }
    }

    private void setPlayback(int id, int playback, float volume, float left, float right, float rate) {
        for (Voice voice : voices) if (voice.sound.id == id && voice.playback == playback) {
            voice.advance(SystemClock.elapsedRealtimeNanos());
            if (!voice.loop && !voice.paused && voice.remaining == 0) {
                finishVoice(voice, false);
                return;
            }
            voice.volume = volume;
            voice.left = left;
            voice.right = right;
            voice.rate = rate;
            applyVolume(voice);
            applyRate(voice);
            scheduleVoice(voice);
            return;
        }
    }

    private void pausePlayback(int id, int playback) {
        for (Voice voice : voices) if (voice.sound.id == id && voice.playback == playback) {
            if (voice.paused) return;
            voice.advance(SystemClock.elapsedRealtimeNanos());
            if (!voice.loop && voice.remaining == 0) {
                finishVoice(voice, false);
                return;
            }
            voice.paused = true;
            ui.removeCallbacks(voice.completion);
            if (voice.track != null) voice.track.pause();
            else if (voice.stream != 0) pool.pause(voice.stream);
            return;
        }
    }

    private void resumePlayback(int id, int playback) {
        for (Voice voice : voices) if (voice.sound.id == id && voice.playback == playback) {
            if (!voice.paused) return;
            voice.paused = false;
            voice.changed = SystemClock.elapsedRealtimeNanos();
            if (voice.track != null) voice.track.play();
            else if (voice.stream != 0) pool.resume(voice.stream);
            scheduleVoice(voice);
            return;
        }
    }

    private void setMono(boolean on) {
        if (mono == on) return;
        mono = on;
        if (media != null) media.post(() -> {
            for (int i = 0; i < players.size(); i++) players.valueAt(i).setMono(on);
        });
        if (pool == null) return;
        for (Voice voice : voices) applyVolume(voice);
    }

    private void stopPlayback(int id, int playback) {
        for (Voice voice : voices) if (voice.sound.id == id && voice.playback == playback) {
            finishVoice(voice, true);
            return;
        }
    }

    private void stop(Sound sound) {
        if (sound == null) return;
        for (int i = voices.size() - 1; i >= 0; i--) {
            Voice voice = voices.get(i);
            if (voice.sound != sound) continue;
            finishVoice(voice, true);
        }
    }

    private void unload(int id) {
        Sound sound = sounds.get(id);
        if (sound == null) return;
        sounds.remove(id);
        if (sound.inspecting != null) sound.inspecting.cancel(true);
        if (sound.decoding != null) sound.decoding.cancel(true);
        if (sound.file != null) {
            sound.file.delete();
            sound.file = null;
        }
        stop(sound);
        if (sound.sample != 0) {
            loading.remove(sound.sample);
            pool.unload(sound.sample);
        }
    }

    void pauseSurface(int owner) {
        eachPlayer(owner, p -> p.pause(PAUSE_SYSTEM));
    }

    private void eachPlayer(int owner, Consumer<AudioPlayer> action) {
        if (media != null) media.post(() -> {
            for (int i = players.size() - 1; i >= 0; i--) {
                AudioPlayer p = players.valueAt(i);
                if (p.owner == owner) action.accept(p);
            }
        });
    }

    void closeSurface(int owner) {
        for (int i = sounds.size() - 1; i >= 0; i--) {
            Sound sound = sounds.valueAt(i);
            if (sound.owner == owner) unload(sound.id);
        }
        eachPlayer(owner, p -> { players.remove(p.id); p.close(); });
    }

    void close() {
        if (observing) {
            observing = false;
            if (noisyReceiver != null) {
                try { context.unregisterReceiver(noisyReceiver); } catch (IllegalArgumentException ignored) {}
                noisyReceiver = null;
            }
            AudioManager am = context.getSystemService(AudioManager.class);
            if (am != null) {
                if (deviceCallback != null) am.unregisterAudioDeviceCallback(deviceCallback);
                if (playbackCallback != null) am.unregisterAudioPlaybackCallback(playbackCallback);
            }
            deviceCallback = null;
            playbackCallback = null;
        }
        if (activeRoute != ROUTE_DEFAULT || routeHoldsCommMode) {
            setRoute(ROUTE_DEFAULT);
        }
        for (int i = sounds.size() - 1; i >= 0; i--) unload(sounds.keyAt(i));
        if (pool != null) { pool.release(); pool = null; }
        if (inspectors != null) inspectors.shutdownNow();
        if (media != null) {
            media.post(() -> {
                for (int i = 0; i < players.size(); i++) players.valueAt(i).close();
                players.clear();
            });
            playerThread.quitSafely();
            media = null;
        }
    }

    void failure(int owner, int id, String code, String message) {
        report(owner, id, FAILURE, 0, 0, 0, 0, 0, false, code, message, 0);
    }

    void report(int owner, int id, int phase, long duration, long position, long bytes,
            int seeks, int laps, boolean buffering, String code, String message) {
        report(owner, id, phase, duration, position, bytes, seeks, laps, buffering, code, message, 0, 0);
    }

    void report(int owner, int id, int phase, long duration, long position, long bytes,
            int seeks, int laps, boolean buffering, String code, String message, int playback) {
        report(owner, id, phase, duration, position, bytes, seeks, laps, buffering, code, message, playback, 0);
    }

    void reportExtra(int owner, int id, int phase, int extra) {
        report(owner, id, phase, 0, 0, 0, 0, 0, false, "", "", 0, extra);
    }

    void report(int owner, int id, int phase, long duration, long position, long bytes,
            int seeks, int laps, boolean buffering, String code, String message, int playback, int extra) {
        ByteArrayOutputStream data = new ByteArrayOutputStream(64);
        DataOutputStream d = new DataOutputStream(data);
        try {
            d.writeInt(owner);
            d.writeInt(id);
            d.writeInt(playback);
            d.writeByte(phase);
            d.writeLong(duration);
            d.writeLong(position);
            d.writeLong(bytes);
            d.writeInt(seeks);
            d.writeInt(laps);
            d.writeBoolean(buffering);
            Protocol.writeString(d, code);
            Protocol.writeString(d, message);
            if (extra != 0 || phase == OTHER_AUDIO) d.writeByte(extra);
        } catch (IOException impossible) {
            throw new AssertionError(impossible);
        }
        out.write(Protocol.AUDIO_REPORT, data.toByteArray());
    }
}
