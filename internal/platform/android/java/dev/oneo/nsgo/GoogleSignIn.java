package dev.oneo.nsgo;

import android.app.Activity;
import android.content.Context;
import android.os.Bundle;
import android.os.CancellationSignal;
import java.lang.reflect.Field;
import java.lang.reflect.InvocationTargetException;
import java.lang.reflect.Method;
import java.lang.reflect.Proxy;
import java.nio.charset.StandardCharsets;
import java.util.concurrent.Executor;
import java.util.concurrent.atomic.AtomicBoolean;
import org.json.JSONException;
import org.json.JSONObject;

/**
 * Reflection and bridge dispatcher between Go's EXT_GOOGLE_SIGN_IN / GOOGLE_SIGN_IN_REPLY
 * JSON messages and Android Credential Manager (androidx.credentials +
 * com.google.android.libraries.identity.googleid:googleid) or an embedded host's
 * {@link NsgoGoogleSignInBridge}.
 *
 * Contains zero compile-time imports of androidx.credentials or Google Identity
 * libraries so standalone APKs remain completely free of their bytecode.
 */
final class GoogleSignIn {
    private GoogleSignIn() {}

    interface Reporter {
        void report(byte[] json);
    }

    interface ActivityProvider {
        Activity activityFor(int surfaceId);
    }

    private static final String CREDENTIAL_MANAGER_CLASS =
            "androidx.credentials.CredentialManager";
    private static final String GET_CREDENTIAL_REQUEST_CLASS =
            "androidx.credentials.GetCredentialRequest";
    private static final String GET_CREDENTIAL_REQUEST_BUILDER_CLASS =
            "androidx.credentials.GetCredentialRequest$Builder";
    private static final String GET_CREDENTIAL_RESPONSE_CLASS =
            "androidx.credentials.GetCredentialResponse";
    private static final String CREDENTIAL_CLASS =
            "androidx.credentials.Credential";
    private static final String CREDENTIAL_OPTION_CLASS =
            "androidx.credentials.CredentialOption";
    private static final String CREDENTIAL_MANAGER_CALLBACK_CLASS =
            "androidx.credentials.CredentialManagerCallback";
    private static final String GET_GOOGLE_ID_OPTION_BUILDER_CLASS =
            "com.google.android.libraries.identity.googleid.GetGoogleIdOption$Builder";
    private static final String GOOGLE_ID_TOKEN_CREDENTIAL_CLASS =
            "com.google.android.libraries.identity.googleid.GoogleIdTokenCredential";
    private static final String TYPE_GOOGLE_ID_TOKEN_CREDENTIAL =
            "com.google.android.libraries.identity.googleid.TYPE_GOOGLE_ID_TOKEN_CREDENTIAL";

    private static final String EXC_CANCELLATION =
            "androidx.credentials.exceptions.GetCredentialCancellationException";
    private static final String EXC_NO_CREDENTIAL =
            "androidx.credentials.exceptions.NoCredentialException";
    private static final String EXC_UNSUPPORTED =
            "androidx.credentials.exceptions.GetCredentialUnsupportedException";
    private static final String EXC_PROVIDER_CONFIG =
            "androidx.credentials.exceptions.GetCredentialProviderConfigurationException";

    /** Reports whether Credential Manager and Google ID classes are present on the classpath. */
    static boolean isSdkPresent() {
        try {
            Class.forName(CREDENTIAL_MANAGER_CLASS);
            Class.forName(GET_CREDENTIAL_REQUEST_BUILDER_CLASS);
            Class.forName(CREDENTIAL_OPTION_CLASS);
            Class.forName(CREDENTIAL_MANAGER_CALLBACK_CLASS);
            Class.forName(GET_GOOGLE_ID_OPTION_BUILDER_CLASS);
            Class.forName(GOOGLE_ID_TOKEN_CREDENTIAL_CLASS);
            return true;
        } catch (Throwable ignored) {
            return false;
        }
    }

