package dev.oneo.nsgo;

import android.app.Activity;
import android.content.Context;
import android.content.pm.PackageManager;
import android.os.Build;
import android.os.Bundle;
import android.speech.RecognizerIntent;
import android.speech.SpeechRecognizer;
import java.util.ArrayList;
import java.util.Arrays;
import java.util.List;
import java.util.function.Consumer;

/** Exercises the real Speech.java on the JVM against minimal Android speech stubs. */
public final class SpeechCheck {
    private static final class TestHost implements Speech.Host {
        final Activity act;
        boolean hasActivity = true;
        final List<String> events = new ArrayList<>();
        Consumer<Boolean> pendingPrompt;

        TestHost(Activity act) {
            this.act = act;
        }

        @Override public Context context() { return act; }

        @Override public boolean askPermission(Consumer<Boolean> answered) {
            if (!hasActivity) return false;
            act.requestPermissions(new String[] {Speech.PERMISSION}, Speech.PERMISSION_REQUEST);
            pendingPrompt = answered;
            return true;
        }

        void answerPrompt(boolean granted) {
            Consumer<Boolean> p = pendingPrompt;
            pendingPrompt = null;
            if (p != null) p.accept(granted);
        }

        @Override public void answer(int surface, long count, int phase, String text, boolean finalResult, String error) {
            events.add(surface + ":" + count + ":" + phase + ":" + text + ":" + finalResult + ":" + error);
        }
    }

    public static void main(String[] args) {
        availability();
        missingManifestPermission();
        permissionPromptFlow();
        viewlessSpeech();
        stopWhileWaitingPermission();
        abortAndReplace();
        errorMapping();
    }

    private static void availability() {
        Activity act = new Activity();
        SpeechRecognizer.recognitionAvailable = false;
        SpeechRecognizer.onDeviceAvailable = false;
        check(!Speech.available(act), "expected unavailable");

        SpeechRecognizer.onDeviceAvailable = true;
        Build.VERSION.SDK_INT = 30;
        check(!Speech.available(act), "on-device requires API 31+");
        Build.VERSION.SDK_INT = 31;
        check(Speech.available(act), "expected on-device available on API 31+");

        SpeechRecognizer.recognitionAvailable = true;
        SpeechRecognizer.onDeviceAvailable = false;
        check(Speech.available(act), "expected cloud recognition available");
    }

    private static void missingManifestPermission() {
        SpeechRecognizer.recognitionAvailable = true;
        SpeechRecognizer.onDeviceAvailable = false;
        Activity act = new Activity();
        act.pm.info.requestedPermissions = new String[] {"android.permission.INTERNET"};
        TestHost host = new TestHost(act);
        Speech speech = new Speech(host);
        speech.handle(0, 1, Speech.START, "en-US", true);
        check(act.requestCalls == 0, "should not prompt when manifest omits RECORD_AUDIO");
        check(host.events.equals(Arrays.asList("0:1:2::false:not-allowed")), "events=" + host.events);
    }

    private static void permissionPromptFlow() {
        Activity act = new Activity();
        act.pm.info.requestedPermissions = new String[] {Speech.PERMISSION};
        act.selfPermission = PackageManager.PERMISSION_DENIED;
        TestHost host = new TestHost(act);
        Speech speech = new Speech(host);

        // Denied permission ends not-allowed.
        speech.handle(0, 2, Speech.START, "en-US", true);
        check(act.requestCalls == 1 && act.requestedCode == Speech.PERMISSION_REQUEST, "expected permission prompt");
        host.answerPrompt(false);
        check(host.events.equals(Arrays.asList("0:2:2::false:not-allowed")), "denied events=" + host.events);

        // Granted permission starts recognizer, reports ready, partial, stop, final, end.
        host.events.clear();
        speech.handle(0, 3, Speech.START, "en-US", true);
        check(act.requestCalls == 2, "expected second prompt");
        act.selfPermission = PackageManager.PERMISSION_GRANTED;
        host.answerPrompt(true);
        SpeechRecognizer rec = SpeechRecognizer.lastCreated;
        check(rec != null && rec.starts == 1, "recognizer did not start");
        check("en-US".equals(rec.lastIntent.extras.get(RecognizerIntent.EXTRA_LANGUAGE)), "lang=" + rec.lastIntent.extras);
        check(Boolean.TRUE.equals(rec.lastIntent.extras.get(RecognizerIntent.EXTRA_PARTIAL_RESULTS)), "interim=" + rec.lastIntent.extras);

        rec.listener.onReadyForSpeech(new Bundle());
        rec.listener.onPartialResults(bundleOf("hello"));
        speech.handle(0, 3, Speech.STOP, "", false);
        check(rec.stops == 1, "stopListening not called");
        rec.listener.onResults(bundleOf("hello world"));
        check(rec.destroys == 1, "recognizer not destroyed");
        check(host.events.equals(Arrays.asList(
                "0:3:0::false:",
                "0:3:1:hello:false:",
                "0:3:1:hello world:true:",
                "0:3:2:hello world:false:"
        )), "full events=" + host.events);

        // Interim: false suppresses partial results.
        host.events.clear();
        speech.handle(0, 4, Speech.START, "ja-JP", false);
        SpeechRecognizer rec4 = SpeechRecognizer.lastCreated;
        rec4.listener.onReadyForSpeech(new Bundle());
        rec4.listener.onPartialResults(bundleOf("ignored"));
        rec4.listener.onResults(bundleOf("final text"));
        check(host.events.equals(Arrays.asList(
                "0:4:0::false:",
                "0:4:1:final text:true:",
                "0:4:2:final text:false:"
        )), "non-interim events=" + host.events);
    }

