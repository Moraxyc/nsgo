package android.text;

import java.lang.reflect.Array;
import java.util.ArrayList;
import java.util.List;

/** The spans of a text, in the order they were set. */
public final class SpanList {
    private static final class Entry {
        final Object what;
        int start, end;

        Entry(Object what, int start, int end) {
            this.what = what;
            this.start = start;
            this.end = end;
        }
    }

    private final List<Entry> entries = new ArrayList<>();

    private Entry find(Object what) {
        for (Entry e : entries) if (e.what == what) return e;
        return null;
    }

    public int start(Object what) {
        Entry e = find(what);
        return e == null ? -1 : e.start;
    }

    public int end(Object what) {
        Entry e = find(what);
        return e == null ? -1 : e.end;
    }

    public void set(Object what, int start, int end) {
        remove(what);
        entries.add(new Entry(what, start, end));
    }

    public void remove(Object what) {
        entries.removeIf(e -> e.what == what);
    }

    @SuppressWarnings("unchecked")
    public <T> T[] get(int start, int end, Class<T> type) {
        List<T> out = new ArrayList<>();
        for (Entry e : entries) if (type.isInstance(e.what) && e.start < end && e.end > start) out.add((T) e.what);
        return out.toArray((T[]) Array.newInstance(type, 0));
    }

    /** Replaces the text from start to end by source, whose spans come with it. */
    public void replace(int start, int end, CharSequence source) {
        entries.removeIf(e -> e.start >= start && e.end <= end);
        int moved = source.length() - (end - start);
        for (Entry e : entries) {
            if (e.start >= end) e.start += moved;
            if (e.end >= end) e.end += moved;
        }
        if (!(source instanceof Spanned)) return;
        Spanned from = (Spanned) source;
        for (Object what : from.getSpans(0, from.length(), Object.class)) {
            set(what, start + from.getSpanStart(what), start + from.getSpanEnd(what));
        }
    }
}
