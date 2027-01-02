package dev.oneo.nsgo;

import android.content.Context;
import android.graphics.SurfaceTexture;
import android.media.MediaPlayer;
import android.os.Handler;
import android.util.Log;
import java.io.ByteArrayInputStream;
import java.io.ByteArrayOutputStream;
import java.io.DataInputStream;
import java.io.DataOutputStream;
import java.io.IOException;
import java.util.ArrayList;
import java.util.List;

/**
 * Verifies that VideoNode does not crash when MediaPlayer rejects playback rate changes
 * in apply() or platformPlay(), keeps playing at the previous valid speed, preserves
 * progress/play event reporting, recovers when a supported rate is later configured,
 * and skips playback parameter queries when the requested rate is unchanged (#7211).
 */
public final class VideoRateCheck {
    private static void require(boolean ok, String why) {
        if (!ok) throw new AssertionError(why);
    }

    private static DataInputStream config(String source, boolean paused, float volume, float rate) throws IOException {
        ByteArrayOutputStream bytes = new ByteArrayOutputStream();
        DataOutputStream out = new DataOutputStream(bytes);
        Protocol.writeString(out, source);
        int flags = (paused ? 1 : 0) | (1 << 1); // paused, muted
        out.writeByte(flags);
        out.writeFloat(volume);
        out.writeFloat(rate);
        out.writeByte(Protocol.RESIZE_CONTAIN);
        out.writeInt(250);
        out.writeByte(0);
        out.writeInt(0);
        out.flush();
        return new DataInputStream(new ByteArrayInputStream(bytes.toByteArray()));
    }

    public static void main(String[] args) throws Exception {
        unsupportedRateOnPreparedKeepsPlaying();
        unsupportedRateOnConfigurePreservesPreviousSpeedAndRecovers();
        unsupportedRateInPlatformPlayStillStartsAndReports();
        illegalStateAndUnsupportedOperationDoNotCrash();
        nonFiniteRatesAreIgnored();
        unchangedRateSkipsPlaybackParams();
        rateChangesWaitForSeekAndBuffering();
        rateChangesWaitForFirstFrame();
    }

    private static void unsupportedRateOnPreparedKeepsPlaying() throws Exception {
        Log.warnings.clear();
        Handler ui = new Handler();
        List<Integer> events = new ArrayList<>();
        VideoNode node = new VideoNode(new Context(), ui, new VideoNode.Reporter() {
            @Override public boolean wants(int kind) { return true; }
            @Override public void report(int kind, String text, long time, long duration,
                    int width, int height, int index, boolean buffering) {
                events.add(kind);
            }
        });

        node.onSurfaceTextureAvailable(new SurfaceTexture(), 1, 1);
        node.configure(config("https://example.com/high-rate.mp4", false, 1.0f, 8.0f));
        MediaPlayer mp = MediaPlayer.lastInstance;
        mp.maxSupportedRate = 2.0f;
        mp.triggerPrepared();

        require(mp.playing, "player must stay playing when onPrepared rate is unsupported");
        require(mp.getParamsCalls == 0 && mp.setParamsCalls == 0,
                "onPrepared must wait for the first video frame before querying playback params");
        require(mp.currentSpeed() == 1.0f, "player must start at 1.0x before the first frame");
        mp.triggerInfo(MediaPlayer.MEDIA_INFO_VIDEO_RENDERING_START, 0);
        require(mp.currentSpeed() == 1.0f,
                "player must keep default 1.0x speed, got " + mp.currentSpeed());
        require(ui.postDelayedCalls > 0, "progress timer must still be scheduled after rate failure");
        require(!events.contains(Protocol.EVENT_ERROR), "unsupported rate must not emit EVENT_ERROR: " + events);
        require(events.contains(Protocol.EVENT_LOAD), "expected EVENT_LOAD: " + events);
        require(Log.warnings.size() == 1, "expected one warning log, got " + Log.warnings);
        node.destroy();
    }

