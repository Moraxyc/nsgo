package dev.oneo.nsgo;

import android.app.LocaleManager;
import android.content.Context;
import android.content.SharedPreferences;
import android.content.res.Configuration;
import android.os.Build;
import android.os.LocaleList;
import java.util.Locale;

/**
 * Applies a standalone app's forced language to Android 13+'s per-app locale
 * ({@link LocaleManager#setApplicationLocales}) so system text selection menus,
 * dialogs and platform widgets follow {@code Scope.SetLocale}.
 *
 * <p>Keeps in private preferences the language NSGo itself last wrote and the
 * per-app languages the user had chosen in Android Settings before it, as
 * PinLanguage does on Apple platforms: clearing a forced language gives those
 * back, or the system's when there were none, and leaves alone what the user
 * chose in Settings since. The reported environment locale stays the user's
 * while NSGo's pin is active.
 */
final class AppLocale {
    static final String PREFS = "dev.oneo.nsgo.locale";
    static final String KEY_PINNED = "pinned";
    /** The user's per-app languages before the pin, absent when there were none, as after a pin by a version that did not keep them. */
    static final String KEY_SAVED = "saved";

    private AppLocale() {}

    /** Normalizes a forced BCP 47 tag, returning "" for empty or pseudo locales. */
    static String normalize(String lang) {
        if (lang == null) return "";
        String s = lang.trim().replace('_', '-');
        if (s.isEmpty() || "en-XA".equalsIgnoreCase(s) || "ar-XB".equalsIgnoreCase(s)) {
            return "";
        }
        return s;
    }

    /**
     * Pins {@code lang} through {@link LocaleManager} on API 33+, or clears
     * NSGo's own pin, giving back the user's per-app languages, when
     * {@code lang} is empty or a pseudo locale.
     */
    static void pin(Context context, String lang) {
        if (Build.VERSION.SDK_INT < 33 || context == null) return;
        LocaleManager lm = context.getSystemService(LocaleManager.class);
        if (lm == null) return;
        SharedPreferences prefs = context.getSharedPreferences(PREFS, Context.MODE_PRIVATE);
        LocaleList pinned = languages(prefs, KEY_PINNED);
        LocaleList current = lm.getApplicationLocales();
        if (current == null) current = LocaleList.getEmptyLocaleList();
        // What the app holds is the user's when it is not the pin. A user who picks the pinned language itself cannot be told from the pin.
        boolean owned = !pinned.isEmpty() && current.equals(pinned);
        LocaleList wanted = LocaleList.forLanguageTags(normalize(lang));
        if (wanted.isEmpty()) {
            if (pinned.isEmpty()) return;
            if (owned) {
                LocaleList saved = languages(prefs, KEY_SAVED);
                if (!saved.equals(current)) lm.setApplicationLocales(saved);
            }
            prefs.edit().remove(KEY_PINNED).remove(KEY_SAVED).apply();
            return;
        }
        if (owned && wanted.equals(pinned)) return;
        SharedPreferences.Editor edit = prefs.edit().putString(KEY_PINNED, wanted.toLanguageTags());
        if (!owned) {
            if (current.isEmpty()) {
                edit.remove(KEY_SAVED);
            } else {
                edit.putString(KEY_SAVED, current.toLanguageTags());
            }
        }
        // On disk before the pin: a process that ended in between would otherwise find a pin it does not know and take it for the user's choice.
        edit.commit();
        if (!wanted.equals(current)) lm.setApplicationLocales(wanted);
    }

    private static LocaleList languages(SharedPreferences prefs, String key) {
        return LocaleList.forLanguageTags(prefs.getString(key, ""));
    }

    /**
     * Reports whether {@link LocaleManager#getApplicationLocales()} currently
     * holds the language NSGo itself pinned (rather than a user choice in
     * Android Settings).
     */
    static boolean isOwnPin(Context context) {
        if (Build.VERSION.SDK_INT < 33 || context == null) return false;
        SharedPreferences prefs = context.getSharedPreferences(PREFS, Context.MODE_PRIVATE);
        LocaleList pinned = languages(prefs, KEY_PINNED);
        if (pinned.isEmpty()) return false;
        LocaleManager lm = context.getSystemService(LocaleManager.class);
        if (lm == null) return false;
        return pinned.equals(lm.getApplicationLocales());
    }

    /**
     * Returns the user's locale to report in the environment: when a standalone
     * app's {@link LocaleManager} currently holds NSGo's own pin, returns the
     * user's per-app language before it, else the system locale, so clearing
     * {@code SetLocale} restores it at once; otherwise returns the
     * configuration's first locale.
     */
    static Locale userLocale(Context context, Configuration config, boolean standalone) {
        if (standalone && isOwnPin(context)) {
            LocaleList saved = languages(context.getSharedPreferences(PREFS, Context.MODE_PRIVATE), KEY_SAVED);
            if (!saved.isEmpty()) return saved.get(0);
            LocaleManager lm = context.getSystemService(LocaleManager.class);
            if (lm != null) {
                LocaleList sys = lm.getSystemLocales();
                if (sys != null && !sys.isEmpty()) {
                    return sys.get(0);
                }
            }
        }
        return config.getLocales().get(0);
    }
}
