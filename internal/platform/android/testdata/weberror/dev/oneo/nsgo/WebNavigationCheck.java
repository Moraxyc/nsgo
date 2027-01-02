package dev.oneo.nsgo;

import android.content.Context;
import android.net.Uri;
import android.os.Message;
import android.webkit.RenderProcessGoneDetail;
import android.webkit.WebResourceRequest;
import android.webkit.WebView;
import android.webkit.WebViewClient;
import java.io.ByteArrayInputStream;
import java.io.ByteArrayOutputStream;
import java.io.DataInputStream;
import java.io.DataOutputStream;
import java.util.ArrayList;
import java.util.Arrays;
import java.util.List;
import java.util.function.Consumer;

/** Has a page change its title and history without loading, and ask for new windows, and checks what WebNode tells the app. */
public final class WebNavigationCheck {
    private static final String HOME = "https://ok.example/", NEXT = "https://ok.example/next", OTHER = "https://other.example/";
    private static final List<String> told = new ArrayList<>();

    public static void main(String[] args) throws Exception {
        navigation();
        windows();
        refusedWindows();
    }

    private static void navigation() throws Exception {
        WebNode node = node("");
        WebView web = node.view;
        // Until the page has a title, WebView calls it by its URL.
        web.currentTitle = "ok.example";
        web.client.onPageStarted(web, HOME, null);
        web.client.doUpdateVisitedHistory(web, HOME, false);
        says("nav " + HOME + " '' loading");
        web.currentTitle = "Home";
        web.chrome.onReceivedTitle(web, "Home");
        says("nav " + HOME + " 'Home' loading");
        web.client.onPageFinished(web, HOME);
        says("nav " + HOME + " 'Home'");
        web.chrome.onReceivedTitle(web, "Home");
        says();

        // history.pushState, then the title the page sets for it.
        web.historySize = 2;
        web.client.doUpdateVisitedHistory(web, NEXT, false);
        web.currentTitle = "Next";
        web.chrome.onReceivedTitle(web, "Next");
        says("nav " + NEXT + " 'Home' back", "nav " + NEXT + " 'Next' back");

        // HTML the app loaded commits as a data: URL, which the app is not told.
        web.client.onPageStarted(web, "about:blank", null);
        told.clear();
        web.client.doUpdateVisitedHistory(web, "data:text/html,x", false);
        says();

        // Another view's page, and a destroyed one's, say nothing.
        WebView other = new WebView(new Context());
        web.chrome.onReceivedTitle(other, "x");
        web.client.doUpdateVisitedHistory(other, OTHER, false);
        WebViewClient client = web.client;
        node.destroy();
        client.doUpdateVisitedHistory(web, OTHER, false);
        says();
    }

    private static void windows() throws Exception {
        WebNode node = node("");
        WebView web = node.view;
        check(!web.getSettings().multipleWindows, "a view whose app hears no window request supports windows");
        check(!web.chrome.onCreateWindow(web, false, true, message()), "a window was made that the app does not hear of");
        node.opensWindows(true);
        check(web.getSettings().multipleWindows, "the view does not support windows");

        WebView window = open(web, true);
        check(window.client.shouldOverrideUrlLoading(window, request(OTHER)), "the window loaded its URL");
        window.client.onPageStarted(window, OTHER, null);
        says("window " + OTHER + " pressed");
        check(window.destroyed && window.stopLoadingCalled, "the window stayed");

        // A URL WebView does not ask about is told as it starts; about:blank comes before the page's own.
        window = open(web, false);
        window.client.onPageStarted(window, "about:blank", null);
        says();
        window.client.onPageStarted(window, NEXT, null);
        says("window " + NEXT);

        // A window that never says its URL goes with the next one, a renderer that is gone, and the view.
        WebView silent = open(web, true), second = open(web, true);
        check(silent.destroyed && !second.destroyed, "the window before stayed");
        web.client.onRenderProcessGone(web, new RenderProcessGoneDetail() {
            @Override public boolean didCrash() { return true; }
            @Override public int rendererPriorityAtExit() { return 0; }
        });
        check(second.destroyed, "a window outlived the renderer");
        check(node.view != web && node.view.getSettings().multipleWindows, "the view made again supports no windows");
        WebView last = open(node.view, true);
        node.destroy();
        check(last.destroyed, "a window outlived its view");
        told.clear();
    }

    private static void refusedWindows() throws Exception {
        WebNode node = node("ok.example");
        node.opensWindows(true);
        WebView window = open(node.view, true);
        window.client.shouldOverrideUrlLoading(window, request(OTHER));
        window = open(node.view, true);
        window.client.shouldOverrideUrlLoading(window, request(NEXT));
        says("refused " + OTHER, "window " + NEXT + " pressed");
    }

    private static WebView open(WebView web, boolean pressed) {
        Message answer = message();
        check(web.chrome.onCreateWindow(web, false, pressed, answer), "no window was made");
        check(answer.sent == 1, "the page was answered " + answer.sent + " times");
        return ((WebView.WebViewTransport) answer.obj).getWebView();
    }

    private static Message message() {
        Message m = new Message();
        m.obj = new WebView.WebViewTransport();
        return m;
    }

    private static WebNode node(String hosts) throws Exception {
        WebNode node = new WebNode(new Context(), new WebNode.Reporter() {
            @Override public void report(int kind, String text, WebNode.Navigation nav) {
                if (kind != Protocol.EVENT_NAVIGATION_STATE_CHANGE) return;
                told.add("nav " + nav.url + " '" + nav.title + "'" + (nav.loading ? " loading" : "") + (nav.canGoBack ? " back" : ""));
            }
            @Override public void error(String text, WebNode.Navigation nav, String domain, int code) { told.add("refused " + nav.url); }
            @Override public void openWindow(String url, boolean userInitiated) { told.add("window " + url + (userInitiated ? " pressed" : "")); }
            @Override public void message(String data, String url) {}
            @Override public void download(String data) {}
            @Override public void askPermissions(String[] permissions, Consumer<Boolean> answer) { answer.accept(false); }
        });
        ByteArrayOutputStream bytes = new ByteArrayOutputStream();
        DataOutputStream d = new DataOutputStream(bytes);
        for (String s : new String[] {HOME, "", "", "", "", "", ""}) Protocol.writeString(d, s);
        d.writeByte(hosts.isEmpty() ? 0 : 1 << 2);
        for (String s : new String[] {hosts, "", ""}) Protocol.writeString(d, s);
        d.writeInt(0); // headers
        d.writeByte(0);
        node.configure(new DataInputStream(new ByteArrayInputStream(bytes.toByteArray())), true, null, 0, 1);
        return node;
    }

    private static WebResourceRequest request(String url) {
        return new WebResourceRequest() {
            @Override public Uri getUrl() { return Uri.parse(url); }
            @Override public boolean isForMainFrame() { return true; }
        };
    }

    private static void says(String... want) {
        check(told.equals(Arrays.asList(want)), "the app was told " + told + ", want " + Arrays.toString(want));
        told.clear();
    }

    private static void check(boolean ok, String message) {
        if (!ok) throw new AssertionError(message);
    }
}