    private static void unsupportedRateOnConfigurePreservesPreviousSpeedAndRecovers() throws Exception {
        Log.warnings.clear();
        Handler ui = new Handler();
        List<Integer> events = new ArrayList<>();
        VideoNode node = new VideoNode(new Context(), ui, new VideoNode.Reporter() {
            @Override public boolean wants(int kind) { return true; }
            @Override public void report(int kind, String text, long time, long duration,
                    int width, int height, int index, boolean buffering) {
                events.add(kind);
            }
        });

        node.onSurfaceTextureAvailable(new SurfaceTexture(), 1, 1);
        node.configure(config("https://example.com/live-rate.mp4", false, 1.0f, 1.5f));
        MediaPlayer mp = MediaPlayer.lastInstance;
        mp.maxSupportedRate = 2.0f;
        mp.triggerPrepared();
        require(mp.getParamsCalls == 0, "prepared video must wait for the first frame before applying 1.5x");
        mp.triggerInfo(MediaPlayer.MEDIA_INFO_VIDEO_RENDERING_START, 0);
        require(mp.currentSpeed() == 1.5f, "expected 1.5x before unsupported rate");

        // Jump to unsupported 4.0x: must keep 1.5x and stay playing.
        ui.postDelayedCalls = 0;
        node.configure(config("https://example.com/live-rate.mp4", false, 1.0f, 4.0f));
        require(mp.playing, "player must stay playing after unsupported rate update");
        require(mp.currentSpeed() == 1.5f,
                "player must keep previous 1.5x speed, got " + mp.currentSpeed());
        require(ui.postDelayedCalls > 0, "progress timer must still be scheduled on configure");
        require(!events.contains(Protocol.EVENT_ERROR), "unsupported rate update must not emit EVENT_ERROR");
        require(Log.warnings.size() == 1, "expected one warning for 4.0x, got " + Log.warnings);

        // Unrelated volume update at the same unsupported rate must not spam warnings.
        node.configure(config("https://example.com/live-rate.mp4", false, 0.5f, 4.0f));
        require(Log.warnings.size() == 1, "repeated configure with same unsupported rate must not spam warnings");

        // Changing back to a supported rate must succeed.
        node.configure(config("https://example.com/live-rate.mp4", false, 0.5f, 2.0f));
        require(mp.currentSpeed() == 2.0f,
                "player must apply subsequent supported rate 2.0x, got " + mp.currentSpeed());
        node.destroy();
    }

    private static void unsupportedRateInPlatformPlayStillStartsAndReports() throws Exception {
        Log.warnings.clear();
        Handler ui = new Handler();
        List<Integer> events = new ArrayList<>();
        VideoNode node = new VideoNode(new Context(), ui, new VideoNode.Reporter() {
            @Override public boolean wants(int kind) { return true; }
            @Override public void report(int kind, String text, long time, long duration,
                    int width, int height, int index, boolean buffering) {
                events.add(kind);
            }
        });

        node.onSurfaceTextureAvailable(new SurfaceTexture(), 1, 1);
        node.configure(config("https://example.com/paused-high-rate.mp4", true, 1.0f, 8.0f));
        MediaPlayer mp = MediaPlayer.lastInstance;
        mp.maxSupportedRate = 2.0f;
        mp.triggerPrepared();
        require(!mp.playing, "paused video must not start on prepared");
        mp.triggerInfo(MediaPlayer.MEDIA_INFO_VIDEO_RENDERING_START, 0);

        events.clear();
        ui.postDelayedCalls = 0;
        node.start(); // MediaController / audio-focus path -> platformPlay()

        require(mp.playing, "platformPlay must start playback even when rate is unsupported");
        require(mp.currentSpeed() == 1.0f,
                "platformPlay must keep 1.0x speed, got " + mp.currentSpeed());
        require(ui.postDelayedCalls > 0, "platformPlay must schedule progress even when rate fails");
        require(events.contains(Protocol.EVENT_VIDEO_PLAY),
                "platformPlay must still report EVENT_VIDEO_PLAY, got " + events);
        require(!events.contains(Protocol.EVENT_ERROR),
                "platformPlay rate failure must not emit EVENT_ERROR, got " + events);
        node.destroy();
    }

