package android.widget;

import android.content.Context;
import android.content.res.ColorStateList;
import android.graphics.drawable.Drawable;
import android.text.Editable;
import android.text.InputFilter;
import android.text.InputType;
import android.text.Layout;
import android.text.SpanList;
import android.text.TextWatcher;
import android.text.method.KeyListener;
import android.text.method.PasswordTransformationMethod;
import android.text.method.TransformationMethod;
import android.view.KeyEvent;
import android.view.View;
import android.view.inputmethod.BaseInputConnection;
import android.view.inputmethod.EditorInfo;
import android.view.inputmethod.InputConnection;
import java.util.ArrayList;
import java.util.List;

public class EditText extends View {
    public interface OnEditorActionListener {
        boolean onEditorAction(EditText v, int actionId, KeyEvent event);
    }

    private final class SimpleEditable implements Editable {
        private final StringBuilder sb = new StringBuilder();
        private final SpanList spans = new SpanList();
        private int compStart = -1, compEnd = -1;
        private InputFilter[] editableFilters = new InputFilter[0];

        @Override public int length() { return sb.length(); }
        @Override public char charAt(int index) { return sb.charAt(index); }
        @Override public CharSequence subSequence(int start, int end) { return sb.subSequence(start, end); }
        @Override public String toString() { return sb.toString(); }
        @Override public int getSpanStart(Object tag) { return spans.start(tag); }
        @Override public int getSpanEnd(Object tag) { return spans.end(tag); }
        @Override public <T> T[] getSpans(int start, int end, Class<T> type) { return spans.get(start, end, type); }
        @Override public void setSpan(Object what, int start, int end, int flags) { spans.set(what, start, end); }
        @Override public void removeSpan(Object what) { spans.remove(what); }
        @Override public void setFilters(InputFilter[] filters) {
            editableFilters = filters != null ? filters : new InputFilter[0];
        }
        @Override public InputFilter[] getFilters() { return editableFilters; }
        @Override public Editable replace(int st, int en, CharSequence source) {
            replaceCalls++;
            lastReplaceBatchDepth = batchEditDepth;
            CharSequence replacement = applyFilters(editableFilters, source, this, st, en);
            sb.replace(st, en, replacement.toString());
            spans.replace(st, en, replacement);
            if (notifyWatcherOnReplace) {
                notifyAfterTextChanged();
            }
            return this;
        }
        @Override public int composingStart() { return compStart; }
        @Override public int composingEnd() { return compEnd; }
        @Override public void setComposingSpan(int start, int end) { compStart = start; compEnd = end; }
        @Override public void clearComposingSpan() { compStart = -1; compEnd = -1; }
    }

    private final SimpleEditable text = new SimpleEditable();
    private final List<TextWatcher> watchers = new ArrayList<>();
    private int inputType;
    private int imeOptions;
    private InputFilter[] filters = new InputFilter[0];
    private int selStart = 0, selEnd = 0;
    public boolean notifyWatcherOnClearComposing;
    public boolean notifyWatcherOnReplace;
    public int singleLineCalls;
    public int setFiltersCalls;
    public int setSelectionCalls;
    public int setTextCalls;
    public int replaceCalls;
    public int beginBatchEditCalls;
    public int endBatchEditCalls;
    public int batchEditDepth;
    public int lastReplaceBatchDepth;

    private static CharSequence applyFilters(InputFilter[] active, CharSequence source, Editable dest, int dstart, int dend) {
        CharSequence replacement = source == null ? "" : source;
        int start = 0;
        int end = replacement.length();
        for (InputFilter filter : active) {
            if (filter == null) continue;
            CharSequence out = filter.filter(replacement, start, end, dest, dstart, dend);
            if (out != null) {
                replacement = out;
                start = 0;
                end = out.length();
            }
        }
        return replacement.subSequence(start, end);
    }

    public EditText(Context context) { super(context); }

