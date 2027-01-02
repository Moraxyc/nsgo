package dev.oneo.nsgo;

import android.content.ClipboardManager;
import android.content.Context;
import android.content.res.ColorStateList;
import android.graphics.Canvas;
import android.graphics.Rect;
import android.graphics.drawable.ColorDrawable;
import android.graphics.drawable.Drawable;
import android.graphics.drawable.DrawableWrapper;
import android.os.Build;
import android.text.Editable;
import android.text.InputFilter;
import android.text.InputType;
import android.text.method.PasswordTransformationMethod;
import android.text.method.SingleLineTransformationMethod;
import android.text.SpannableString;
import android.text.Spanned;
import android.text.TextWatcher;
import android.view.ActionMode;
import android.view.DragEvent;
import android.view.KeyCharacterMap;
import android.view.KeyEvent;
import android.view.Menu;
import android.view.MenuItem;
import android.view.View;
import android.view.inputmethod.BaseInputConnection;
import android.view.inputmethod.EditorInfo;
import android.view.inputmethod.InputConnection;
import android.view.inputmethod.InputConnectionWrapper;
import android.view.inputmethod.InputMethodManager;
import android.view.inputmethod.TextAttribute;
import android.widget.EditText;
import android.widget.ScrollView;
import java.io.DataInputStream;
import java.io.IOException;
import java.util.ArrayList;
import java.util.Locale;

/**
 * An input's EditText, as NSH's InputBox: it counts the user's edits,
 * answers maxLength (an InputFilter) and Return (SubmitBehavior) natively,
 * reports selections, keys and compositions, and holds a value the app
 * sets during a composition until it ends, since setting the text restarts
 * the input method, which commits the pre-edit text.
 */
final class InputField extends EditText {
    /** What the field tells the engine. */
    interface Listener {
        boolean has(int kind);

        void send(int kind, long count, int index, String text, boolean finished);

        /** An edit of the user's or a selection of theirs, with what the field showed (shown()). */
        default void send(int kind, long count, int index, String text, String shown) {
            send(kind, count, index, text, false);
        }

        /** Whether the engine reads a composition's detail. */
        default boolean composesInDetail() { return false; }

        /** The input method composes text, with its selection and clauses in detail (ComposingSpans.describe), or ended when finished. */
        default void composition(String text, String detail, boolean finished) {
            send(Protocol.EVENT_COMPOSITION_CHANGE, 0, 0, text, finished);
        }

        void blur();

        /** Offers an IME's Return to the keymap; null is a software action or committed newline. */
        boolean keyBinding(KeyEvent event);

        /**
         * Offers a hardware key the field passes on (Tab or Shift+Tab on a single line, and F1–F24, outside an input
         * method composition) to the views around the field before EditText or Tab sees it.
         */
        default boolean passKey(KeyEvent event) { return false; }

        /** Whether the input connection being made edits the field's text, which the one the device's keyboard gets in a test does not (TestInputGate). */
        default boolean takesInput() { return true; }

        /** The caret is at (x, y), w by h, in points in the field's parent. */
        void caret(float x, float y, float w, float h);

        /** The user pasted text and data (as Go's readPaste reads it). */
        void paste(String text, String data);

        /** The multiline field's scroll offset and vertical scroll range, in points. */
        void scroll(float x, float y, float maxY);

        /** The user chose Cut, Copy or Select all from the touch edit menu. */
        void editAction(int action);

        /** A hardware-keyboard field editing command on an input with ReportTextCommands. */
        default void textCommand(String command) {}

        /**
         * The field's context menu, in place of the system's, at (x, y) in
         * points in the field's parent, with the edit actions (Protocol.EDIT_*)
         * it can take.
         */
        void contextMenu(float x, float y, int edits);
    }

    /** core.SubmitBehavior's codes, as InputConfig.Submit resolves them. */
    static final int SUBMIT = 1, BLUR_AND_SUBMIT = 2, NEWLINE = 3;

    private final Listener listener;
    /** Edits reported to the engine. */
    long count;
    /** The text as last reported or set. */
    private String known = "";
    /** The text the engine has from the event numbered tells, null before the first. */
    private String told;
    private long tells;
    /** The selection moved with an edit the field has yet to report. */
    private boolean selectionDue;
    private boolean multiline;
    private boolean readonly, disabled;
    /** Whether the field hides its characters, which it does not copy. */
    private boolean masked;
    private int maxLength;
    private InputFilter.LengthFilter lengthFilter;
    private int submit = BLUR_AND_SUBMIT;
    private boolean applying, configured;
    /** The app's text goes in whole: lines and MaxLength bind only the user's edits. */
    private boolean unlimited;
    /** The language whose decimal separator the number rules take, null without number rules. */
    private Locale numberLocale;
    /** The input type last set, which TextView forgets as it turns read-only. */
    private int inputType = InputType.TYPE_CLASS_TEXT;
    /** The theme's colors and cursor, for a color the app takes back. */
    private final ColorStateList themeHint;
    private final int themeHighlight;
    private Drawable themeCursor;
    /** What draws the caret from Android 10 on, in the look it has now: the editor keeps the first drawable it drew the caret with, whatever setTextCursorDrawable gives it later. */
    private DrawableWrapper caret;
    private Drawable[] themeHandles;
    private int caretTint;
    private boolean inComposition;
    private String composed = "";
    /** The selection and clauses last reported with composed. */
    private String composedDetail = "";
    /** The composition in known, as the edit last reported held it; field.State's inText. */
    private String composedInText = "";
    private String pendingText;
    private long pendingCount;
    /** The count of a selection the app set during a composition, 0 for none, as field.State's selectionCount, and its range. */
    private long pendingSelection;
    private int pendingStart, pendingEnd;
    /** Inside the text watcher, where replacing the text would corrupt the IME's edit. */
    private boolean watching;
    private int selStart = -1, selEnd = -1;
    /** core.PasteReport: a paste is only reported. */
    private boolean pasteReport;
    /** InputConfig.ReportTextCommands: report hardware-keyboard field commands via EVENT_TEXT_COMMAND. */
    private boolean reportTextCommands;
    /** The floating edit menu ItemEditMenu opened on this input, while open. */
    private ActionMode editMenu, toolbar;
    private float menuX, menuY, menuWidth, menuHeight, menuDensity;
    private int menuActions;
    private boolean caretPosted;
    /** A multiline field's lines' height, the glyphs centered in each as in a Text; null for the font's own. */
    private Text.LineHeight lineHeight;
    /** Padding in points, carried on the field while a multiline ScrollHost fills the padding box. */
    private float padTop, padRight, padBottom, padLeft;
    /** The ARGB color the selection handles were tinted, 0 for the theme's. */
    private int handleTint;
    /** The ScrollView hosting a multiline field inside its padding box, or null when single-line. */
    private ScrollView host;
    private boolean hideIndicator;
    private float lastScrollX, lastScrollY, lastScrollMax;
    private boolean scrollReported;

    /**
     * A multiline field's scroll view, filling the input's padding box so its
     * vertical scroll bar runs along the edges while the field inside carries
     * the padding and scrolls under it.
     */
    static final class ScrollHost extends ScrollView {
        private final InputField field;

        ScrollHost(Context context, InputField field) {
            super(context);
            this.field = field;
            setFillViewport(true);
            setClipToPadding(false);
            setVerticalScrollBarEnabled(!field.hideIndicator);
            setHorizontalScrollBarEnabled(false);
            setScrollBarStyle(View.SCROLLBARS_OUTSIDE_OVERLAY);
            setNestedScrollingEnabled(true);
            setFocusable(false);
            setFocusableInTouchMode(false);
            setImportantForAccessibility(View.IMPORTANT_FOR_ACCESSIBILITY_NO);
        }

