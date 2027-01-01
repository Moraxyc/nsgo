package dev.oneo.nsgo;

import android.content.Context;
import android.content.pm.PackageManager;
import android.view.View;
import android.view.ViewGroup;
import android.webkit.RenderProcessGoneDetail;
import android.webkit.WebView;
import android.webkit.WebViewFactory;
import android.widget.TextView;
import java.io.ByteArrayInputStream;
import java.io.ByteArrayOutputStream;
import java.io.DataInputStream;
import java.io.DataOutputStream;
import java.io.IOException;
import java.util.ArrayList;
import java.util.List;
import java.util.function.Consumer;

/** Makes WebNode on the JVM where the system has no WebView provider, from the start and as it replaces the view whose renderer process is gone: it keeps the app alive, shows the placeholder, does nothing it is told, and reports what is missing once, which it writes for Go to read. */
public final class WebMissingCheck {
    private static final List<byte[]> frames = new ArrayList<>();

    public static void main(String[] args) throws Exception {
        // From the start.
        WebView.failure = WebViewFactory.missing("no provider");
        WebNode node = new WebNode(new Context(), reporter());
        ViewGroup holder = hold(node);
        check(frames.isEmpty(), "reported before the source came");
        node.appearance(true, true);
        configure(node, "https://app.example/first");
        useAll(node);
        configure(node, "https://app.example/second");
        check(frames.size() == 1, "reported " + frames.size() + " errors, want 1");
        check(holder.indexOfChild(node.content()) == 0, "the placeholder left its place");
        node.destroy();
        useAll(node);

        // A device that never has one.
        WebView.failure = new UnsupportedOperationException();
        PackageManager.hasWebView = false;
        node = new WebNode(new Context(), reporter());
        configure(node, "https://app.example/watch");
        check(frames.size() == 2, "a device without WebView reported " + (frames.size() - 1) + " errors, want 1");
        PackageManager.hasWebView = true;

        // Another failure is not a missing engine, and stays the app's to hear of as before.
        WebView.failure = new IllegalStateException("another process uses the data directory");
        try {
            new WebNode(new Context(), reporter());
            throw new AssertionError("a WebView that failed for another reason made a placeholder");
        } catch (IllegalStateException expected) {
        }

        // As the renderer process ends.
        WebView.failure = null;
        node = new WebNode(new Context(), reporter());
        holder = hold(node);
        configure(node, "https://app.example/live");
        WebView dead = node.view;
        check(node.content() == dead, "a WebView that could be made does not fill the view");
        WebView.failure = WebViewFactory.missing("being updated");
        check(dead.client.onRenderProcessGone(dead, new RenderProcessGoneDetail() {
            @Override
            public boolean didCrash() {
                return false;
            }

            @Override
            public int rendererPriorityAtExit() {
                return 0;
            }
        }), "onRenderProcessGone returned false, which ends the app");
        check(dead.destroyed && holder.indexOfChild(dead) < 0 && holder.indexOfChild(node.content()) == 0
                && node.content().getLayoutParams() == dead.getLayoutParams(), "the placeholder did not take the dead view's place");
        useAll(node);
        configure(node, "https://app.example/later");
        node.destroy();

        DataOutputStream out = new DataOutputStream(System.out);
        out.writeInt(frames.size());
        for (byte[] frame : frames) {
            out.writeInt(frame.length);
            out.write(frame);
        }
        out.flush();
    }

    private static ViewGroup hold(WebNode node) {
        ViewGroup holder = new ViewGroup(new Context());
        holder.addView(node.content(), new ViewGroup.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.MATCH_PARENT));
        return holder;
    }

    /** Tells the node everything Go may, none of which finds a page. */
    private static void useAll(WebNode node) {
        View content = node.content();
        check(node.view == null && content instanceof TextView
                && "WebView is not available on this system".contentEquals(((TextView) content).text), "no placeholder shows");
        int[] commands = {Protocol.WEB_RELOAD, Protocol.WEB_GO_BACK, Protocol.WEB_GO_FORWARD, Protocol.WEB_STOP_LOADING,
                Protocol.WEB_POST_MESSAGE, Protocol.WEB_INJECT_JAVASCRIPT, Protocol.WEB_LOAD};
        for (int command : commands) node.command(command, "https://app.example/", "", "");
        node.decideDownload("1", "/tmp/file");
        node.leaveFullScreen(false);
        node.appearance(false, false);
        check(node.checkpoint(true) == null, "a placeholder has a checkpoint");
        String[] error = {null};
        node.snapshot(false, (png, e) -> error[0] = e);
        check(error[0] != null && !error[0].isEmpty(), "a placeholder's snapshot did not fail");
    }

    private static WebNode.Reporter reporter() {
        return new WebNode.Reporter() {
            @Override
            public void report(int kind, String text, WebNode.Navigation navigation) {}

            @Override
            public void error(String text, WebNode.Navigation nav, String domain, int code) {
                frames.add(WebErrorCheck.encodeEvent(Protocol.EVENT_ERROR, 79, text, code, nav, domain != null ? domain : ""));
            }

            @Override
            public void message(String data, String url) {}

            @Override
            public void download(String data) {}

            @Override
            public void askPermissions(String[] permissions, Consumer<Boolean> answer) {
                answer.accept(false);
            }
        };
    }

    private static void check(boolean ok, String message) {
        if (!ok) throw new AssertionError(message);
    }

    /** Configures node with src, checking that it reads the whole item, which others follow in its message. */
    private static void configure(WebNode node, String src) throws IOException {
        ByteArrayOutputStream bytes = new ByteArrayOutputStream();
        DataOutputStream d = new DataOutputStream(bytes);
        Protocol.writeString(d, src);
        for (int i = 0; i < 6; i++) Protocol.writeString(d, ""); // html, baseURL, injected, injectedBefore, userAgent, userAgentSuffix
        d.writeByte(1 << 7); // subresources
        for (int i = 0; i < 3; i++) Protocol.writeString(d, ""); // hosts, schemes, downloadDir
        d.writeInt(1); // headerCount
        for (int i = 0; i < 4; i++) Protocol.writeString(d, "x"); // a header, the subresources' hosts and schemes
        d.writeByte(1 << 1); // debugging
        DataInputStream in = new DataInputStream(new ByteArrayInputStream(bytes.toByteArray()));
        node.configure(in, true, null, 0, 0);
        check(in.available() == 0, "configure left " + in.available() + " bytes of its item");
    }
}
