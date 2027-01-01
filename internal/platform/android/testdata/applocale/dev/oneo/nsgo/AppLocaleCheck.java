package dev.oneo.nsgo;

import android.app.LocaleManager;
import android.content.Context;
import android.content.res.Configuration;
import android.os.Build;
import android.os.LocaleList;
import java.util.Locale;

public final class AppLocaleCheck {
    private static void check(boolean cond, String msg) {
        if (!cond) throw new AssertionError(msg);
    }

    public static void main(String[] args) {
        // Normalization & pseudo locales.
        check("".equals(AppLocale.normalize(null)), "null normalizes to empty");
        check("".equals(AppLocale.normalize("  ")), "blank normalizes to empty");
        check("zh-Hans".equals(AppLocale.normalize("zh_Hans")), "underscore normalized");
        check("".equals(AppLocale.normalize("en-XA")), "en-XA ignored");
        check("".equals(AppLocale.normalize("ar-XB")), "ar-XB ignored");
        check("".equals(AppLocale.normalize("AR_xb")), "case-insensitive pseudo ignored");

        // API < 33 is a no-op.
        Build.VERSION.SDK_INT = 32;
        LocaleManager lm32 = new LocaleManager();
        Context ctx32 = new Context(lm32);
        AppLocale.pin(ctx32, "de");
        check(lm32.setCalls == 0, "API 32 must not call LocaleManager");
        check(!AppLocale.isOwnPin(ctx32), "API 32 must not report own pin");

        // API 33+: pin, idempotency, system locale reporting, and reset.
        Build.VERSION.SDK_INT = 33;
        LocaleManager lm = new LocaleManager();
        lm.setSystemLocalesForTest(LocaleList.forLanguageTags("en-US"));
        Context ctx = new Context(lm);
        Configuration cfg = new Configuration(LocaleList.forLanguageTags("en-US"));

        // Fresh unforced launch does nothing.
        AppLocale.pin(ctx, "");
        check(lm.setCalls == 0, "unforced launch must not call setApplicationLocales");
        check("en-US".equals(AppLocale.userLocale(ctx, cfg, true).toLanguageTag()), "initial userLocale");

        // Pin zh-Hans.
        AppLocale.pin(ctx, "zh_Hans");
        check(lm.setCalls == 1, "first pin calls setApplicationLocales once");
        check("zh-Hans".equals(lm.getApplicationLocales().toLanguageTags()), "app locales set to zh-Hans");
        check(AppLocale.isOwnPin(ctx), "own pin detected");

        // Simulate Android updating configuration to the pinned app locale.
        cfg.setLocales(LocaleList.forLanguageTags("zh-Hans"));
        check("en-US".equals(AppLocale.userLocale(ctx, cfg, true).toLanguageTag()),
                "standalone userLocale keeps system locale while pinned");
        check("zh-Hans".equals(AppLocale.userLocale(ctx, cfg, false).toLanguageTag()),
                "embedded userLocale uses configuration locale");

        // Pinning the same tag again is idempotent (no redundant config churn).
        AppLocale.pin(ctx, "zh-Hans");
        check(lm.setCalls == 1, "redundant pin must not call setApplicationLocales again");

        // Switching to another language updates LocaleManager.
        AppLocale.pin(ctx, "de");
        check(lm.setCalls == 2, "switching language updates LocaleManager");
        check("de".equals(lm.getApplicationLocales().toLanguageTags()), "app locales switched to de");

        // Pseudo locale clears prior NSGo pin instead of pinning en-XA.
        AppLocale.pin(ctx, "en-XA");
        check(lm.setCalls == 3, "pseudo locale clears prior NSGo pin");
        check(lm.getApplicationLocales().isEmpty(), "pseudo locale leaves app locales empty");
        check(!AppLocale.isOwnPin(ctx), "pin removed after pseudo locale");

        // Pin ja, then clear with "".
        AppLocale.pin(ctx, "ja");
        check(lm.setCalls == 4, "pin ja");
        AppLocale.pin(ctx, "");
        check(lm.setCalls == 5, "clear ja");
        check(lm.getApplicationLocales().isEmpty(), "cleared app locales empty");
        check(!AppLocale.isOwnPin(ctx), "own pin cleared");

        // Clearing again is a no-op.
        AppLocale.pin(ctx, "");
        check(lm.setCalls == 5, "second clear is no-op");

        // User-chosen per-app language in Android Settings is preserved when unforced.
        LocaleManager userLm = new LocaleManager();
        userLm.setSystemLocalesForTest(LocaleList.forLanguageTags("en-US"));
        userLm.setApplicationLocalesByUserForTest(LocaleList.forLanguageTags("fr"));
        Context userCtx = new Context(userLm);
        Configuration userCfg = new Configuration(LocaleList.forLanguageTags("fr"));
        AppLocale.pin(userCtx, "");
        check(userLm.setCalls == 0, "unforced app must preserve user's Android Settings locale");
        check("fr".equals(userLm.getApplicationLocales().toLanguageTags()), "user's fr preserved");
        check("fr".equals(AppLocale.userLocale(userCtx, userCfg, true).toLanguageTag()),
                "user's Android Settings locale reported as userLocale");

        // If user overrides in Android Settings after NSGo pinned de, clearing leaves user's choice alone.
        AppLocale.pin(userCtx, "de");
        check("de".equals(userLm.getApplicationLocales().toLanguageTags()), "NSGo pinned de");
        int callsBefore = userLm.setCalls;
        userLm.setApplicationLocalesByUserForTest(LocaleList.forLanguageTags("es"));
        userCfg.setLocales(LocaleList.forLanguageTags("es"));
        check(!AppLocale.isOwnPin(userCtx), "user override is no longer NSGo's own pin");
        check("es".equals(AppLocale.userLocale(userCtx, userCfg, true).toLanguageTag()),
                "user override reported as userLocale");
        AppLocale.pin(userCtx, "");
        check(userLm.setCalls == callsBefore, "clearing after user override must not wipe user's choice");
        check("es".equals(userLm.getApplicationLocales().toLanguageTags()), "user's es preserved");

        restores();
    }

