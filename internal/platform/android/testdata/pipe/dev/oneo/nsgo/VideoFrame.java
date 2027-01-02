package dev.oneo.nsgo;

final class VideoFrame {
    interface Reporter { void report(byte[] reply); }
    static void handle(byte[] request, Reporter reporter) { reporter.report(request); }
}
