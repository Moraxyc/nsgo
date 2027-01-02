package dev.oneo.nsgo;

import android.content.Context;
import android.graphics.SurfaceTexture;
import android.media.MediaPlayer;
import android.os.Handler;
import android.os.Looper;
import java.io.ByteArrayInputStream;
import java.io.ByteArrayOutputStream;
import java.io.DataInputStream;
import java.io.DataOutputStream;
import java.nio.charset.StandardCharsets;
import java.util.ArrayList;
import java.util.List;

public final class VideoFirstFrameCheck {
    private static void require(boolean ok, String why) {
        if (!ok) throw new AssertionError(why);
    }

    private static byte[] config(String source, boolean paused) throws Exception {
        ByteArrayOutputStream raw = new ByteArrayOutputStream();
        DataOutputStream out = new DataOutputStream(raw);
        byte[] src = source.getBytes(StandardCharsets.UTF_8);
        out.writeInt(src.length);
        out.write(src);
        out.writeByte((paused ? 1 : 0) | (1 << 1)); // paused, muted
        out.writeFloat(1.0f);
        out.writeFloat(1.0f);
        out.writeByte(Protocol.RESIZE_CONTAIN);
        out.writeInt(250);
        out.writeByte(0);
        out.writeInt(0);
        out.flush();
        return raw.toByteArray();
    }