    /** An Android 13 app whose system is English and for which the user chose app, "" for nothing, in Android Settings. */
    private static LocaleManager chosen(String app) {
        LocaleManager lm = new LocaleManager();
        lm.setSystemLocalesForTest(LocaleList.forLanguageTags("en-US"));
        lm.setApplicationLocalesByUserForTest(LocaleList.forLanguageTags(app));
        return lm;
    }

    private static void holds(LocaleManager lm, String want, String when) {
        String got = lm.getApplicationLocales().toLanguageTags();
        check(want.equals(got), when + ": the app's languages are \"" + got + "\", want \"" + want + "\"");
    }

    private static void reports(Context ctx, LocaleManager lm, String want, String when) {
        String got = AppLocale.userLocale(ctx, new Configuration(lm.getApplicationLocales()), true).toLanguageTag();
        check(want.equals(got), when + ": the user's locale is " + got + ", want " + want);
    }

    /** The user's own per-app languages come back when the override is cleared (#5667). */
    private static void restores() {
        // Through a second pin, which is not taken for the user's choice, a pin again and a process that ends in between.
        for (String user : new String[] {"fr", "zh-Hans-CN,ja,pt-BR", ""}) {
            LocaleManager lm = chosen(user);
            Context ctx = new Context(lm);
            String first = user.isEmpty() ? "en-US" : user.split(",")[0];
            AppLocale.pin(ctx, "de");
            holds(lm, "de", "pinned over " + user);
            reports(ctx, lm, first, "pinned over " + user);
            ctx = ctx.restarted();
            check(AppLocale.isOwnPin(ctx), "the next process does not know the pin over " + user);
            reports(ctx, lm, first, "restarted, pinned over " + user);
            AppLocale.pin(ctx, "it");
            AppLocale.pin(ctx, "it");
            ctx = ctx.restarted();
            holds(lm, "it", "pinned twice over " + user);
            AppLocale.pin(ctx, "");
            holds(lm, user, "cleared");
            check(!AppLocale.isOwnPin(ctx), "a pin is left once cleared");
            int calls = lm.setCalls;
            AppLocale.pin(ctx, "");
            check(lm.setCalls == calls, "clearing again set the languages");
            // The next pin saves what the user has by then, not what it saved before.
            lm.setApplicationLocalesByUserForTest(LocaleList.forLanguageTags("sv"));
            AppLocale.pin(ctx, "de");
            AppLocale.pin(ctx, "en-XA");
            holds(lm, "sv", "a later choice, cleared by a pseudo locale");
        }

        // The process ends as the pin is set.
        LocaleManager lm = chosen("fr");
        Context ctx = new Context(lm);
        lm.endsProcess = true;
        try {
            AppLocale.pin(ctx, "de");
            throw new AssertionError("the pin was not set");
        } catch (LocaleManager.ProcessEnded expected) {
        }
        lm.endsProcess = false;
        ctx = ctx.restarted();
        check(AppLocale.isOwnPin(ctx), "a process that ended as it pinned left a pin the next one does not know");
        AppLocale.pin(ctx, "");
        holds(lm, "fr", "cleared after a process that ended as it pinned");

        // The user's newer choice wins, the system's language included, and is what a pin after it saves.
        for (String newer : new String[] {"es", "de,fr", ""}) {
            lm = chosen("fr");
            ctx = new Context(lm);
            AppLocale.pin(ctx, "de");
            lm.setApplicationLocalesByUserForTest(LocaleList.forLanguageTags(newer));
            int calls = lm.setCalls;
            AppLocale.pin(ctx, "");
            holds(lm, newer, "cleared after a newer choice");
            check(lm.setCalls == calls, "clearing after a newer choice set the languages");

            lm = chosen("fr");
            ctx = new Context(lm);
            AppLocale.pin(ctx, "de");
            lm.setApplicationLocalesByUserForTest(LocaleList.forLanguageTags(newer));
            AppLocale.pin(ctx, "de");
            holds(lm, "de", "pinned again over a newer choice");
            AppLocale.pin(ctx, "");
            holds(lm, newer, "cleared after a pin over a newer choice");
        }

        // The user had chosen the pinned language already.
        lm = chosen("de");
        ctx = new Context(lm);
        AppLocale.pin(ctx, "de");
        check(lm.setCalls == 0, "pinning what the user chose set the languages");
        reports(ctx, lm, "de", "pinned to what the user chose");
        AppLocale.pin(ctx, "");
        holds(lm, "de", "cleared, the user's choice being the pin");
        AppLocale.pin(ctx, "de");
        AppLocale.pin(ctx, "it");
        AppLocale.pin(ctx, "");
        holds(lm, "de", "cleared after a second pin, the user's choice being the first");

        // An app updated from a version that pinned and saved nothing: what was there is lost, and its pin is not the user's.
        for (String next : new String[] {"", "it"}) {
            lm = chosen("de");
            ctx = new Context(lm);
            ctx.getSharedPreferences(AppLocale.PREFS, Context.MODE_PRIVATE).edit().putString("pinned", "de").commit();
            check(AppLocale.isOwnPin(ctx), "an older version's pin is not known");
            reports(ctx, lm, "en-US", "pinned by an older version");
            AppLocale.pin(ctx, next);
            AppLocale.pin(ctx, "");
            holds(lm, "", "cleared after a pin by an older version");
        }

        // Android 12 and below have no per-app languages.
        Build.VERSION.SDK_INT = 32;
        lm = chosen("fr");
        ctx = new Context(lm);
        AppLocale.pin(ctx, "de");
        AppLocale.pin(ctx, "");
        check(lm.setCalls == 0, "Android 12 set the app's languages");
        check(ctx.getSharedPreferences(AppLocale.PREFS, Context.MODE_PRIVATE).getString("saved", "none").equals("none"), "Android 12 saved a language");
        Build.VERSION.SDK_INT = 33;
    }
}
