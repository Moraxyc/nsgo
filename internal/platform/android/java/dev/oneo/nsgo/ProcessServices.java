package dev.oneo.nsgo;

import android.app.Activity;
import android.content.Context;
import android.content.Intent;
import android.content.pm.PackageManager;
import android.media.AudioDeviceCallback;
import android.media.AudioDeviceInfo;
import android.media.AudioManager;
import android.net.Uri;
import android.os.Build;
import android.os.Handler;
import android.os.Looper;
import android.provider.Settings;
import android.util.Log;
import android.view.View;
import java.io.ByteArrayInputStream;
import java.io.DataInputStream;
import java.io.IOException;
import java.nio.charset.StandardCharsets;
import java.util.ArrayList;
import java.util.Arrays;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import java.util.function.Consumer;
import org.json.JSONException;
import org.json.JSONObject;

/**
 * The system services and one-time requests an engine's process uses whether a view is attached or not: notifications, Now Playing, the microphone, cameras, PCM output, audio players and sounds, local discovery, sensors, speech recognition, speaking, permissions, biometrics, video frames, Play Games, cloud storage, and Activity-scoped requests. Their state is the engine's, so a service a view started goes on without it, and it holds only the application's context. A request answers once, to the surface that asked; what only an activity can do, such as asking the user for a permission, biometric authentication, pickers, saving, sharing or opening a URL, fails at once without one.
 */
final class ProcessServices {
    private static final String TAG = "nsgo";
    /** Request code for SavePhoto/SaveVideo WRITE_EXTERNAL_STORAGE prompt on API <= 28. */
    static final int SAVE_MEDIA_PERMISSION_REQUEST = 0x6e83;

    private final NsgoEngine engine;
    private final Context context;
    private final Handler main = new Handler(Looper.getMainLooper());
    private volatile boolean closed;

    // Made on the reader's thread as the app first uses them, under this.
    private AudioOutput audioOutputs;
    private CameraStream cameras;

    // On the UI thread.
    private final PermissionPrompts prompts = new PermissionPrompts();
    private NowPlaying nowPlaying;
    private ExecutorService artwork;
    private ExecutorService mediaIO;
    private AudioDeviceCallback microphones;
    /** The microphones' state the app last heard. */
    private String microphoneState;
    private Discovery discovery;
    private Audio audio;
    private Sensors sensors;
    private Speech speech;
    private Permissions systemPermissions;

    ProcessServices(NsgoEngine engine) {
        this.engine = engine;
        context = engine.applicationContext();
    }

    /** Tells the app of the microphones from now on, as its process starts. */
    void start() {
        main.post(this::watchMicrophones);
    }

    /** Releases per-surface resources when an overlay or secondary surface ends permanently. */
    void closeSurface(int surface) {
        post(() -> {
            if (discovery != null) discovery.closeSurface(surface);
            if (audio != null) audio.closeSurface(surface);
        });
    }

    /** Ends every service, as the app or its process ended; it is safe to call twice, from any thread. */
    void close() {
        synchronized (this) {
            if (closed) return;
            closed = true;
            if (audioOutputs != null) audioOutputs.closeAll();
            if (cameras != null) cameras.closeAll();
        }
        main.post(() -> {
            prompts.close();
            if (nowPlaying != null) nowPlaying.release();
            nowPlaying = null;
            if (artwork != null) artwork.shutdownNow();
            if (mediaIO != null) mediaIO.shutdownNow();
            if (microphones != null) context.getSystemService(AudioManager.class).unregisterAudioDeviceCallback(microphones);
            microphones = null;
            if (discovery != null) discovery.close();
            discovery = null;
            if (audio != null) audio.close();
            audio = null;
            if (sensors != null) sensors.close();
            sensors = null;
            if (speech != null) speech.close();
            speech = null;
            Speaker.releaseOwner(engine);
            if (systemPermissions != null) systemPermissions.clear();
            systemPermissions = null;
        });
    }

    /** Takes a message on the engine's reader thread, and reports whether it is for a service of the process. */
    boolean message(int kind, byte[] payload) {
        if (kind == Protocol.RECORDING) {
            recording(payload);
            return true;
        }
        if (kind != Protocol.EXTENDED || payload.length == 0) return false;
        DataInputStream in = new DataInputStream(new ByteArrayInputStream(payload, 1, payload.length - 1));
        try {
            return extended(payload[0] & 0xff, in, payload);
        } catch (IOException e) {
            Log.w(TAG, "invalid service message from app", e);
            return true;
        }
    }