    /** Handles one EXT_GOOGLE_SIGN_IN JSON request from Go. */
    static void handle(
            NsgoGoogleSignInBridge bridge,
            ActivityProvider activities,
            byte[] payload,
            Reporter reporter) {
        handle(bridge, activities, payload, null, reporter);
    }

    /** Handles one EXT_GOOGLE_SIGN_IN JSON request from Go with an optional cancellation signal. */
    static void handle(
            NsgoGoogleSignInBridge bridge,
            ActivityProvider activities,
            byte[] payload,
            CancellationSignal cancelSignal,
            Reporter reporter) {
        int surface = 0;
        long count = 0;
        try {
            JSONObject cmd = new JSONObject(new String(payload, StandardCharsets.UTF_8));
            surface = cmd.optInt("surface", 0);
            count = cmd.optLong("count", 0);
            String serverClientId = cmd.optString("serverClientId", "").trim();
            if (serverClientId.isEmpty()) {
                replyError(reporter, surface, count, NsgoGoogleSignInBridge.ERROR_FAILED, "missing server client ID");
                return;
            }
            NsgoGoogleSignInBridge.Request request = new NsgoGoogleSignInBridge.Request(
                    serverClientId,
                    cmd.optString("nonce", ""),
                    cmd.optBoolean("filterByAuthorizedAccounts", false),
                    cmd.optBoolean("autoSelectEnabled", false),
                    cmd.optString("hostedDomainFilter", "").trim());

            final int replySurface = surface;
            final long replyCount = count;
            final AtomicBoolean replied = new AtomicBoolean(false);
            Activity activity = activities != null ? activities.activityFor(surface) : null;

            if (bridge != null) {
                bridge.signIn(activity, request, new NsgoGoogleSignInBridge.Callback() {
                    @Override
                    public void onSuccess(NsgoGoogleSignInBridge.Credential credential) {
                        if (!replied.compareAndSet(false, true)) return;
                        replyCredential(reporter, replySurface, replyCount, credential);
                    }

                    @Override
                    public void onError(String errorCode, String message) {
                        if (!replied.compareAndSet(false, true)) return;
                        replyError(reporter, replySurface, replyCount, normalizeError(errorCode), message);
                    }
                });
                return;
            }

            if (!isSdkPresent()) {
                replyError(
                        reporter,
                        replySurface,
                        replyCount,
                        NsgoGoogleSignInBridge.ERROR_UNAVAILABLE,
                        "Credential Manager Google ID dependencies are not packaged");
                return;
            }
            if (activity == null) {
                replyError(reporter, replySurface, replyCount, NsgoGoogleSignInBridge.ERROR_FAILED, "no active Activity");
                return;
            }

            signInViaReflection(activity, request, cancelSignal, replied, reporter, replySurface, replyCount);
        } catch (Throwable t) {
            replyThrowable(reporter, surface, count, t);
        }
    }

