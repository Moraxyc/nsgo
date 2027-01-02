package android.util;

import java.util.ArrayList;
import java.util.List;

public class Log {
    public static final List<String> warnings = new ArrayList<>();

    public static int w(String tag, String message) {
        warnings.add(tag + ": " + message);
        return 0;
    }

    public static int w(String tag, String message, Throwable error) {
        warnings.add(tag + ": " + message);
        return 0;
    }
}