    public void setFallbackLineSpacing(boolean enabled) {}
    public void setSingleLine(boolean singleLine) {
        singleLineCalls++;
        if (singleLine) {
            // Mirrors Android 17 TextView.applySingleLine(): when no LengthFilter is
            // present, it installs a system single-line LengthFilter and resets text
            // via setText(getText()), clearing any active IME composing span.
            boolean hasLength = false;
            for (InputFilter f : filters) {
                if (f instanceof InputFilter.LengthFilter) {
                    hasLength = true;
                    break;
                }
            }
            if (!hasLength) {
                InputFilter[] next = new InputFilter[filters.length + 1];
                System.arraycopy(filters, 0, next, 0, filters.length);
                next[filters.length] = new InputFilter.LengthFilter(5000);
                filters = next;
                setText(getText().toString());
            }
        }
    }
    public void setMaxLines(int maxLines) {}
    public void setInputType(int type) {
        // Mirrors TextView: only a type it still knows was a password brings the text back.
        boolean was = (inputType & InputType.TYPE_TEXT_VARIATION_PASSWORD) != 0, is = (type & InputType.TYPE_TEXT_VARIATION_PASSWORD) != 0;
        inputType = type;
        if (is) transformation = new PasswordTransformationMethod();
        else if (was) transformation = null;
        keyListener = new KeyListener() {};
    }
    public int getInputType() { return inputType; }
    public void setImeOptions(int imeOptions) { this.imeOptions = imeOptions; }
    public int getImeOptions() { return imeOptions; }
    public void setFilters(InputFilter[] filters) {
        setFiltersCalls++;
        this.filters = filters != null ? filters : new InputFilter[0];
    }
    public InputFilter[] getFilters() { return filters; }
    private KeyListener keyListener = new KeyListener() {};
    public void setKeyListener(KeyListener listener) {
        keyListener = listener;
        // Mirrors TextView, whose editor forgets its type with the listener.
        if (listener == null) inputType = 0;
    }
    public KeyListener getKeyListener() { return keyListener; }
    private boolean textSelectable;
    public void setTextIsSelectable(boolean selectable) {
        textSelectable = selectable;
        setText(getText().toString());
    }
    public boolean isTextSelectable() { return textSelectable; }
    public boolean fontPadding = true;
    public void setIncludeFontPadding(boolean include) { fontPadding = include; }
    private TransformationMethod transformation;
    public void setTransformationMethod(TransformationMethod method) { transformation = method; }
    public TransformationMethod getTransformationMethod() { return transformation; }
    public static final int THEME_HINT = 7;
    public int hintColor = THEME_HINT;
    public void setHintTextColor(int color) { hintColor = color; }
    public void setHintTextColor(ColorStateList colors) { hintColor = colors.color; }
    public ColorStateList getHintTextColors() { return new ColorStateList(hintColor); }
    private java.util.Locale textLocale = java.util.Locale.US;
    public void setTextLocale(java.util.Locale locale) { textLocale = locale; }
    public java.util.Locale getTextLocale() { return textLocale; }
    public void setCursorVisible(boolean visible) {}
    public int getCurrentTextColor() { return 0xff000000; }
    private Drawable cursor = new Drawable();
    public void setTextCursorDrawable(Drawable drawable) { cursor = drawable; }
    public Drawable getTextCursorDrawable() { return cursor; }
    public int highlightColor = 9;
    public int getHighlightColor() { return highlightColor; }
    public void setHighlightColor(int color) { highlightColor = color; }
    private Drawable handle = new Drawable(), handleLeft = new Drawable(), handleRight = new Drawable();
    public Drawable getTextSelectHandle() { return handle; }
    public Drawable getTextSelectHandleLeft() { return handleLeft; }
    public Drawable getTextSelectHandleRight() { return handleRight; }
    public void setTextSelectHandle(Drawable d) { handle = d; }
    public void setTextSelectHandleLeft(Drawable d) { handleLeft = d; }
    public void setTextSelectHandleRight(Drawable d) { handleRight = d; }
    public void setHint(CharSequence hint) {}
    public OnEditorActionListener editorActionListener;
    public void setOnEditorActionListener(OnEditorActionListener l) { editorActionListener = l; }
    /** How many pastes reached TextView, which inserts the clipboard's text. */
    public int systemPastes;
    public void addTextChangedListener(TextWatcher watcher) { watchers.add(watcher); }

    public Editable getText() { return text; }
    public int length() { return text.length(); }
    public int getSelectionStart() { return selStart; }
    public int getSelectionEnd() { return selEnd; }
    public Layout getLayout() { return null; }
    public int getTotalPaddingLeft() { return 0; }
    public int getTotalPaddingTop() { return 0; }
    public int getTotalPaddingBottom() { return 0; }

    public void beginBatchEdit() {
        beginBatchEditCalls++;
        batchEditDepth++;
    }

    public void endBatchEdit() {
        endBatchEditCalls++;
        batchEditDepth--;
    }

    public void setText(CharSequence s) {
        setTextCalls++;
        CharSequence replacement = applyFilters(filters, s, text, 0, text.length());
        text.sb.replace(0, text.sb.length(), replacement.toString());
        text.clearComposingSpan();
        selStart = text.length();
        selEnd = text.length();
        notifyAfterTextChanged();
    }

    public void setSelection(int index) {
        setSelection(index, index);
    }

    public void setSelection(int start, int end) {
        setSelectionCalls++;
        selStart = start;
        selEnd = end;
        onSelectionChanged(start, end);
    }

    protected void onSelectionChanged(int selStart, int selEnd) {}

    public void clearComposingText() {
        boolean had = text.composingStart() >= 0;
        text.clearComposingSpan();
        if (had && notifyWatcherOnClearComposing) {
            notifyAfterTextChanged();
        }
    }

    public void notifyAfterTextChanged() {
        for (TextWatcher w : watchers) {
            w.afterTextChanged(text);
        }
    }

    public boolean onKeyDown(int keyCode, KeyEvent event) { return false; }
    public boolean onKeyUp(int keyCode, KeyEvent event) { return false; }
    public boolean onKeyShortcut(int keyCode, KeyEvent event) { return false; }
    public boolean onTextContextMenuItem(int id) {
        if (id == android.R.id.selectAll) {
            setSelection(0, getText().length());
            return true;
        }
        if (id == android.R.id.paste) systemPastes++;
        return false;
    }

    public InputConnection onCreateInputConnection(EditorInfo outAttrs) {
        return new BaseInputConnection(this);
    }
}
