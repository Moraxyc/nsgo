package android.graphics;

public class SurfaceTexture {
    public boolean released;

    public void release() { released = true; }
}
