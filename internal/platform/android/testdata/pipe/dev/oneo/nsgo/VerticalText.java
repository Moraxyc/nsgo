package dev.oneo.nsgo;

final class VerticalText {
    static final class Layout {
        final float width, height;

        Layout(float width, float height) {
            this.width = width;
            this.height = height;
        }

        float[][] lines() { return new float[][]{{0, 0, height}}; }
        byte[] carets(float density) { return new byte[0]; }
    }
}
