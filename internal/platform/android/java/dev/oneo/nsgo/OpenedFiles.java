package dev.oneo.nsgo;

import android.content.Context;
import android.content.Intent;
import android.net.Uri;
import android.util.Log;
import java.io.File;
import java.io.IOException;
import java.util.Collections;
import java.util.HashSet;
import java.util.Set;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import java.util.function.Predicate;

/**
 * Copies the document another app opens with this one into the cache while
 * the receiving activity holds its URI permission, as iOS imports opened
 * documents, so the app gets a path it can read at any time.
 */
final class OpenedFiles {
    private static final String TAG = "NsgoOpenFile";
    // Documents arrive in the order they were opened, and provider I/O stays off the UI thread.
    private static final ExecutorService worker = Executors.newSingleThreadExecutor();
    /** The URIs of the app's own files it asked the system to open, which the user may open with the app itself. */
    private static final Set<Uri> own = Collections.synchronizedSet(new HashSet<>());

    private OpenedFiles() {}

    /** Whether intent opens a document rather than a link. */
    static boolean opens(Intent intent) {
        Uri uri = intent.getData();
        return Intent.ACTION_VIEW.equals(intent.getAction()) && uri != null && "content".equals(uri.getScheme());
    }

    /** Lets the app receive uri, one of its FileProvider's, which it hands to whichever app the user chooses. */
    static void offer(Uri uri) {
        own.add(uri);
    }

    /** Copies the document of an intent that opens() and declared says the manifest's filters take, and hands it to view. */
    static void receive(Context context, NsgoView view, Intent intent, Predicate<Intent> declared) {
        if ((intent.getFlags() & Intent.FLAG_ACTIVITY_LAUNCHED_FROM_HISTORY) != 0) return;
        Uri uri = intent.getData();
        String sent = intent.getType();
        worker.execute(() -> {
            try {
                // A provider on another thread than the UI's may take its time to name the type.
                String type = Intent.normalizeMimeType(sent != null ? sent : context.getContentResolver().getType(uri));
                if (type == null || !declared.test(new Intent(Intent.ACTION_VIEW).setDataAndType(uri, type))) {
                    Log.w(TAG, "the app declares no file type for a document of type " + type);
                    return;
                }
                if (!own.contains(uri) && !IncomingShare.granted(context, uri)) {
                    Log.w(TAG, "the app that opened a document did not grant reading it");
                    return;
                }
                File file = Services.copyOpened(context, uri);
                view.post(() -> view.openFile(file.getAbsolutePath()));
            } catch (IOException | RuntimeException e) {
                Log.w(TAG, "cannot read an opened document", e);
            }
        });
    }
}
