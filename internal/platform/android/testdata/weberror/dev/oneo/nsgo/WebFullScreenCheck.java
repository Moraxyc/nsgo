package dev.oneo.nsgo;

import android.content.Context;
import android.graphics.Color;
import android.os.Handler;
import android.view.KeyEvent;
import android.view.View;
import android.view.WindowInsets;
import android.view.WindowInsetsController;
import android.webkit.RenderProcessGoneDetail;
import android.webkit.WebChromeClient;
import android.widget.FrameLayout;
import java.util.function.Consumer;

/**
 * Verifies WebNode HTML fullscreen enter, duplicate refusal, app-initiated
 * leaveFullScreen (Back), page-initiated onHideCustomView, system bar hiding
 * and restoration, Back and Escape keys, a hidden or detached web view, one
 * in an overlay, and cleanup on renderer process death.
 */
public final class WebFullScreenCheck {
    private static void check(boolean ok, String why) {
        if (!ok) throw new AssertionError(why);
    }

    public static void main(String[] args) {
        Context ctx = new Context();
        FrameLayout root = new FrameLayout(ctx);
        WindowInsetsController insets = new WindowInsetsController();
        insets.behavior = 1; // arbitrary preexisting behavior
        root.windowInsetsController = insets;

        final boolean[] fullScreenActive = {false};
        final int[] fullScreenTransitions = {0};
        final boolean[] overlay = {false};

        WebNode.Reporter reporter = new WebNode.Reporter() {
            @Override
            public void report(int kind, String text, WebNode.Navigation navigation) {}

            @Override
            public void error(String text, WebNode.Navigation nav, String domain, int code) {}

            @Override
            public void message(String data, String url) {}

            @Override
            public void download(String data) {}

            @Override
            public void askPermissions(String[] permissions, Consumer<Boolean> answer) {
                answer.accept(false);
            }

            @Override
            public void fullScreen(boolean active) {
                fullScreenActive[0] = active;
                fullScreenTransitions[0]++;
            }

            @Override
            public boolean hasFullScreenWeb() {
                return fullScreenActive[0];
            }

            @Override
            public boolean overlay() {
                return overlay[0];
            }
        };

        WebNode node = new WebNode(ctx, reporter);
        FrameLayout app = new FrameLayout(ctx);
        root.addView(app, new FrameLayout.LayoutParams(
                FrameLayout.LayoutParams.MATCH_PARENT, FrameLayout.LayoutParams.MATCH_PARENT));
        app.addView(node.view, new FrameLayout.LayoutParams(
                FrameLayout.LayoutParams.MATCH_PARENT, FrameLayout.LayoutParams.MATCH_PARENT));
        node.view.rootView = root;
        node.view.attachedToWindow = true;

        WebChromeClient chrome = node.view.chrome;
        check(chrome != null, "WebNode did not install WebChromeClient");

        int allBars = WindowInsets.Type.statusBars() | WindowInsets.Type.navigationBars();

        // 1. Enter fullscreen.
        View video = new View(ctx);
        int[] hiddenCalls = {0};
        chrome.onShowCustomView(video, () -> hiddenCalls[0]++);
        check(fullScreenActive[0], "reporter should see fullscreen active");
        check(root.children.size() == 2, "root should have WebView + cover, got " + root.children.size());
        FrameLayout cover = (FrameLayout) root.children.get(1);
        check(cover.backgroundColor == Color.BLACK, "cover background must be black");
        check(cover.clickable, "cover must consume clicks");
        check(cover.children.size() == 1 && cover.children.get(0) == video, "cover must hold custom view");
        check(video.focused, "custom view must request focus");
        check(insets.behavior == WindowInsetsController.BEHAVIOR_SHOW_TRANSIENT_BARS_BY_SWIPE,
                "transient bars behavior should be set");
        check((insets.hiddenMask & allBars) == allBars, "status and navigation bars should be hidden");

        // 2. Second fullscreen request while active is refused immediately.
        int[] refusedCalls = {0};
        chrome.onShowCustomView(new View(ctx), () -> refusedCalls[0]++);
        check(refusedCalls[0] == 1, "second fullscreen request must be refused");
        check(root.children.size() == 2, "refused request must not add cover");

        // 3. App-side exit (Back) removes cover, restores bars, and notifies callback once.
        node.leaveFullScreen(false);
        check(!fullScreenActive[0], "reporter should see fullscreen ended");
        check(root.children.size() == 1, "cover should be removed");
        check(insets.behavior == 1, "system bar behavior should be restored");
        check((insets.shownMask & allBars) == allBars && insets.hiddenMask == 0, "system bars should be restored");
        check(hiddenCalls[0] == 1, "callback should fire once on leaveFullScreen");

        // 4. Page-side hide (onHideCustomView) removes cover and restores bars without firing callback again.
        View video2 = new View(ctx);
        int[] hiddenCalls2 = {0};
        chrome.onShowCustomView(video2, () -> hiddenCalls2[0]++);
        check(fullScreenActive[0] && root.children.size() == 2, "second enter should succeed");
        chrome.onHideCustomView();
        check(!fullScreenActive[0] && root.children.size() == 1, "onHideCustomView should remove cover");
        check(insets.behavior == 1 && insets.hiddenMask == 0, "onHideCustomView should restore bars");
        check(hiddenCalls2[0] == 0, "onHideCustomView should not invoke page callback");

        // 5. Back and an unmodified Escape leave as their key goes up; the page's view gets the others.
        for (int code : new int[] {KeyEvent.KEYCODE_BACK, KeyEvent.KEYCODE_ESCAPE}) {
            int[] calls = {0};
            chrome.onShowCustomView(new View(ctx), () -> calls[0]++);
            FrameLayout keyed = (FrameLayout) root.children.get(1);
            check(!keyed.dispatchKeyEvent(new KeyEvent(KeyEvent.ACTION_DOWN, KeyEvent.KEYCODE_A)), "a letter is the page's");
            KeyEvent canceled = new KeyEvent(KeyEvent.ACTION_UP, code);
            canceled.canceled = true;
            check(keyed.dispatchKeyEvent(new KeyEvent(KeyEvent.ACTION_DOWN, code)), "the key should be taken");
            check(keyed.dispatchKeyEvent(canceled) && fullScreenActive[0], "a canceled key should not leave");
            check(keyed.dispatchKeyEvent(new KeyEvent(KeyEvent.ACTION_UP, code)), "the key should be taken");
            check(!fullScreenActive[0] && calls[0] == 1 && root.children.size() == 1, "the key should leave fullscreen");
        }

        // 6. A web view hidden with a view around it ends fullscreen and gets none; the system hiding a stopped activity's root does not end it.
        int[] hiddenCalls4 = {0};
        chrome.onShowCustomView(new View(ctx), () -> hiddenCalls4[0]++);
        root.setVisibility(View.INVISIBLE);
        root.setVisibility(View.VISIBLE);
        check(fullScreenActive[0] && hiddenCalls4[0] == 0, "a stopped activity should keep fullscreen");
        app.setVisibility(View.GONE);
        check(!fullScreenActive[0] && hiddenCalls4[0] == 1 && root.children.size() == 1, "a hidden web view should end fullscreen");
        chrome.onShowCustomView(new View(ctx), () -> hiddenCalls4[0]++);
        check(!fullScreenActive[0] && hiddenCalls4[0] == 2, "a hidden web view should get no fullscreen");
        app.setVisibility(View.VISIBLE);

        // 7. While the window detaches its views, the cover leaves the root only afterwards.
        int[] hiddenCalls5 = {0};
        chrome.onShowCustomView(new View(ctx), () -> hiddenCalls5[0]++);
        Handler.defer = true;
        node.leaveFullScreen(true);
        check(!fullScreenActive[0] && hiddenCalls5[0] == 1 && insets.hiddenMask == 0, "detaching should end fullscreen at once");
        check(root.children.size() == 2 && root.children.get(1).getVisibility() == View.GONE, "detaching should keep the root's children");
        Handler.flush();
        Handler.defer = false;
        check(root.children.size() == 1, "the cover should go after detaching");

        // 8. An overlay's fullscreen leaves the system bars alone.
        overlay[0] = true;
        chrome.onShowCustomView(new View(ctx), () -> {});
        check(fullScreenActive[0] && insets.hiddenMask == 0, "an overlay should not hide the bars");
        chrome.onHideCustomView();
        check(insets.behavior == 1 && insets.hiddenMask == 0, "an overlay should not touch the bars");
        overlay[0] = false;

        // 9. Renderer process death clears active fullscreen cover cleanly.
        View video3 = new View(ctx);
        int[] hiddenCalls3 = {0};
        chrome.onShowCustomView(video3, () -> hiddenCalls3[0]++);
        check(fullScreenActive[0] && root.children.size() == 2, "third enter should succeed");
        node.view.client.onRenderProcessGone(node.view, new RenderProcessGoneDetail() {
            @Override public boolean didCrash() { return true; }
            @Override public int rendererPriorityAtExit() { return 0; }
        });
        check(!fullScreenActive[0], "renderer death should clear fullscreen state");
        check(hiddenCalls3[0] == 1, "renderer death should fire the callback once");
        check(root.children.size() == 1, "renderer death should remove cover");
        check(insets.behavior == 1 && insets.hiddenMask == 0, "renderer death should restore bars");

        System.out.println("ok");
    }
}
