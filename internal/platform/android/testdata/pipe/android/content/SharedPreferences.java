package android.content;

import java.util.HashMap;
import java.util.Map;

public class SharedPreferences {
    private final Map<String, Boolean> bools = new HashMap<>();

    public boolean getBoolean(String key, boolean def) {
        Boolean v = bools.get(key);
        return v != null ? v : def;
    }

    public Editor edit() {
        return new Editor();
    }

    public void clear() {
        bools.clear();
    }

    public final class Editor {
        public Editor putBoolean(String key, boolean value) {
            bools.put(key, value);
            return this;
        }

        public void apply() {}
    }
}
