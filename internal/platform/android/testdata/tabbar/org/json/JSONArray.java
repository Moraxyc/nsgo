package org.json;

import java.util.ArrayList;
import java.util.List;

public class JSONArray {
    private final List<Object> items = new ArrayList<>();

    public JSONArray() {}

    public JSONArray(String json) throws JSONException {
        if (json == null) throw new JSONException("null");
        Parser p = new Parser(json);
        p.expect('[');
        p.ws();
        if (!p.peek(']')) {
            while (true) {
                items.add(p.value());
                p.ws();
                if (p.peek(',')) {
                    p.pos++;
                } else {
                    break;
                }
            }
        }
        p.expect(']');
    }

    public int length() { return items.size(); }

    public JSONObject optJSONObject(int index) {
        if (index < 0 || index >= items.size()) return null;
        Object v = items.get(index);
        return v instanceof JSONObject ? (JSONObject) v : null;
    }

    private static final class Parser {
        final String s;
        int pos;

        Parser(String s) { this.s = s; }

        void ws() {
            while (pos < s.length() && Character.isWhitespace(s.charAt(pos))) pos++;
        }

        boolean peek(char c) {
            ws();
            return pos < s.length() && s.charAt(pos) == c;
        }

        void expect(char c) throws JSONException {
            ws();
            if (pos >= s.length() || s.charAt(pos) != c) throw new JSONException("expected " + c);
            pos++;
        }

        Object value() throws JSONException {
            ws();
            if (pos >= s.length()) throw new JSONException("eof");
            char c = s.charAt(pos);
            if (c == '{') return object();
            if (c == '"') return string();
            if (s.startsWith("true", pos)) { pos += 4; return Boolean.TRUE; }
            if (s.startsWith("false", pos)) { pos += 5; return Boolean.FALSE; }
            if (s.startsWith("null", pos)) { pos += 4; return null; }
            int start = pos;
            if (c == '-') pos++;
            while (pos < s.length() && Character.isDigit(s.charAt(pos))) pos++;
            if (pos == start) throw new JSONException("bad token at " + pos);
            return Long.parseLong(s.substring(start, pos));
        }

        JSONObject object() throws JSONException {
            expect('{');
            JSONObject o = new JSONObject();
            ws();
            if (!peek('}')) {
                while (true) {
                    String k = string();
                    expect(':');
                    o.put(k, value());
                    ws();
                    if (peek(',')) {
                        pos++;
                    } else {
                        break;
                    }
                }
            }
            expect('}');
            return o;
        }

        String string() throws JSONException {
            expect('"');
            StringBuilder out = new StringBuilder();
            while (pos < s.length()) {
                char c = s.charAt(pos++);
                if (c == '"') return out.toString();
                if (c == '\\' && pos < s.length()) out.append(s.charAt(pos++));
                else out.append(c);
            }
            throw new JSONException("unterminated string");
        }
    }
}
