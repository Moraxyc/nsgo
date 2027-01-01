package android.app;

import android.os.LocaleList;

public class LocaleManager {
    private LocaleList appLocales = LocaleList.getEmptyLocaleList();
    private LocaleList systemLocales = LocaleList.forLanguageTags("en-US");
    public int setCalls;
    /** Whether the process ends as it sets the locales, once they are set. */
    public boolean endsProcess;

    public LocaleList getApplicationLocales() {
        return appLocales;
    }

    public void setApplicationLocales(LocaleList locales) {
        setCalls++;
        appLocales = locales == null ? LocaleList.getEmptyLocaleList() : locales;
        if (endsProcess) throw new ProcessEnded();
    }

    public static final class ProcessEnded extends RuntimeException {}

    public LocaleList getSystemLocales() {
        return systemLocales;
    }

    public void setSystemLocalesForTest(LocaleList locales) {
        systemLocales = locales;
    }

    public void setApplicationLocalesByUserForTest(LocaleList locales) {
        appLocales = locales == null ? LocaleList.getEmptyLocaleList() : locales;
    }
}
