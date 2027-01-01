package org.json;

import java.util.LinkedHashMap;
import java.util.Map;

public class JSONObject {
    private final Map<String, Object> fields = new LinkedHashMap<>();

    JSONObject() {}

    void put(String k, Object v) { fields.put(k, v); }

    public String optString(String name) {
        Object v = fields.get(name);
        return v == null ? "" : String.valueOf(v);
    }

    public boolean optBoolean(String name) {
        Object v = fields.get(name);
        return v instanceof Boolean && (Boolean) v;
    }

    public long optLong(String name) {
        Object v = fields.get(name);
        return v instanceof Number ? ((Number) v).longValue() : 0L;
    }
}
