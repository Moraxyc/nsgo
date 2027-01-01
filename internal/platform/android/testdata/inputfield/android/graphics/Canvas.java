package android.graphics;

public class Canvas {
    public int save() { return 1; }
    public void restoreToCount(int count) {}
    public boolean clipRect(int left, int top, int right, int bottom) { return true; }
}
