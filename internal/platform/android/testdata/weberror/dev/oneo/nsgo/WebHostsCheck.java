package dev.oneo.nsgo;

import android.content.Context;
import android.net.Uri;
import android.webkit.RenderProcessGoneDetail;
import android.webkit.WebBackForwardList;
import android.webkit.WebResourceRequest;
import android.webkit.WebView;
import java.io.ByteArrayInputStream;
import java.io.ByteArrayOutputStream;
import java.io.DataInputStream;
import java.io.DataOutputStream;
import java.util.ArrayList;
import java.util.Arrays;
import java.util.List;
import java.util.function.Consumer;

/** Has WebNode start loads its hosts refuse, without Go's check before it: sources, base URLs, and what WebNode starts itself once the hosts narrowed while a page is shown (a reload, a history step, a page loaded again after its renderer process was gone, a restored checkpoint). */
public final class WebHostsCheck {
    private static final String OK = "https://ok.example/", OLD = "https://old.example/page";
    private static final List<String> refused = new ArrayList<>();
    private static final List<Integer> kinds = new ArrayList<>();

    public static void main(String[] args) throws Exception {
        WebNode node = node();
        node.command(Protocol.WEB_LOAD, OK, "", "");
        check(node.view.loadUrlCalls == 0, "a load before the config loaded");
        refusals(OK);

        configure(node, "ok.example", OLD, "", "", false, null);
        check(node.view.loadUrlCalls == 0, "a source outside the hosts loaded");
        refusals(OLD);
        configure(node, "ok.example", "", "<p>x</p>", OLD, false, null);
        check(node.view.loadUrlCalls == 0, "a base URL outside the hosts loaded");
        refusals(OLD);
        node.command(Protocol.WEB_LOAD, OLD, "", "");
        node.command(Protocol.WEB_LOAD, "", "<p>x</p>", OLD);
        node.command(Protocol.WEB_LOAD, "file:///x.html", "", "");
        check(node.view.loadUrlCalls == 0, "a WebLoad outside the hosts loaded");
        refusals(OLD, OLD, "file:///x.html");

        int loads = 0;
        for (String[] src : new String[][] {{OK, "", ""}, {"about:blank", "", ""}, {"data:text/html,x", "", ""}, {"", "<p>x</p>", ""}, {"", "<p>x</p>", OK}}) {
            node.command(Protocol.WEB_LOAD, src[0], src[1], src[2]);
            check(node.view.loadUrlCalls == ++loads, "an allowed load did not: " + Arrays.toString(src));
        }
        refusals();

        // The hosts narrow while the page at OLD is shown.
        node = shown();
        configure(node, "ok.example", OK, "", "", false, null);
        check(node.view.loadUrlCalls == 1, "narrowing the hosts loaded a page");
        node.command(Protocol.WEB_RELOAD, "", null, null);
        check(node.view.reloadCalls == 0, "a page outside the narrowed hosts reloaded");
        refusals(OLD);
        node.view.history = new WebBackForwardList(Arrays.asList(OK, OLD, OK, OK, OLD), 3);
        node.command(Protocol.WEB_GO_FORWARD, "", null, null);
        check(node.view.steps.isEmpty(), "went forward outside the hosts");
        refusals(OLD);
        // goBack might skip the allowed entry for the refused one behind it.
        node.command(Protocol.WEB_GO_BACK, "", null, null);
        check(node.view.steps.equals(List.of("-1")), "back past a refused entry went " + node.view.steps);
        node.view.history = new WebBackForwardList(Arrays.asList(OK, OK, "about:blank"), 1);
        node.command(Protocol.WEB_GO_BACK, "", null, null);
        node.command(Protocol.WEB_GO_FORWARD, "", null, null);
        check(node.view.steps.equals(List.of("-1", "back", "forward")), "allowed steps went " + node.view.steps);
        refusals();

        // What WebView starts without asking: the request is answered here, the page left for about:blank, and neither its load nor a script reaches the app or the page.
        node = shown();
        configure(node, "ok.example", OK, "", "", false, null);
        node.view.loadUrlCalls = 0;
        kinds.clear();
        check(node.view.client.shouldInterceptRequest(node.view, request(OLD, true)).statusCode == 403, "the page's request went out");
        check(node.view.client.shouldInterceptRequest(node.view, request(OLD, false)) == null, "a frame's request was held");
        check(node.view.client.shouldInterceptRequest(node.view, request(OK, true)) == null, "an allowed request was held");
        node.view.lastEvaluatedScript = "";
        node.view.client.onPageStarted(node.view, OLD, null);
        node.view.client.onReceivedError(node.view, request(OLD, true), null);
        node.command(Protocol.WEB_INJECT_JAVASCRIPT, "x", null, null);
        node.view.client.onPageFinished(node.view, OLD);
        check(node.view.loadUrlCalls == 1 && node.view.lastLoadedUrl.equals("about:blank"), "the page stayed at " + node.view.lastLoadedUrl);
        check(kinds.isEmpty() && node.view.lastEvaluatedScript.isEmpty(), "the page was reported " + kinds + " or ran " + node.view.lastEvaluatedScript);
        refusals(OLD);
        node.view.client.onPageStarted(node.view, "about:blank", null);
        node.view.client.onPageFinished(node.view, "about:blank");
        check(kinds.contains(Protocol.EVENT_LOAD), "about:blank did not load");
        node.view.history = new WebBackForwardList(Arrays.asList(OK, OLD, "about:blank"), 2);
        node.command(Protocol.WEB_GO_BACK, "", null, null);
        check(node.view.steps.equals(List.of("-2")), "back from about:blank went " + node.view.steps);
        refusals();

        // Its renderer process gone, the page does not load again, nor when asked to, but an allowed source does.
        node = shown();
        configure(node, "ok.example", OK, "", "", false, null);
        WebView dead = node.view;
        dead.currentUrl = OLD;
        dead.client.onRenderProcessGone(dead, new RenderProcessGoneDetail() {
            @Override public boolean didCrash() { return true; }
            @Override public int rendererPriorityAtExit() { return 0; }
        });
        node.command(Protocol.WEB_RELOAD, "", null, null);
        check(node.view != dead && node.view.loadUrlCalls == 0, "a page outside the hosts loaded again after its renderer was gone");
        refusals("gone " + OLD, OLD, OLD);
        node.command(Protocol.WEB_LOAD, OK, "", "");
        check(OK.equals(node.view.lastLoadedUrl), "the view did not recover");

        // A checkpoint of a page the hosts leave out is not restored: the source loads.
        for (String hosts : new String[] {"ok.example", "ok.example old.example"}) {
            NativeStateStore store = new NativeStateStore();
            node = node();
            configure(node, "ok.example old.example", OK, "", "", true, store);
            node.view.currentUrl = OLD;
            store.putWeb(0, 1, node.checkpoint(true));
            node = node();
            configure(node, hosts, OK, "", "", true, store);
            boolean narrowed = hosts.equals("ok.example");
            check(node.view.restoreStateCalls == (narrowed ? 0 : 1) && node.view.loadUrlCalls == (narrowed ? 1 : 0), "checkpoint under " + hosts);
            refusals(narrowed ? new String[] {OLD} : new String[0]);
        }

        // An unrestricted view loads, reloads and steps anywhere.
        node = node();
        configure(node, "", OLD, "", "", false, null);
        node.command(Protocol.WEB_LOAD, "file:///x.html", "", "");
        node.command(Protocol.WEB_LOAD, "", "<p>x</p>", OLD);
        node.command(Protocol.WEB_RELOAD, "", null, null);
        node.view.history = new WebBackForwardList(Arrays.asList("file:///x.html", OLD), 1);
        node.command(Protocol.WEB_GO_BACK, "", null, null);
        check(node.view.loadUrlCalls == 3 && node.view.reloadCalls == 1 && node.view.steps.equals(List.of("back")), "an unrestricted view was held");
        refusals();
    }