    private static void illegalStateAndUnsupportedOperationDoNotCrash() throws Exception {
        Log.warnings.clear();
        Handler ui = new Handler();
        List<Integer> events = new ArrayList<>();
        VideoNode node = new VideoNode(new Context(), ui, new VideoNode.Reporter() {
            @Override public boolean wants(int kind) { return true; }
            @Override public void report(int kind, String text, long time, long duration,
                    int width, int height, int index, boolean buffering) {
                events.add(kind);
            }
        });

        node.onSurfaceTextureAvailable(new SurfaceTexture(), 1, 1);
        node.configure(config("https://example.com/state-errors.mp4", false, 1.0f, 1.0f));
        MediaPlayer mp = MediaPlayer.lastInstance;
        mp.triggerPrepared();
        mp.triggerInfo(MediaPlayer.MEDIA_INFO_VIDEO_RENDERING_START, 0);

        // IllegalStateException from getPlaybackParams in apply() and platformPlay().
        mp.getParamsFailure = new IllegalStateException("player not initialized");
        node.configure(config("https://example.com/state-errors.mp4", false, 1.0f, 1.5f));
        require(mp.playing, "apply must keep playing on getPlaybackParams IllegalStateException");
        node.pause();
        events.clear();
        node.start();
        require(mp.playing && events.contains(Protocol.EVENT_VIDEO_PLAY),
                "platformPlay must keep playing and report on getPlaybackParams IllegalStateException");

        // IllegalStateException from setPlaybackParams.
        mp.getParamsFailure = null;
        mp.setParamsFailure = new IllegalStateException("invalid player state");
        node.configure(config("https://example.com/state-errors.mp4", false, 1.0f, 1.75f));
        require(mp.playing && mp.currentSpeed() == 1.0f,
                "apply must keep playing at 1.0x on setPlaybackParams IllegalStateException");

        // UnsupportedOperationException from setPlaybackParams in apply() and platformPlay().
        mp.setParamsFailure = new UnsupportedOperationException("speed change unsupported");
        node.configure(config("https://example.com/state-errors.mp4", false, 1.0f, 1.25f));
        require(mp.playing && mp.currentSpeed() == 1.0f,
                "apply must keep playing at 1.0x on UnsupportedOperationException");
        node.pause();
        events.clear();
        node.start();
        require(mp.playing && events.contains(Protocol.EVENT_VIDEO_PLAY),
                "platformPlay must keep playing and report on UnsupportedOperationException");

        // Once the error clears, a subsequent apply succeeds.
        mp.setParamsFailure = null;
        node.configure(config("https://example.com/state-errors.mp4", false, 1.0f, 1.25f));
        require(mp.currentSpeed() == 1.25f,
                "expected rate 1.25x once player accepts playback params again");
        require(!events.contains(Protocol.EVENT_ERROR), "must not emit EVENT_ERROR on rate exceptions");
        node.destroy();
    }

    private static void nonFiniteRatesAreIgnored() throws Exception {
        Handler ui = new Handler();
        VideoNode node = new VideoNode(new Context(), ui, new VideoNode.Reporter() {
            @Override public boolean wants(int kind) { return false; }
            @Override public void report(int kind, String text, long time, long duration,
                    int width, int height, int index, boolean buffering) {}
        });

        node.onSurfaceTextureAvailable(new SurfaceTexture(), 1, 1);
        node.configure(config("https://example.com/nonfinite.mp4", false, 1.0f, 1.0f));
        MediaPlayer mp = MediaPlayer.lastInstance;
        mp.triggerPrepared();
        int before = mp.setParamsCalls;

        node.configure(config("https://example.com/nonfinite.mp4", false, 1.0f, Float.POSITIVE_INFINITY));
        node.configure(config("https://example.com/nonfinite.mp4", false, 1.0f, Float.NaN));
        require(mp.setParamsCalls == before, "non-finite rates must not call setPlaybackParams");
        require(mp.playing && mp.currentSpeed() == 1.0f,
                "player must remain playing at 1.0x for non-finite rates");
        node.destroy();
    }