        /** Clips the text to the padding box: the views around clip no children, and this one's own clip is the field's whole height. */
        @Override
        protected void dispatchDraw(Canvas canvas) {
            int save = canvas.save();
            canvas.clipRect(getScrollX(), getScrollY(), getScrollX() + getWidth(), getScrollY() + getHeight());
            super.dispatchDraw(canvas);
            canvas.restoreToCount(save);
        }

        @Override
        protected void onScrollChanged(int x, int y, int oldX, int oldY) {
            super.onScrollChanged(x, y, oldX, oldY);
            field.caretMoved();
            field.reportScroll(false);
        }
    }

    InputField(Context context, Listener listener) {
        super(context);
        this.listener = listener;
        setBackground(null);
        setPadding(0, 0, 0, 0);
        // The line's height from its own font, as Text's StaticLayout has it:
        // fallback fonts' taller metrics (HyperOS's sans-serif has them) would
        // put the centered text above the middle of the field.
        if (android.os.Build.VERSION.SDK_INT >= 28) setFallbackLineSpacing(false);
        setSingleLine(true);
        setInputType(InputType.TYPE_CLASS_TEXT);
        setImeOptions(EditorInfo.IME_ACTION_DONE);
        themeHint = getHintTextColors();
        themeHighlight = getHighlightColor();
        InputFilter[] installed = getFilters(), filters = new InputFilter[installed.length + 1];
        System.arraycopy(installed, 0, filters, 1, installed.length);
        // Pastes, keyboards and dictation may all bring line breaks.
        filters[0] = (source, start, end, dest, from, to) -> {
            if (multiline || unlimited) return null;
            String text = source.subSequence(start, end).toString(), line = singleLine(text);
            return line.equals(text) ? null : line;
        };
        setFilters(filters);
        addTextChangedListener(new TextWatcher() {
            @Override public void beforeTextChanged(CharSequence s, int a, int b, int c) {}
            @Override public void onTextChanged(CharSequence s, int a, int b, int c) {}
            @Override public void afterTextChanged(Editable s) {
                spanLines(s);
                if (applying) return;
                // Reconfiguring sets the same text again: only real edits count.
                String text = s.toString();
                // A composition that starts or changes is reported before the
                // text holding it, one that ends after the text it committed.
                boolean composingNow = BaseInputConnection.getComposingSpanStart(s) >= 0;
                watching = true;
                try {
                    if (composingNow) syncComposition();
                    edited(text);
                    if (!composingNow) syncComposition();
                } finally {
                    watching = false;
                }
                if (selectionDue) selectionMoved(getSelectionStart(), getSelectionEnd());
            }
        });
        setOnEditorActionListener((v, action, event) -> {
            if (listener.keyBinding(event)) return true;
            // A hardware Enter breaks the line where Return does, and with
            // Shift or Alt in any multiline input.
            if (multiline && event != null
                    && (submit == NEWLINE || event.isShiftPressed() || event.isAltPressed())) return false;
            if (event == null) key("Enter");
            // A hardware Enter reports its down and its up: act once.
            if (event != null && event.getAction() != KeyEvent.ACTION_DOWN) return true;
            submitted();
            return true;
        });
    }

    @Override
    public boolean dispatchKeyEvent(KeyEvent event) {
        if (listener != null && event != null && listener.passKey(event)) return true;
        return super.dispatchKeyEvent(event);
    }

    /** Whether this field passes key (with HardwareKeys modifier bits) to surrounding OnKeyDown listeners now. */
    boolean passesKey(String key, int modifiers) {
        return !disabled && HardwareKeys.inputPassesKey(key, modifiers, multiline, composing());
    }

    @Override
    public boolean onKeyDown(int code, KeyEvent event) {
        if (code == KeyEvent.KEYCODE_ENTER && listener.keyBinding(event)) return true;
        if (dispatchTextCommand(code, event)) return true;
        // Hardware keys, and keys the keyboard sends as key events.
        int c = event.getUnicodeChar();
        if (code == KeyEvent.KEYCODE_DEL) key("Backspace");
        else if (code == KeyEvent.KEYCODE_ENTER) key("Enter");
        else if (c != 0 && (c & KeyCharacterMap.COMBINING_ACCENT) == 0) key(new String(Character.toChars(c)));
        // TextView submits a bare Enter alone and types a line break with a modifier, which a single line has none of.
        if (code == KeyEvent.KEYCODE_ENTER && !multiline && !event.hasNoModifiers()) {
            submitted();
            return true;
        }
        return super.onKeyDown(code, event);
    }

    @Override
    public boolean onKeyUp(int code, KeyEvent event) {
        if (code == KeyEvent.KEYCODE_ENTER && listener.keyBinding(event)) return true;
        // The up of an Enter whose down submitted must not move the focus.
        if (code == KeyEvent.KEYCODE_ENTER && submit != NEWLINE) return true;
        return super.onKeyUp(code, event);
    }

    @Override
    public boolean onKeyShortcut(int code, KeyEvent event) {
        if (dispatchTextCommand(code, event)) return true;
        return super.onKeyShortcut(code, event);
    }

    private boolean dispatchTextCommand(int code, KeyEvent event) {
        if (!reportTextCommands || disabled || composing() || event == null) return false;
        boolean virtual = event.getDeviceId() == KeyCharacterMap.VIRTUAL_KEYBOARD;
        String cmd = resolveTextCommand(code, event.getMetaState(), virtual);
        if (cmd == null) return false;
        if (listener != null) listener.textCommand(cmd);
        return true;
    }

    /**
     * Maps Android EditText's native hardware-keyboard navigation, deletion, and
     * Select All key bindings (ArrowKeyMovementMethod, BaseKeyListener, and
     * TextView.onKeyShortcut) to canonical Cocoa NSResponder selector names, or
     * null when the key is not a native field editing command or comes from a
     * virtual keyboard's unmodified Backspace.
     */
    static String resolveTextCommand(int code, int metaState, boolean virtualKeyboard) {
        if ((metaState & KeyEvent.META_META_ON) != 0) return null;
        boolean ctrl = (metaState & KeyEvent.META_CTRL_ON) != 0;
        boolean alt = (metaState & KeyEvent.META_ALT_ON) != 0;
        boolean shift = (metaState & KeyEvent.META_SHIFT_ON) != 0;
        String base;
        switch (code) {
            case KeyEvent.KEYCODE_DPAD_LEFT:
                if (ctrl && alt) return null;
                base = alt ? "moveToBeginningOfLine" : ctrl ? "moveWordLeft" : "moveLeft";
                break;
            case KeyEvent.KEYCODE_DPAD_RIGHT:
                if (ctrl && alt) return null;
                base = alt ? "moveToEndOfLine" : ctrl ? "moveWordRight" : "moveRight";
                break;
            case KeyEvent.KEYCODE_DPAD_UP:
                if (ctrl) return null;
                base = alt ? "moveToBeginningOfDocument" : "moveUp";
                break;
            case KeyEvent.KEYCODE_DPAD_DOWN:
                if (ctrl) return null;
                base = alt ? "moveToEndOfDocument" : "moveDown";
                break;
            case KeyEvent.KEYCODE_MOVE_HOME:
                if (alt) return null;
                base = ctrl ? "moveToBeginningOfDocument" : "moveToBeginningOfLine";
                break;
            case KeyEvent.KEYCODE_MOVE_END:
                if (alt) return null;
                base = ctrl ? "moveToEndOfDocument" : "moveToEndOfLine";
                break;
            case KeyEvent.KEYCODE_PAGE_UP:
                if (ctrl || alt) return null;
                base = "pageUp";
                break;
            case KeyEvent.KEYCODE_PAGE_DOWN:
                if (ctrl || alt) return null;
                base = "pageDown";
                break;
            case KeyEvent.KEYCODE_DEL:
                if (ctrl && alt) return null;
                if (alt) return shift ? null : "deleteToBeginningOfLine:";
                if (ctrl) return shift ? null : "deleteWordBackward:";
                return virtualKeyboard ? null : "deleteBackward:";
            case KeyEvent.KEYCODE_FORWARD_DEL:
                if (alt || shift) return null;
                return ctrl ? "deleteWordForward:" : "deleteForward:";
            case KeyEvent.KEYCODE_A:
                return ctrl && !alt && !shift ? "selectAll:" : null;
            default:
                return null;
        }
        return shift ? base + "AndModifySelection:" : base + ":";
    }

