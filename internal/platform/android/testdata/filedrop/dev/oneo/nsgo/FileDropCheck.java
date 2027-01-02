package dev.oneo.nsgo;

import android.content.ClipData;
import android.content.ClipDescription;
import android.net.Uri;
import android.view.DragAndDropPermissions;
import android.view.DragEvent;
import android.view.View;
import java.util.ArrayList;
import java.util.List;
import java.util.concurrent.BlockingQueue;
import java.util.concurrent.LinkedBlockingQueue;
import java.util.concurrent.TimeUnit;

/** Checks which drags the surface takes, what its views hear of them, and what becomes of a drop's copies. */
public final class FileDropCheck implements FileDrop.Host {
    private static final ClipDescription IMAGE = new ClipDescription("image/png", "text/uri-list"),
            TEXT = new ClipDescription("text/plain"), LINK = new ClipDescription("text/plain", "text/uri-list");

    /** left is under x < 100 and right under x < 200. */
    private final View left = new View("left"), right = new View("right");
    private final List<View> gone = new ArrayList<>();
    private final StringBuilder said = new StringBuilder();
    private final BlockingQueue<Runnable> posted = new LinkedBlockingQueue<>();
    private final FileDrop drop = new FileDrop(this);
    private DragAndDropPermissions permissions;
    private boolean listens = true, own;
    private Thread copier;

    @Override public boolean listens() { return listens; }

    @Override public View target(float x, float y) {
        return x < 100 ? left : x < 200 ? right : null;
    }

    @Override public boolean report(View target, int kind, String data) {
        if (gone.contains(target)) return false;
        said.append(kind == Protocol.EVENT_FILE_DRAG_ENTER ? "enter " : kind == Protocol.EVENT_FILE_DRAG_LEAVE ? "leave " : "drop ")
                .append(target.name).append(data.isEmpty() ? "" : " " + data.trim().replace('\n', ',')).append("; ");
        return true;
    }

    @Override public DragAndDropPermissions permissions(DragEvent e) {
        check("permissions asked for the app's own files", own, false);
        return permissions = new DragAndDropPermissions();
    }

    @Override public boolean own(DragEvent e) { return own; }

    /** Copies every URI but those that hold "unreadable". */
    @Override public List<String> copy(List<Uri> uris, boolean own) {
        copier = Thread.currentThread();
        check("whose files are copied", own, this.own);
        if (!own) check("the permissions while copying", permissions.released, false);
        List<String> copies = new ArrayList<>();
        for (Uri uri : uris) {
            String s = uri.toString();
            if (!s.contains("unreadable")) copies.add(s.substring(s.lastIndexOf('/')));
        }
        return copies;
    }

    @Override public void discard(List<String> copies) { said.append("discard ").append(copies).append("; "); }

    @Override public void post(Runnable r) { posted.add(r); }

    private boolean drag(int action, float x, ClipDescription d, ClipData clip) {
        return drop.onDrag(new DragEvent(action, x, d, clip));
    }

    private void delivered() throws Exception {
        Runnable r = posted.poll(20, TimeUnit.SECONDS);
        if (r == null) throw new AssertionError("the drop was never delivered");
        r.run();
        if (!own) check("the permissions are released", permissions.released, true);
        check("copies off the UI thread", copier != Thread.currentThread(), true);
    }

    private void heard(String name, String want) {
        check(name, said.toString().trim(), want);
        said.setLength(0);
    }

    private static void check(String name, Object got, Object want) {
        if (!got.equals(want)) throw new AssertionError(name + ": got " + got + ", want " + want);
    }

    private static void carries(int want, String... types) {
        check("a drag of " + String.join(", ", types), FileDrop.carries(new ClipDescription(types)), want);
    }

    private static void name(String name, String extension, String want) {
        check("the name of " + name, Protocol.fileName(name, extension), want);
    }

    public static void main(String[] args) throws Exception {
        carries(FileDrop.FILES, "image/png");
        carries(FileDrop.FILES, "text/uri-list", "Application/PDF");
        carries(FileDrop.FILES, "application/vnd.android.package-archive");
        carries(FileDrop.FILES, "*/*");
        carries(FileDrop.MAYBE, "text/plain");
        carries(FileDrop.MAYBE, "chrome/link", "text/html", "text/x-moz-url", "text/plain");
        carries(FileDrop.NONE);
        carries(FileDrop.NONE, "application/vnd.android.shortcut");
        carries(FileDrop.NONE, "vnd.android.document/directory");
        check("a drag of nothing", FileDrop.carries(null), FileDrop.NONE);

        name("photo.jpg", "jpg", "photo.jpg");
        name("photo", "jpg", "photo.jpg");
        name("..", null, "file");
        name(null, "pdf", "file.pdf");
        name(" ", null, "file");
        name("../../databases/app.db", null, ".._.._databases_app.db");
        name("..\\a\n\tb\0.txt", "txt", ".._a__b_.txt");
        name("/", null, "_");
        name(".hidden", null, ".hidden");
        name("a\ud800.txt", null, "a?.txt");
        String longName = Protocol.fileName("\u6587".repeat(300) + ".txt", null);
        check("a long name", longName, "\u6587".repeat(78) + ".txt");

        new FileDropCheck().run();
    }