    private static void signInViaReflection(
            Activity activity,
            NsgoGoogleSignInBridge.Request request,
            CancellationSignal cancelSignal,
            AtomicBoolean replied,
            Reporter reporter,
            int surface,
            long count) throws Exception {
        Class<?> optionBuilderClass = Class.forName(GET_GOOGLE_ID_OPTION_BUILDER_CLASS);
        Object optionBuilder = optionBuilderClass.getConstructor().newInstance();
        optionBuilder = optionBuilderClass.getMethod("setServerClientId", String.class)
                .invoke(optionBuilder, request.serverClientId);
        optionBuilder = optionBuilderClass.getMethod("setFilterByAuthorizedAccounts", boolean.class)
                .invoke(optionBuilder, request.filterByAuthorizedAccounts);
        optionBuilder = optionBuilderClass.getMethod("setAutoSelectEnabled", boolean.class)
                .invoke(optionBuilder, request.autoSelectEnabled);
        if (!request.nonce.isEmpty()) {
            optionBuilder = optionBuilderClass.getMethod("setNonce", String.class)
                    .invoke(optionBuilder, request.nonce);
        }
        if (!request.hostedDomainFilter.isEmpty()) {
            optionBuilder = optionBuilderClass.getMethod("setHostedDomainFilter", String.class)
                    .invoke(optionBuilder, request.hostedDomainFilter);
        }
        Object googleIdOption = optionBuilderClass.getMethod("build").invoke(optionBuilder);

        Class<?> credentialOptionClass = Class.forName(CREDENTIAL_OPTION_CLASS);
        Class<?> requestBuilderClass = Class.forName(GET_CREDENTIAL_REQUEST_BUILDER_CLASS);
        Object reqBuilder = requestBuilderClass.getConstructor().newInstance();
        reqBuilder = requestBuilderClass.getMethod("addCredentialOption", credentialOptionClass)
                .invoke(reqBuilder, googleIdOption);
        Object getCredentialRequest = requestBuilderClass.getMethod("build").invoke(reqBuilder);

        Class<?> managerClass = Class.forName(CREDENTIAL_MANAGER_CLASS);
        Object manager = createCredentialManager(managerClass, activity);
        if (manager == null) {
            if (replied.compareAndSet(false, true)) {
                replyError(reporter, surface, count, NsgoGoogleSignInBridge.ERROR_UNAVAILABLE, "CredentialManager is unavailable");
            }
            return;
        }

        Class<?> callbackClass = Class.forName(CREDENTIAL_MANAGER_CALLBACK_CLASS);
        Object callback = Proxy.newProxyInstance(
                callbackClass.getClassLoader(),
                new Class<?>[] {callbackClass},
                (proxy, method, args) -> {
                    switch (method.getName()) {
                        case "hashCode":
                            return System.identityHashCode(proxy);
                        case "equals":
                            return args != null && args.length > 0 && proxy == args[0];
                        case "toString":
                            return "NsgoGoogleSignInCallback";
                        case "onResult":
                            if (replied.compareAndSet(false, true)) {
                                handleCredentialResponse(reporter, surface, count, args != null && args.length > 0 ? args[0] : null);
                            }
                            return null;
                        case "onError":
                            if (replied.compareAndSet(false, true)) {
                                Object err = args != null && args.length > 0 ? args[0] : null;
                                if (err instanceof Throwable) {
                                    replyThrowable(reporter, surface, count, (Throwable) err);
                                } else {
                                    replyError(reporter, surface, count, NsgoGoogleSignInBridge.ERROR_FAILED,
                                            err != null ? err.toString() : "");
                                }
                            }
                            return null;
                        default:
                            return null;
                    }
                });

        Class<?> getRequestClass = Class.forName(GET_CREDENTIAL_REQUEST_CLASS);
        Method getCredentialAsync = managerClass.getMethod(
                "getCredentialAsync",
                Context.class,
                getRequestClass,
                CancellationSignal.class,
                Executor.class,
                callbackClass);
        Executor directExecutor = Runnable::run;
        getCredentialAsync.invoke(manager, activity, getCredentialRequest, cancelSignal, directExecutor, callback);
    }

    private static Object createCredentialManager(Class<?> managerClass, Context context) throws Exception {
        try {
            return managerClass.getMethod("create", Context.class).invoke(null, context);
        } catch (NoSuchMethodException ignored) {
            Field companionField = managerClass.getField("Companion");
            Object companion = companionField.get(null);
            if (companion == null) return null;
            return companion.getClass().getMethod("create", Context.class).invoke(companion, context);
        }
    }