    @Override
    public InputConnection onCreateInputConnection(EditorInfo info) {
        InputConnection connection = super.onCreateInputConnection(info);
        // TextView hides the action key of multiline inputs; one that submits
        // shows it, as React Native does.
        if (multiline && submit != NEWLINE) info.imeOptions &= ~EditorInfo.IME_FLAG_NO_ENTER_ACTION;
        // The keyboard shows as ever, but edits a text of its own. It would end a composition it did not make, when it hears of it or connects anew, in the middle of a test's.
        if (connection != null && !listener.takesInput()) return new BaseInputConnection(this, true);
        return connection == null ? null : new KeyConnection(connection);
    }

    @Override
    protected void onSelectionChanged(int start, int end) {
        super.onSelectionChanged(start, end);
        // After the layout takes the text the selection moved with.
        if (!caretPosted) {
            caretPosted = true;
            post(() -> {
                caretPosted = false;
                caretMoved();
            });
        }
        if (listener != null && !applying) moveInComposition();
        if (listener == null || applying) return;
        selectionMoved(start, end);
    }

    /** Reports a selection of the user's, once the engine has heard the edit it moved with, as it is one of the text that edit left. */
    private void selectionMoved(int start, int end) {
        selectionDue = false;
        if (!listener.has(Protocol.EVENT_SELECTION_CHANGE) || start == selStart && end == selEnd) return;
        String text = String.valueOf(getText());
        if (cancels(text)) return;
        if (!text.equals(known)) {
            selectionDue = true;
            return;
        }
        if (!inComposition && holdsSelection()) return; // about to be replaced
        selStart = start;
        selEnd = end;
        listener.send(Protocol.EVENT_SELECTION_CHANGE, Math.max(start, end), Math.min(start, end), "", shown());
    }

    /** What the field showed before the event about to go: its number and, where the engine does not have it since the app set another, a colon and the text. As shownTexts.read reads it. */
    private String shown() {
        if (known.equals(told)) return Long.toString(tells);
        told = known;
        return ++tells + ":" + known;
    }

    /** Reports that the user's edit left text in the field. */
    private void changed(String text) {
        String shown = shown();
        known = told = text;
        tells++;
        count++;
        listener.send(Protocol.EVENT_CHANGE_TEXT, count, 0, text, shown);
    }

    /** Reports where the caret is, while the field has the focus, from its Layout. */
    void caretMoved() {
        if (listener == null || !hasFocus() || !listener.has(Protocol.EVENT_CARET_MOVE)) return;
        android.text.Layout l = getLayout();
        float density = getResources().getDisplayMetrics().density;
        if (l == null) {
            listener.caret(0, 0, 0, 0);
            return;
        }
        int at = Math.max(getSelectionEnd(), 0), line = l.getLineForOffset(at);
        float x = l.getPrimaryHorizontal(at) + getTotalPaddingLeft() - getScrollX() + getLeft();
        float top = l.getLineTop(line) + getTotalPaddingTop() - getScrollY() + getTop();
        float bottom = l.getLineBottom(line) + getTotalPaddingTop() - getScrollY() + getTop();
        if (host != null) {
            x += host.getLeft() - host.getScrollX();
            top += host.getTop() - host.getScrollY();
            bottom += host.getTop() - host.getScrollY();
        }
        listener.caret(x / density, top / density, 2, (bottom - top) / density);
    }

    @Override
    protected void onScrollChanged(int x, int y, int oldX, int oldY) {
        super.onScrollChanged(x, y, oldX, oldY);
        caretMoved();
        if (multiline) reportScroll(false);
    }

    /** The multiline field's vertical scroll range in points. */
    float maxScrollYPoints() {
        if (!multiline || length() == 0) return 0;
        float density = getResources().getDisplayMetrics().density;
        if (host != null && host.getHeight() > 0) {
            return Math.max(getHeight() - host.getHeight(), 0) / density;
        }
        android.text.Layout l = getLayout();
        if (l == null) return 0;
        int visible = getHeight() - getTotalPaddingTop() - getTotalPaddingBottom();
        return Math.max(l.getHeight() - visible, 0) / density;
    }

    /** Reports the multiline field's scroll offset and vertical scroll range to the engine. */
    void reportScroll(boolean force) {
        if (listener == null || !multiline) return;
        float density = getResources().getDisplayMetrics().density;
        float x = Math.max(host != null ? host.getScrollX() : getScrollX(), 0) / density;
        float y = Math.max(host != null ? host.getScrollY() : getScrollY(), 0) / density;
        float maxY = maxScrollYPoints();
        if (!force && scrollReported && x == lastScrollX && y == lastScrollY && maxY == lastScrollMax) return;
        scrollReported = true;
        lastScrollX = x;
        lastScrollY = y;
        lastScrollMax = maxY;
        listener.scroll(x, y, maxY);
    }

    /** ItemScrollTo: moves a multiline field's scroll offset to (x, y) in points. */
    void scrollToPoints(float x, float y) {
        if (!multiline) return;
        float density = getResources().getDisplayMetrics().density;
        int maxPx = Math.round(maxScrollYPoints() * density);
        int targetY = Math.min(Math.max(Math.round(y * density), 0), maxPx);
        int prevY = host != null ? host.getScrollY() : getScrollY();
        if (targetY != prevY) {
            scrollReported = false;
            if (host != null) host.scrollTo(0, targetY); else scrollTo(0, targetY);
        } else {
            reportScroll(true);
        }
    }

    /** Whether the app takes the field's context menus (EVENT_CONTEXT_MENU). */
    private boolean appMenu() {
        return listener != null && listener.has(Protocol.EVENT_CONTEXT_MENU);
    }

    /**
     * The edit actions (Protocol.EDIT_*) the field can take, as the system's
     * menu offers them: Cut and Copy with a selection, Paste with a clip,
     * checked without reading it, Undo and Redo whenever it is editable, as
     * TextView does not say what its history holds, and Select all with text.
     */
    int edits() {
        boolean editable = !readonly && !disabled && isEnabled();
        int a = getSelectionStart(), b = getSelectionEnd();
        boolean selected = a >= 0 && b >= 0 && a != b && !masked;
        int edits = 0;
        if (selected) edits |= Protocol.EDIT_COPY;
        if (selected && editable) edits |= Protocol.EDIT_CUT;
        if (editable) {
            ClipboardManager cm = (ClipboardManager) getContext().getSystemService(Context.CLIPBOARD_SERVICE);
            if (cm != null && cm.hasPrimaryClip()) edits |= Protocol.EDIT_PASTE;
            edits |= Protocol.EDIT_UNDO | Protocol.EDIT_REDO;
        }
        Editable text = getText();
        if (text != null && text.length() > 0) edits |= Protocol.EDIT_SELECT_ALL;
        return edits;
    }

    /** ItemEditCommand: runs action (one Protocol.EDIT_*) as the system's menu would; Paste through the field's own paste. */
    void editCommand(int action) {
        if ((edits() & action) == 0) return;
        switch (action) {
            case Protocol.EDIT_CUT: onTextContextMenuItem(android.R.id.cut); break;
            case Protocol.EDIT_COPY: onTextContextMenuItem(android.R.id.copy); break;
            case Protocol.EDIT_PASTE: onTextContextMenuItem(android.R.id.paste); break;
            case Protocol.EDIT_SELECT_ALL: onTextContextMenuItem(android.R.id.selectAll); break;
            case Protocol.EDIT_UNDO: onTextContextMenuItem(android.R.id.undo); break;
            case Protocol.EDIT_REDO: onTextContextMenuItem(android.R.id.redo); break;
            default: break;
        }
    }

