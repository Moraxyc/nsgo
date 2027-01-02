package android.graphics;

public class SurfaceTexture {
    public boolean released;
    /** The picture's, which a test sets as a frame arrives. */
    public long timestamp;

    public long getTimestamp() { return timestamp; }

    public void release() { released = true; }
}
