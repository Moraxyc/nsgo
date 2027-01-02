package android.graphics;

/** A view's matrix that only scales, around its left top. */
public class Matrix {
    public float scale = 1;

    public void mapPoints(float[] p) {
        for (int i = 0; i < p.length; i++) p[i] *= scale;
    }
}