    private static void unchangedRateSkipsPlaybackParams() throws Exception {
        Handler ui = new Handler();
        VideoNode node = new VideoNode(new Context(), ui, new VideoNode.Reporter() {
            @Override public boolean wants(int kind) { return false; }
            @Override public void report(int kind, String text, long time, long duration,
                    int width, int height, int index, boolean buffering) {}
        });

        node.onSurfaceTextureAvailable(new SurfaceTexture(), 1, 1);
        node.configure(config("https://example.com/rate-cache.mp4", false, 1.0f, 1.0f));
        MediaPlayer mp = MediaPlayer.lastInstance;
        mp.triggerPrepared();
        require(mp.playing, "player must start at the default rate");
        require(mp.getParamsCalls == 0, "default 1x playback must not query playback params");
        require(mp.setParamsCalls == 0, "default 1x playback must not set playback params");
        mp.triggerInfo(MediaPlayer.MEDIA_INFO_VIDEO_RENDERING_START, 0);

        // Play and pause updates at 1x, including during a pending seek, must keep the player untouched.
        node.configure(config("https://example.com/rate-cache.mp4", true, 1.0f, 1.0f));
        node.configure(config("https://example.com/rate-cache.mp4", false, 1.0f, 1.0f));
        node.pause();
        node.start();
        require(mp.getParamsCalls == 0, "unchanged 1x updates must not query playback params");

        node.configure(config("https://example.com/rate-cache.mp4", false, 1.0f, 2.0f));
        require(mp.currentSpeed() == 2.0f, "new 2x rate must be applied, got " + mp.currentSpeed());
        int queried = mp.getParamsCalls;
        require(queried > 0, "new rate must query playback params");

        node.configure(config("https://example.com/rate-cache.mp4", false, 0.5f, 2.0f));
        require(mp.currentSpeed() == 2.0f, "2x rate must stay applied");
        require(mp.getParamsCalls == queried, "unchanged 2x rate must not query playback params again");

        node.configure(config("https://example.com/rate-cache.mp4", false, 0.5f, 1.0f));
        require(mp.currentSpeed() == 1.0f, "return to 1x must be applied, got " + mp.currentSpeed());
        require(mp.getParamsCalls > queried, "return to 1x from another speed must query playback params");

        // A recreated player starts at 1x again.
        node.configure(config("https://example.com/rate-cache-2.mp4", false, 0.5f, 1.0f));
        MediaPlayer recreated = MediaPlayer.lastInstance;
        require(recreated != mp, "source change must create a new player");
        recreated.triggerPrepared();
        require(recreated.currentSpeed() == 1.0f, "new player must start at 1x");
        require(recreated.getParamsCalls == 0, "new player at 1x must not query playback params");
        recreated.triggerInfo(MediaPlayer.MEDIA_INFO_VIDEO_RENDERING_START, 0);
        node.configure(config("https://example.com/rate-cache-2.mp4", false, 0.5f, 2.0f));
        require(recreated.currentSpeed() == 2.0f, "new player must apply 2x after recreation");
        require(recreated.getParamsCalls > 0, "new player must query playback params for 2x");
        node.destroy();
    }

