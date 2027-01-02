package android.media;

import android.content.Context;
import android.content.res.AssetFileDescriptor;
import android.net.Uri;
import android.os.Handler;
import android.os.Looper;
import android.view.Surface;
import java.io.IOException;
import java.util.Map;

/** Refuses calls from any thread but the one that made it, as a call the network holds up would hold up that thread too. */
public class MediaPlayer {
    public static final int MEDIA_INFO_VIDEO_RENDERING_START = 3;
    public static final int MEDIA_INFO_BUFFERING_START = 701;
    public static final int MEDIA_INFO_BUFFERING_END = 702;
    public static final int SEEK_CLOSEST = 3;

    public interface OnPreparedListener { void onPrepared(MediaPlayer mp); }
    public interface OnVideoSizeChangedListener { void onVideoSizeChanged(MediaPlayer mp, int w, int h); }
    public interface OnCompletionListener { void onCompletion(MediaPlayer mp); }
    public interface OnSeekCompleteListener { void onSeekComplete(MediaPlayer mp); }
    public interface OnInfoListener { boolean onInfo(MediaPlayer mp, int what, int extra); }
    public interface OnErrorListener { boolean onError(MediaPlayer mp, int what, int extra); }

    public static MediaPlayer lastInstance;
    public static int nextDuration = 120_000;
    public static boolean nextFailSeek;

    private float speed = 1.0f;
    public float maxSupportedRate = Float.POSITIVE_INFINITY;
    public RuntimeException getParamsFailure;
    public RuntimeException setParamsFailure;
    public int getParamsCalls;
    public int setParamsCalls;
    private OnPreparedListener preparedListener;
    private OnVideoSizeChangedListener sizeListener;
    private OnInfoListener infoListener;
    private OnSeekCompleteListener seekListener;
    private OnErrorListener errorListener;
    public int duration = nextDuration;
    public int videoWidth = 640;
    public int videoHeight = 360;
    public int currentPosition;
    public boolean playing;
    public boolean failSeek = nextFailSeek;
    public int seekCalls;
    public long lastSeekMs = -1;

    private final Looper home = Looper.myLooper();
    public Surface surface;
    public boolean released;

    public MediaPlayer() {
        require(home != Looper.getMainLooper(), "made on the UI thread");
        lastInstance = this;
    }

    private static void require(boolean ok, String why) {
        if (!ok) throw new AssertionError("MediaPlayer " + why);
    }
    private void onHome() { require(Looper.myLooper() == home, "called off its own thread"); }
    /** Runs a listener as the real player does, on the thread that made it. */
    private void event(Runnable r) { new Handler(home).post(r); }

    public void setOnPreparedListener(OnPreparedListener l) { preparedListener = l; }
    public void setOnVideoSizeChangedListener(OnVideoSizeChangedListener l) { sizeListener = l; }
    public void setOnCompletionListener(OnCompletionListener l) {}
    public void setOnSeekCompleteListener(OnSeekCompleteListener l) { seekListener = l; }
    public void setOnInfoListener(OnInfoListener l) { infoListener = l; }
    public void setOnErrorListener(OnErrorListener l) { errorListener = l; }
    public void setSurface(Surface s) { onHome(); surface = s; }
    public void setAudioAttributes(AudioAttributes a) { onHome(); }
    public void setDataSource(Context ctx, Uri uri) throws IOException { onHome(); }
    public void setDataSource(Context ctx, Uri uri, Map<String, String> headers) throws IOException { onHome(); }
    public void setDataSource(AssetFileDescriptor fd) throws IOException { onHome(); }
    public void setDataSource(String path) throws IOException { onHome(); }
    public void prepareAsync() { onHome(); }
    public void triggerPrepared() {
        if (preparedListener != null) event(() -> preparedListener.onPrepared(this));
    }
    public void triggerInfo(int what, int extra) {
        if (infoListener != null) event(() -> infoListener.onInfo(this, what, extra));
    }
    public void triggerSeekComplete() {
        if (seekListener != null) event(() -> seekListener.onSeekComplete(this));
    }
    public void triggerVideoSizeChanged(int w, int h) {
        videoWidth = w;
        videoHeight = h;
        if (sizeListener != null) event(() -> sizeListener.onVideoSizeChanged(this, w, h));
    }
    public void triggerError(int what, int extra) {
        if (errorListener != null) event(() -> errorListener.onError(this, what, extra));
    }
    public void start() { onHome(); playing = true; }
    public void pause() { onHome(); playing = false; }
    public void release() { onHome(); playing = false; released = true; }
    public void setVolume(float left, float right) { onHome(); }
    public void seekTo(int msec) {
        onHome();
        seekCalls++;
        if (failSeek) throw new IllegalStateException("simulated seek failure");
        lastSeekMs = msec;
        currentPosition = msec;
    }
    public void seekTo(long msec, int mode) {
        onHome();
        seekCalls++;
        if (failSeek) throw new IllegalStateException("simulated seek failure");
        lastSeekMs = msec;
        currentPosition = (int) msec;
    }
    public boolean isPlaying() { onHome(); return playing; }
    public int getDuration() { onHome(); return duration; }
    public int getCurrentPosition() { onHome(); return currentPosition; }
    public int getVideoWidth() { onHome(); return videoWidth; }
    public int getVideoHeight() { onHome(); return videoHeight; }
    public int getAudioSessionId() { onHome(); return 0; }
    public PlaybackParams getPlaybackParams() {
        onHome();
        getParamsCalls++;
        if (getParamsFailure != null) throw getParamsFailure;
        return new PlaybackParams().setSpeed(speed);
    }
    public float currentSpeed() { return speed; }
    public void setPlaybackParams(PlaybackParams p) {
        onHome();
        setParamsCalls++;
        if (setParamsFailure != null) throw setParamsFailure;
        if (p.getSpeed() > maxSupportedRate) {
            throw new IllegalArgumentException("unsupported playback rate " + p.getSpeed());
        }
        speed = p.getSpeed();
    }
}