    public static void main(String[] args) throws Exception {
        Context context = new Context();
        Handler ui = new Handler();
        List<Integer> events = new ArrayList<>();
        VideoNode.Reporter reporter = new VideoNode.Reporter() {
            @Override public boolean wants(int kind) { return true; }
            @Override public void report(int kind, String text, long time, long duration,
                    int width, int height, int index, boolean buffering) {
                events.add(kind);
            }
        };
        VideoNode node = new VideoNode(context, ui, reporter);
        SurfaceTexture texture = new SurfaceTexture();
        node.texture = texture;
        node.onSurfaceTextureAvailable(texture, 1, 1);

        // 1. Playing video: EVENT_LOAD then EVENT_FIRST_FRAME once on MEDIA_INFO_VIDEO_RENDERING_START.
        node.configure(new DataInputStream(new ByteArrayInputStream(config("https://example.com/a.mp4", false))));
        MediaPlayer mp1 = MediaPlayer.lastInstance;
        mp1.triggerPrepared();
        require(events.size() == 2 && events.get(0) == Protocol.EVENT_LOAD_START && events.get(1) == Protocol.EVENT_LOAD,
                "expected load start and load before first frame, got " + events);
        mp1.triggerInfo(MediaPlayer.MEDIA_INFO_VIDEO_RENDERING_START, 0);
        mp1.triggerInfo(MediaPlayer.MEDIA_INFO_VIDEO_RENDERING_START, 0);
        node.onSurfaceTextureUpdated(texture);
        require(events.size() == 3 && events.get(2) == Protocol.EVENT_FIRST_FRAME,
                "expected single EVENT_FIRST_FRAME, got " + events);

        // 2. Source change with paused video: resets and fires once the texture holds a new frame, never on an update without one, such as a resize's (the texture still holds the last source's).
        events.clear();
        texture.timestamp = 1;
        node.configure(new DataInputStream(new ByteArrayInputStream(config("https://example.com/b.mp4", true))));
        MediaPlayer mp2 = MediaPlayer.lastInstance;
        mp2.triggerPrepared();
        require(events.size() == 2 && events.get(1) == Protocol.EVENT_LOAD,
                "expected load after source change, got " + events);
        node.onSurfaceTextureSizeChanged(texture, 2, 2);
        node.onSurfaceTextureUpdated(texture);
        require(events.size() == 2, "a texture update without a frame must not emit EVENT_FIRST_FRAME, got " + events);
        // A new texture holds no frame either.
        node.onSurfaceTextureDestroyed(texture);
        texture = new SurfaceTexture();
        node.texture = texture;
        node.onSurfaceTextureAvailable(texture, 2, 2);
        node.onSurfaceTextureUpdated(texture);
        require(events.size() == 2, "a new texture must not emit EVENT_FIRST_FRAME, got " + events);
        // The render thread takes the frame after the update is told.
        Looper.getMainLooper().hold();
        node.onSurfaceTextureUpdated(texture);
        texture.timestamp = 2;
        Looper.getMainLooper().resume();
        node.onSurfaceTextureUpdated(texture);
        require(events.size() == 3 && events.get(2) == Protocol.EVENT_FIRST_FRAME,
                "expected single EVENT_FIRST_FRAME for paused second source, got " + events);

        // 3. First frame arriving before onPrepared is held until after EVENT_LOAD.
        events.clear();
        node.configure(new DataInputStream(new ByteArrayInputStream(config("https://example.com/c.mp4", false))));
        MediaPlayer mp3 = MediaPlayer.lastInstance;
        mp3.triggerInfo(MediaPlayer.MEDIA_INFO_VIDEO_RENDERING_START, 0);
        require(events.size() == 1 && events.get(0) == Protocol.EVENT_LOAD_START,
                "must not emit EVENT_FIRST_FRAME before EVENT_LOAD, got " + events);
        mp3.triggerPrepared();
        require(events.size() == 3 && events.get(1) == Protocol.EVENT_LOAD && events.get(2) == Protocol.EVENT_FIRST_FRAME,
                "expected EVENT_LOAD then EVENT_FIRST_FRAME, got " + events);

        // 4. Audio-only source (0x0 video): must not emit EVENT_FIRST_FRAME.
        events.clear();
        node.configure(new DataInputStream(new ByteArrayInputStream(config("https://example.com/audio.mp3", false))));
        MediaPlayer mp4 = MediaPlayer.lastInstance;
        mp4.videoWidth = 0;
        mp4.videoHeight = 0;
        mp4.triggerPrepared();
        mp4.triggerInfo(MediaPlayer.MEDIA_INFO_VIDEO_RENDERING_START, 0);
        texture.timestamp++;
        node.onSurfaceTextureUpdated(texture);
        require(events.size() == 2 && events.get(1) == Protocol.EVENT_LOAD,
                "audio-only source must not emit EVENT_FIRST_FRAME, got " + events);

        // 5. Delayed video size after MEDIA_INFO_VIDEO_RENDERING_START still emits EVENT_FIRST_FRAME once.
        events.clear();
        node.configure(new DataInputStream(new ByteArrayInputStream(config("https://example.com/delayed-size.mp4", false))));
        MediaPlayer mp5 = MediaPlayer.lastInstance;
        mp5.videoWidth = 0;
        mp5.videoHeight = 0;
        mp5.triggerPrepared();
        mp5.triggerInfo(MediaPlayer.MEDIA_INFO_VIDEO_RENDERING_START, 0);
        require(events.size() == 2 && events.get(1) == Protocol.EVENT_LOAD,
                "must wait for non-zero video size before EVENT_FIRST_FRAME, got " + events);
        mp5.triggerVideoSizeChanged(1280, 720);
        mp5.triggerVideoSizeChanged(1280, 720);
        require(events.size() == 3 && events.get(2) == Protocol.EVENT_FIRST_FRAME,
                "delayed video size must emit single EVENT_FIRST_FRAME, got " + events);

        // 6. Error suppresses EVENT_FIRST_FRAME even if prepared earlier.
        events.clear();
        node.configure(new DataInputStream(new ByteArrayInputStream(config("https://example.com/fail.mp4", false))));
        MediaPlayer mp6 = MediaPlayer.lastInstance;
        mp6.triggerPrepared();
        mp6.triggerError(1, -1004);
        mp6.triggerInfo(MediaPlayer.MEDIA_INFO_VIDEO_RENDERING_START, 0);
        texture.timestamp++;
        node.onSurfaceTextureUpdated(texture);
        require(events.size() == 3 && events.get(2) == Protocol.EVENT_ERROR,
                "failed source must not emit EVENT_FIRST_FRAME, got " + events);

        // 7. Destroyed node suppresses EVENT_FIRST_FRAME.
        events.clear();
        node.configure(new DataInputStream(new ByteArrayInputStream(config("https://example.com/disposed.mp4", false))));
        MediaPlayer mp7 = MediaPlayer.lastInstance;
        mp7.triggerPrepared();
        node.destroy();
        mp7.triggerInfo(MediaPlayer.MEDIA_INFO_VIDEO_RENDERING_START, 0);
        texture.timestamp++;
        node.onSurfaceTextureUpdated(texture);
        require(events.size() == 2 && events.get(1) == Protocol.EVENT_LOAD,
                "destroyed node must not emit EVENT_FIRST_FRAME, got " + events);
    }
}
