package dev.oneo.nsgo;

import android.content.Context;
import android.net.Uri;

final class IncomingShare {
    static boolean granted(Context context, Uri uri) { return uri.toString().startsWith("content://files/"); }
}
