package dev.oneo.nsgo;

import android.content.Context;
import android.net.Uri;
import java.io.IOException;

final class Services {
    static final String CAMERA_PERMISSION = "camera";

    static boolean openURL(Context context, String url) { return true; }
    static String share(Context context, String text, String[] paths, String[] names, String[] mimes) { return ""; }
    static boolean openFile(Context context, String path, String name, String mime, String[] error) { return true; }
    static String installPackage(Context context, String path, String name) { return ""; }
    static boolean installSettings(Context context) { return true; }
    static Uri savePhoto(Context context, String from, String name, String mime) throws IOException {
        return Uri.parse("content://media/photos/" + name);
    }
    static Uri saveVideo(Context context, String from, String name, String mime) throws IOException {
        return Uri.parse("content://media/videos/" + name);
    }
}