    private static void handleCredentialResponse(Reporter reporter, int surface, long count, Object response) {
        try {
            if (response == null) {
                replyError(reporter, surface, count, NsgoGoogleSignInBridge.ERROR_FAILED, "empty credential response");
                return;
            }
            Class<?> responseClass = Class.forName(GET_CREDENTIAL_RESPONSE_CLASS);
            Object credential = responseClass.getMethod("getCredential").invoke(response);
            if (credential == null) {
                replyError(reporter, surface, count, NsgoGoogleSignInBridge.ERROR_FAILED, "missing credential");
                return;
            }
            Class<?> googleIdCredClass = Class.forName(GOOGLE_ID_TOKEN_CREDENTIAL_CLASS);
            Object googleCred;
            if (googleIdCredClass.isInstance(credential)) {
                googleCred = credential;
            } else {
                Class<?> credClass = Class.forName(CREDENTIAL_CLASS);
                String type = readString(credClass, credential, "getType");
                if (!TYPE_GOOGLE_ID_TOKEN_CREDENTIAL.equals(type)) {
                    replyError(
                            reporter,
                            surface,
                            count,
                            NsgoGoogleSignInBridge.ERROR_FAILED,
                            "unexpected credential type: " + type);
                    return;
                }
                Object data = credClass.getMethod("getData").invoke(credential);
                if (!(data instanceof Bundle)) {
                    replyError(reporter, surface, count, NsgoGoogleSignInBridge.ERROR_FAILED, "missing credential bundle");
                    return;
                }
                googleCred = createGoogleIdCredential(googleIdCredClass, (Bundle) data);
            }
            if (googleCred == null) {
                replyError(reporter, surface, count, NsgoGoogleSignInBridge.ERROR_FAILED, "missing Google ID credential");
                return;
            }
            String id = readString(googleIdCredClass, googleCred, "getId");
            String idToken = readString(googleIdCredClass, googleCred, "getIdToken");
            String displayName = readString(googleIdCredClass, googleCred, "getDisplayName");
            String givenName = readString(googleIdCredClass, googleCred, "getGivenName");
            String familyName = readString(googleIdCredClass, googleCred, "getFamilyName");
            Object picUri = invokeOptional(googleIdCredClass, googleCred, "getProfilePictureUri");
            String profilePictureUri = picUri != null ? picUri.toString() : "";
            String phoneNumber = readString(googleIdCredClass, googleCred, "getPhoneNumber");

            NsgoGoogleSignInBridge.Credential out = new NsgoGoogleSignInBridge.Credential.Builder(id, idToken)
                    .displayName(displayName)
                    .givenName(givenName)
                    .familyName(familyName)
                    .profilePictureUri(profilePictureUri)
                    .phoneNumber(phoneNumber)
                    .build();
            replyCredential(reporter, surface, count, out);
        } catch (Throwable t) {
            replyThrowable(reporter, surface, count, t);
        }
    }

    private static Object createGoogleIdCredential(Class<?> googleIdCredClass, Bundle data) throws Exception {
        try {
            return googleIdCredClass.getMethod("createFrom", Bundle.class).invoke(null, data);
        } catch (NoSuchMethodException ignored) {
            Field companionField = googleIdCredClass.getField("Companion");
            Object companion = companionField.get(null);
            if (companion == null) return null;
            return companion.getClass().getMethod("createFrom", Bundle.class).invoke(companion, data);
        }
    }

    private static void replyCredential(
            Reporter reporter, int surface, long count, NsgoGoogleSignInBridge.Credential cred) {
        if (cred == null || cred.idToken.isEmpty()) {
            replyError(reporter, surface, count, NsgoGoogleSignInBridge.ERROR_FAILED, "missing ID token");
            return;
        }
        try {
            JSONObject out = new JSONObject();
            out.put("surface", surface);
            out.put("count", count);
            if (!cred.id.isEmpty()) out.put("id", cred.id);
            out.put("idToken", cred.idToken);
            if (!cred.displayName.isEmpty()) out.put("displayName", cred.displayName);
            if (!cred.givenName.isEmpty()) out.put("givenName", cred.givenName);
            if (!cred.familyName.isEmpty()) out.put("familyName", cred.familyName);
            if (!cred.profilePictureUri.isEmpty()) out.put("profilePictureUri", cred.profilePictureUri);
            if (!cred.phoneNumber.isEmpty()) out.put("phoneNumber", cred.phoneNumber);
            reporter.report(out.toString().getBytes(StandardCharsets.UTF_8));
        } catch (JSONException t) {
            replyError(reporter, surface, count, NsgoGoogleSignInBridge.ERROR_FAILED, messageOf(t));
        }
    }

