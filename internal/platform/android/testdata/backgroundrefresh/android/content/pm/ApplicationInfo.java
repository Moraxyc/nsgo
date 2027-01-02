package android.content.pm;

import android.os.Bundle;

public class ApplicationInfo {
    public String label;
    public Bundle metaData;
    public CharSequence loadLabel(PackageManager packages) { return label; }
}
