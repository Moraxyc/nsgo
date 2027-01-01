package dev.oneo.nsgo;

import android.content.Context;
import android.content.res.AssetFileDescriptor;
import android.media.AudioAttributes;
import android.media.MediaPlayer;
import android.media.PlaybackParams;
import android.net.Uri;
import android.os.Handler;
import android.util.Log;
import android.view.Surface;
import java.io.File;
import java.io.FileNotFoundException;
import java.io.FileOutputStream;
import java.io.IOException;
import java.io.InputStream;
import java.io.OutputStream;
import java.util.Map;

/**
 * One source's MediaPlayer, which only the video's player thread touches: while
 * a slow connection holds the media service up, getPlaybackParams,
 * setPlaybackParams and setSurface wait for the data, and every other call
 * waits for them in turn. The UI thread calls everything here and hears the
 * Listener, and never waits: commands run in order on the player thread, and
 * reads answer with the state last commanded or heard.
 */
final class VideoPlayer {
    /** Hears the player on the UI thread, until release. */
    interface Listener {
        /** The source is ready, seeking to position when that is not 0. */
        void prepared(int position);

        void sizeChanged(int width, int height);

        /** The video reached its end; playing is false when a pause came before the news. */
        void completed(boolean playing);

        void seekCompleted();

        void buffering(boolean buffering);

        void renderingStarted();

        void failed(String message);

        /** Answers sample: whether the player runs, and position is fresh. */
        void sampled(boolean running);
    }

    private static final String TAG = "nsgo";

    private final Context context;
    private final Handler ui, thread;
    private final Listener listener;

    // The player thread's.
    private MediaPlayer player;
    /** The speed the player took last. */
    private float speed = 1;
    private float warnedRate = Float.NaN;

    // The UI thread's.
    private boolean released, playing, sampling;
    /** Counts what moves the position, so a sample taken before it is not believed. */
    private int moves;
    private int position, duration, videoWidth, videoHeight;

    private volatile int audioSessionId;

    /** Opens source on thread, starting at restore milliseconds when the source reaches that far and seeks. */
    VideoPlayer(Context context, Handler ui, Handler thread, Listener listener, String source,
            Map<String, String> headers, Surface surface, AudioAttributes attributes, long restore) {
        this.context = context;
        this.ui = ui;
        this.thread = thread;
        this.listener = listener;
        thread.post(() -> open(source, headers, surface, attributes, restore));
    }

    private void open(String source, Map<String, String> headers, Surface surface, AudioAttributes attributes,
            long restore) {
        // Its listeners run on the thread that makes it.
        MediaPlayer p = new MediaPlayer();
        player = p;
        audioSessionId = p.getAudioSessionId();
        p.setOnPreparedListener(mp -> {
            int duration = mp.getDuration(), width = mp.getVideoWidth(), height = mp.getVideoHeight();
            int start = 0;
            if (duration > 0 && restore > 0) {
                int target = (int) Math.min(restore, duration);
                try {
                    mp.seekTo(target, MediaPlayer.SEEK_CLOSEST);
                    start = target;
                } catch (RuntimeException ignored) {
                    // Fall back cleanly to the start when the decoder rejects seeking.
                }
            }
            int position = start;
            tell(() -> {
                this.duration = duration;
                this.position = position;
                videoWidth = width;
                videoHeight = height;
                listener.prepared(position);
            });
        });
        p.setOnVideoSizeChangedListener((mp, width, height) -> tell(() -> {
            videoWidth = width;
            videoHeight = height;
            listener.sizeChanged(width, height);
        }));
        p.setOnCompletionListener(mp -> tell(() -> {
            boolean wasPlaying = playing;
            playing = false;
            position = duration;
            moves++;
            listener.completed(wasPlaying);
        }));
        p.setOnSeekCompleteListener(mp -> tell(listener::seekCompleted));
        p.setOnInfoListener((mp, what, extra) -> {
            if (what == MediaPlayer.MEDIA_INFO_BUFFERING_START || what == MediaPlayer.MEDIA_INFO_BUFFERING_END) {
                tell(() -> listener.buffering(what == MediaPlayer.MEDIA_INFO_BUFFERING_START));
            } else if (what == MediaPlayer.MEDIA_INFO_VIDEO_RENDERING_START) {
                tell(listener::renderingStarted);
            }
            return false;
        });
        p.setOnErrorListener((mp, what, extra) -> {
            fail("media error " + what + " (" + extra + ")");
            return true;
        });
        if (surface != null) p.setSurface(surface);
        if (attributes != null) p.setAudioAttributes(attributes);
        try {
            setSource(p, source, headers);
            p.prepareAsync();
        } catch (Exception e) {
            fail(String.valueOf(e.getMessage()));
        }
    }

