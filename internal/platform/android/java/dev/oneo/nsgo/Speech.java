package dev.oneo.nsgo;

import android.content.Context;
import android.content.Intent;
import android.content.pm.PackageManager;
import android.os.Build;
import android.os.Bundle;
import android.speech.RecognitionListener;
import android.speech.RecognizerIntent;
import android.speech.SpeechRecognizer;
import android.util.Log;
import java.util.ArrayList;
import java.util.Arrays;
import java.util.function.Consumer;

/**
 * Recognizing speech through Android's SpeechRecognizer, as core's StartSpeech: one session per engine at a time, a new one aborting the one before. Works with only the application context once RECORD_AUDIO is granted; requests RECORD_AUDIO through Host.askPermission when declared in the manifest and not yet granted, ending not-allowed without an activity or without RECORD_AUDIO in the manifest. Its state is the main thread's.
 */
final class Speech {
    static final int PERMISSION_REQUEST = 0x6e7f;
    static final String PERMISSION = "android.permission.RECORD_AUDIO";

    // What ITEM_SPEECH asks, as driver.SpeechCommand.
    static final int START = 0, STOP = 1, ABORT = 2;
    // What EVENT_SPEECH reports, as driver.SpeechPhase.
    static final int STARTED = 0, RESULT = 1, ENDED = 2;

    interface Host {
        Context context();
        /** Asks the user for RECORD_AUDIO; returns false without a usable activity. */
        boolean askPermission(Consumer<Boolean> answered);
        void answer(int surface, long count, int phase, String text, boolean finalResult, String error);
    }

    private final Host host;
    private Session current;

    private static final class Session {
        final int surface;
        final long count;
        final String lang;
        final boolean interim;
        SpeechRecognizer recognizer;
        String text = "";
        boolean started;
        boolean waitingPermission;
        boolean done;

        Session(int surface, long count, String lang, boolean interim) {
            this.surface = surface;
            this.count = count;
            this.lang = lang == null ? "" : lang;
            this.interim = interim;
        }
    }

    Speech(Host host) {
        this.host = host;
    }

    /**
     * Whether the device has a speech recognition service, which Environment.Speech reports; an app targeting API 30 or later sees the RecognitionService only with the query the runtime's manifest declares.
     */
    static boolean available(Context context) {
        try {
            if (SpeechRecognizer.isRecognitionAvailable(context)) return true;
            return Build.VERSION.SDK_INT >= 31 && SpeechRecognizer.isOnDeviceRecognitionAvailable(context);
        } catch (RuntimeException e) {
            return false;
        }
    }

    private static boolean declaresRecordAudio(Context context) {
        try {
            String[] asked = context.getPackageManager()
                    .getPackageInfo(context.getPackageName(), PackageManager.GET_PERMISSIONS)
                    .requestedPermissions;
            return asked != null && Arrays.asList(asked).contains(PERMISSION);
        } catch (PackageManager.NameNotFoundException e) {
            return false;
        }
    }

    /** Carries out ITEM_SPEECH count of surface, on the main thread. */
    void handle(int surface, long count, int command, String lang, boolean interim) {
        switch (command) {
            case START: {
                if (current != null) teardown(current);
                Session s = new Session(surface, count, lang, interim);
                current = s;
                Context ctx = host.context();
                if (!available(ctx)) {
                    finish(s, "unavailable");
                    return;
                }
                if (!declaresRecordAudio(ctx)) {
                    Log.w("NSGo", "nsgo: speech needs android.permission.RECORD_AUDIO in the app's manifest (nsgo.yaml's android.permissions)");
                    finish(s, "not-allowed");
                    return;
                }
                if (ctx.checkSelfPermission(PERMISSION) != PackageManager.PERMISSION_GRANTED) {
                    s.waitingPermission = true;
                    boolean asked = host.askPermission(answered -> {
                        if (s.done || current != s) return;
                        s.waitingPermission = false;
                        if (!answered || ctx.checkSelfPermission(PERMISSION) != PackageManager.PERMISSION_GRANTED) {
                            finish(s, "not-allowed");
                            return;
                        }
                        begin(s);
                    });
                    if (!asked) {
                        s.waitingPermission = false;
                        finish(s, "not-allowed");
                    }
                    return;
                }
                begin(s);
                break;
            }
            case STOP: {
                Session s = current;
                if (s == null || s.surface != surface || s.count != count || s.done) return;
                if (s.waitingPermission || s.recognizer == null) {
                    finish(s, "");
                    return;
                }
                try {
                    s.recognizer.stopListening();
                } catch (RuntimeException e) {
                    finish(s, "");
                }
                break;
            }
            case ABORT: {
                Session s = current;
                if (s != null && s.surface == surface && s.count == count) {
                    teardown(s);
                }
                break;
            }
        }
    }

    /** Tears down any active session when the engine ends. */
    void close() {
        if (current != null) {
            teardown(current);
        }
    }

