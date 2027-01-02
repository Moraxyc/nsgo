package android.os;

import java.util.HashMap;
import java.util.Map;

public class Bundle {
    private final Map<String, Object> values = new HashMap<>();

    public Bundle() {}
    public Bundle(Bundle other) { values.putAll(other.values); }
    public void putInt(String key, int value) { values.put(key, value); }
    public void putBundle(String key, Bundle value) { values.put(key, value); }
    public Bundle getBundle(String key) { return (Bundle) values.get(key); }
    public String getString(String key) { return (String) values.get(key); }
    public boolean getBoolean(String key) { return Boolean.TRUE.equals(values.get(key)); }
    public void putBoolean(String key, boolean value) { values.put(key, value); }
    public void putString(String key, String value) { values.put(key, value); }
    public boolean containsKey(String key) { return values.containsKey(key); }
    public Object get(String key) { return values.get(key); }
}