    /** Takes a message of an extended kind, whose body in reads, after the kind in payload. */
    private boolean extended(int kind, DataInputStream in, byte[] payload) throws IOException {
        switch (kind) {
            case Protocol.EXT_VIDEO_FRAME:
                VideoFrame.handle(body(payload), reply -> engine.write(Protocol.VIDEO_FRAME_REPLY, reply));
                return true;
            case Protocol.EXT_GAME_SERVICES:
                GameServices.handle(engine.currentActivityFor(0), body(payload), report -> engine.write(Protocol.GAME_SERVICES_REPORT, report));
                return true;
            case Protocol.EXT_CLOUD_STORAGE:
                CloudStorage.handle(engine.currentActivityFor(0), body(payload), report -> engine.write(Protocol.CLOUD_STORAGE_REPORT, report));
                return true;
            case Protocol.EXT_NOW_PLAYING:
                post(() -> nowPlaying(body(payload)));
                return true;
            case Protocol.EXT_NOTIFICATION:
                showNotification(in.readInt(), in, true);
                return true;
            case Protocol.EXT_NOTIFICATION_COMMAND:
                notificationCommand(in);
                return true;
            case Protocol.EXT_DISCOVERY: {
                int surface = in.readInt();
                byte[] rest = Arrays.copyOfRange(payload, 5, payload.length);
                post(() -> discovery().request(surface, new DataInputStream(new ByteArrayInputStream(rest))));
                return true;
            }
            case Protocol.EXT_AUDIO_OBSERVE: {
                int surface = in.readInt();
                post(() -> audio().observe(surface));
                return true;
            }
            case Protocol.EXT_AUDIO_FILE: {
                int surface = in.readInt(), id = in.readInt();
                String path = Protocol.readString(in);
                String code = Protocol.readString(in), reason = Protocol.readString(in);
                post(() -> { if (audio != null) audio.file(surface, id, path, code, reason); });
                return true;
            }
            case Protocol.EXT_SERVICE_ITEM: {
                int surface = in.readInt();
                int item = in.readUnsignedByte();
                byte[] itemBody = Arrays.copyOfRange(payload, 6, payload.length);
                post(() -> serviceItem(surface, item, itemBody));
                return true;
            }
            case Protocol.EXT_AUDIO_OUTPUT:
                synchronized (this) {
                    if (closed) return true;
                    if (audioOutputs == null) audioOutputs = new AudioOutput(context, engine::write);
                }
                audioOutputs.message(in);
                return true;
            case Protocol.EXT_CAMERA:
                synchronized (this) {
                    if (closed) return true;
                    if (cameras == null) {
                        cameras = new CameraStream(context, () -> engine.currentActivityFor(0),
                                answered -> ask(CameraStream.PERMISSION_REQUEST, new String[] {Services.CAMERA_PERMISSION}, answered), engine::write);
                    }
                }
                cameras.message(in);
                return true;
            default:
                return false;
        }
    }

    private static byte[] body(byte[] payload) {
        return Arrays.copyOfRange(payload, 1, payload.length);
    }

    /** Runs work on the UI thread unless the services end before. */
    private void post(Runnable work) {
        main.post(() -> {
            if (!closed) work.run();
        });
    }

    private void answerEvent(int surface, int kind, long count, String text, int index, String data, boolean finished) {
        engine.write(Protocol.EVENT, Protocol.serviceEvent(surface, kind, count, text, index, data, finished));
    }

    private void nowPlaying(byte[] body) {
        if (nowPlaying == null) {
            artwork = Executors.newSingleThreadExecutor(r -> {
                Thread t = new Thread(r, "nsgo-artwork");
                t.setDaemon(true);
                return t;
            });
            nowPlaying = new NowPlaying(context, engine, main, artwork, engine::write);
        }
        nowPlaying.handle(body);
    }

    private Discovery discovery() {
        if (discovery == null) discovery = new Discovery(context, main, engine::write);
        return discovery;
    }

    private Audio audio() {
        if (audio == null) audio = new Audio(context, engine::write);
        return audio;
    }