    private void begin(Session s) {
        if (s.done || current != s) return;
        Context ctx = host.context();
        SpeechRecognizer recognizer = createRecognizer(ctx);
        if (recognizer == null) {
            finish(s, "unavailable");
            return;
        }
        s.recognizer = recognizer;
        recognizer.setRecognitionListener(new RecognitionListener() {
            @Override public void onReadyForSpeech(Bundle params) {
                markStarted(s);
            }

            @Override public void onBeginningOfSpeech() {
                markStarted(s);
            }

            @Override public void onRmsChanged(float rmsdB) {}

            @Override public void onBufferReceived(byte[] buffer) {}

            @Override public void onEndOfSpeech() {}

            @Override public void onError(int error) {
                if (s.done || current != s) return;
                finish(s, mapError(error));
            }

            @Override public void onResults(Bundle results) {
                if (s.done || current != s) return;
                String text = bestResult(results);
                if (!text.isEmpty()) {
                    s.text = text;
                    host.answer(s.surface, s.count, RESULT, text, true, "");
                    finish(s, "");
                } else if (!s.text.isEmpty()) {
                    host.answer(s.surface, s.count, RESULT, s.text, true, "");
                    finish(s, "");
                } else {
                    finish(s, "no-speech");
                }
            }

            @Override public void onPartialResults(Bundle partialResults) {
                if (s.done || current != s || !s.interim) return;
                String text = bestResult(partialResults);
                if (text.isEmpty()) return;
                s.text = text;
                host.answer(s.surface, s.count, RESULT, text, false, "");
            }

            @Override public void onEvent(int eventType, Bundle params) {}
        });

        Intent intent = new Intent(RecognizerIntent.ACTION_RECOGNIZE_SPEECH);
        intent.putExtra(RecognizerIntent.EXTRA_LANGUAGE_MODEL, RecognizerIntent.LANGUAGE_MODEL_FREE_FORM);
        intent.putExtra(RecognizerIntent.EXTRA_PARTIAL_RESULTS, s.interim);
        intent.putExtra(RecognizerIntent.EXTRA_MAX_RESULTS, 1);
        if (!s.lang.isEmpty()) {
            intent.putExtra(RecognizerIntent.EXTRA_LANGUAGE, s.lang);
        }
        try {
            recognizer.startListening(intent);
        } catch (SecurityException e) {
            finish(s, "not-allowed");
        } catch (RuntimeException e) {
            finish(s, "failed");
        }
    }

    private static SpeechRecognizer createRecognizer(Context ctx) {
        try {
            if (SpeechRecognizer.isRecognitionAvailable(ctx)) {
                return SpeechRecognizer.createSpeechRecognizer(ctx);
            }
            if (Build.VERSION.SDK_INT >= 31 && SpeechRecognizer.isOnDeviceRecognitionAvailable(ctx)) {
                return SpeechRecognizer.createOnDeviceSpeechRecognizer(ctx);
            }
        } catch (RuntimeException ignored) {}
        return null;
    }

    private void markStarted(Session s) {
        if (s.done || current != s || s.started) return;
        s.started = true;
        host.answer(s.surface, s.count, STARTED, "", false, "");
    }

    private void finish(Session s, String error) {
        if (s.done) return;
        String text = s.text;
        teardown(s);
        host.answer(s.surface, s.count, ENDED, text, false, error);
    }

    private void teardown(Session s) {
        s.done = true;
        s.waitingPermission = false;
        if (current == s) current = null;
        if (s.recognizer != null) {
            SpeechRecognizer r = s.recognizer;
            s.recognizer = null;
            try {
                r.setRecognitionListener(null);
                r.cancel();
                r.destroy();
            } catch (RuntimeException ignored) {}
        }
    }

    /** Extracts the highest-ranked non-empty transcript from a RecognitionListener Bundle. */
    static String bestResult(Bundle results) {
        if (results == null) return "";
        ArrayList<String> matches = results.getStringArrayList(SpeechRecognizer.RESULTS_RECOGNITION);
        if (matches == null) return "";
        for (String match : matches) {
            if (match != null && !match.isEmpty()) return match;
        }
        return "";
    }

    /** Maps a SpeechRecognizer.ERROR_* code to driver's Web Speech API error name. */
    static String mapError(int error) {
        switch (error) {
            case SpeechRecognizer.ERROR_AUDIO:
                return "audio-capture";
            case SpeechRecognizer.ERROR_INSUFFICIENT_PERMISSIONS:
                return "not-allowed";
            case SpeechRecognizer.ERROR_NETWORK:
            case SpeechRecognizer.ERROR_NETWORK_TIMEOUT:
            case SpeechRecognizer.ERROR_SERVER:
            case SpeechRecognizer.ERROR_SERVER_DISCONNECTED:
                return "network";
            case SpeechRecognizer.ERROR_NO_MATCH:
            case SpeechRecognizer.ERROR_SPEECH_TIMEOUT:
                return "no-speech";
            case SpeechRecognizer.ERROR_LANGUAGE_NOT_SUPPORTED:
            case SpeechRecognizer.ERROR_LANGUAGE_UNAVAILABLE:
                return "language-not-supported";
            default:
                return "failed";
        }
    }
}
