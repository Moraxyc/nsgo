package android.os;

import java.util.HashSet;
import java.util.Set;

public class PowerManager {
    public static final Set<String> ignoring = new HashSet<>();
    public boolean isIgnoringBatteryOptimizations(String packageName) {
        return ignoring.contains(packageName);
    }
}
