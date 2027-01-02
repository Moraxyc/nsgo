package dev.oneo.nsgo;

import android.annotation.SuppressLint;
import android.content.BroadcastReceiver;
import android.content.Context;
import android.graphics.Matrix;
import android.graphics.SurfaceTexture;
import android.content.Intent;
import android.content.IntentFilter;
import android.os.Build;
import android.os.Handler;
import android.os.HandlerThread;
import android.media.AudioAttributes;
import android.media.AudioFocusRequest;
import android.media.AudioManager;
import android.view.MotionEvent;
import android.view.Surface;
import android.view.TextureView;
import android.widget.MediaController;
import java.io.DataInputStream;
import java.io.IOException;
import java.util.Collections;
import java.util.HashMap;
import java.util.Map;
import java.util.Objects;

/**
 * A video node's player, as NSH's VideoBox: a MediaPlayer (VideoPlayer)
 * drawing into a TextureView, which unlike a SurfaceView transforms, clips
 * and animates like any view, filling the node's view. Controls attaches the
 * platform's MediaController.
 */
@SuppressLint("ViewConstructor")
final class VideoNode extends TextureView implements TextureView.SurfaceTextureListener,
        MediaController.MediaPlayerControl, VideoPlayer.Listener {
    /** Receives a video's events, times in milliseconds and sizes in pixels. UI thread. */
    interface Reporter {
        boolean wants(int kind);

        void report(int kind, String text, long time, long duration, int width, int height, int index,
                boolean buffering);

        default void pictureInPictureChanged(VideoNode video) {}
        default void pictureInPictureState(String json) {}
    }

    /** The longest a position is left unread while the video plays: the controls and a checkpoint show it between progress reports. */
    private static final long SAMPLE_MILLIS = 250;

    private final Context context;
    private final Handler ui;
    private final Reporter reporter;
    private VideoPlayer player;
    /** Runs the players one after another, so each lets go of the surface before the next takes it; from the first source until destroy. */
    private HandlerThread playerThread;
    private Handler playerHandler;
    private Surface surface;
    private String source;
    private Map<String, String> headers = Collections.emptyMap();
    private boolean prepared, failed;
    private boolean firstFrameReady, firstFrame;
    /** The timestamp of the texture's picture before the source drew any: 0, or the last source's. */
    private long staleFrame;
    private final Runnable checkFrame = this::checkFrame;
    /** A non-repeating end stays stopped until an explicit replay, seek or source change. */
    private boolean completed;
    /** A seek that moved a completed player back has not landed yet: it plays, if paused is false, once it does. */
    private boolean replaying;
    /** A seek or a buffer stall is pending; playback settings wait until both end. */
    private boolean seeking, buffering;
    private boolean paused, muted, repeat;
    private boolean preserveState;
    private NativeStateStore.VideoCheckpoint pendingCheckpoint;
    private boolean pictureInPicture, automaticPictureInPicture, disposed;
    private long pictureInPictureGeneration;
    /** Whether the player plays or not is the controls' or the system's, not paused, until paused changes: each such play or pause is reported once. resumable is a pause for a transient loss of the audio focus, which plays on when the focus comes back. */
    private boolean held, resumable;
    private float volume = 1, rate = 1;
    private int resizeMode = Protocol.RESIZE_CONTAIN;
    private long progressInterval = 250;
    /** Milliseconds until the next progress report. */
    private long progressIn;
    /** Protocol's audio session: 0 default, 1 playback, 2 mix with others. */
    private int audioSession;
    /** Audio focus while a playback video plays (updateFocus). */
    private AudioFocusRequest focusRequest;
    private boolean hasFocus;
    private int videoWidth, videoHeight;
    private MediaController controller;
    /** Hears the sound's output go away, such as headphones unplugged, while the video plays and is heard. */
    private final BroadcastReceiver noisy = new BroadcastReceiver() {
        @Override
        public void onReceive(Context ignored, Intent intent) {
            if (AudioManager.ACTION_AUDIO_BECOMING_NOISY.equals(intent.getAction())) {
                platformPause(Protocol.VIDEO_PAUSE_ROUTE_LOST, false);
            }
        }
    };
    private boolean hearsNoisy;
    private final Runnable progress = this::progress;

    VideoNode(Context context, Handler ui, Reporter reporter) {
        super(context);
        this.context = context.getApplicationContext();
        this.ui = ui;
        this.reporter = reporter;
        // TextureView defaults to opaque, which ignores alpha from transparent decoders.
        setOpaque(false);
        setSurfaceTextureListener(this);
    }

    /** Applies an ItemVideo's fields, in the order android.go writes them. */
    void configure(DataInputStream in) throws IOException {
        configure(in, null, 0, 0);
    }

    /** Applies an ItemVideo's fields and, when opted in, consumes any saved playback checkpoint for this node. */
    void configure(DataInputStream in, NativeStateStore store, int surfaceId, int nodeId) throws IOException {
        String source = Protocol.readString(in);
        int flags = in.readUnsignedByte();
        float volume = in.readFloat(), rate = in.readFloat();
        int resizeMode = in.readUnsignedByte();
        long interval = in.readInt() & 0xffffffffL;
        int audioSession = in.readUnsignedByte();
        int headerCount = in.readInt();
        Map<String, String> headers = headerCount == 0 ? Collections.emptyMap() : new HashMap<>();
        for (int i = 0; i < headerCount; i++) {
            headers.put(Protocol.readString(in), Protocol.readString(in));
        }
        boolean wasPaused = paused;
        paused = Protocol.flag(flags, 0);
        if (paused != wasPaused) {
            // The app decides again.
            held = false;
            resumable = false;
            if (!paused) completed = false;
        }
        muted = Protocol.flag(flags, 1);
        repeat = Protocol.flag(flags, 2);
        boolean controls = Protocol.flag(flags, 3);
        pictureInPicture = Protocol.flag(flags, 4);
        automaticPictureInPicture = Protocol.flag(flags, 5);
        preserveState = Protocol.flag(flags, 6);
        this.volume = volume;
        this.rate = rate;
        progressInterval = interval;
        // A player takes its audio attributes before it prepares: another
        // session opens the source again.
        boolean reopen = audioSession != this.audioSession && player != null;
        if (audioSession != this.audioSession) {
            this.audioSession = audioSession;
            if (focusRequest != null) {
                abandonFocus();
                focusRequest = null;
            }
        }
        if (resizeMode != this.resizeMode) {
            this.resizeMode = resizeMode;
            fit();
        }
        if (controls && controller == null) {
            controller = new MediaController(getContext());
            controller.setMediaPlayer(this);
            controller.setAnchorView(this);
        } else if (!controls && controller != null) {
            controller.hide();
            controller = null;
        }
        // Go sends no source as an empty one.
        if (source.isEmpty()) source = null;
        if (store != null && this.source == null) {
            NativeStateStore.VideoCheckpoint cp = store.takeVideo(surfaceId, nodeId);
            if (preserveState && cp != null && source != null && cp.matchesSource(source)) {
                pendingCheckpoint = cp;
                if (cp.completed) completed = true;
            } else {
                pendingCheckpoint = null;
            }
        }
        if (!Objects.equals(source, this.source) || !headers.equals(this.headers) || reopen) {
            if (this.source != null && !Objects.equals(source, this.source)) {
                pendingCheckpoint = null;
            }
            this.source = source;
            this.headers = headers;
            open();
        } else {
            apply();
        }
        reporter.pictureInPictureChanged(this);
    }

    /** Captures an in-memory playback checkpoint when opted in, or null if declined/unprepared. */
    NativeStateStore.VideoCheckpoint checkpoint(boolean storeEnabled) {
        if (!storeEnabled || !preserveState || disposed || source == null || source.isEmpty()) return null;
        VideoPlayer p = player;
        if (p == null || !prepared) return null;
        return new NativeStateStore.VideoCheckpoint(source, p.getCurrentPosition(), p.isPlaying(), rate, completed);
    }

    private void open() {
        pictureInPictureGeneration++;
        release();
        if (source == null) return;
        if (playerThread == null) {
            playerThread = new HandlerThread("nsgo-video-player");
            playerThread.start();
            playerHandler = new Handler(playerThread.getLooper());
        }
        NativeStateStore.VideoCheckpoint cp = pendingCheckpoint;
        report(Protocol.EVENT_LOAD_START, "", 0, 0, 0, 0, false);
        player = new VideoPlayer(getContext(), ui, playerHandler, this, source, headers, surface, audioAttributes(),
                cp != null && cp.matchesSource(source) ? cp.positionMs : 0);
    }

    // VideoPlayer.Listener

    @Override
    public void prepared(int position) {
        prepared = true;
        staleFrame = frameTimestamp();
        NativeStateStore.VideoCheckpoint cp = pendingCheckpoint;
        pendingCheckpoint = null;
        if (cp != null && cp.matchesSource(source) && cp.rate > 0) rate = cp.rate;
        // A restored position is still being sought.
        seeking = position > 0;
        // A paused player draws nothing until it seeks: show the first frame (or restored position).
        if (paused && position == 0) player.showFirstFrame();
        report(Protocol.EVENT_LOAD, "", position, player.getDuration(), player.getVideoWidth(),
                player.getVideoHeight(), false);
        emitFirstFrame();
        apply();
    }

    @Override
    public void sizeChanged(int width, int height) {
        videoWidth = width;
        videoHeight = height;
        fit();
        emitFirstFrame();
        reporter.pictureInPictureChanged(this);
    }

    @Override
    public void completed(boolean playing) {
        // One that repeats plays on from its start, and whoever held its play state keeps it, so a play from the controls while paused goes on; one that does not stops, the play state is paused's again, and it stays at its end through unrelated configuration until paused changes, a seek or the controls play it.
        if (!repeat) {
            completed = true;
            held = false;
            resumable = false;
        }
        report(Protocol.EVENT_END, "", 0, 0, 0, 0, false);
        if (repeat && playing) player.replay();
        scheduleProgress(player.isPlaying(), progressInterval);
        followPlaying();
    }

    @Override
    public void seekCompleted() {
        seeking = false;
        if (replaying) {
            replaying = false;
            apply();
        } else {
            applyRate();
        }
    }

    @Override
    public void buffering(boolean buffering) {
        this.buffering = buffering;
        report(Protocol.EVENT_BUFFER, "", 0, 0, 0, 0, buffering);
        applyRate();
    }

    @Override
    public void renderingStarted() {
        markFirstFrameReady();
    }

    @Override
    public void failed(String message) {
        failed = true;
        report(Protocol.EVENT_ERROR, message, 0, 0, 0, 0, false);
    }

    private boolean hasVideoTrack() {
        if (videoWidth > 0 && videoHeight > 0) return true;
        VideoPlayer p = player;
        return p != null && prepared && p.getVideoWidth() > 0 && p.getVideoHeight() > 0;
    }

    private void markFirstFrameReady() {
        if (disposed || failed || firstFrame) return;
        firstFrameReady = true;
        emitFirstFrame();
        applyRate();
    }

    /** The timestamp of the picture the texture holds, 0 before its first. */
    private long frameTimestamp() {
        SurfaceTexture texture = getSurfaceTexture();
        return texture == null ? 0 : texture.getTimestamp();
    }

    /** Marks the first frame once the texture holds a picture of this source. */
    private void checkFrame() {
        if (player != null && prepared && surface != null && hasVideoTrack() && frameTimestamp() != staleFrame) {
            markFirstFrameReady();
        }
    }

    private void emitFirstFrame() {
        if (disposed || failed || !prepared || !firstFrameReady || firstFrame || !hasVideoTrack()) return;
        firstFrame = true;
        report(Protocol.EVENT_FIRST_FRAME, "", 0, 0, 0, 0, false);
    }

    private void report(int kind, String text, long time, long duration, int width, int height, boolean buffering) {
        report(kind, text, time, duration, width, height, 0, buffering);
    }

    private void report(int kind, String text, long time, long duration, int width, int height, int index,
            boolean buffering) {
        // A stream without a duration, such as a live one, has -1.
        if (reporter.wants(kind)) {
            reporter.report(kind, text, Math.max(0, time), Math.max(0, duration), width, height, index, buffering);
        }
    }

    /** Applies the playback properties to a prepared player. */
    private void apply() {
        VideoPlayer p = player;
        if (p == null || !prepared) return;
        p.setVolume(muted ? 0 : Math.max(0, Math.min(1, volume)));
        if (!held) {
            if (paused) {
                if (p.isPlaying()) p.pause();
            } else if (!completed && !replaying) {
                p.start();
            }
        }
        applyRate();
        scheduleProgress(p.isPlaying(), progressInterval);
        followPlaying();
    }

    /** Applies rate to a playing video, once a seek, a buffer stall or the wait for its first frame ends: until then the player would hold up the commands after it, such as a pause, for the data. */
    private void applyRate() {
        VideoPlayer p = player;
        if (p == null || !prepared || !p.isPlaying() || rate <= 0 || !Float.isFinite(rate)) return;
        if (seeking || buffering) return;
        // Without a surface no frame comes.
        if (!firstFrameReady && surface != null && hasVideoTrack()) return;
        p.setRate(rate);
    }

    /** The sound of a playback or mix-with-others video is speech; a default one keeps the player's own. */
    private AudioAttributes audioAttributes() {
        if (audioSession == 0) return null;
        return new AudioAttributes.Builder()
                .setUsage(AudioAttributes.USAGE_MEDIA)
                .setContentType(AudioAttributes.CONTENT_TYPE_SPEECH)
                .build();
    }

    /** Holds the audio focus while the video plays, and hears the output go away while it plays and is heard: a muted video has nothing to stop. */
    private void followPlaying() {
        VideoPlayer p = player;
        boolean heard = p != null && prepared && p.isPlaying() && !muted;
        if (heard != hearsNoisy) {
            hearsNoisy = heard;
            if (heard) {
                IntentFilter filter = new IntentFilter(AudioManager.ACTION_AUDIO_BECOMING_NOISY);
                // A system broadcast reaches a receiver that is not exported.
                if (Build.VERSION.SDK_INT >= 33) {
                    context.registerReceiver(noisy, filter, Context.RECEIVER_NOT_EXPORTED);
                } else {
                    context.registerReceiver(noisy, filter);
                }
            } else {
                context.unregisterReceiver(noisy);
            }
        }
        updateFocus();
        reporter.pictureInPictureChanged(this);
    }

    /** Holds audio focus while a playback video plays, and only then: other apps pause while it plays and resume once it pauses, ends or goes. Speech pauses rather than ducks when another app takes the focus, and plays on when it comes back unless the app changed paused meanwhile; the focus is kept for that. */
    private void updateFocus() {
        VideoPlayer p = player;
        boolean wanted = audioSession == 1 && p != null && prepared && (p.isPlaying() || resumable);
        if (wanted == hasFocus) return;
        if (!wanted) {
            abandonFocus();
            return;
        }
        AudioManager manager = (AudioManager) getContext().getSystemService(Context.AUDIO_SERVICE);
        if (manager == null) return;
        if (focusRequest == null) {
            focusRequest = new AudioFocusRequest.Builder(AudioManager.AUDIOFOCUS_GAIN_TRANSIENT)
                    .setAudioAttributes(audioAttributes())
                    .setWillPauseWhenDucked(true)
                    .setOnAudioFocusChangeListener(this::focusChanged)
                    .build();
        }
        hasFocus = manager.requestAudioFocus(focusRequest) == AudioManager.AUDIOFOCUS_REQUEST_GRANTED;
    }

    private void focusChanged(int change) {
        if (change == AudioManager.AUDIOFOCUS_GAIN) {
            hasFocus = true;
            boolean resume = resumable && held;
            resumable = false;
            if (resume) platformPlay();
            updateFocus();
        } else if (change == AudioManager.AUDIOFOCUS_LOSS) {
            // Gone for good: it stays paused.
            hasFocus = false;
            platformPause(Protocol.VIDEO_PAUSE_INTERRUPTION, false);
        } else {
            // Lost for a while (a call, a navigation prompt): it plays on when the focus is back.
            platformPause(Protocol.VIDEO_PAUSE_INTERRUPTION, true);
        }
    }

    /** Pauses a playing player that the app did not pause, and reports it. */
    private void platformPause(int reason, boolean transientLoss) {
        VideoPlayer p = player;
        if (p == null || !prepared || !p.isPlaying()) return;
        p.pause();
        held = !paused;
        resumable = held && transientLoss;
        ui.removeCallbacks(progress);
        report(Protocol.EVENT_VIDEO_PAUSE, "", 0, 0, 0, 0, reason, false);
        followPlaying();
    }

    /** Plays a paused player that the app did not play, and reports it. */
    private void platformPlay() {
        VideoPlayer p = player;
        if (p == null || !prepared || p.isPlaying()) return;
        completed = replaying = false;
        p.start();
        held = paused;
        resumable = false;
        applyRate();
        scheduleProgress(true, 0);
        report(Protocol.EVENT_VIDEO_PLAY, "", 0, 0, 0, 0, false);
        followPlaying();
    }

    private void abandonFocus() {
        if (focusRequest == null || !hasFocus) return;
        hasFocus = false;
        AudioManager manager = (AudioManager) getContext().getSystemService(Context.AUDIO_SERVICE);
        if (manager != null) manager.abandonAudioFocusRequest(focusRequest);
    }

    /** Progress follows the player even when the view has no window. */
    private void scheduleProgress(boolean playing, long delay) {
        ui.removeCallbacks(progress);
        progressIn = delay;
        if (playing) ui.postDelayed(progress, Math.min(SAMPLE_MILLIS, delay));
    }

    private void progress() {
        VideoPlayer p = player;
        if (p != null && prepared && p.isPlaying()) p.sample();
    }

    @Override
    public void sampled(boolean running) {
        // One that lost its surface or is about to end reports no progress; what plays it again schedules it.
        if (!running || !player.isPlaying()) return;
        progressIn -= SAMPLE_MILLIS;
        if (progressIn <= 0) {
            progressIn = Math.max(16, progressInterval);
            report(Protocol.EVENT_PROGRESS, "", player.getCurrentPosition(), player.getDuration(), 0, 0, false);
            reporter.pictureInPictureChanged(this);
        }
        ui.removeCallbacks(progress);
        ui.postDelayed(progress, Math.min(SAMPLE_MILLIS, progressIn));
    }

    void seek(long millis) {
        VideoPlayer p = player;
        if (p == null || !prepared) return;
        millis = Math.max(0, millis);
        boolean replay = completed && millis < p.getDuration();
        if (replay) {
            // Leave PlaybackCompleted before seeking: start() in that state restarts at zero instead of resuming at the requested time.
            p.pause();
            completed = false;
            // The seek is asynchronous, and a start before it lands plays on from the end, which ends again at once: the seek's completion applies paused.
            replaying = true;
        }
        seeking = true;
        p.seekTo(millis);
    }

    /** Scales the picture inside the view by its resize mode. */
    private void fit() {
        int w = getWidth(), h = getHeight();
        if (w == 0 || h == 0 || videoWidth == 0 || videoHeight == 0) return;
        Matrix m = new Matrix();
        if (resizeMode != Protocol.RESIZE_STRETCH) {
            // The texture stretches the picture to the view: undo, then fit.
            float sx = (float) videoWidth / w, sy = (float) videoHeight / h;
            float s = resizeMode == Protocol.RESIZE_COVER
                    ? Math.max((float) w / videoWidth, (float) h / videoHeight)
                    : Math.min((float) w / videoWidth, (float) h / videoHeight);
            m.setScale(sx * s, sy * s, w / 2f, h / 2f);
        }
        setTransform(m);
        invalidate();
    }

    @Override
    protected void onSizeChanged(int w, int h, int oldw, int oldh) {
        super.onSizeChanged(w, h, oldw, oldh);
        fit();
    }

    @SuppressLint("ClickableViewAccessibility")
    @Override
    public boolean onTouchEvent(MotionEvent e) {
        if (controller != null && e.getActionMasked() == MotionEvent.ACTION_UP) {
            if (controller.isShowing()) controller.hide(); else controller.show();
            return true;
        }
        // Without controls the node's view takes the touch, for its presses.
        return controller != null && e.getActionMasked() == MotionEvent.ACTION_DOWN;
    }

    private void release() {
        ui.removeCallbacks(progress);
        ui.removeCallbacks(checkFrame);
        prepared = false;
        failed = false;
        firstFrameReady = false;
        firstFrame = false;
        videoWidth = 0;
        videoHeight = 0;
        completed = replaying = false;
        if (player != null) {
            player.release();
            player = null;
        }
        buffering = false;
        seeking = false;
        held = false;
        resumable = false;
        followPlaying();
        abandonFocus();
    }

    /** Stops the player and frees it and the surface. */
    void destroy() {
        disposed = true;
        pictureInPicture = automaticPictureInPicture = false;
        reporter.pictureInPictureChanged(this);
        if (controller != null) controller.hide();
        release();
        freeSurface(null);
        if (playerThread != null) {
            // The player's release still runs first.
            playerThread.quitSafely();
            playerThread = null;
            playerHandler = null;
        }
    }

    /** Frees the surface, and the texture it draws into, once the player has let go of it. */
    private void freeSurface(SurfaceTexture texture) {
        Surface gone = surface;
        surface = null;
        Runnable free = () -> {
            if (gone != null) gone.release();
            if (texture != null) texture.release();
        };
        if (playerHandler != null) playerHandler.post(free);
        else free.run();
    }

    long pictureInPictureGeneration() { return pictureInPictureGeneration; }
    boolean pictureInPictureEnabled() { return pictureInPicture && !disposed; }
    boolean automaticPictureInPicture() { return automaticPictureInPicture; }
    boolean pictureInPictureReady() { return prepared && surface != null && videoWidth > 0 && videoHeight > 0; }
    boolean disposed() { return disposed; }
    int pictureWidth() { return videoWidth; }
    int pictureHeight() { return videoHeight; }
    void hideControls() { if (controller != null) controller.hide(); }
    void backgroundPause() { platformPause(Protocol.VIDEO_PAUSE_INTERRUPTION, false); }
    void pictureInPictureState(String json) { reporter.pictureInPictureState(json); }

    // TextureView.SurfaceTextureListener

    @Override
    public void onSurfaceTextureAvailable(SurfaceTexture st, int width, int height) {
        if (disposed) return;
        surface = new Surface(st);
        staleFrame = st.getTimestamp();
        if (player != null) {
            player.setSurface(surface);
            // Losing its output can stop a video-only player: play it on, whoever plays it.
            if (player.isPlaying()) player.start();
        }
        apply();
        fit();
        reporter.pictureInPictureChanged(this);
    }

    @Override
    public void onSurfaceTextureSizeChanged(SurfaceTexture st, int width, int height) {
        fit();
    }

    @Override
    public boolean onSurfaceTextureDestroyed(SurfaceTexture st) {
        if (player != null) player.setSurface(null);
        freeSurface(st);
        reporter.pictureInPictureChanged(this);
        // freeSurface releases it.
        return false;
    }

    @Override
    public void onSurfaceTextureUpdated(SurfaceTexture st) {
        if (disposed || failed || firstFrame || !prepared) return;
        // A resize updates the texture too, without a frame, and a frame's timestamp is there only once the render thread has taken it, after this draw.
        ui.removeCallbacks(checkFrame);
        ui.post(checkFrame);
    }

    // MediaController.MediaPlayerControl: the controller plays and pauses the player directly, which holds until the app changes paused and is reported as the native controls are on Apple platforms.

    @Override
    public void start() {
        platformPlay();
    }

    @Override
    public void pause() {
        platformPause(Protocol.VIDEO_PAUSE_CONTROLS, false);
    }

    @Override
    public int getDuration() {
        return player != null && prepared ? player.getDuration() : 0;
    }

    @Override
    public int getCurrentPosition() {
        return player != null && prepared ? player.getCurrentPosition() : 0;
    }

    @Override
    public void seekTo(int pos) {
        seek(pos);
    }

    @Override
    public boolean isPlaying() {
        return player != null && prepared && player.isPlaying();
    }

    @Override
    public int getBufferPercentage() {
        return 0;
    }

    @Override
    public boolean canPause() {
        return true;
    }

    @Override
    public boolean canSeekBackward() {
        return true;
    }

    @Override
    public boolean canSeekForward() {
        return true;
    }

    @Override
    public int getAudioSessionId() {
        return player != null ? player.getAudioSessionId() : 0;
    }
}
