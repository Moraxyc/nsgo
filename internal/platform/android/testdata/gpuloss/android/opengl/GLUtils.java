package android.opengl;

import android.graphics.Bitmap;

public final class GLUtils {
    public static void texImage2D(int target, int level, Bitmap bitmap, int border) {
        GLES30.recordTexAlloc();
    }
    public static void texSubImage2D(int target, int level, int x, int y, Bitmap bitmap, int format, int type) {
        GLES30.recordTexUpload();
    }
}
