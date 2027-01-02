package android.app;

import android.content.Context;

public class Activity extends Context {
    public final String tag;

    public Activity(String tag) {
        this.tag = tag;
    }
}
