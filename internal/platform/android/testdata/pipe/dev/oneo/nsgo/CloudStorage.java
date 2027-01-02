package dev.oneo.nsgo;

import android.app.Activity;

/** Answers whether it was given an activity. */
final class CloudStorage {
    interface Reporter { void report(byte[] json); }
    static void handle(Activity activity, byte[] payload, Reporter reporter) {
        reporter.report(new byte[] {(byte) (activity == null ? 0 : 1)});
    }
}
