package android.text;

public class SpannableString implements Spannable {
    private final String text;
    private final SpanList spans = new SpanList();
    public SpannableString(CharSequence source) { this.text = source.toString(); }
    @Override public int length() { return text.length(); }
    @Override public char charAt(int index) { return text.charAt(index); }
    @Override public CharSequence subSequence(int start, int end) { return start == 0 && end == text.length() ? this : text.subSequence(start, end); }
    @Override public String toString() { return text; }
    @Override public int getSpanStart(Object tag) { return spans.start(tag); }
    @Override public int getSpanEnd(Object tag) { return spans.end(tag); }
    @Override public <T> T[] getSpans(int start, int end, Class<T> type) { return spans.get(start, end, type); }
    @Override public void setSpan(Object what, int start, int end, int flags) { spans.set(what, start, end); }
    @Override public void removeSpan(Object what) { spans.remove(what); }
}