    /** Runs an audio command for surface on the UI thread. */
    void audioCommand(int surface, boolean playbackAllowed, DataInputStream in) throws IOException {
        if (closed) return;
        audio().command(surface, playbackAllowed, engine.hasFeature(Protocol.FEAT_SOUND_REGION),
                engine.hasFeature(Protocol.FEAT_AUDIO_MICROS), in);
    }

    /** Pauses surface's audio players on the UI thread when its view hides or detaches. */
    void pauseAudio(int surface) {
        if (audio != null) audio.pauseSurface(surface);
    }

    /** Refreshes whether another app's music is active on the UI thread. */
    void refreshOtherAudio() {
        if (audio != null) audio.refreshOtherAudio();
    }

    private Sensors sensors() {
        if (sensors == null) {
            sensors = new Sensors(context, this::activity,
                    (perms, answered) -> ask(Sensors.PERMISSION_REQUEST, perms, answered),
                    engine, engine::sensorBackgroundEnded);
        }
        return sensors;
    }

    /** Runs a sensor request on the UI thread. */
    void sensorCommand(DataInputStream in) throws IOException {
        if (closed) return;
        sensors().handle(in);
    }

    /** Reports whether a background location or motion foreground service is active. */
    boolean hasBackgroundSensors() {
        return sensors != null && sensors.hasBackground();
    }

    private Speech speech() {
        if (speech == null) {
            speech = new Speech(new Speech.Host() {
                @Override public Context context() { return context; }
                @Override public boolean askPermission(Consumer<Boolean> answered) {
                    return ask(Speech.PERMISSION_REQUEST, new String[] {Speech.PERMISSION}, answered);
                }
                @Override public void answer(int surface, long count, int phase, String text, boolean finalResult, String error) {
                    answerEvent(surface, Protocol.EVENT_SPEECH, count, text, phase, error, finalResult);
                }
            });
        }
        return speech;
    }

    /** Runs a speech recognition command on the UI thread. */
    void speechCommand(int surface, long count, int command, String lang, boolean interim) {
        if (closed) return;
        speech().handle(surface, count, command, lang, interim);
    }

    /** Runs a text-to-speech command on the UI thread. */
    void speakCommand(int surface, long count, int command, String text, String lang, String voice, float rate, float pitch) {
        if (closed) return;
        Speaker.handle(context, engine, surface, count, command, text, lang, voice, rate, pitch,
                (s, c, stopped, error, voices) -> answerEvent(s, Protocol.EVENT_SPEAK, c, error, stopped ? 1 : 0, voices, false));
    }

    private Permissions systemPermissions() {
        if (systemPermissions == null) {
            systemPermissions = new Permissions(new Permissions.Host() {
                @Override public int sdkInt() { return Build.VERSION.SDK_INT; }

                @Override public boolean granted(String permission) {
                    return context.checkSelfPermission(permission) == PackageManager.PERMISSION_GRANTED;
                }

                @Override public boolean declared(String permission) {
                    try {
                        String[] requested = context.getPackageManager()
                                .getPackageInfo(context.getPackageName(), PackageManager.GET_PERMISSIONS)
                                .requestedPermissions;
                        return requested != null && Arrays.asList(requested).contains(permission);
                    } catch (PackageManager.NameNotFoundException e) {
                        return false;
                    }
                }

                @Override public boolean asked(String key) {
                    return context.getSharedPreferences(Permissions.PREFS, Context.MODE_PRIVATE).getBoolean(key, false);
                }

                @Override public void markAsked(String key) {
                    context.getSharedPreferences(Permissions.PREFS, Context.MODE_PRIVATE).edit().putBoolean(key, true).apply();
                }

                @Override public boolean request(String[] permissions) {
                    return ask(Permissions.PERMISSION_REQUEST, permissions, answered -> {
                        if (systemPermissions != null) {
                            systemPermissions.permissionResult(
                                    answered ? permissions : new String[0],
                                    answered ? new int[permissions.length] : new int[0]);
                        }
                    });
                }

                @Override public boolean openSettings() {
                    Activity a = activity();
                    if (a == null) return false;
                    Intent intent = new Intent(Settings.ACTION_APPLICATION_DETAILS_SETTINGS,
                            Uri.fromParts("package", context.getPackageName(), null));
                    try {
                        a.startActivity(intent);
                        return true;
                    } catch (RuntimeException e) {
                        Log.w(TAG, "the permission's setting does not open", e);
                        return false;
                    }
                }

                @Override public void warn(String message) {
                    Log.w(TAG, message);
                }
            });
        }
        return systemPermissions;
    }

