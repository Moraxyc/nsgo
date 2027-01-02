package dev.oneo.nsgo;

import android.content.ClipData;
import android.content.ClipDescription;
import android.net.Uri;
import android.view.DragAndDropPermissions;
import android.view.DragEvent;
import android.view.View;
import java.util.ArrayList;
import java.util.List;
import java.util.Locale;

/**
 * Files dragged in from another app, for View.OnFileDrop: the surface's drag
 * events become enters, leaves and drops on the views the host finds under
 * them. A drop's content is copied into the cache on a thread of its own
 * while the drag's permissions last, as iOS copies its items, so the app gets
 * files it can open at any time.
 *
 * Where a drag is of text or a link that may be a file's too, which only the
 * drop tells, nothing hears of it before the drop.
 */
final class FileDrop {
    /** The surface files are dropped on, called on the UI thread but for copy. */
    interface Host {
        /** Whether any view takes files. */
        boolean listens();

        /** The view that takes files dropped at (x, y), in the surface's pixels, or null. */
        View target(float x, float y);

        /** Sends target's view an event of kind, or returns false if it no longer takes files. */
        boolean report(View target, int kind, String data);

        /** Asks to read the URIs of the drop e, null where its app grants none. */
        DragAndDropPermissions permissions(DragEvent e);

        /** Whether the drag e is of comes from a view of the same surface (FileDrag), whose URIs are the app's own. */
        boolean own(DragEvent e);

        /** Copies the URIs that can be read, on a thread of the drop's, and returns the copies' paths; own says that the app dragged them itself. */
        List<String> copy(List<Uri> uris, boolean own);

        /** Deletes copies no view was told of. */
        void discard(List<String> copies);

        /** Runs r on the UI thread. */
        void post(Runnable r);
    }

    /** What a drag carries: no files, perhaps files or files. */
    static final int NONE = 0, MAYBE = 1, FILES = 2;

    private final Host host;
    private int carries;
    /** The view that heard the drag enter. */
    private View over;

    FileDrop(Host host) {
        this.host = host;
    }

    /** What a drag of these types carries. An app describes a file by its type, and most add text/uri-list for its URI, as a link's drag has too. */
    static int carries(ClipDescription d) {
        int carries = NONE;
        for (int i = 0; d != null && i < d.getMimeTypeCount(); i++) {
            String type = d.getMimeType(i);
            if (type == null) continue;
            type = type.toLowerCase(Locale.ROOT);
            switch (type) {
                case "text/vnd.android.intent":
                case "application/vnd.android.activity":
                case "application/vnd.android.shortcut":
                case "application/vnd.android.task":
                case "vnd.android.document/directory":
                case "chrome/link":
                    break;
                case "text/plain":
                case "text/html":
                case "text/uri-list":
                    carries = Math.max(carries, MAYBE);
                    break;
                default:
                    if (!type.startsWith("text/x-moz")) return FILES;
            }
        }
        return carries;
    }

    /** Answers the surface's drag event e, whose point is in its pixels. */
    boolean onDrag(DragEvent e) {
        switch (e.getAction()) {
            case DragEvent.ACTION_DRAG_STARTED:
                move(null);
                carries = carries(e.getClipDescription());
                return carries != NONE && host.listens();
            case DragEvent.ACTION_DRAG_LOCATION:
                if (carries == FILES) move(host.target(e.getX(), e.getY()));
                return true;
            case DragEvent.ACTION_DRAG_EXITED:
            case DragEvent.ACTION_DRAG_ENDED:
                move(null);
                return true;
            case DragEvent.ACTION_DROP:
                return drop(e);
            default:
                return true;
        }
    }

    private void move(View to) {
        if (over == to) return;
        View from = over;
        over = to;
        if (from != null) host.report(from, Protocol.EVENT_FILE_DRAG_LEAVE, "");
        if (to != null) host.report(to, Protocol.EVENT_FILE_DRAG_ENTER, "");
    }

    /** Copies what e drops and reports it to the view under it, which hears the drag leave once it has the files, as on the desktops. */
    private boolean drop(DragEvent e) {
        List<Uri> uris = new ArrayList<>();
        ClipData clip = e.getClipData();
        for (int i = 0; clip != null && i < clip.getItemCount(); i++) {
            Uri uri = clip.getItemAt(i).getUri();
            // Only a content provider can grant what it offers. A file: URI could name this app's own private files.
            if (uri != null && "content".equals(uri.getScheme())) uris.add(uri);
        }
        move(uris.isEmpty() ? null : host.target(e.getX(), e.getY()));
        View to = over;
        if (to == null) return false;
        // The drag's end, which comes before the copies are ready, leaves the view to the drop.
        over = null;
        boolean own = host.own(e);
        DragAndDropPermissions permissions = own ? null : host.permissions(e);
        new Thread(() -> {
            List<String> copies = host.copy(uris, own);
            host.post(() -> {
                if (permissions != null) permissions.release();
                StringBuilder data = new StringBuilder();
                for (String path : copies) data.append(Protocol.sanitizeField(path)).append('\n');
                if (!copies.isEmpty() && !host.report(to, Protocol.EVENT_FILE_DROP, data.toString())) host.discard(copies);
                // Another drag may have come over the view since.
                if (over != to) host.report(to, Protocol.EVENT_FILE_DRAG_LEAVE, "");
            });
        }, "nsgo-file-drop").start();
        return true;
    }
}
