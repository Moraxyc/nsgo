package dev.oneo.nsgo;

import android.content.Context;
import android.net.Uri;
import java.io.File;
import java.io.IOException;

final class Services {
    static File copyOpened(Context context, Uri uri) throws IOException {
        String text = uri.toString();
        if (text.contains("unreadable")) throw new IOException("unreadable");
        if (text.contains("revoked")) throw new SecurityException("revoked");
        return new File("/copies/" + text.substring(text.lastIndexOf('/') + 1));
    }
}