    /** Runs a permission check/ask/settings command on the UI thread. */
    void permissionCommand(int surface, long count, int command, String name) {
        if (closed) return;
        systemPermissions().handle(count, command, name,
                (c, status, opened) -> answerEvent(surface, Protocol.EVENT_PERMISSION, c, "", status, "", opened));
    }

    /** Answers biometric or device-credential availability without an Activity, on the UI thread. */
    void biometricAvailability(int surface, long count, boolean deviceCredential) {
        if (closed) return;
        int result = deviceCredential
                ? (Biometrics.deviceCredentialAvailable(context) ? 1 : 0)
                : Biometrics.availability(context);
        answerEvent(surface, Protocol.EVENT_BIOMETRIC, count, "", result, "", false);
    }

    /** Authenticates with biometrics on an attached Activity, or answers BIOMETRIC_UNAVAILABLE at once without one. */
    void biometricAuthenticate(int surface, long count, String reason, boolean allowDeviceCredential) {
        if (closed) return;
        Biometrics.authenticate(context, activityFor(surface), reason, allowDeviceCredential,
                result -> answerEvent(surface, Protocol.EVENT_BIOMETRIC, count, "", result, "", false));
    }

    private void saveMedia(int surface, long count, boolean isVideo, String from, String name, String mime) {
        Consumer<Boolean> save = allowed -> {
            if (!allowed) {
                String denied = isVideo ? "video library access denied" : "photo library access denied";
                answerEvent(surface, Protocol.EVENT_FILES, count, denied, 0, "", false);
                return;
            }
            if (mediaIO == null) {
                mediaIO = Executors.newSingleThreadExecutor(r -> {
                    Thread t = new Thread(r, "nsgo-media-save");
                    t.setDaemon(true);
                    return t;
                });
            }
            mediaIO.execute(() -> {
                String error = "", uri = "";
                try {
                    Uri saved = isVideo
                            ? Services.saveVideo(context, from, name, mime)
                            : Services.savePhoto(context, from, name, mime);
                    uri = saved.toString();
                } catch (IOException | RuntimeException e) {
                    String msg = e.getMessage();
                    error = (msg != null && !msg.isEmpty()) ? msg : e.toString();
                }
                final String message = error, savedURI = uri;
                post(() -> answerEvent(surface, Protocol.EVENT_FILES, count, message, 0, savedURI, message.isEmpty()));
            });
        };
        String permission = android.Manifest.permission.WRITE_EXTERNAL_STORAGE;
        if (Build.VERSION.SDK_INT <= 28 && context.checkSelfPermission(permission) != PackageManager.PERMISSION_GRANTED) {
            boolean asking = ask(SAVE_MEDIA_PERMISSION_REQUEST, new String[] {permission}, answered ->
                    save.accept(answered && context.checkSelfPermission(permission) == PackageManager.PERMISSION_GRANTED));
            if (!asking) save.accept(false);
        } else {
            save.accept(true);
        }
    }

