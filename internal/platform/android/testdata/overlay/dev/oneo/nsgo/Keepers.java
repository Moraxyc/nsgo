package dev.oneo.nsgo;

/** The other services that keep a view without an activity, none running. */
final class RecordingService {
    static boolean active(Object engine) { return false; }
}

final class VoiceSession {
    static boolean active(Object engine) { return false; }
}

final class DataSyncService {
    static boolean active(Object engine) { return false; }
}

final class MediaPlaybackService {
    static boolean publishes(Object engine) { return false; }
}