    /** Reports the context menu at (x, y) in pixels in the field, or above the selection when x is NaN. */
    private void reportMenu(float x, float y) {
        float density = getResources().getDisplayMetrics().density;
        if (Float.isNaN(x)) {
            android.text.Layout l = getLayout();
            int at = Math.max(Math.min(getSelectionStart(), getSelectionEnd()), 0);
            x = 0;
            y = 0;
            if (l != null) {
                int line = l.getLineForOffset(at);
                x = l.getPrimaryHorizontal(at) + getTotalPaddingLeft() - getScrollX();
                y = l.getLineTop(line) + getTotalPaddingTop() - getScrollY();
            }
        }
        x += getLeft();
        y += getTop();
        if (host != null) {
            x += host.getLeft() - host.getScrollX();
            y += host.getTop() - host.getScrollY();
        }
        listener.contextMenu(x / density, y / density, edits());
    }

    /**
     * The floating toolbar the system opens as a long press or a tap selects
     * or places the caret: the app's menu replaces it when it asks, while
     * the selection and its handles stay the system's, as the field is
     * editable.
     */
    @Override
    public ActionMode startActionMode(ActionMode.Callback callback, int type) {
        if (type == ActionMode.TYPE_FLOATING && appMenu()) {
            reportMenu(Float.NaN, Float.NaN);
            return null;
        }
        return super.startActionMode(new ActionMode.Callback2() {
            @Override
            public boolean onCreateActionMode(ActionMode mode, Menu menu) {
                if (!callback.onCreateActionMode(mode, menu)) return false;
                toolbar = mode;
                return true;
            }

            @Override
            public boolean onPrepareActionMode(ActionMode mode, Menu menu) {
                return callback.onPrepareActionMode(mode, menu);
            }

            @Override
            public boolean onActionItemClicked(ActionMode mode, MenuItem item) {
                return callback.onActionItemClicked(mode, item);
            }

            @Override
            public void onDestroyActionMode(ActionMode mode) {
                if (toolbar == mode) toolbar = null;
                callback.onDestroyActionMode(mode);
            }

            @Override
            public void onGetContentRect(ActionMode mode, View view, Rect out) {
                if (callback instanceof ActionMode.Callback2) ((ActionMode.Callback2) callback).onGetContentRect(mode, view, out);
                else super.onGetContentRect(mode, view, out);
            }
        }, type);
    }

    /** Whether the field's own toolbar shows, which Escape closes first as back does. */
    boolean showsToolbar() {
        return toolbar != null;
    }

    /**
     * A long click asks for a context menu before TextView selects the word
     * under it, which it skips when one shows: the app's menu waits for the
     * selection's toolbar (startActionMode).
     */
    private boolean longClicking;

    @Override
    public boolean performLongClick() {
        longClicking = true;
        try {
            return super.performLongClick();
        } finally {
            longClicking = false;
        }
    }

    @Override
    public boolean performLongClick(float x, float y) {
        longClicking = true;
        try {
            return super.performLongClick(x, y);
        } finally {
            longClicking = false;
        }
    }

    /** A mouse's secondary click, at (x, y) in the field's pixels. */
    @Override
    public boolean showContextMenu(float x, float y) {
        if (appMenu() && !longClicking) {
            reportMenu(x, y);
            return true;
        }
        return super.showContextMenu(x, y);
    }

    /** The menu key, or a context menu asked for without a point. */
    @Override
    public boolean showContextMenu() {
        if (appMenu() && !longClicking) {
            reportMenu(Float.NaN, Float.NaN);
            return true;
        }
        return super.showContextMenu();
    }

    /** Leaves dragged files, whose URIs EditText would write as text, to the view around the field that takes them (FileDrop). */
    @Override
    public boolean onDragEvent(DragEvent e) {
        if (e.getAction() == DragEvent.ACTION_DRAG_STARTED && FileDrop.carries(e.getClipDescription()) == FileDrop.FILES) return false;
        return super.onDragEvent(e);
    }

    @Override
    public boolean onTextContextMenuItem(int id) {
        if (id == android.R.id.paste || id == android.R.id.pasteAsPlainText) {
            if (readonly || disabled) return true;
            boolean insert = !pasteReport;
            if (listener != null && listener.has(Protocol.EVENT_PASTE)) insert &= reportPaste();
            if (!insert) return true;
        }
        return super.onTextContextMenuItem(id);
    }

    /**
     * Reports the clipboard as a paste: its text, its HTML, the local
     * files it names and the bytes of the images it holds. Returns
     * whether its text goes in.
     */
    private boolean reportPaste() {
        android.content.ClipboardManager cm =
                (android.content.ClipboardManager) getContext().getSystemService(Context.CLIPBOARD_SERVICE);
        android.content.ClipData clip = cm == null ? null : cm.getPrimaryClip();
        StringBuilder text = new StringBuilder(), html = new StringBuilder(), data = new StringBuilder();
        for (int i = 0; clip != null && i < clip.getItemCount(); i++) {
            android.content.ClipData.Item item = clip.getItemAt(i);
            android.net.Uri uri = item.getUri();
            if (uri != null && "file".equals(uri.getScheme())) {
                Protocol.appendPasteURI(data, uri.toString());
            } else if (uri != null) {
                String mime = getContext().getContentResolver().getType(uri);
                if (mime != null && mime.startsWith("image/")) {
                    try (java.io.InputStream s = getContext().getContentResolver().openInputStream(uri)) {
                        java.io.ByteArrayOutputStream b = new java.io.ByteArrayOutputStream();
                        byte[] buf = new byte[16384];
                        for (int n; s != null && (n = s.read(buf)) > 0; ) b.write(buf, 0, n);
                        Protocol.appendPasteFile(data, mime, b.toByteArray());
                    } catch (IOException | SecurityException e) {
                        // An image the app may not read is left out.
                    }
                    continue;
                }
            }
            CharSequence t = item.getText();
            if (t != null) text.append(t);
            String h = item.getHtmlText();
            if (h != null) html.append(h);
        }
        Protocol.appendPasteHTML(data, html.toString());
        listener.paste(text.toString(), data.toString());
        return text.length() > 0;
    }

    @Override
    protected void onFocusChanged(boolean focused, int direction, android.graphics.Rect previous) {
        if (!focused) {
            closeEditMenu();
            // A composition does not outlive the focus; end it before View's
            // focus listener reports the blur.
            endComposition();
        }
        super.onFocusChanged(focused, direction, previous);
        if (focused) {
            post(this::caretMoved);
        }
    }

    @Override
    protected void onDetachedFromWindow() {
        closeEditMenu();
        super.onDetachedFromWindow();
    }

    /** ItemCommitComposition: the keyboard's composition ends as the user's commit would, the text it composed staying as committed text, which the engine already knows; the end applies the value the app set during it ({@link #syncComposition}). The keyboard restarts, so it drops the word it was composing rather than editing it on. */
    void commitComposition() {
        if (!inComposition) return;
        endComposition();
        InputMethodManager imm = (InputMethodManager) getContext().getSystemService(Context.INPUT_METHOD_SERVICE);
        if (imm != null) imm.restartInput(this);
    }

    /** Ends an active IME composition, keeping its text and reporting any unreported text change before the composition's end. */
    private void endComposition() {
        clearComposingText();
        Editable text = getText();
        if (text != null) edited(text.toString());
        syncComposition();
    }