    private void tell(Runnable news) {
        ui.post(() -> {
            if (!released) news.run();
        });
    }

    private void fail(String message) {
        tell(() -> {
            playing = false;
            listener.failed(message);
        });
    }

    /**
     * Points a player at a URL, a file or an "asset:" path in the APK's
     * assets, where packaging puts the app's resources.
     */
    private void setSource(MediaPlayer player, String uri, Map<String, String> headers) throws IOException {
        if (!uri.startsWith("asset:")) {
            Uri location = Uri.parse(uri);
            String scheme = location.getScheme();
            if (!headers.isEmpty() && ("http".equalsIgnoreCase(scheme) || "https".equalsIgnoreCase(scheme))) {
                player.setDataSource(context, location, headers);
            } else {
                player.setDataSource(context, location);
            }
            return;
        }
        String path = uri.substring("asset:".length()).replaceFirst("^/+", "");
        try (AssetFileDescriptor fd = context.getAssets().openFd(path)) {
            player.setDataSource(fd);
        } catch (FileNotFoundException compressed) {
            // Compressed in the APK: players need a seekable file.
            File copy = new File(context.getCacheDir(), "nsgo-media/" + path);
            if (!copy.exists()) {
                copy.getParentFile().mkdirs();
                // Videos of the same asset may copy it at once, each on its thread.
                File tmp = File.createTempFile("copy", ".tmp", copy.getParentFile());
                try (InputStream in = context.getAssets().open(path); OutputStream out = new FileOutputStream(tmp)) {
                    byte[] buf = new byte[64 * 1024];
                    for (int n; (n = in.read(buf)) > 0; ) out.write(buf, 0, n);
                }
                tmp.renameTo(copy);
            }
            player.setDataSource(copy.getPath());
        }
    }

    // Reads: what the UI thread last commanded or heard.

    /** Whether the player was told to play and has not ended or failed since, even while it waits for data or a surface. */
    boolean isPlaying() { return playing; }
    int getCurrentPosition() { return position; }
    int getDuration() { return duration; }
    int getVideoWidth() { return videoWidth; }
    int getVideoHeight() { return videoHeight; }
    int getAudioSessionId() { return audioSessionId; }

    // Commands.

    void setSurface(Surface surface) {
        thread.post(() -> player.setSurface(surface));
    }

    void setVolume(float volume) {
        thread.post(() -> player.setVolume(volume, volume));
    }

    /** Plays; one that already does plays on, and one the system stopped starts again. */
    void start() {
        if (!playing) moves++;
        playing = true;
        thread.post(() -> {
            if (!player.isPlaying()) player.start();
        });
    }

    void pause() {
        playing = false;
        int move = ++moves;
        thread.post(() -> {
            if (player.isPlaying()) {
                int at = player.getCurrentPosition();
                tell(() -> {
                    if (move == moves) position = at;
                });
            }
            player.pause();
        });
    }

    void seekTo(long millis) {
        position = (int) millis;
        moves++;
        thread.post(() -> player.seekTo(millis, MediaPlayer.SEEK_CLOSEST));
    }

    /** Shows the first frame of a paused player, which draws nothing until it seeks. */
    void showFirstFrame() {
        thread.post(() -> player.seekTo(0));
    }

    /** Plays a completed player again from its start. */
    void replay() {
        playing = true;
        position = 0;
        moves++;
        thread.post(() -> {
            player.seekTo(0);
            player.start();
        });
    }

    /** Sets a playing player's speed, keeping the current one when the decoder or state rejects the change. */
    void setRate(float rate) {
        thread.post(() -> {
            // Setting a speed starts playback, so only while playing.
            if (rate == speed || !player.isPlaying()) return;
            try {
                PlaybackParams params = player.getPlaybackParams();
                if (params == null) return;
                if (params.getSpeed() != rate) player.setPlaybackParams(params.setSpeed(rate));
                speed = rate;
                warnedRate = Float.NaN;
            } catch (IllegalArgumentException | IllegalStateException | UnsupportedOperationException e) {
                if (warnedRate != rate) {
                    warnedRate = rate;
                    Log.w(TAG, "video playback rate " + rate + " is not supported", e);
                }
            }
        });
    }

    /** Reads the position afresh and answers with sampled, once for all the calls a held up player has not answered. */
    void sample() {
        if (sampling) return;
        sampling = true;
        int move = moves;
        thread.post(() -> {
            boolean running = player.isPlaying();
            int at = running ? player.getCurrentPosition() : 0;
            tell(() -> {
                sampling = false;
                if (running && move == moves) position = at;
                listener.sampled(running);
            });
        });
    }

    /** Frees the player once its earlier commands are done; the Listener hears nothing more. */
    void release() {
        released = true;
        playing = false;
        thread.post(() -> player.release());
    }
}
