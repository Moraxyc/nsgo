package android.content;

import android.net.Uri;

public class ContentResolver {
    public String getType(Uri uri) { return uri.toString().endsWith(".flow") ? "application/octet-stream" : null; }
}