    /** Reports the user's edit leaving text in the field, unless a value the app set waits and the edit only took what was composed out again: the composition's end applies the value, and the app hears no edit. As field.State's Edited. */
    private void edited(String text) {
        if (text.equals(known) || cancels(text)) return;
        composedInText = inComposition && text.contains(composed) ? composed : "";
        changed(text);
    }

    /** Whether text only lacks what was composed, while a value the app set waits to replace it. */
    private boolean cancels(String text) {
        return inComposition && pendingText != null && pendingCount >= count && uncomposed(known, composedInText, text);
    }

    /** Whether text is known without the composition in it. */
    static boolean uncomposed(String known, String composed, String text) {
        if (composed.isEmpty() || text.length() + composed.length() != known.length()) return false;
        for (int at = known.indexOf(composed); at >= 0; at = known.indexOf(composed, at + 1)) {
            if (text.regionMatches(0, known, 0, at)
                    && text.regionMatches(at, known, at + composed.length(), text.length() - at)) return true;
        }
        return false;
    }

    /**
     * Applies {@code type} to the field; number-class types install
     * {@link NumberKeys} so decimal separators in comma locales (e.g. pt-BR)
     * are not dropped by TextView's locale-less DigitsKeyListener.
     */
    private void applyInputType(int type) {
        setInputType(type);
        numberLocale = (type & InputType.TYPE_MASK_CLASS) == InputType.TYPE_CLASS_NUMBER ? getTextLocale() : null;
        if (numberLocale != null) setKeyListener(new NumberKeys(type, numberLocale));
    }

    /**
     * Reads what ItemInput appends after the fields NsgoView reads, and
     * applies it with the keyboard type, mask and editability. The number
     * rules follow the text locale, which is set before.
     */
    void configure(DataInputStream in, int keyboard, boolean masked, boolean readonly, boolean disabled,
            float density) throws IOException {
        boolean multiline = Protocol.flag(in.readUnsignedByte(), 0);
        int maxLength = in.readInt();
        int submit = in.readUnsignedByte();
        int returnKey = in.readUnsignedByte();
        int capitalize = in.readUnsignedByte();
        int flags = in.readUnsignedByte();
        boolean noAutoCorrect = Protocol.flag(flags, 0), hideCaret = Protocol.flag(flags, 1);
        boolean hideIndicator = Protocol.flag(flags, 2);
        reportTextCommands = Protocol.flag(flags, 3);
        String autofill = Protocol.readString(in);
        int placeholderColor = in.readInt(), caretColor = in.readInt();
        pasteReport = in.readUnsignedByte() == 1;
        padTop = in.readFloat();
        padRight = in.readFloat();
        padBottom = in.readFloat();
        padLeft = in.readFloat();
        int highlight = in.readInt();

        boolean restart = configured && multiline && this.submit != submit;
        boolean lineModeChanged = this.multiline != multiline;
        if (lineModeChanged) {
            scrollReported = false;
            lastScrollX = 0;
            lastScrollY = 0;
            lastScrollMax = 0;
        }
        this.multiline = multiline;
        this.submit = submit;
        this.hideIndicator = hideIndicator;
        if (host != null) {
            host.setVerticalScrollBarEnabled(!hideIndicator);
        }
        setVerticalScrollBarEnabled(multiline && host == null && !hideIndicator);
        setHorizontalScrollBarEnabled(false);
        int type = NsgoView.inputType(keyboard, masked && !multiline);
        if ((type & InputType.TYPE_MASK_CLASS) == InputType.TYPE_CLASS_TEXT) {
            // core.AutoCapitalize: sentences, none, words, characters.
            switch (capitalize) {
                case 0: type |= InputType.TYPE_TEXT_FLAG_CAP_SENTENCES; break;
                case 2: type |= InputType.TYPE_TEXT_FLAG_CAP_WORDS; break;
                case 3: type |= InputType.TYPE_TEXT_FLAG_CAP_CHARACTERS; break;
                default: break;
            }
            type |= noAutoCorrect ? InputType.TYPE_TEXT_FLAG_NO_SUGGESTIONS : InputType.TYPE_TEXT_FLAG_AUTO_CORRECT;
            if (multiline) type |= InputType.TYPE_TEXT_FLAG_MULTI_LINE;
        }
        if ((readonly || disabled) && inComposition) {
            endComposition();
        }
        // A read-only field has no key listener, which setting the type gives back.
        boolean typeChanged = inputType != type || this.readonly && !readonly
                || numberLocale != null && !numberLocale.equals(getTextLocale());
        if (lineModeChanged || typeChanged) {
            int start = getSelectionStart(), end = getSelectionEnd();
            // Before the input type: setSingleLine replaces a password's
            // transformation, and repeating it while single-line on API 37
            // can re-add TextView's LengthFilter via setText and end IME composition.
            applying = unlimited = true;
            if (lineModeChanged) {
                // The padding fonts ask for above the first and below the last line is not in the height Text measures.
                setIncludeFontPadding(!multiline);
                setSingleLine(!multiline);
                if (multiline) {
                    setMaxLines(Integer.MAX_VALUE);
                    setVerticalScrollBarEnabled(false);
                }
            }
            // Setting the input type restarts the keyboard, so only on change.
            if (typeChanged) {
                boolean bullets = getTransformationMethod() instanceof PasswordTransformationMethod;
                applyInputType(type);
                // TextView shows the text again only when it knows it was a password.
                if (bullets && !(masked && !multiline)) {
                    setTransformationMethod(multiline ? null : SingleLineTransformationMethod.getInstance());
                }
                inputType = type;
            }
            if (start >= 0 && end >= 0 && Math.max(start, end) <= length()) setSelection(start, end);
            applying = unlimited = false;
        }
        int ime;
        switch (returnKey) {
            case 1: ime = EditorInfo.IME_ACTION_DONE; break;
            case 2: ime = EditorInfo.IME_ACTION_GO; break;
            case 3: ime = EditorInfo.IME_ACTION_NEXT; break;
            case 4: ime = EditorInfo.IME_ACTION_SEARCH; break;
            case 5: ime = EditorInfo.IME_ACTION_SEND; break;
            default: ime = multiline && submit == NEWLINE ? EditorInfo.IME_ACTION_NONE : EditorInfo.IME_ACTION_DONE;
        }
        if (getImeOptions() != ime) setImeOptions(ime);
        applyMaxLength(maxLength, lineModeChanged);
        this.readonly = readonly;
        this.disabled = disabled;
        this.masked = masked && !multiline;
        // Without a key listener the field takes no input, and selects by touch only when told to.
        if (readonly) {
            if (!isTextSelectable()) {
                int start = getSelectionStart(), end = getSelectionEnd();
                applying = unlimited = true;
                setTextIsSelectable(true);
                if (start >= 0 && end >= 0) setSelection(start, end);
                applying = unlimited = false;
            }
            if (getKeyListener() != null) setKeyListener(null);
        }
        setEnabled(!disabled);
        if (placeholderColor != 0) setHintTextColor(Text.argb(placeholderColor));
        else setHintTextColor(themeHint);
        setCursorVisible(!hideCaret);
        if (Build.VERSION.SDK_INT >= 29) tintCaret(caretColor, density);
        if (highlight != 0) {
            int c = Text.argb(highlight);
            setHighlightColor(c);
            tintHandles(SelectionColors.handle(c));
        } else {
            setHighlightColor(themeHighlight);
            tintHandles(0);
        }
        if (Build.VERSION.SDK_INT >= 26) {
            if (autofill == null || autofill.equals("-")) {
                setImportantForAutofill(View.IMPORTANT_FOR_AUTOFILL_AUTO);
                setAutofillHints((String[]) null);
            } else if (autofill.isEmpty()) {
                setImportantForAutofill(View.IMPORTANT_FOR_AUTOFILL_NO);
                setAutofillHints((String[]) null);
            } else {
                setImportantForAutofill(View.IMPORTANT_FOR_AUTOFILL_YES);
                setAutofillHints(autofill);
            }
        }
        configured = true;
        // The keyboard reads the action key when the input connects.
        if (restart && hasFocus()) {
            InputMethodManager imm = (InputMethodManager) getContext().getSystemService(Context.INPUT_METHOD_SERVICE);
            if (imm != null) imm.restartInput(this);
        }
    }