    /** Carries out one EXT_SERVICE_ITEM on the UI thread, answering at once when an activity-scoped request has no attached activity. */
    private void serviceItem(int surface, int item, byte[] body) {
        DataInputStream in = new DataInputStream(new ByteArrayInputStream(body));
        try {
            switch (item) {
                case Protocol.ITEM_AUDIO:
                    audioCommand(surface, engine.isAudioPlaybackAllowed(surface), in);
                    break;
                case Protocol.ITEM_SENSOR:
                    sensorCommand(in);
                    break;
                case Protocol.ITEM_SPEECH: {
                    long count = in.readInt() & 0xffffffffL;
                    int command = in.readUnsignedByte();
                    String lang = Protocol.readString(in);
                    boolean interim = Protocol.flag(in.readUnsignedByte(), 0);
                    speechCommand(surface, count, command, lang, interim);
                    break;
                }
                case Protocol.ITEM_SPEAK: {
                    long count = in.readInt() & 0xffffffffL;
                    int command = in.readUnsignedByte();
                    String text = Protocol.readString(in), lang = Protocol.readString(in), voice = Protocol.readString(in);
                    float rate = in.readFloat(), pitch = in.readFloat();
                    speakCommand(surface, count, command, text, lang, voice, rate, pitch);
                    break;
                }
                case Protocol.ITEM_PERMISSION: {
                    long count = in.readInt() & 0xffffffffL;
                    int command = in.readUnsignedByte();
                    String name = Protocol.readString(in);
                    permissionCommand(surface, count, command, name);
                    break;
                }
                case Protocol.ITEM_BIOMETRIC_AVAILABILITY: {
                    long count = in.readInt() & 0xffffffffL;
                    boolean deviceCredential = in.available() > 0 && Protocol.flag(in.readUnsignedByte(), 0);
                    biometricAvailability(surface, count, deviceCredential);
                    break;
                }
                case Protocol.ITEM_BIOMETRIC_AUTHENTICATE: {
                    long count = in.readInt() & 0xffffffffL;
                    String reason = Protocol.readString(in);
                    boolean allowDeviceCredential = in.available() > 0 && Protocol.flag(in.readUnsignedByte(), 0);
                    biometricAuthenticate(surface, count, reason, allowDeviceCredential);
                    break;
                }
                case Protocol.ITEM_OVERLAY_PERMISSION: {
                    long count = in.readInt() & 0xffffffffL;
                    boolean ask = in.readUnsignedByte() != 0;
                    if (ask && engine.dispatchViewRequest(surface, item, body)) break;
                    answerEvent(surface, Protocol.EVENT_OVERLAY_PERMISSION, count, "", Overlays.permission(context), "", false);
                    break;
                }
                case Protocol.ITEM_CAN_INSTALL_PACKAGES: {
                    long count = in.readInt() & 0xffffffffL;
                    boolean allowed = context.getPackageManager().canRequestPackageInstalls();
                    answerEvent(surface, Protocol.EVENT_FILES, count, "", 0, "", allowed);
                    break;
                }
                case Protocol.ITEM_SAVE_PHOTO:
                case Protocol.ITEM_SAVE_VIDEO: {
                    long count = in.readInt() & 0xffffffffL;
                    String from = Protocol.readString(in), name = Protocol.readString(in), mime = Protocol.readString(in);
                    if (!from.isEmpty()) saveMedia(surface, count, item == Protocol.ITEM_SAVE_VIDEO, from, name, mime);
                    break;
                }
                case Protocol.ITEM_OPEN_URL: {
                    long count = in.readInt() & 0xffffffffL;
                    String url = Protocol.readString(in);
                    Activity a = activityFor(surface);
                    boolean opened = a != null && Services.openURL(a, url);
                    answerEvent(surface, Protocol.EVENT_OPEN_URL, count, "", 0, "", opened);
                    break;
                }
                case Protocol.ITEM_SHARE: {
                    long count = in.readInt() & 0xffffffffL;
                    String text = Protocol.readString(in);
                    int n = in.readInt();
                    String[] paths = new String[n], names = new String[n], mimes = new String[n];
                    for (int i = 0; i < n; i++) {
                        paths[i] = Protocol.readString(in);
                        names[i] = Protocol.readString(in);
                        mimes[i] = Protocol.readString(in);
                    }
                    Activity a = activityFor(surface);
                    String error = a != null ? Services.share(a, text, paths, names, mimes) : "no activity shows the share sheet";
                    answerEvent(surface, Protocol.EVENT_FILES, count, error, 0, "", error.isEmpty());
                    break;
                }
                case Protocol.ITEM_OPEN_FILE: {
                    long count = in.readInt() & 0xffffffffL;
                    String path = Protocol.readString(in), name = Protocol.readString(in), mime = Protocol.readString(in);
                    Activity a = activityFor(surface);
                    if (a == null) {
                        answerEvent(surface, Protocol.EVENT_FILES, count, "no activity opens files", 0, "", false);
                        break;
                    }
                    String[] error = {""};
                    boolean opened = Services.openFile(a, path, name, mime, error);
                    answerEvent(surface, Protocol.EVENT_FILES, count, error[0], 0, "", opened);
                    break;
                }
                case Protocol.ITEM_INSTALL_PACKAGE: {
                    long count = in.readInt() & 0xffffffffL;
                    String path = Protocol.readString(in), name = Protocol.readString(in);
                    Activity a = activityFor(surface);
                    String error = a != null ? Services.installPackage(a, path, name) : "no activity installs packages";
                    answerEvent(surface, Protocol.EVENT_FILES, count, error, 0, "", error.isEmpty());
                    break;
                }
                case Protocol.ITEM_INSTALL_SETTINGS: {
                    long count = in.readInt() & 0xffffffffL;
                    Activity a = activityFor(surface);
                    boolean opened = a != null && Services.installSettings(a);
                    answerEvent(surface, Protocol.EVENT_FILES, count, "", 0, "", opened);
                    break;
                }
                case Protocol.ITEM_PICK_IMAGES: {
                    if (engine.dispatchViewRequest(surface, item, body)) break;
                    long count = in.readInt() & 0xffffffffL;
                    answerEvent(surface, Protocol.EVENT_PICK, count, "no activity shows the photo picker", 0, "", false);
                    break;
                }
                case Protocol.ITEM_TAKE_PHOTO: {
                    if (engine.dispatchViewRequest(surface, item, body)) break;
                    long count = in.readInt() & 0xffffffffL;
                    answerEvent(surface, Protocol.EVENT_PICK, count, "no activity shows the camera", 0, "", false);
                    break;
                }
                case Protocol.ITEM_PICK_FILES:
                case Protocol.ITEM_PICK_DIRECTORIES: {
                    if (engine.dispatchViewRequest(surface, item, body)) break;
                    long count = in.readInt() & 0xffffffffL;
                    answerEvent(surface, Protocol.EVENT_FILES, count, "no activity shows documents", 0, "", false);
                    break;
                }
                case Protocol.ITEM_SAVE_FILE:
                case Protocol.ITEM_SAVE_FILE_PREFLIGHT: {
                    if (engine.dispatchViewRequest(surface, item, body)) break;
                    long count = in.readInt() & 0xffffffffL;
                    String from = Protocol.readString(in);
                    if (!from.isEmpty()) {
                        answerEvent(surface, Protocol.EVENT_FILES, count, "no activity shows documents", 0, "", false);
                    }
                    break;
                }
                case Protocol.ITEM_SAVE_PREFLIGHT_ANSWER:
                    engine.dispatchViewRequest(surface, item, body);
                    break;
                case Protocol.ITEM_AUTH_SESSION: {
                    if (engine.dispatchViewRequest(surface, item, body)) break;
                    long id = in.readInt() & 0xffffffffL;
                    int command = in.readUnsignedByte();
                    if (command == Protocol.AUTH_START) {
                        answerEvent(surface, Protocol.EVENT_AUTH_SESSION, id, "unavailable", Protocol.AUTH_ENDED,
                                "authentication needs a live Activity", false);
                    }
                    break;
                }
                default:
                    Log.w(TAG, "unknown service item " + item);
            }
        } catch (IOException e) {
            Log.w(TAG, "invalid service item " + item + " from app", e);
        }
    }