    /** A node showing OLD, which its page went to from OK. */
    private static WebNode shown() throws Exception {
        WebNode node = node();
        configure(node, "ok.example old.example", OK, "", "", false, null);
        node.view.currentUrl = OLD;
        return node;
    }

    private static WebNode node() {
        return new WebNode(new Context(), new WebNode.Reporter() {
            @Override public void report(int kind, String text, WebNode.Navigation navigation) { kinds.add(kind); }
            @Override public void error(String text, WebNode.Navigation nav, String domain, int code) {
                boolean gone = domain.equals(WebNode.GONE_DOMAIN);
                check(gone || domain.isEmpty() && text.equals("nsgo: the web view may not navigate to " + nav.url + " (the webview capability's hosts or schemes)"), "reported " + text);
                refused.add(gone ? "gone " + nav.url : nav.url);
            }
            @Override public void message(String data, String url) {}
            @Override public void download(String data) {}
            @Override public void askPermissions(String[] permissions, Consumer<Boolean> answer) { answer.accept(false); }
        });
    }

    private static WebResourceRequest request(String url, boolean mainFrame) {
        return new WebResourceRequest() {
            @Override public Uri getUrl() { return Uri.parse(url); }
            @Override public boolean isForMainFrame() { return mainFrame; }
        };
    }

    private static void refusals(String... want) {
        check(refused.equals(Arrays.asList(want)), "refused " + refused + ", want " + Arrays.toString(want));
        refused.clear();
    }

    private static void check(boolean ok, String message) {
        if (!ok) throw new AssertionError(message);
    }

    /** Sends node a config, restricted to hosts unless they are "". */
    private static void configure(WebNode node, String hosts, String src, String html, String baseURL, boolean preserve, NativeStateStore store) throws Exception {
        ByteArrayOutputStream bytes = new ByteArrayOutputStream();
        DataOutputStream d = new DataOutputStream(bytes);
        for (String s : new String[] {src, html, baseURL, "", "", "", ""}) Protocol.writeString(d, s);
        d.writeByte(hosts.isEmpty() ? 0 : 1 << 2);
        for (String s : new String[] {hosts, "", ""}) Protocol.writeString(d, s);
        d.writeInt(0); // headers
        d.writeByte(preserve ? 1 : 0);
        node.configure(new DataInputStream(new ByteArrayInputStream(bytes.toByteArray())), true, store, 0, 1);
    }
}