    private static void rateChangesWaitForSeekAndBuffering() throws Exception {
        Handler ui = new Handler();
        VideoNode node = new VideoNode(new Context(), ui, new VideoNode.Reporter() {
            @Override public boolean wants(int kind) { return false; }
            @Override public void report(int kind, String text, long time, long duration,
                    int width, int height, int index, boolean buffering) {}
        });

        node.onSurfaceTextureAvailable(new SurfaceTexture(), 1, 1);
        node.configure(config("https://example.com/seek-rate.mp4", false, 1.0f, 1.0f));
        MediaPlayer mp = MediaPlayer.lastInstance;
        mp.triggerPrepared();
        require(mp.playing, "player must start at the default rate");
        mp.triggerInfo(MediaPlayer.MEDIA_INFO_VIDEO_RENDERING_START, 0);

        node.seek(55_000);
        require(mp.lastSeekMs == 55_000, "seek must request the target position");
        node.configure(config("https://example.com/seek-rate.mp4", false, 1.0f, 2.0f));
        require(mp.getParamsCalls == 0 && mp.setParamsCalls == 0,
                "rate change during a pending seek must not query or set playback params");
        require(mp.currentSpeed() == 1.0f, "speed must stay 1x until the seek lands");

        mp.triggerInfo(MediaPlayer.MEDIA_INFO_BUFFERING_START, 0);
        node.configure(config("https://example.com/seek-rate.mp4", false, 1.0f, 1.5f));
        require(mp.getParamsCalls == 0 && mp.setParamsCalls == 0,
                "rate change while buffering must not query or set playback params");
        mp.triggerSeekComplete();
        require(mp.getParamsCalls == 0 && mp.setParamsCalls == 0,
                "seek completion during buffering must still wait for the buffer");

        mp.triggerInfo(MediaPlayer.MEDIA_INFO_BUFFERING_END, 0);
        require(mp.currentSpeed() == 1.5f,
                "buffering end must apply the requested 1.5x rate, got " + mp.currentSpeed());
        require(mp.getParamsCalls > 0, "buffering end must query playback params once");

        int queried = mp.getParamsCalls;
        node.seek(20_000);
        node.configure(config("https://example.com/seek-rate.mp4", false, 1.0f, 2.0f));
        require(mp.getParamsCalls == queried, "rate change during a pending seek must stay deferred");
        mp.triggerSeekComplete();
        require(mp.currentSpeed() == 2.0f,
                "seek completion must apply the requested 2x rate, got " + mp.currentSpeed());
        require(mp.getParamsCalls > queried, "seek completion must query playback params");
        node.destroy();
    }

