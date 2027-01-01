package dev.oneo.nsgo;

final class ShaderPicture {
    static int resetCalls;
    int width, height, texture;
    volatile boolean outOfMemory;
    static void resetGL() {
        resetCalls++;
    }
}