    // Permissions, on the UI thread.

    /** The attached activity that shows, else one that can show a prompt, else null. */
    private Activity activity() {
        Activity hidden = null;
        for (Activity a : engine.activities()) {
            if (!PermissionPrompts.usable(a)) continue;
            if (a.getWindow().getDecorView().getWindowVisibility() == View.VISIBLE) return a;
            if (hidden == null) hidden = a;
        }
        return hidden;
    }

    /** A usable attached activity for surface, falling back to any usable attached activity. */
    private Activity activityFor(int surface) {
        Activity a = engine.currentActivityFor(surface);
        return PermissionPrompts.usable(a) ? a : activity();
    }

    private boolean visible() {
        Activity a = activity();
        return a != null && a.getWindow().getDecorView().getWindowVisibility() == View.VISIBLE;
    }

    /** Asks the user for permissions, as PermissionPrompts.ask; false without an activity to ask from. */
    boolean ask(int request, String[] permissions, Consumer<Boolean> answered) {
        return !closed && prompts.ask(activity(), request, permissions, answered);
    }

    /** Hears an activity's prompt answered and reports whether its request code is one of the services'. */
    boolean permissionResult(int request, String[] permissions) {
        return permissionResult(request, permissions, permissions == null ? null : new int[permissions.length]);
    }