    private static void rateChangesWaitForFirstFrame() throws Exception {
        Handler ui = new Handler();
        VideoNode node = new VideoNode(new Context(), ui, new VideoNode.Reporter() {
            @Override public boolean wants(int kind) { return false; }
            @Override public void report(int kind, String text, long time, long duration,
                    int width, int height, int index, boolean buffering) {}
        });

        node.onSurfaceTextureAvailable(new SurfaceTexture(), 1, 1);

        node.configure(config("https://example.com/first-frame.mp4", false, 1.0f, 1.0f));
        MediaPlayer mp = MediaPlayer.lastInstance;
        mp.triggerPrepared();
        require(mp.playing, "player must start playing before its first frame");
        node.configure(config("https://example.com/first-frame.mp4", false, 1.0f, 2.0f));
        require(mp.getParamsCalls == 0 && mp.setParamsCalls == 0,
                "rate change before the first video frame must not query or set playback params");
        require(mp.currentSpeed() == 1.0f, "speed must stay 1x until the first video frame");

        mp.triggerInfo(MediaPlayer.MEDIA_INFO_BUFFERING_START, 0);
        mp.triggerInfo(MediaPlayer.MEDIA_INFO_VIDEO_RENDERING_START, 0);
        require(mp.getParamsCalls == 0 && mp.setParamsCalls == 0,
                "first frame during buffering must still wait for the buffer");
        mp.triggerInfo(MediaPlayer.MEDIA_INFO_BUFFERING_END, 0);
        require(mp.currentSpeed() == 2.0f,
                "buffering end after the first frame must apply the requested 2x rate, got " + mp.currentSpeed());
        require(mp.getParamsCalls > 0, "buffering end after the first frame must query playback params");

        node.configure(config("https://example.com/first-frame-seek.mp4", false, 1.0f, 1.0f));
        MediaPlayer mp2 = MediaPlayer.lastInstance;
        mp2.triggerPrepared();
        node.seek(30_000);
        node.configure(config("https://example.com/first-frame-seek.mp4", false, 1.0f, 1.5f));
        require(mp2.getParamsCalls == 0 && mp2.setParamsCalls == 0,
                "rate change during a seek before the first frame must wait");
        mp2.triggerInfo(MediaPlayer.MEDIA_INFO_VIDEO_RENDERING_START, 0);
        require(mp2.getParamsCalls == 0 && mp2.setParamsCalls == 0,
                "first frame during a pending seek must still wait for the seek");
        mp2.triggerSeekComplete();
        require(mp2.currentSpeed() == 1.5f,
                "seek completion after the first frame must apply the requested 1.5x rate, got " + mp2.currentSpeed());
        require(mp2.getParamsCalls > 0, "seek completion after the first frame must query playback params");

        node.configure(config("https://example.com/paused-first-frame.mp4", true, 1.0f, 2.0f));
        MediaPlayer mp3 = MediaPlayer.lastInstance;
        mp3.triggerPrepared();
        require(!mp3.playing, "paused video must not play before its first frame");
        require(mp3.getParamsCalls == 0 && mp3.setParamsCalls == 0,
                "paused video must not query or set playback params before play");
        mp3.triggerInfo(MediaPlayer.MEDIA_INFO_VIDEO_RENDERING_START, 0);
        require(mp3.getParamsCalls == 0 && mp3.setParamsCalls == 0,
                "paused video must not query or set playback params on first frame");
        node.start();
        require(mp3.playing && mp3.currentSpeed() == 2.0f,
                "play after the first frame must apply the requested 2x rate, got " + mp3.currentSpeed());

        node.configure(config("https://example.com/first-frame-surface.mp4", false, 1.0f, 1.0f));
        MediaPlayer mp4 = MediaPlayer.lastInstance;
        mp4.triggerPrepared();
        node.configure(config("https://example.com/first-frame-surface.mp4", false, 1.0f, 1.5f));
        require(mp4.getParamsCalls == 0, "rate change before the surface frame must wait");
        node.texture = new SurfaceTexture();
        node.onSurfaceTextureAvailable(node.texture, 1, 1);
        node.onSurfaceTextureUpdated(node.texture);
        require(mp4.getParamsCalls == 0, "a surface update without a frame must not apply the rate");
        node.texture.timestamp = 1;
        node.onSurfaceTextureUpdated(node.texture);
        require(mp4.currentSpeed() == 1.5f,
                "surface update must apply the requested 1.5x rate after the first frame, got " + mp4.currentSpeed());

        node.configure(config("https://example.com/audio-only.m4a", false, 1.0f, 1.0f));
        MediaPlayer audio = MediaPlayer.lastInstance;
        audio.videoWidth = 0;
        audio.videoHeight = 0;
        audio.triggerPrepared();
        node.configure(config("https://example.com/audio-only.m4a", false, 1.0f, 2.0f));
        require(audio.currentSpeed() == 2.0f,
                "audio-only media must apply the requested 2x rate without waiting for a video frame");
        require(audio.getParamsCalls > 0, "audio-only rate change must query playback params");

        // Without a surface no frame comes to wait for.
        node.onSurfaceTextureDestroyed(new SurfaceTexture());
        node.configure(config("https://example.com/no-surface.mp4", false, 1.0f, 2.0f));
        MediaPlayer unseen = MediaPlayer.lastInstance;
        unseen.triggerPrepared();
        require(unseen.currentSpeed() == 2.0f,
                "a video without a surface must take its rate without a frame, got " + unseen.currentSpeed());
        node.destroy();
    }
}
