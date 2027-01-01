package dev.oneo.nsgo;

import java.util.HashMap;
import java.util.Map;

final class CanvasImages<T> {
    static final int LIMIT = 64;
    private final Map<String, T> entries = new HashMap<>();

    final class Lease implements AutoCloseable {
        final T value;
        Lease(T v) { this.value = v; }
        @Override public void close() {}
    }

    void put(String key, T value) { entries.put(key, value); }
    Lease acquire(String key) {
        T v = entries.get(key);
        return v != null ? new Lease(v) : null;
    }
    boolean isKept(String key) { return false; }
}
