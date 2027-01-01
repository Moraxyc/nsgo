package dev.oneo.nsgo;

import android.content.Context;
import android.graphics.SurfaceTexture;
import android.media.MediaPlayer;
import android.os.Handler;
import android.os.HandlerThread;
import android.os.Looper;
import java.io.ByteArrayInputStream;
import java.io.ByteArrayOutputStream;
import java.io.DataInputStream;
import java.io.DataOutputStream;
import java.io.IOException;
import java.util.ArrayList;
import java.util.List;

/**
 * Verifies that VideoNode reaches its MediaPlayer only on the player thread, and that the UI thread
 * keeps an up to date play state while a call the network holds up blocks that thread (#7378).
 * The fake MediaPlayer refuses calls from the UI thread; Looper.hold stands for the stalled call.
 */
public final class VideoStallCheck {
    private static final List<Integer> events = new ArrayList<>();
    private static final List<Long> positions = new ArrayList<>();
    private static Handler ui;

    public static void main(String[] args) throws Exception {
        controlsAnswerDuringAStall();
        sourceAndSurfaceChangeDuringAStall();
        destroyDuringAStall();
        staleSampleKeepsTheSoughtPosition();
        progressKeepsItsInterval();
    }

    /** A playing video whose player thread a stalled call holds, before any buffering report. */
    private static VideoNode playing(String source) throws IOException {
        events.clear();
        positions.clear();
        ui = new Handler();
        VideoNode node = new VideoNode(new Context(), ui, new VideoNode.Reporter() {
            @Override public boolean wants(int kind) { return true; }
            @Override public void report(int kind, String text, long time, long duration,
                    int width, int height, int index, boolean buffering) {
                events.add(kind);
                if (kind == Protocol.EVENT_PROGRESS) positions.add(time);
            }
        });
        node.onSurfaceTextureAvailable(new SurfaceTexture(), 1, 1);
        node.configure(config(source, false, 1, 250));
        MediaPlayer mp = MediaPlayer.lastInstance;
        mp.triggerPrepared();
        mp.triggerInfo(MediaPlayer.MEDIA_INFO_VIDEO_RENDERING_START, 0);
        require(mp.playing && node.isPlaying(), "the video must play");
        events.clear();
        return node;
    }

    private static void controlsAnswerDuringAStall() throws Exception {
        VideoNode node = playing("https://example.com/a.mp4");
        MediaPlayer mp = MediaPlayer.lastInstance;
        Looper player = HandlerThread.lastInstance.getLooper();
        player.hold();
        node.configure(config("https://example.com/a.mp4", false, 2, 250));
        node.pause();
        require(!node.isPlaying() && events.contains(Protocol.EVENT_VIDEO_PAUSE), "a pause must show at once: " + events);
        node.start();
        require(node.isPlaying() && events.contains(Protocol.EVENT_VIDEO_PLAY), "a play must show at once: " + events);
        node.seek(55_000);
        require(node.getCurrentPosition() == 55_000, "a seek must show at once: " + node.getCurrentPosition());
        node.configure(config("https://example.com/a.mp4", true, 2, 250));
        require(!node.isPlaying() && node.getDuration() == mp.duration, "the app's pause must show at once");
        require(mp.playing && mp.lastSeekMs == -1, "the held player must not have moved");

        player.resume();
        require(!mp.playing, "playback must stay paused when data resumes");
        require(mp.lastSeekMs == 55_000, "the seek must follow the stall, got " + mp.lastSeekMs);
        require(mp.currentSpeed() == 2, "the rate must follow the stall, got " + mp.currentSpeed());
        require(node.getCurrentPosition() == 55_000, "an older pause moved the position to " + node.getCurrentPosition());
        node.destroy();
    }

    private static void sourceAndSurfaceChangeDuringAStall() throws Exception {
        VideoNode node = playing("https://example.com/a.mp4");
        MediaPlayer first = MediaPlayer.lastInstance;
        Looper player = HandlerThread.lastInstance.getLooper();
        player.hold();
        SurfaceTexture texture = new SurfaceTexture();
        require(!node.onSurfaceTextureDestroyed(texture), "the view must leave the texture to the player");
        require(!texture.released && first.surface != null, "the texture must outlive the player's use of it");
        node.onSurfaceTextureAvailable(new SurfaceTexture(), 1, 1);
        node.configure(config("https://example.com/b.mp4", false, 1, 250));
        first.triggerInfo(MediaPlayer.MEDIA_INFO_BUFFERING_START, 0);
        require(MediaPlayer.lastInstance == first, "the next player must wait for the surface");

        player.resume();
        MediaPlayer second = MediaPlayer.lastInstance;
        require(second != first && first.released, "the next source must open once the stall ends");
        require(texture.released && second.surface != null, "the next player must take the new surface");
        require(!events.contains(Protocol.EVENT_BUFFER), "a released player must report nothing: " + events);
        second.triggerPrepared();
        require(second.playing, "the next source must play");
        node.destroy();
    }

    private static void destroyDuringAStall() throws Exception {
        VideoNode node = playing("https://example.com/a.mp4");
        MediaPlayer mp = MediaPlayer.lastInstance;
        Looper player = HandlerThread.lastInstance.getLooper();
        player.hold();
        node.configure(config("https://example.com/a.mp4", false, 2, 250));
        node.destroy();
        SurfaceTexture texture = new SurfaceTexture();
        node.onSurfaceTextureDestroyed(texture);
        require(texture.released, "a destroyed video must free its texture");
        player.resume();
        require(mp.released, "the player must be released once the stall ends");
    }

    private static void staleSampleKeepsTheSoughtPosition() throws Exception {
        VideoNode node = playing("https://example.com/a.mp4");
        MediaPlayer mp = MediaPlayer.lastInstance;
        Looper player = HandlerThread.lastInstance.getLooper();
        mp.currentPosition = 5_000;
        player.hold();
        ui.runDelayed();
        node.seek(55_000);
        player.resume();
        require(node.getCurrentPosition() == 55_000, "a sample from before the seek won: " + node.getCurrentPosition());
        mp.currentPosition = 56_000;
        ui.runDelayed();
        require(node.getCurrentPosition() == 56_000, "sampling must go on after the stall: " + node.getCurrentPosition());
        node.destroy();
    }

    private static void progressKeepsItsInterval() throws Exception {
        VideoNode node = playing("https://example.com/a.mp4");
        MediaPlayer mp = MediaPlayer.lastInstance;
        node.configure(config("https://example.com/a.mp4", false, 1, 1000));
        for (int i = 1; i <= 8; i++) {
            mp.currentPosition = i * 250;
            ui.runDelayed();
            require(node.getCurrentPosition() == i * 250, "the position must be fresh between reports");
        }
        require(positions.equals(List.of(1000L, 2000L)), "progress must come each second, got " + positions);
        node.destroy();
    }

    private static DataInputStream config(String source, boolean paused, float rate, int interval) throws IOException {
        ByteArrayOutputStream bytes = new ByteArrayOutputStream();
        DataOutputStream out = new DataOutputStream(bytes);
        Protocol.writeString(out, source);
        out.writeByte(paused ? 1 : 0);
        out.writeFloat(1);
        out.writeFloat(rate);
        out.writeByte(Protocol.RESIZE_CONTAIN);
        out.writeInt(interval);
        out.writeByte(0);
        out.writeInt(0);
        return new DataInputStream(new ByteArrayInputStream(bytes.toByteArray()));
    }

    private static void require(boolean ok, String why) {
        if (!ok) throw new AssertionError(why);
    }
}