    /** Hears an activity's prompt answered with its results and reports whether its request code is one of the services'. */
    boolean permissionResult(int request, String[] permissions, int[] results) {
        switch (request) {
            case RecordingService.PERMISSION_REQUEST:
            case VoiceSession.PERMISSION_REQUEST:
            case CameraStream.PERMISSION_REQUEST:
            case Notifications.PERMISSION_REQUEST:
            case Permissions.PERMISSION_REQUEST:
            case Sensors.PERMISSION_REQUEST:
            case Speech.PERMISSION_REQUEST:
            case SAVE_MEDIA_PERMISSION_REQUEST:
                break;
            default:
                return false;
        }
        // Android asks for notifications once; a prompt another one kept from showing has no results.
        if (permissions != null && Arrays.asList(permissions).contains(Notifications.PERMISSION)) Notifications.markAsked(context);
        boolean answered = request != Permissions.PERMISSION_REQUEST
                || (permissions != null && results != null && permissions.length > 0 && results.length > 0);
        prompts.result(request, answered);
        return true;
    }

    // Notifications.

    /** Shows or schedules the notification in reads for surface, with its pictures after it if they are sent, on any thread. */
    void showNotification(int surface, DataInputStream in, boolean pictures) throws IOException {
        int count = in.readInt();
        String id = Protocol.readString(in), title = Protocol.readString(in), body = Protocol.readString(in);
        boolean silent = in.readUnsignedByte() != 0;
        long at = in.readLong();
        int repeat = in.readUnsignedByte();
        String actions = Protocol.readString(in), sound = Protocol.readString(in);
        byte[] icon = pictures ? Protocol.readBytes(in) : null, image = pictures ? Protocol.readBytes(in) : null;
        post(() -> {
            boolean shown = at == 0
                    ? Notifications.showNow(context, engine.currentActivityFor(surface), id, title, body, silent, actions, sound, icon, image)
                    : Notifications.schedule(context, id, title, body, silent, actions, sound, at, repeat, icon, image);
            engine.write(Protocol.EVENT, Protocol.notificationAnswer(surface, count, 0, shown));
        });
    }

    private void notificationCommand(DataInputStream in) throws IOException {
        int op = in.readUnsignedByte();
        switch (op) {
            case Protocol.NOTIFICATION_PERMISSION:
            case Protocol.NOTIFICATION_ASK: {
                int surface = in.readInt(), count = in.readInt();
                post(() -> notificationPermission(surface, count, op == Protocol.NOTIFICATION_ASK));
                break;
            }
            case Protocol.NOTIFICATION_CLOSE: {
                String id = Protocol.readString(in);
                post(() -> Notifications.close(context, id));
                break;
            }
            case Protocol.NOTIFICATION_BADGE: {
                int badge = in.readInt();
                post(() -> Notifications.badge = badge);
                break;
            }
            default:
                Log.w(TAG, "unknown notification command " + op);
        }
    }

    /** Answers whether the app may show notifications, once the user answered its prompt when ask is set and it was never shown. */
    void notificationPermission(int surface, int count, boolean ask) {
        Consumer<Boolean> answer = answered -> {
            // A permission callback may start a Live Activity at once, which reads the state this reports.
            engine.write(Protocol.LIVE_REPORT, LiveUpdates.state(context));
            engine.write(Protocol.EVENT, Protocol.notificationAnswer(surface, count, Notifications.permission(context), false));
        };
        if (ask && Notifications.needsPrompt(context)
                && ask(Notifications.PERMISSION_REQUEST, new String[] {Notifications.PERMISSION}, answer)) {
            return;
        }
        answer.accept(false);
    }

    // Package microphone's recordings and live captures (RecordingService).

    /** Takes a RECORDING message: a stop and the app's taking of an earlier recording go to the service at once, a start and an authorize to the UI thread. */
    private void recording(byte[] payload) {
        JSONObject m;
        try {
            m = new JSONObject(new String(payload, StandardCharsets.UTF_8));
        } catch (JSONException e) {
            Log.w(TAG, "invalid recording message from app");
            return;
        }
        long id = m.optLong("id");
        switch (m.optString("op")) {
            case "stop":
                RecordingService.stop(engine, id);
                break;
            case "start":
                post(() -> startRecording(m));
                break;
            case "capture_start":
                post(() -> startCapture(m));
                break;
            case "capture_stop":
                RecordingService.stopCapture(engine, id);
                break;
            case "authorize":
                post(() -> authorize(id));
                break;
            case "taken":
                RecordingService.taken(m.optString("path"));
                break;
            default:
        }
    }

