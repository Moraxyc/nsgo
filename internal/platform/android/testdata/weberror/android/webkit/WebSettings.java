package android.webkit;

import android.content.Context;

public class WebSettings {
    public static final int FORCE_DARK_OFF = 0;
    public static final int FORCE_DARK_AUTO = 1;
    public static final int FORCE_DARK_ON = 2;
    public static final int LOAD_DEFAULT = -1;
    public static final int LOAD_NO_CACHE = 2;

    private boolean jsEnabled = true;
    private boolean domStorage, saveFormData = true, builtInZoom, fileAccess;
    private int forceDark = FORCE_DARK_AUTO, cacheMode = LOAD_DEFAULT;
    public String userAgent;

    public void setDomStorageEnabled(boolean flag) {
        domStorage = flag;
    }

    public boolean getDomStorageEnabled() {
        return domStorage;
    }

    public void setForceDark(int forceDark) {
        this.forceDark = forceDark;
    }

    public int getForceDark() {
        return forceDark;
    }

    public void setCacheMode(int mode) {
        cacheMode = mode;
    }

    public int getCacheMode() {
        return cacheMode;
    }

    public void setSaveFormData(boolean save) {
        saveFormData = save;
    }

    public boolean getSaveFormData() {
        return saveFormData;
    }

    public void setJavaScriptEnabled(boolean flag) {
        jsEnabled = flag;
    }

    public boolean getJavaScriptEnabled() {
        return jsEnabled;
    }

    public void setBuiltInZoomControls(boolean enabled) {
        builtInZoom = enabled;
    }

    public boolean getBuiltInZoomControls() {
        return builtInZoom;
    }

    public void setDisplayZoomControls(boolean enabled) {}

    public boolean multipleWindows;

    public void setSupportMultipleWindows(boolean support) {
        multipleWindows = support;
    }

    public void setUserAgentString(String ua) {
        userAgent = ua;
    }

    public void setAllowFileAccess(boolean allow) {
        fileAccess = allow;
    }

    public boolean getAllowFileAccess() {
        return fileAccess;
    }

    public static String getDefaultUserAgent(Context context) {
        return "NSGoTestWebView/1.0";
    }
}
