package dev.oneo.nsgo;

import android.graphics.Bitmap;
import java.util.Iterator;
import java.util.LinkedHashMap;
import java.util.Map;

/**
 * Process-wide decoded static-bitmap LRU cache for {@link ImageNode}, bounded
 * by allocation bytes ({@link #setLimit}) and entry count, matching the
 * decoded-picture caches on Apple, Linux and Windows. Evicted bitmaps are
 * dropped rather than recycled so views currently displaying a shared bitmap
 * stay safe until GC collects it.
 */
final class ImageCache {
    static final long DEFAULT_LIMIT = 32L * 1024 * 1024;
    static final int MAX_ENTRIES = 256;

    static final class Entry {
        final Bitmap bitmap;
        final int width, height;
        final int sample;
        final boolean reduced;
        final long bytes;

        Entry(Bitmap bitmap, int width, int height, int sample, boolean reduced) {
            this.bitmap = bitmap;
            this.width = width;
            this.height = height;
            this.sample = Math.max(sample, 1);
            this.reduced = reduced;
            this.bytes = Math.max(bitmap.getAllocationByteCount(), 0);
        }

        /**
         * Reports whether this cached decode has enough pixels for a view of
         * reqWidth by reqHeight pixels (0 when layout has not sized it yet).
         */
        boolean satisfies(int reqWidth, int reqHeight, boolean cover) {
            int bw = bitmap.getWidth(), bh = bitmap.getHeight();
            if (bw <= 0 || bh <= 0) return false;
            if (reqWidth <= 0 || reqHeight <= 0) {
                return sample <= 1 && !reduced;
            }
            if (reduced) {
                return cover && reqWidth <= bw && reqHeight <= bh;
            }
            if (sample > 1) {
                int needW = Math.min(width, reqWidth);
                int needH = Math.min(height, reqHeight);
                return bw >= needW && bh >= needH;
            }
            return true;
        }

        boolean covers(Entry other) {
            return sample <= other.sample && !reduced
                    && bitmap.getWidth() >= other.bitmap.getWidth()
                    && bitmap.getHeight() >= other.bitmap.getHeight();
        }
    }

    private static final LinkedHashMap<String, Entry> entries = new LinkedHashMap<>(64, .75f, true);
    private static long usedBytes;
    private static long limit = DEFAULT_LIMIT;

    private ImageCache() {}

    static String key(String sourceKey, boolean still, boolean nearest) {
        if (sourceKey == null || sourceKey.isEmpty()) return null;
        return sourceKey + "|" + (still ? '1' : '0') + "|" + (nearest ? '1' : '0');
    }

    static synchronized Entry get(String key, int reqWidth, int reqHeight, boolean cover) {
        if (key == null || limit <= 0) return null;
        Entry entry = entries.get(key);
        if (entry == null || entry.bitmap.isRecycled()) {
            if (entry != null) {
                entries.remove(key);
                usedBytes -= entry.bytes;
            }
            return null;
        }
        if (!entry.satisfies(reqWidth, reqHeight, cover)) return null;
        return entry;
    }

    static synchronized void put(String key, Entry entry) {
        if (key == null || entry == null || entry.bitmap == null || entry.bitmap.isRecycled()) return;
        if (limit <= 0 || entry.bytes > limit) return;
        Entry existing = entries.get(key);
        if (existing != null && !existing.bitmap.isRecycled() && existing.covers(entry)) {
            return;
        }
        Entry prev = entries.put(key, entry);
        if (prev != null) usedBytes -= prev.bytes;
        usedBytes += entry.bytes;
        evictLocked();
    }

    static synchronized void setLimit(long maxBytes) {
        limit = Math.max(maxBytes, 0L);
        evictLocked();
    }

    static synchronized void clear() {
        entries.clear();
        usedBytes = 0;
    }

    private static void evictLocked() {
        if (limit <= 0) {
            entries.clear();
            usedBytes = 0;
            return;
        }
        Iterator<Map.Entry<String, Entry>> it = entries.entrySet().iterator();
        while ((usedBytes > limit || entries.size() > MAX_ENTRIES) && it.hasNext()) {
            Map.Entry<String, Entry> oldest = it.next();
            usedBytes -= oldest.getValue().bytes;
            it.remove();
        }
        if (usedBytes < 0) usedBytes = 0;
    }
}