    private void run() throws Exception {
        listens = false;
        check("a drag no view takes", drag(DragEvent.ACTION_DRAG_STARTED, 0, IMAGE, null), false);
        listens = true;
        check("a shortcut's drag", drag(DragEvent.ACTION_DRAG_STARTED, 0, new ClipDescription("application/vnd.android.shortcut"), null), false);

        check("an image's drag", drag(DragEvent.ACTION_DRAG_STARTED, 0, IMAGE, null), true);
        heard("a drag elsewhere", "");
        drag(DragEvent.ACTION_DRAG_ENTERED, 0, IMAGE, null);
        drag(DragEvent.ACTION_DRAG_LOCATION, 10, IMAGE, null);
        drag(DragEvent.ACTION_DRAG_LOCATION, 20, IMAGE, null);
        heard("over the left", "enter left;");
        drag(DragEvent.ACTION_DRAG_LOCATION, 110, IMAGE, null);
        heard("on to the right", "leave left; enter right;");
        drag(DragEvent.ACTION_DRAG_LOCATION, 210, IMAGE, null);
        heard("past both", "leave right;");
        drag(DragEvent.ACTION_DRAG_LOCATION, 110, IMAGE, null);
        drag(DragEvent.ACTION_DRAG_EXITED, 0, IMAGE, null);
        heard("out of the surface", "enter right; leave right;");
        drag(DragEvent.ACTION_DRAG_LOCATION, 110, IMAGE, null);
        drag(DragEvent.ACTION_DRAG_ENDED, 0, null, null);
        heard("a cancelled drag", "enter right; leave right;");

        ClipData two = new ClipData("content://a/1.png", "content://a/unreadable.png", "file:///data/secret", null, "content://a/2.png");
        drag(DragEvent.ACTION_DRAG_STARTED, 0, IMAGE, null);
        drag(DragEvent.ACTION_DRAG_LOCATION, 10, IMAGE, null);
        check("the drop is taken", drag(DragEvent.ACTION_DROP, 10, IMAGE, two), true);
        drag(DragEvent.ACTION_DRAG_ENDED, 0, null, null);
        heard("while the files are copied", "enter left;");
        delivered();
        heard("a drop", "drop left /1.png,/2.png; leave left;");

        // The view goes while its files are copied.
        drag(DragEvent.ACTION_DRAG_STARTED, 0, IMAGE, null);
        drag(DragEvent.ACTION_DROP, 110, IMAGE, new ClipData("content://a/1.png"));
        gone.add(right);
        delivered();
        heard("a drop on a view that went", "enter right; discard [/1.png];");
        gone.clear();

        drag(DragEvent.ACTION_DRAG_STARTED, 0, IMAGE, null);
        drag(DragEvent.ACTION_DROP, 10, IMAGE, new ClipData("content://a/unreadable.png"));
        delivered();
        heard("a drop of nothing readable", "enter left; leave left;");

        // The next drag comes over the view before the last one's files are ready, and leaves it by itself.
        drag(DragEvent.ACTION_DRAG_STARTED, 0, IMAGE, null);
        drag(DragEvent.ACTION_DROP, 10, IMAGE, new ClipData("content://a/1.png"));
        drag(DragEvent.ACTION_DRAG_STARTED, 0, IMAGE, null);
        drag(DragEvent.ACTION_DRAG_LOCATION, 10, IMAGE, null);
        delivered();
        drag(DragEvent.ACTION_DRAG_ENDED, 0, null, null);
        heard("a drag after a drop", "enter left; enter left; drop left /1.png; leave left;");

        // The app drags its own files, whose URIs need no permission and grant none.
        own = true;
        drag(DragEvent.ACTION_DRAG_STARTED, 0, IMAGE, null);
        check("the app's own files are taken", drag(DragEvent.ACTION_DROP, 10, IMAGE, new ClipData("content://own/1.png")), true);
        delivered();
        heard("a drop of the app's own files", "enter left; drop left /1.png; leave left;");
        own = false;

        check("a link's drag", drag(DragEvent.ACTION_DRAG_STARTED, 0, LINK, null), true);
        drag(DragEvent.ACTION_DRAG_LOCATION, 10, LINK, null);
        heard("a link over a view", "");
        check("a link's drop", drag(DragEvent.ACTION_DROP, 10, LINK, new ClipData("https://nsgo.dev")), false);
        heard("a link dropped", "");
        drag(DragEvent.ACTION_DRAG_STARTED, 0, TEXT, null);
        check("a text's drop", drag(DragEvent.ACTION_DROP, 10, TEXT, new ClipData((String) null)), false);
        heard("text dropped", "");
        drag(DragEvent.ACTION_DRAG_STARTED, 0, LINK, null);
        check("a text file's drop", drag(DragEvent.ACTION_DROP, 10, LINK, new ClipData("content://a/n.txt")), true);
        delivered();
        heard("a text file dropped", "enter left; drop left /n.txt; leave left;");
    }
}
