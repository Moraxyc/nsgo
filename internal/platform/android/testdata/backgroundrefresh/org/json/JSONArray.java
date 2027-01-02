package org.json;

import java.util.ArrayList;
import java.util.List;

/** Minimal org.json.JSONArray for the lists in BackgroundRefreshService's reports. */
public class JSONArray {
    private final List<Object> values = new ArrayList<>();
    public JSONArray put(Object value) { values.add(value); return this; }
    public int length() { return values.size(); }
    public JSONObject optJSONObject(int i) { return i < values.size() && values.get(i) instanceof JSONObject o ? o : null; }
    @Override
    public String toString() {
        List<String> parts = new ArrayList<>();
        for (Object v : values) parts.add(String.valueOf(v));
        return "[" + String.join(",", parts) + "]";
    }
}
