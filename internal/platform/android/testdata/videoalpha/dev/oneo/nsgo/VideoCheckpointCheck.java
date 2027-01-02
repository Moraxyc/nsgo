package dev.oneo.nsgo;

import android.content.Context;
import android.graphics.SurfaceTexture;
import android.media.MediaPlayer;
import android.os.Handler;
import java.io.ByteArrayInputStream;
import java.io.ByteArrayOutputStream;
import java.io.DataInputStream;
import java.io.DataOutputStream;
import java.io.IOException;

/**
 * Verifies opt-in VideoNode playback state checkpoint/restore across detach/reattach resync (#3809):
 * 1. Default (preserveState = false) declines checkpointing; recreated player starts at 0.
 * 2. Opt-in (preserveState = true) captures position, rate, and play state, and seeks to the
 *    saved position when the recreated player finishes preparing.
 * 3. Source change while detached discards stale checkpoint and starts at 0.
 * 4. Live stream (duration <= 0) and failing seekTo fall back cleanly to position 0 without crashing.
 */
public final class VideoCheckpointCheck {
    private static final VideoNode.Reporter NOOP_REPORTER = new VideoNode.Reporter() {
        public boolean wants(int kind) { return false; }
        public void report(int kind, String text, long time, long duration, int width, int height, int index, boolean buffering) {}
    };

    public static void main(String[] args) throws Exception {
        defaultOptOutStartsAtZero();
        optInRestoresPositionAndRate();
        sourceChangeDiscardsCheckpoint();
        liveStreamAndSeekFailureFallbackCleanly();
    }

    private static void defaultOptOutStartsAtZero() throws Exception {
        NativeStateStore store = new NativeStateStore();
        MediaPlayer.nextDuration = 120_000;
        MediaPlayer.nextFailSeek = false;
        VideoNode first = new VideoNode(new Context(), new Handler(), NOOP_REPORTER);
        first.configure(videoConfig("https://cdn.example/movie.mp4", false, 1.0f, false), store, 0, 20);
        MediaPlayer p1 = MediaPlayer.lastInstance;
        p1.triggerPrepared();
        p1.currentPosition = 35_000;
        check(first.checkpoint(store.isEnabled()) == null, "opt-out VideoNode must not create checkpoint");
        first.destroy();
    }

    private static void optInRestoresPositionAndRate() throws Exception {
        NativeStateStore store = new NativeStateStore();
        MediaPlayer.nextDuration = 120_000;
        MediaPlayer.nextFailSeek = false;
        Handler ui = new Handler();
        VideoNode first = new VideoNode(new Context(), ui, NOOP_REPORTER);
        first.configure(videoConfig("https://cdn.example/movie.mp4", false, 1.5f, true), store, 0, 21);
        MediaPlayer p1 = MediaPlayer.lastInstance;
        p1.triggerPrepared();
        p1.currentPosition = 42_500;
        ui.runDelayed(); // The position is read as the video plays.
        NativeStateStore.VideoCheckpoint cp = first.checkpoint(store.isEnabled());
        check(cp != null, "opted-in VideoNode returned null checkpoint");
        check(cp.positionMs == 42_500 && cp.playing && cp.rate == 1.5f, "checkpoint fields mismatch");
        check(store.putVideo(0, 21, cp), "store rejected video checkpoint");
        first.destroy();

        // Recreated VideoNode on reattach restores position and rate upon onPrepared.
        VideoNode second = new VideoNode(new Context(), new Handler(), NOOP_REPORTER);
        second.onSurfaceTextureAvailable(new SurfaceTexture(), 1, 1);
        second.configure(videoConfig("https://cdn.example/movie.mp4", false, 1.0f, true), store, 0, 21);
        MediaPlayer p2 = MediaPlayer.lastInstance;
        p2.triggerPrepared();
        check(p2.lastSeekMs == 42_500 && p2.currentPosition == 42_500, "recreated video did not seek to 42500ms: " + p2.lastSeekMs);
        check(p2.playing, "recreated video did not resume playing");
        check(p2.currentSpeed() == 1.0f, "recreated video changed rate before its restore seek completed");
        p2.triggerSeekComplete();
        check(p2.currentSpeed() == 1.0f, "recreated video changed rate before its first frame");
        p2.triggerInfo(MediaPlayer.MEDIA_INFO_VIDEO_RENDERING_START, 0);
        check(p2.currentSpeed() == 1.5f, "recreated video did not restore playback rate 1.5f");
        check(store.takeVideo(0, 21) == null, "video checkpoint was not one-shot consumed");
        second.destroy();
    }

