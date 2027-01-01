package android.content;

import android.net.Uri;

public class ClipData {
    public static class Item {
        private final Uri uri;

        Item(Uri uri) { this.uri = uri; }
        public Uri getUri() { return uri; }
    }

    private final Item[] items;

    /** A clip of URIs; null is an item of text. */
    public ClipData(String... uris) {
        items = new Item[uris.length];
        for (int i = 0; i < uris.length; i++) items[i] = new Item(uris[i] == null ? null : new Uri(uris[i]));
    }

    public int getItemCount() { return items.length; }
    public Item getItemAt(int index) { return items[index]; }
}
