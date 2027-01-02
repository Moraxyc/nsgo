package dev.oneo.nsgo.embedhost;

import android.app.Activity;
import android.content.Intent;
import android.os.Bundle;
import android.util.Log;
import android.view.ViewGroup;
import android.widget.Button;
import android.widget.LinearLayout;
import dev.oneo.nsgo.NsgoEngine;
import dev.oneo.nsgo.NsgoView;
import java.text.DateFormat;
import java.util.Date;
import java.util.Map;

/**
 * Shows the app EngineService keeps running. The system may destroy and
 * recreate this activity, as it does on a rotation: the new one's views show
 * the same app where they were, each the surface of the one before it. A
 * second view, here or in another instance of the activity, shows the app's
 * shared state in a tree of its own.
 */
public class SharedEngineActivity extends Activity {
    private NsgoEngine engine;
    private LinearLayout column;
    private NsgoView app;
    private NsgoView second;
    private int sent;

    @Override
    protected void onCreate(Bundle state) {
        super.onCreate(state);
        if (state != null) sent = state.getInt("sent");
        column = new LinearLayout(this);
        column.setOrientation(LinearLayout.VERTICAL);
        column.setFitsSystemWindows(true);
        LinearLayout bar = new LinearLayout(this);
        bar.addView(button("Send", () -> app.send("message", Map.of("text", "Message " + ++sent))));
        bar.addView(button("Second view", this::toggleSecond));
        bar.addView(button("New activity", () -> startActivity(new Intent(this, SharedEngineActivity.class))));
        bar.addView(button("End", () -> {
            // First, as the engine's end waits for the app's process on this thread.
            finishAffinity();
            EngineService.stop(this);
        }));
        column.addView(bar);
        engine = EngineService.start(this);
        // Surfaces are the engine's own: another engine, as after the app's process died, has none of those saved.
        boolean same = state != null && engine.engineId().equals(state.getString("engine"));
        app = show(same ? state.getInt("app") : 0);
        if (state != null && state.containsKey("second")) second = show(same ? state.getInt("second") : 0);
        setContentView(column);
    }

    /** Adds a view of the shared engine: the surface an earlier view of this activity showed or, for 0, the app's first where no other view shows it, else a new one. */
    private NsgoView show(int surface) {
        NsgoView view = new NsgoView(this);
        // A launch parameter: only the view that starts the app's process sets it.
        view.setParams(Map.of("user", "Ada"));
        view.handle("time", (data, reply) ->
                reply.resolve(DateFormat.getTimeInstance(DateFormat.MEDIUM).format(new Date())));
        view.handle("tapped", (data, reply) -> Log.i("embedhost", "tapped " + data));
        view.setOpenUrlHandler(url -> url.startsWith("https://example.com/orders/"));
        view.setStoppedListener(reason -> {
            // The app ended by itself: its engine cannot start again.
            Log.w("embedhost", "the app stopped: " + reason);
            finish();
            EngineService.stop(this);
        });
        view.registerComponent("host.badge", MainActivity.Badge::new);
        if (surface != 0) view.attachToEngine(engine, surface);
        else view.attachToEngine(engine);
        column.addView(view, new LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, 0, 1));
        return view;
    }

    private void toggleSecond() {
        if (second == null) {
            second = show(0);
            return;
        }
        second.destroySurface();
        column.removeView(second);
        second = null;
    }

    private Button button(String label, Runnable press) {
        Button button = new Button(this);
        button.setText(label);
        button.setAllCaps(false);
        button.setOnClickListener(v -> press.run());
        return button;
    }

    @Override
    protected void onSaveInstanceState(Bundle state) {
        super.onSaveInstanceState(state);
        state.putInt("sent", sent);
        state.putString("engine", engine.engineId());
        state.putInt("app", app.surfaceId());
        if (second != null) state.putInt("second", second.surfaceId());
    }

    @Override
    protected void onActivityResult(int request, int result, Intent data) {
        super.onActivityResult(request, result, data);
        app.activityResult(request, result, data);
        if (second != null) second.activityResult(request, result, data);
    }

    @Override
    protected void onDestroy() {
        end(app);
        if (second != null) end(second);
        super.onDestroy();
    }

    /** Ends a view's surface with this activity, or keeps it for the activity the system makes in this one's place. The app's first surface is kept either way. */
    private void end(NsgoView view) {
        if (isFinishing()) view.destroySurface();
        else view.detachFromEngine();
    }
}