    /** Draws the caret in color, 0 for the theme's own. */
    private void tintCaret(int color, float density) {
        if (caret == null) {
            themeCursor = getTextCursorDrawable();
            // Without a cursor drawable in the theme, the editor draws the caret in the text's color.
            if (themeCursor == null && color == 0) return;
            caret = new DrawableWrapper(themeCursor) {};
            setTextCursorDrawable(caret);
        }
        if (color == caretTint) return;
        caretTint = color;
        Rect was = new Rect(), pad = new Rect(), at = caret.copyBounds();
        caret.getPadding(was);
        caret.setDrawable(color == 0 && themeCursor != null ? themeCursor : new ColorDrawable(color != 0 ? Text.argb(color) : getCurrentTextColor()) {
            @Override
            public int getIntrinsicWidth() {
                return Math.round(2 * density);
            }
        });
        if (at.isEmpty()) return;
        // The editor places the caret only as it moves: the new look stands where the old one did, around it by its own padding.
        caret.getPadding(pad);
        int left = at.left + was.left - pad.left;
        caret.setBounds(left, at.top + was.top - pad.top, left + caret.getIntrinsicWidth(), at.bottom - was.bottom + pad.bottom);
        invalidate();
    }

    /** Tints the selection handles argb (SelectionColors.handle), 0 for the theme's own, where Android lets an app set them. */
    private void tintHandles(int argb) {
        if (argb == handleTint || Build.VERSION.SDK_INT < 29) return;
        handleTint = argb;
        if (themeHandles == null) {
            themeHandles = new Drawable[] {getTextSelectHandle(), getTextSelectHandleLeft(), getTextSelectHandleRight()};
        }
        Drawable[] handles = new Drawable[3];
        for (int i = 0; i < 3; i++) {
            Drawable own = themeHandles[i];
            Drawable.ConstantState state = own == null ? null : own.getConstantState();
            if (argb == 0 || state == null) {
                handles[i] = own;
                continue;
            }
            handles[i] = state.newDrawable(getResources()).mutate();
            handles[i].setTint(argb);
        }
        if (handles[0] != null) setTextSelectHandle(handles[0]);
        if (handles[1] != null) setTextSelectHandleLeft(handles[1]);
        if (handles[2] != null) setTextSelectHandleRight(handles[2]);
    }

    /**
     * Updates the app-configured LengthFilter while preserving any filters
     * TextView itself installs (such as its single-line LengthFilter on API 37).
     */
    private void applyMaxLength(int maxLength, boolean lineModeChanged) {
        int want = Math.max(0, maxLength);
        if (want == this.maxLength && (!lineModeChanged || lengthFilter == null)) {
            return;
        }
        InputFilter[] existing = getFilters();
        ArrayList<InputFilter> next = new ArrayList<>((existing != null ? existing.length : 0) + 1);
        if (existing != null) {
            for (InputFilter f : existing) {
                if (f != null && f != lengthFilter) next.add(f);
            }
        }
        InputFilter.LengthFilter replacement = want > 0 ? new InputFilter.LengthFilter(want) {
            @Override
            public CharSequence filter(CharSequence source, int start, int end, Spanned dest, int from, int to) {
                return unlimited ? null : super.filter(source, start, end, dest, from, to);
            }
        } : null;
        if (replacement != null) next.add(replacement);
        lengthFilter = replacement;
        this.maxLength = want;
        setFilters(next.toArray(new InputFilter[0]));
    }

    boolean multiline() {
        return multiline;
    }

    float padTop() { return padTop; }
    float padRight() { return padRight; }
    float padBottom() { return padBottom; }
    float padLeft() { return padLeft; }

    void setHost(ScrollView host) {
        this.host = host;
        if (host != null) {
            host.setVerticalScrollBarEnabled(!hideIndicator);
        }
    }

    private void submitted() {
        listener.send(Protocol.EVENT_SUBMIT_EDITING, count, 0, getText().toString(), false);
        if (submit == BLUR_AND_SUBMIT) listener.blur();
    }

    /** Reports a key the user typed, which a read-only field takes none of. */
    private void key(String key) {
        if (!readonly && listener.has(Protocol.EVENT_KEY_PRESS)) listener.send(Protocol.EVENT_KEY_PRESS, 0, 0, key, false);
    }

    /** Whether an input method composes text in the field now. */
    boolean composing() {
        return inComposition || hasComposingSpan(getText());
    }

    static boolean hasComposingSpan(Editable text) {
        if (text == null) return false;
        int start = BaseInputConnection.getComposingSpanStart(text);
        int end = BaseInputConnection.getComposingSpanEnd(text);
        return start >= 0 && end >= 0 && start != end;
    }

    /**
     * Reports a change of the composition and applies the value the app set
     * during it once it ends. Read from the composing span after every edit:
     * keyboards start, change and end compositions in many ways.
     */
    private void syncComposition() {
        Editable text = getText();
        int start = text == null ? -1 : BaseInputConnection.getComposingSpanStart(text);
        int end = text == null ? -1 : BaseInputConnection.getComposingSpanEnd(text);
        boolean now = start >= 0 && end >= 0 && start != end;
        String composedNow = now ? text.subSequence(Math.min(start, end), Math.max(start, end)).toString() : "";
        String detail = now && listener.composesInDetail()
                ? ComposingSpans.describe(text, Math.min(start, end), Math.max(start, end), getSelectionStart(), getSelectionEnd()) : "";
        if (now == inComposition && composedNow.equals(composed) && detail.equals(composedDetail)) return;
        inComposition = now;
        composed = composedNow;
        composedDetail = detail;
        if (!now) composedInText = "";
        if (listener.has(Protocol.EVENT_COMPOSITION_CHANGE)) {
            listener.composition(composedNow, detail, !now);
        }
        if (!now && (pendingText != null || holdsSelection())) {
            // Not from inside the text watcher: the edit that ended the
            // composition is still in progress there.
            if (watching) post(this::applyPending);
            else applyPending();
        }
    }

    /** Reports the selection moving in the composing text, unless an edit is under way, which changes the span or the text and reports itself. */
    private void moveInComposition() {
        Editable text = getText();
        if (!inComposition || !hasComposingSpan(text)) return;
        int start = BaseInputConnection.getComposingSpanStart(text), end = BaseInputConnection.getComposingSpanEnd(text);
        if (text.subSequence(Math.min(start, end), Math.max(start, end)).toString().equals(composed)) syncComposition();
    }

    private void applyPending() {
        if (inComposition) return;
        // Before setValue, which gives count the app's.
        boolean select = holdsSelection();
        pendingSelection = 0;
        if (pendingText != null) {
            String text = pendingText;
            pendingText = null;
            setValue(text, pendingCount);
        }
        if (select) select(pendingStart, pendingEnd, 0);
    }

    /** Whether a selection the app set during the composition waits, and the user has not edited the text since. */
    private boolean holdsSelection() { return pendingSelection > count; }

    /** driver.CaretAfter, a caret's place once the app replaces old by text. */
    static int caretAfter(String old, int caret, String text) {
        int at = Math.min(Math.max(caret, 0), old.length());
        String rest = old.substring(at);
        if (text.endsWith(rest)) return text.length() - rest.length();
        if (text.startsWith(old.substring(0, at))) return at;
        at = Math.min(at, text.length());
        if (at > 0 && at < text.length() && Character.isSurrogatePair(text.charAt(at - 1), text.charAt(at))) at++;
        return at;
    }

