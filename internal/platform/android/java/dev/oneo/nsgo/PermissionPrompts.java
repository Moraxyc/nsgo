package dev.oneo.nsgo;

import android.app.Activity;
import android.app.Application;
import android.os.Bundle;
import java.util.ArrayList;
import java.util.HashMap;
import java.util.List;
import java.util.Map;
import java.util.function.Consumer;

/**
 * The permission prompts of an engine's services, on the UI thread. Each ask is answered once: when the user answers, or when the activity that asked goes without another taking its place, as Android then reports the answer to none. One recreated for a change of configuration hears it in the old one's stead.
 */
final class PermissionPrompts {
    private static final class Prompt {
        final Class<?> type;
        final List<Consumer<Boolean>> waiting = new ArrayList<>();
        /** The activity that hears the answer, null while it is recreated. */
        Activity activity;

        Prompt(Activity activity) {
            this.activity = activity;
            type = activity.getClass();
        }
    }

    private final Map<Integer, Prompt> prompts = new HashMap<>();
    private Application watched;

    /** Whether activity can show a prompt. */
    static boolean usable(Activity activity) {
        return activity != null && !activity.isFinishing() && !activity.isDestroyed();
    }

    /**
     * Asks for permissions from activity under the request code, or joins the prompt that shows under it, and reports whether it did; false calls nothing. answered hears whether the user answered, which says nothing of what they granted, or false once no activity is left to hear them.
     */
    boolean ask(Activity activity, int request, String[] permissions, Consumer<Boolean> answered) {
        Prompt showing = prompts.get(request);
        if (showing != null) {
            showing.waiting.add(answered);
            return true;
        }
        if (!usable(activity)) return false;
        Prompt prompt = new Prompt(activity);
        prompt.waiting.add(answered);
        prompts.put(request, prompt);
        watch(activity.getApplication());
        // Android answers at once, with no results, while another prompt of the activity shows.
        activity.requestPermissions(permissions, request);
        return true;
    }

    /** Hears the prompt under request answered. */
    void result(int request) {
        settle(request, true);
    }

    /** Hears the prompt under request answered, reporting whether the user gave an answer (false when interrupted). */
    void result(int request, boolean answered) {
        settle(request, answered);
    }

    /** Forgets every ask, whose process ended. */
    void close() {
        prompts.clear();
        unwatch();
    }

    private void settle(int request, boolean answered) {
        Prompt prompt = prompts.remove(request);
        if (prompts.isEmpty()) unwatch();
        if (prompt == null) return;
        for (Consumer<Boolean> w : prompt.waiting) w.accept(answered);
    }

    private void watch(Application application) {
        if (watched != null || application == null) return;
        watched = application;
        application.registerActivityLifecycleCallbacks(lifecycle);
    }

    private void unwatch() {
        if (watched == null) return;
        watched.unregisterActivityLifecycleCallbacks(lifecycle);
        watched = null;
    }

    private final Application.ActivityLifecycleCallbacks lifecycle = new Application.ActivityLifecycleCallbacks() {
        @Override
        public void onActivityCreated(Activity activity, Bundle state) {
            for (Prompt p : prompts.values()) {
                if (p.activity == null && p.type == activity.getClass()) p.activity = activity;
            }
        }

        @Override
        public void onActivityDestroyed(Activity activity) {
            List<Integer> gone = new ArrayList<>();
            for (Map.Entry<Integer, Prompt> e : prompts.entrySet()) {
                if (e.getValue().activity != activity) continue;
                if (activity.isChangingConfigurations()) {
                    e.getValue().activity = null;
                } else {
                    gone.add(e.getKey());
                }
            }
            for (int request : gone) settle(request, false);
        }

        @Override public void onActivityStarted(Activity activity) {}
        @Override public void onActivityResumed(Activity activity) {}
        @Override public void onActivityPaused(Activity activity) {}
        @Override public void onActivityStopped(Activity activity) {}
        @Override public void onActivitySaveInstanceState(Activity activity, Bundle state) {}
    };
}
