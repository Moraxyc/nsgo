package dev.oneo.nsgo;

import android.content.Context;
import android.content.Intent;
import android.net.Uri;
import java.util.concurrent.TimeUnit;

public final class OpenedFilesCheck {
    private static final NsgoView view = new NsgoView();

    private static Intent open(String uri, String type) {
        return new Intent(Intent.ACTION_VIEW).setDataAndType(new Uri(uri), type);
    }

    private static void receive(Intent intent) {
        OpenedFiles.receive(new Context(), view, intent, asked -> asked.getType().equals("application/octet-stream")
                && asked.getAction().equals(Intent.ACTION_VIEW) && asked.getData().equals(intent.getData()));
    }

    /** Opens intent and then a document that is always read, so that the next one delivered tells whether intent's was. */
    private static void check(String name, Intent intent, String want) throws InterruptedException {
        receive(intent);
        receive(open("content://files/last.flow", "application/octet-stream"));
        String got = view.opened.poll(10, TimeUnit.SECONDS);
        if (!("/copies/" + (want == null ? "last.flow" : want)).equals(got)) throw new AssertionError(name + ": opened " + got);
        if (want != null && !"/copies/last.flow".equals(view.opened.poll(10, TimeUnit.SECONDS))) throw new AssertionError(name + ": the next document is lost");
    }

    public static void main(String[] args) throws InterruptedException {
        for (Intent other : new Intent[] {new Intent(Intent.ACTION_VIEW), open("myapp://settings", null), open("file:///sdcard/a.flow", null),
                new Intent("android.intent.action.SEND").setDataAndType(new Uri("content://files/a.flow"), null)}) {
            if (OpenedFiles.opens(other)) throw new AssertionError("no document: " + other.getAction() + " " + other.getData());
        }
        if (!OpenedFiles.opens(open("content://files/a.flow", null))) throw new AssertionError("a document is none");

        check("a declared type", open("content://files/a.flow", "Application/Octet-Stream"), "a.flow");
        check("the provider's type", open("content://files/b.flow", null), "b.flow");
        check("no type", open("content://files/c", null), null);
        check("an undeclared type", open("content://files/d.pdf", "application/pdf"), null);
        check("one not granted", open("content://private/e.flow", "application/octet-stream"), null);
        check("one not read", open("content://files/unreadable.flow", "application/octet-stream"), null);
        check("one revoked", open("content://files/revoked.flow", "application/octet-stream"), null);
        check("one of the recents", open("content://files/f.flow", "application/octet-stream")
                .addFlags(Intent.FLAG_ACTIVITY_LAUNCHED_FROM_HISTORY), null);
        OpenedFiles.offer(new Uri("content://own/g.flow"));
        check("the app's own", open("content://own/g.flow", "application/octet-stream"), "g.flow");
        check("the app's own it did not offer", open("content://own/h.flow", "application/octet-stream"), null);
        // The worker is no daemon.
        System.exit(0);
    }
}