    /** ItemInputValue: the app's text unless the user typed since it saw count. It drops a selection held from before it, as field.State's Value. */
    void setValue(String text, long count) {
        if (count >= this.count) pendingSelection = 0;
        if (inComposition) {
            pendingText = text;
            pendingCount = count;
            return;
        }
        pendingText = null;
        if (count < this.count) return;
        this.count = count;
        if (text.contentEquals(getText())) {
            known = text;
            return;
        }
        int caret = caretAfter(getText().toString(), getSelectionEnd(), text);
        applying = unlimited = true;
        beginBatchEdit();
        try {
            if (hasFocus()) {
                // TextView.setText invalidates the IME's input, interrupting
                // held backspace when a rich editor updates its input sink.
                Editable editable = getText();
                InputFilter[] filters = editable.getFilters();
                // The key listener's filter is for user edits; the undo's stays, or
                // the offsets it keeps would be into a text that is gone.
                ArrayList<InputFilter> kept = new ArrayList<>();
                for (InputFilter f : filters) {
                    if (f != getKeyListener()) kept.add(f);
                }
                editable.setFilters(kept.toArray(new InputFilter[0]));
                try {
                    editable.replace(0, editable.length(), text);
                } finally {
                    editable.setFilters(filters);
                }
            } else {
                setText(text);
            }
            known = getText().toString();
            setSelection(Math.min(caret, length()));
        } finally {
            endBatchEdit();
            applying = unlimited = false;
        }
    }

    /**
     * How many lines of a multiline field's placeholder fit in its content box
     * height, each lineHeight tall (in points): at least one, so a box shorter
     * than a line still shows the first, ellipsized.
     */
    static int hintLines(float height, float lineHeight) {
        if (lineHeight <= 0) return 1;
        // A box sized to whole lines in fractional points still holds them all.
        return Math.max(1, (int) ((height + 0.5f) / lineHeight));
    }

    /**
     * Gives the lines, and the hint's, the height px, 0 for the font's own,
     * centering the glyphs in each as Text lays out a text's lines.
     */
    void setLineHeights(int px, String hint) {
        if (px != (lineHeight == null ? 0 : lineHeight.height)) {
            Editable text = getText();
            if (lineHeight != null) text.removeSpan(lineHeight);
            lineHeight = px > 0 ? new Text.LineHeight(px) : null;
            spanLines(text);
        }
        if (lineHeight == null || hint.isEmpty()) {
            setHint(hint);
            return;
        }
        SpannableString spanned = new SpannableString(hint);
        spanned.setSpan(new Text.LineHeight(px), 0, hint.length(), Spanned.SPAN_INCLUSIVE_INCLUSIVE);
        setHint(spanned);
    }

    /** Keeps the line height over the whole text, which a new text or an edit at its ends leaves without it. */
    private void spanLines(Editable text) {
        if (lineHeight != null && (text.getSpanStart(lineHeight) != 0 || text.getSpanEnd(lineHeight) != text.length())) {
            text.setSpan(lineHeight, 0, text.length(), Spanned.SPAN_INCLUSIVE_INCLUSIVE);
        }
    }

    /** ItemSelection: selects start to end, clamped to the text, unless the user edited the text since the app chose them: count is one more than the edits it had seen, 0 for any. One that comes during a composition is held until it ends, after the value that waits for that. As field.State's Select. */
    void select(int start, int end, long count) {
        if (count == 0) count = this.count + 1;
        if (count <= this.count) return;
        if (inComposition || holdsSelection() || pendingText != null && pendingCount >= this.count) {
            pendingSelection = count;
            pendingStart = start;
            pendingEnd = end;
            return;
        }
        int length = length();
        int s = Math.min(Math.max(start, 0), length);
        applying = true;
        setSelection(s, Math.min(Math.max(s, end), length));
        applying = false;
        selStart = getSelectionStart();
        selEnd = getSelectionEnd();
    }

    /**
     * ItemInsertText: replaces the current selection (or inserts at a collapsed
     * caret) with plain text in one native {@link Editable#replace} edit obeying
     * single-line, maxLength, readonly and disabled rules without re-triggering
     * paste or key-press events, keeping the editable's undo filter active.
     */
    void insertText(String text) {
        if (readonly || disabled || !isEnabled()) return;
        if (inComposition) {
            endComposition();
        }
        Editable editable = getText();
        if (editable == null) return;
        String current = editable.toString();
        int curLen = current.length();
        int rawA = getSelectionStart();
        int rawB = getSelectionEnd();
        if (rawA < 0 || rawB < 0) {
            rawA = selStart >= 0 ? selStart : curLen;
            rawB = selEnd >= 0 ? selEnd : rawA;
        }
        int rawStart = Math.min(Math.max(Math.min(rawA, rawB), 0), curLen);
        int rawEnd = Math.min(Math.max(Math.max(rawA, rawB), rawStart), curLen);
        int start = alignUTF16(current, rawStart);
        int end = alignUTF16(current, rawEnd);
        if (end < start) end = start;

        int replaced = end - start;
        String insert = text == null ? "" : text;
        String kept;
        if (insert.isEmpty()) {
            if (replaced == 0) return;
            kept = "";
        } else {
            String normalized = multiline ? insert : singleLine(insert);
            if (maxLength > 0) {
                int room = maxLength - (curLen - replaced);
                if (room <= 0) return;
                kept = clipUTF16(normalized, room);
                if (kept.isEmpty()) return;
            } else {
                kept = normalized;
            }
        }

        int prevSelStart = selStart, prevSelEnd = selEnd;
        applying = true;
        beginBatchEdit();
        try {
            editable.replace(start, end, kept);
            int caret = Math.min(start + kept.length(), editable.length());
            setSelection(caret, caret);
        } finally {
            endBatchEdit();
            applying = false;
        }
        String after = editable.toString();
        boolean changed = !after.equals(known);
        if (changed) changed(after);
        int newStart = getSelectionStart(), newEnd = getSelectionEnd();
        if (newStart != prevSelStart || newEnd != prevSelEnd) {
            selStart = newStart;
            selEnd = newEnd;
            if (listener.has(Protocol.EVENT_SELECTION_CHANGE)) {
                listener.send(Protocol.EVENT_SELECTION_CHANGE, Math.max(newStart, newEnd), Math.min(newStart, newEnd), "", shown());
            }
        }
        if ((changed || newStart != prevSelStart || newEnd != prevSelEnd) && !caretPosted) {
            caretPosted = true;
            post(() -> {
                caretPosted = false;
                caretMoved();
            });
        }
    }

    /** Aligns a UTF-16 offset to a Unicode scalar boundary, matching driver.UTF16Offset. */
    private static int alignUTF16(String s, int units) {
        if (units <= 0) return 0;
        if (units >= s.length()) return s.length();
        if (Character.isHighSurrogate(s.charAt(units - 1)) && Character.isLowSurrogate(s.charAt(units))) {
            return units + 1;
        }
        return units;
    }

    /** Cuts s to at most maxUnits UTF-16 code units without splitting a surrogate pair. */
    private static String clipUTF16(String s, int maxUnits) {
        if (maxUnits <= 0) return "";
        if (s.length() <= maxUnits) return s;
        int cut = maxUnits;
        if (cut > 0 && Character.isHighSurrogate(s.charAt(cut - 1)) && Character.isLowSurrogate(s.charAt(cut))) {
            cut--;
        }
        return s.substring(0, cut);
    }

    /** Replaces line breaks with single spaces, matching driver.SingleLine. */
    private static String singleLine(String s) {
        StringBuilder out = null;
        int n = s.length();
        for (int i = 0; i < n; i++) {
            char c = s.charAt(i);
            if (c != '\n' && c != '\r') {
                if (out != null) out.append(c);
                continue;
            }
            if (out == null) {
                out = new StringBuilder(n);
                out.append(s, 0, i);
            }
            if (c == '\r' && i + 1 < n && s.charAt(i + 1) == '\n') i++;
            out.append(' ');
        }
        return out == null ? s : out.toString();
    }