    private static void sourceChangeDiscardsCheckpoint() throws Exception {
        NativeStateStore store = new NativeStateStore();
        MediaPlayer.nextDuration = 90_000;
        MediaPlayer.nextFailSeek = false;
        store.putVideo(0, 22, new NativeStateStore.VideoCheckpoint("https://cdn.example/old.mp4", 30_000, true, 1.0f, false));

        VideoNode next = new VideoNode(new Context(), new Handler(), NOOP_REPORTER);
        next.configure(videoConfig("https://cdn.example/new.mp4", false, 1.0f, true), store, 0, 22);
        MediaPlayer p = MediaPlayer.lastInstance;
        p.triggerPrepared();
        check(p.seekCalls == 0 && p.currentPosition == 0, "stale checkpoint applied after Source changed");
        next.destroy();
    }

    private static void liveStreamAndSeekFailureFallbackCleanly() throws Exception {
        NativeStateStore store = new NativeStateStore();
        // Live stream (duration = 0) skips seek cleanly.
        MediaPlayer.nextDuration = 0;
        MediaPlayer.nextFailSeek = false;
        store.putVideo(0, 23, new NativeStateStore.VideoCheckpoint("https://cdn.example/live.m3u8", 15_000, true, 1.0f, false));
        VideoNode live = new VideoNode(new Context(), new Handler(), NOOP_REPORTER);
        live.configure(videoConfig("https://cdn.example/live.m3u8", false, 1.0f, true), store, 0, 23);
        MediaPlayer pLive = MediaPlayer.lastInstance;
        pLive.triggerPrepared();
        check(pLive.seekCalls == 0 && pLive.playing, "live stream should skip seek and play cleanly");
        live.destroy();

        // Failing seekTo falls back cleanly without throwing.
        MediaPlayer.nextDuration = 60_000;
        MediaPlayer.nextFailSeek = true;
        store.putVideo(0, 24, new NativeStateStore.VideoCheckpoint("https://cdn.example/clip.mp4", 25_000, true, 1.0f, false));
        VideoNode failing = new VideoNode(new Context(), new Handler(), NOOP_REPORTER);
        failing.configure(videoConfig("https://cdn.example/clip.mp4", false, 1.0f, true), store, 0, 24);
        MediaPlayer pFail = MediaPlayer.lastInstance;
        pFail.triggerPrepared();
        check(pFail.seekCalls == 1 && pFail.currentPosition == 0 && pFail.playing,
                "seek failure did not fall back cleanly to position 0");
        failing.destroy();
        MediaPlayer.nextFailSeek = false;
    }

    private static DataInputStream videoConfig(String source, boolean paused, float rate, boolean preserveState) throws IOException {
        ByteArrayOutputStream bytes = new ByteArrayOutputStream();
        DataOutputStream out = new DataOutputStream(bytes);
        Protocol.writeString(out, source);
        int flags = (paused ? 1 : 0) | (preserveState ? 64 : 0);
        out.writeByte(flags);
        out.writeFloat(1.0f);
        out.writeFloat(rate);
        out.writeByte(Protocol.RESIZE_CONTAIN);
        out.writeInt(250);
        out.writeByte(0);
        out.writeInt(0);
        return new DataInputStream(new ByteArrayInputStream(bytes.toByteArray()));
    }

    private static void check(boolean ok, String message) {
        if (!ok) throw new AssertionError(message);
    }
}
