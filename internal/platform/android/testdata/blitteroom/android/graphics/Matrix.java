package android.graphics;

public class Matrix {
    public static final int MSCALE_X = 0;
    public static final int MSKEW_X = 1;
    public static final int MTRANS_X = 2;
    public static final int MSKEW_Y = 3;
    public static final int MSCALE_Y = 4;
    public static final int MTRANS_Y = 5;
    public void setScale(float sx, float sy) {}
    public boolean preConcat(Matrix other) { return true; }
    public void getValues(float[] values) {
        values[MSCALE_X] = 1f;
        values[MSCALE_Y] = 1f;
    }
}