    private static void replyThrowable(Reporter reporter, int surface, long count, Throwable t) {
        Throwable cur = unwrap(t);
        String code = errorCodeFor(cur);
        String msg = NsgoGoogleSignInBridge.ERROR_CANCELLED.equals(code) ? "" : messageOf(cur);
        replyError(reporter, surface, count, code, msg);
    }

    private static void replyError(Reporter reporter, int surface, long count, String error, String message) {
        try {
            JSONObject out = new JSONObject();
            out.put("surface", surface);
            out.put("count", count);
            out.put("error", normalizeError(error));
            if (message != null && !message.isEmpty()) {
                out.put("message", message);
            }
            reporter.report(out.toString().getBytes(StandardCharsets.UTF_8));
        } catch (Throwable ignored) {}
    }

    private static String normalizeError(String error) {
        if (error == null) return NsgoGoogleSignInBridge.ERROR_FAILED;
        switch (error) {
            case NsgoGoogleSignInBridge.ERROR_CANCELLED:
            case NsgoGoogleSignInBridge.ERROR_NO_CREDENTIALS:
            case NsgoGoogleSignInBridge.ERROR_UNAVAILABLE:
            case NsgoGoogleSignInBridge.ERROR_FAILED:
                return error;
            default:
                return NsgoGoogleSignInBridge.ERROR_FAILED;
        }
    }

    private static String errorCodeFor(Throwable t) {
        if (t == null) return NsgoGoogleSignInBridge.ERROR_FAILED;
        if (t instanceof ClassNotFoundException || t instanceof NoClassDefFoundError) {
            return NsgoGoogleSignInBridge.ERROR_UNAVAILABLE;
        }
        if (isInstanceOfName(t.getClass(), EXC_CANCELLATION)) {
            return NsgoGoogleSignInBridge.ERROR_CANCELLED;
        }
        if (isInstanceOfName(t.getClass(), EXC_NO_CREDENTIAL)) {
            return NsgoGoogleSignInBridge.ERROR_NO_CREDENTIALS;
        }
        if (isInstanceOfName(t.getClass(), EXC_UNSUPPORTED)
                || isInstanceOfName(t.getClass(), EXC_PROVIDER_CONFIG)) {
            return NsgoGoogleSignInBridge.ERROR_UNAVAILABLE;
        }
        return NsgoGoogleSignInBridge.ERROR_FAILED;
    }

    private static boolean isInstanceOfName(Class<?> cls, String targetName) {
        for (Class<?> cur = cls; cur != null; cur = cur.getSuperclass()) {
            if (targetName.equals(cur.getName())) {
                return true;
            }
        }
        return false;
    }

    private static Throwable unwrap(Throwable t) {
        while (t instanceof InvocationTargetException && t.getCause() != null) {
            t = t.getCause();
        }
        return t;
    }

    private static String messageOf(Throwable t) {
        if (t == null) return "";
        String msg = t.getMessage();
        if (msg != null && !msg.isEmpty()) return msg;
        Object errMsg = invokeOptional(t, "getErrorMessage");
        if (errMsg != null) {
            String s = errMsg.toString();
            if (!s.isEmpty()) return s;
        }
        return t.getClass().getSimpleName();
    }

    private static Object invokeOptional(Class<?> apiClass, Object target, String methodName) {
        try {
            return apiClass.getMethod(methodName).invoke(target);
        } catch (Throwable ignored) {
            return null;
        }
    }

    private static Object invokeOptional(Object target, String methodName) {
        return invokeOptional(target.getClass(), target, methodName);
    }

    private static String readString(Class<?> apiClass, Object target, String methodName) {
        Object v = invokeOptional(apiClass, target, methodName);
        return v instanceof String ? (String) v : "";
    }
}