    private static void viewlessSpeech() {
        Activity act = new Activity();
        act.pm.info.requestedPermissions = new String[] {Speech.PERMISSION};
        act.selfPermission = PackageManager.PERMISSION_DENIED;
        TestHost host = new TestHost(act);
        host.hasActivity = false;
        Speech speech = new Speech(host);

        // Without an activity and without RECORD_AUDIO, fails immediately with not-allowed.
        speech.handle(7, 10, Speech.START, "en-US", false);
        check(act.requestCalls == 0, "should not prompt without an activity");
        check(host.events.equals(Arrays.asList("7:10:2::false:not-allowed")), "viewless ungranted=" + host.events);

        // Without an activity once RECORD_AUDIO is granted, recognizes speech on the application context.
        host.events.clear();
        act.selfPermission = PackageManager.PERMISSION_GRANTED;
        speech.handle(7, 11, Speech.START, "en-US", false);
        SpeechRecognizer rec = SpeechRecognizer.lastCreated;
        check(rec != null && rec.starts == 1, "viewless recognizer did not start");
        rec.listener.onReadyForSpeech(new Bundle());
        rec.listener.onResults(bundleOf("from background"));
        check(host.events.equals(Arrays.asList(
                "7:11:0::false:",
                "7:11:1:from background:true:",
                "7:11:2:from background:false:"
        )), "viewless granted=" + host.events);
    }

    private static void stopWhileWaitingPermission() {
        Activity act = new Activity();
        act.pm.info.requestedPermissions = new String[] {Speech.PERMISSION};
        act.selfPermission = PackageManager.PERMISSION_DENIED;
        TestHost host = new TestHost(act);
        Speech speech = new Speech(host);
        SpeechRecognizer.lastCreated = null;

        speech.handle(0, 5, Speech.START, "", true);
        speech.handle(0, 5, Speech.STOP, "", false);
        host.answerPrompt(true);
        check(SpeechRecognizer.lastCreated == null, "late grant started stopped session");
        check(host.events.equals(Arrays.asList("0:5:2::false:")), "stop while waiting=" + host.events);
    }

    private static void abortAndReplace() {
        Activity act = new Activity();
        act.pm.info.requestedPermissions = new String[] {Speech.PERMISSION};
        act.selfPermission = PackageManager.PERMISSION_GRANTED;
        TestHost host = new TestHost(act);
        Speech speech = new Speech(host);

        speech.handle(0, 6, Speech.START, "", true);
        SpeechRecognizer rec6 = SpeechRecognizer.lastCreated;
        speech.handle(0, 6, Speech.ABORT, "", false);
        check(rec6.cancels == 1 && rec6.destroys == 1, "abort did not teardown");
        check(host.events.isEmpty(), "abort emitted events=" + host.events);

        speech.handle(0, 7, Speech.START, "", true);
        SpeechRecognizer rec7 = SpeechRecognizer.lastCreated;
        speech.handle(0, 8, Speech.START, "", true);
        SpeechRecognizer rec8 = SpeechRecognizer.lastCreated;
        check(rec7.cancels == 1 && rec7.destroys == 1, "replacement did not teardown old");
        speech.close();
        check(rec8.cancels == 1 && rec8.destroys == 1, "close did not teardown");
    }

    private static void errorMapping() {
        check("audio-capture".equals(Speech.mapError(SpeechRecognizer.ERROR_AUDIO)), "ERROR_AUDIO");
        check("not-allowed".equals(Speech.mapError(SpeechRecognizer.ERROR_INSUFFICIENT_PERMISSIONS)), "ERROR_INSUFFICIENT_PERMISSIONS");
        check("network".equals(Speech.mapError(SpeechRecognizer.ERROR_NETWORK)), "ERROR_NETWORK");
        check("network".equals(Speech.mapError(SpeechRecognizer.ERROR_NETWORK_TIMEOUT)), "ERROR_NETWORK_TIMEOUT");
        check("network".equals(Speech.mapError(SpeechRecognizer.ERROR_SERVER)), "ERROR_SERVER");
        check("network".equals(Speech.mapError(SpeechRecognizer.ERROR_SERVER_DISCONNECTED)), "ERROR_SERVER_DISCONNECTED");
        check("no-speech".equals(Speech.mapError(SpeechRecognizer.ERROR_NO_MATCH)), "ERROR_NO_MATCH");
        check("no-speech".equals(Speech.mapError(SpeechRecognizer.ERROR_SPEECH_TIMEOUT)), "ERROR_SPEECH_TIMEOUT");
        check("language-not-supported".equals(Speech.mapError(SpeechRecognizer.ERROR_LANGUAGE_NOT_SUPPORTED)), "ERROR_LANGUAGE_NOT_SUPPORTED");
        check("language-not-supported".equals(Speech.mapError(SpeechRecognizer.ERROR_LANGUAGE_UNAVAILABLE)), "ERROR_LANGUAGE_UNAVAILABLE");
        check("failed".equals(Speech.mapError(SpeechRecognizer.ERROR_CLIENT)), "ERROR_CLIENT");
        check("failed".equals(Speech.mapError(SpeechRecognizer.ERROR_RECOGNIZER_BUSY)), "ERROR_RECOGNIZER_BUSY");
    }

    private static Bundle bundleOf(String... items) {
        Bundle b = new Bundle();
        b.putStringArrayList(SpeechRecognizer.RESULTS_RECOGNITION, new ArrayList<>(Arrays.asList(items)));
        return b;
    }

    private static void check(boolean ok, String msg) {
        if (!ok) throw new AssertionError(msg);
    }
}