    private void refuse(String type, long id, String code, String detail) {
        engine.write(Protocol.RECORDING_REPORT, RecordingService.refusal(type, id, code, detail));
    }

    /**
     * Starts a recording: only for an app that declares the service, while an activity of the app is visible, as Android lets only a foreground app start using the microphone, and once RECORD_AUDIO is granted, which it asks for first. From Android 13 it asks for POST_NOTIFICATIONS with it, or alone the first time, as without it the service's notification does not show; a refusal still records.
     */
    private void startRecording(JSONObject m) {
        long id = m.optLong("id");
        String refusal = recordingRefusal();
        if (refusal != null) {
            refuse("ended", id, "unavailable", refusal);
            return;
        }
        askMicrophone(true, "ended", id, () -> {
            // The activity may have gone while the prompt showed.
            String late = recordingRefusal();
            if (late != null) {
                refuse("ended", id, "unavailable", late);
            } else {
                RecordingService.start(context, engine, m);
            }
        });
    }

    /** Starts a live capture, which needs no service, and so no notification. */
    private void startCapture(JSONObject m) {
        askMicrophone(false, "capture_ended", m.optLong("id"), () -> RecordingService.startCapture(context, engine, m));
    }

    /** Answers an authorize: at once if the app holds RECORD_AUDIO or cannot ask, else once the user answers. */
    private void authorize(long id) {
        Runnable granted = () -> refuse("authorized", id, "", "");
        if (RecordingService.granted(context)) {
            granted.run();
            return;
        }
        String refusal = recordingRefusal();
        if (refusal != null) {
            refuse("authorized", id, "unavailable", refusal);
            return;
        }
        askMicrophone(true, "authorized", id, granted);
    }

    /** Runs granted once the app may use the microphone, asking the user where it may not yet, and for the notifications of the service if set and never asked; answers id with type and why otherwise. */
    private void askMicrophone(boolean notifications, String type, long id, Runnable granted) {
        ArrayList<String> asked = new ArrayList<>();
        if (!RecordingService.granted(context)) asked.add(RecordingService.PERMISSION);
        if (notifications && Notifications.needsPrompt(context)) asked.add(Notifications.PERMISSION);
        if (asked.isEmpty()) {
            granted.run();
            return;
        }
        boolean asking = visible() && ask(RecordingService.PERMISSION_REQUEST, asked.toArray(new String[0]), answered -> {
            reportMicrophones();
            if (RecordingService.granted(context)) {
                granted.run();
            } else if (answered) {
                refuse(type, id, "denied", "");
            } else {
                refuse(type, id, "unavailable", "the activity went before the user answered");
            }
        });
        if (!asking) refuse(type, id, "unavailable", "no activity of the app is visible");
    }

    /** Why the app cannot start recording now, or null. */
    private String recordingRefusal() {
        if (!RecordingService.declared(context)) return "the app declares no recording service (nsgo.yaml's android.recording)";
        return visible() ? null : "no activity of the app is visible";
    }

    private void watchMicrophones() {
        AudioManager audio = context.getSystemService(AudioManager.class);
        if (closed || audio == null || microphones != null) return;
        microphones = new AudioDeviceCallback() {
            @Override
            public void onAudioDevicesAdded(AudioDeviceInfo[] added) {
                changed(added);
            }

            @Override
            public void onAudioDevicesRemoved(AudioDeviceInfo[] removed) {
                changed(removed);
            }

            private void changed(AudioDeviceInfo[] devices) {
                for (AudioDeviceInfo d : devices) {
                    if (d != null && d.isSource()) {
                        reportMicrophones();
                        return;
                    }
                }
            }
        };
        audio.registerAudioDeviceCallback(microphones, main);
        reportMicrophones();
    }

    /** Tells the app its recording service support, permission state and input devices where they changed, on the UI thread: a device comes or goes, and the user may change the permission in the system's settings. */
    void reportMicrophones() {
        if (closed) return;
        byte[] state = RecordingService.state(context);
        String now = new String(state, StandardCharsets.UTF_8);
        if (!now.equals(microphoneState) && engine.write(Protocol.RECORDING_REPORT, state)) microphoneState = now;
    }
}