    /**
     * ItemEditMenu: opens the system's floating text toolbar clear of
     * {@code (x, y, width, height)} in surface points on {@code host}, offering
     * {@code actions} (Protocol.EDIT_*). Cut, Copy and Select all report
     * EVENT_EDIT_ACTION; Paste runs the field's own paste.
     */
    void openEditMenu(View host, float x, float y, float width, float height, int actions, float d) {
        menuX = x;
        menuY = y;
        menuWidth = width;
        menuHeight = height;
        menuActions = actions;
        menuDensity = d;
        if (editMenu != null) {
            editMenu.invalidate();
            editMenu.invalidateContentRect();
            return;
        }
        // Start from the surface (or modal's root): a floating toolbar anchors to the view that started it, and an editor's hidden sink is a 1x1 sliver at the caret.
        View origin = getRootView() == host.getRootView() ? host : getRootView();
        editMenu = origin.startActionMode(new ActionMode.Callback2() {
            @Override
            public boolean onCreateActionMode(ActionMode mode, Menu menu) {
                menu.add(Menu.NONE, android.R.id.cut, 0, android.R.string.cut);
                menu.add(Menu.NONE, android.R.id.copy, 1, android.R.string.copy);
                menu.add(Menu.NONE, android.R.id.paste, 2, android.R.string.paste);
                menu.add(Menu.NONE, android.R.id.selectAll, 3, android.R.string.selectAll);
                return true;
            }

            @Override
            public boolean onPrepareActionMode(ActionMode mode, Menu menu) {
                ClipboardManager cm = (ClipboardManager) getContext().getSystemService(Context.CLIPBOARD_SERVICE);
                boolean pastes = cm != null && cm.hasPrimaryClip();
                MenuItem cut = menu.findItem(android.R.id.cut);
                MenuItem copy = menu.findItem(android.R.id.copy);
                MenuItem paste = menu.findItem(android.R.id.paste);
                MenuItem selectAll = menu.findItem(android.R.id.selectAll);
                if (cut != null) cut.setVisible((menuActions & Protocol.EDIT_CUT) != 0);
                if (copy != null) copy.setVisible((menuActions & Protocol.EDIT_COPY) != 0);
                if (paste != null) paste.setVisible((menuActions & Protocol.EDIT_PASTE) != 0 && pastes);
                if (selectAll != null) selectAll.setVisible((menuActions & Protocol.EDIT_SELECT_ALL) != 0);
                return true;
            }

            @Override
            public boolean onActionItemClicked(ActionMode mode, MenuItem item) {
                int itemId = item.getItemId();
                if (itemId == android.R.id.cut) {
                    if (listener != null) listener.editAction(Protocol.EDIT_CUT);
                } else if (itemId == android.R.id.copy) {
                    if (listener != null) listener.editAction(Protocol.EDIT_COPY);
                } else if (itemId == android.R.id.selectAll) {
                    if (listener != null) listener.editAction(Protocol.EDIT_SELECT_ALL);
                } else if (itemId == android.R.id.paste) {
                    onTextContextMenuItem(android.R.id.paste);
                } else {
                    return false;
                }
                mode.finish();
                return true;
            }

            @Override
            public void onDestroyActionMode(ActionMode mode) {
                if (editMenu == mode) editMenu = null;
            }

            @Override
            public void onGetContentRect(ActionMode mode, View v, Rect out) {
                View root = v.getRootView() == host.getRootView() ? host : v.getRootView();
                int[] rootAt = new int[2], at = new int[2];
                root.getLocationOnScreen(rootAt);
                v.getLocationOnScreen(at);
                int left = Math.round(menuX * menuDensity) + rootAt[0] - at[0];
                int top = Math.round(menuY * menuDensity) + rootAt[1] - at[1];
                out.set(left, top, left + Math.round(menuWidth * menuDensity), top + Math.round(menuHeight * menuDensity));
            }
        }, ActionMode.TYPE_FLOATING);
    }

    /** Closes any edit menu {@link #openEditMenu} opened. */
    void closeEditMenu() {
        ActionMode m = editMenu;
        editMenu = null;
        if (m != null) m.finish();
    }

    /** Reports the keys of soft keyboards, which edit through the input connection. */
    private final class KeyConnection extends InputConnectionWrapper {
        private CharSequence composing;

        KeyConnection(InputConnection target) {
            super(target, true);
        }

        /** The end of text, from its last character on: a keyboard may compose a pair or a cluster at once. */
        private String typed(CharSequence text) {
            String now = text.toString();
            if (composing != null && now.startsWith(composing.toString())) return now.substring(composing.length());
            return now.substring(now.offsetByCodePoints(now.length(), -1));
        }

        private void composing(CharSequence text) {
            int before = composing == null ? 0 : composing.length();
            if (text.length() > before) key(typed(text));
            else if (text.length() < before) key("Backspace");
            composing = text.toString();
        }

        /** Reports the text committed, and whether that was all: a binding took it, or the field submits. */
        private boolean committed(CharSequence text) {
            String added = text.toString();
            boolean line = added.equals("\n");
            if (line && listener.keyBinding(null)) return true;
            if (composing != null && added.startsWith(composing.toString())) added = added.substring(composing.length());
            composing = null;
            if (added.equals("\n")) key("Enter");
            else if (!added.isEmpty()) key(added);
            // Keyboards that type Return as a line break: an input that
            // submits takes none.
            if (!line || multiline && submit == NEWLINE) return false;
            submitted();
            return true;
        }

        private boolean synced(boolean done) {
            syncComposition();
            return done;
        }

        /** The word the keyboard takes back to compose, so its next edit is told from it. */
        private void adopted(int start, int end) {
            Editable text = getText();
            int from = Math.max(Math.min(start, end), 0), to = Math.min(Math.max(start, end), text.length());
            composing = from < to ? text.subSequence(from, to).toString() : null;
        }

        @Override
        public boolean setComposingText(CharSequence text, int position) {
            composing(text);
            return synced(super.setComposingText(text, position));
        }

        @Override
        public boolean setComposingText(CharSequence text, int position, TextAttribute attribute) {
            composing(text);
            return synced(super.setComposingText(text, position, attribute));
        }

        @Override
        public boolean setComposingRegion(int start, int end) {
            adopted(start, end);
            return synced(super.setComposingRegion(start, end));
        }

        @Override
        public boolean setComposingRegion(int start, int end, TextAttribute attribute) {
            adopted(start, end);
            return synced(super.setComposingRegion(start, end, attribute));
        }

        @Override
        public boolean finishComposingText() {
            composing = null;
            return synced(super.finishComposingText());
        }

        @Override
        public boolean commitText(CharSequence text, int position) {
            return committed(text) || synced(super.commitText(text, position));
        }

        @Override
        public boolean commitText(CharSequence text, int position, TextAttribute attribute) {
            return committed(text) || synced(super.commitText(text, position, attribute));
        }

        @Override
        public boolean deleteSurroundingText(int before, int after) {
            if (before > 0 || after > 0) key("Backspace");
            return synced(super.deleteSurroundingText(before, after));
        }

        @Override
        public boolean deleteSurroundingTextInCodePoints(int before, int after) {
            if (before > 0 || after > 0) key("Backspace");
            return synced(super.deleteSurroundingTextInCodePoints(before, after));
        }

        @Override
        public boolean endBatchEdit() {
            boolean more = super.endBatchEdit();
            syncComposition();
            return more;
        }

        @Override
        public void closeConnection() {
            super.closeConnection();
            syncComposition();
        }
    }
}
