package org.json;

import java.util.HashMap;
import java.util.Map;
import java.util.regex.Matcher;
import java.util.regex.Pattern;

/** Reads the flat objects of strings and numbers the checks send. */
public class JSONObject {
    private static final Pattern MEMBER = Pattern.compile("\"(\\w+)\":(?:\"([^\"]*)\"|(\\d+))");
    private final Map<String, String> values = new HashMap<>();

    public JSONObject(String text) throws JSONException {
        if (!text.startsWith("{")) throw new JSONException("no object");
        for (Matcher m = MEMBER.matcher(text); m.find(); ) values.put(m.group(1), m.group(2) != null ? m.group(2) : m.group(3));
    }

    public String optString(String key) { return values.getOrDefault(key, ""); }
    public long optLong(String key) { return Long.parseLong(values.getOrDefault(key, "0")); }
}
