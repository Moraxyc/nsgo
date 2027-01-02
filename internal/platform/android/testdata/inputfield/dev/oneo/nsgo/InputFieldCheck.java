package dev.oneo.nsgo;

import android.content.Context;
import android.text.InputFilter;
import android.text.SpannableString;
import android.text.Spanned;
import android.text.method.KeyListener;
import android.text.style.BackgroundColorSpan;
import android.text.style.ForegroundColorSpan;
import android.text.style.SuggestionSpan;
import android.text.style.UnderlineSpan;
import android.view.KeyEvent;
import android.view.inputmethod.BaseInputConnection;
import android.view.inputmethod.EditorInfo;
import android.view.inputmethod.InputConnection;
import java.io.ByteArrayInputStream;
import java.io.ByteArrayOutputStream;
import java.io.DataInputStream;
import java.io.DataOutputStream;
import java.io.IOException;
import java.util.ArrayList;
import java.util.Arrays;
import java.util.List;

/**
 * Exercises InputField's real Java implementation on the host JVM to verify
 * that ending a composition on blur, disable or read-only reports
 * EVENT_COMPOSITION_CHANGE(finished=true) before View's focus listener reports
 * EVENT_BLUR, keeps composed text, and applies or drops held values cleanly.
 */
public final class InputFieldCheck {
    private static final class Fixture {
        final List<String> events = new ArrayList<>();
        final InputField field;
        final InputConnection ic;
        boolean trackSelection;
        boolean trackKeys;
        boolean detail;
        boolean trackShown;
        boolean appMenu;
        boolean ancestorHearsKeys;
        boolean consumePassedKeys;
        boolean isolated;

        Fixture(boolean notifyWatcherOnClear) {
            field = new InputField(new Context(), new InputField.Listener() {
                @Override public boolean has(int kind) {
                    return kind == Protocol.EVENT_COMPOSITION_CHANGE
                            || kind == Protocol.EVENT_CHANGE_TEXT
                            || kind == Protocol.EVENT_SELECTION_CHANGE
                            || kind == Protocol.EVENT_KEY_PRESS
                            || kind == Protocol.EVENT_PASTE
                            || kind == Protocol.EVENT_FOCUS
                            || kind == Protocol.EVENT_BLUR
                            || kind == Protocol.EVENT_CONTEXT_MENU && appMenu;
                }

                @Override public void send(int kind, long count, int index, String text, boolean finished) {
                    if (kind == Protocol.EVENT_CHANGE_TEXT) {
                        events.add("change:" + text);
                    } else if (kind == Protocol.EVENT_COMPOSITION_CHANGE) {
                        events.add(finished ? "comp:end" : "comp:" + text);
                    } else if (kind == Protocol.EVENT_SELECTION_CHANGE && trackSelection) {
                        events.add("sel:" + index + ".." + count);
                    } else if (kind == Protocol.EVENT_KEY_PRESS && trackKeys) {
                        events.add("key:" + text);
                    }
                }

                @Override public void send(int kind, long count, int index, String text, String shown) {
                    int before = events.size();
                    send(kind, count, index, text, false);
                    if (trackShown && events.size() > before) events.set(before, events.get(before) + "<" + shown + ">");
                }

                @Override public boolean composesInDetail() { return detail; }

                @Override public void composition(String text, String said, boolean finished) {
                    events.add(finished ? "comp:end" : "comp:" + text + (said.isEmpty() ? "" : "[" + said + "]"));
                }

                @Override public void blur() {
                    field.clearFocus();
                }

                @Override public boolean keyBinding(KeyEvent event) { return false; }
                @Override public boolean passKey(KeyEvent event) {
                    if (!ancestorHearsKeys || !field.hasFocus()) return false;
                    String name = event.getKeyCode() == KeyEvent.KEYCODE_TAB ? "tab"
                            : event.getKeyCode() == KeyEvent.KEYCODE_F5 ? "f5"
                            : event.getKeyCode() == KeyEvent.KEYCODE_F13 ? "f13" : "a";
                    int mods = (event.isCtrlPressed() ? 1 : 0) | (event.isAltPressed() ? 2 : 0) | (event.isShiftPressed() ? 4 : 0);
                    if (!field.passesKey(name, mods)) return false;
                    events.add("pass:" + name + ":" + (event.getAction() == KeyEvent.ACTION_UP ? "up" : "down") + ":" + mods);
                    return consumePassedKeys;
                }
                @Override public boolean takesInput() { return !isolated; }
                @Override public void caret(float x, float y, float w, float h) {}
                @Override public void paste(String text, String data) {}
                @Override public void scroll(float x, float y, float maxY) {}
                @Override public void editAction(int action) {}
                @Override public void textCommand(String command) {
                    events.add("cmd:" + command);
                }
                @Override public void contextMenu(float x, float y, int edits) {
                    events.add("menu:" + edits);
                }
            });
            field.notifyWatcherOnClearComposing = notifyWatcherOnClear;
            field.setOnFocusChangeListener((v, focused) -> events.add(focused ? "focus" : "blur"));
            field.requestFocus();
            ic = field.onCreateInputConnection(new EditorInfo());
        }

        void configure(boolean readonly, boolean disabled) throws IOException {
            configure(false, 0, readonly, disabled);
        }

        void configure(boolean multiline, int maxLength, boolean readonly, boolean disabled) throws IOException {
            configure(multiline, maxLength, readonly, disabled, 0);
        }

        void configure(boolean multiline, int maxLength, boolean readonly, boolean disabled, int highlight) throws IOException {
            configure(multiline, maxLength, readonly, disabled, highlight, 0);
        }

        void configure(boolean multiline, int maxLength, boolean readonly, boolean disabled, int highlight, int flags) throws IOException {
            ByteArrayOutputStream buf = new ByteArrayOutputStream();
            DataOutputStream out = new DataOutputStream(buf);
            out.writeByte(multiline ? 1 : 0);
            out.writeInt(maxLength);
            out.writeByte(InputField.BLUR_AND_SUBMIT);
            out.writeByte(0); // returnKey
            out.writeByte(0); // capitalize
            out.writeByte(flags); // flags
            out.writeInt(0);  // autofill length
            out.writeInt(0);  // placeholderColor
            out.writeInt(0);  // caretColor
            out.writeByte(0); // pasteReport
            out.writeFloat(0);
            out.writeFloat(0);
            out.writeFloat(0);
            out.writeFloat(0);
            out.writeInt(highlight);
            field.configure(new DataInputStream(new ByteArrayInputStream(buf.toByteArray())),
                    0, false, readonly, disabled, 1f);
        }
    }

    private static void expect(String name, List<String> got, String... want) {
        List<String> expected = Arrays.asList(want);
        if (!got.equals(expected)) {
            throw new AssertionError(name + ": events = " + got + ", want " + expected);
        }
    }

    private static void expectText(String name, InputField field, String want) {
        String got = field.getText().toString();
        if (!got.equals(want)) {
            throw new AssertionError(name + ": text = \"" + got + "\", want \"" + want + "\"");
        }
    }

    public static void main(String[] args) throws Exception {
        // Files dragged over a field are the view's around it; text and links are the field's own.
        {
            Fixture f = new Fixture(false);
            for (String type : new String[] {"image/png", "text/plain"}) {
                boolean takes = f.field.onDragEvent(new android.view.DragEvent(android.view.DragEvent.ACTION_DRAG_STARTED, 0,
                        new android.content.ClipDescription(type), null));
                if (takes != type.equals("text/plain")) throw new AssertionError("the field takes a drag of " + type + ": " + takes);
            }
        }

        // 1. Blur while composing ends composition before View's focus listener reports blur,
        // both when clearComposingText does not notify TextWatchers and when it does.
        for (boolean notify : new boolean[] {false, true}) {
            Fixture f = new Fixture(notify);
            f.ic.setComposingText("ni", 1);
            f.field.clearFocus();
            f.field.flushPosted();
            expect("blur-notify=" + notify, f.events, "focus", "comp:ni", "change:ni", "comp:end", "blur");
            expectText("blur-notify=" + notify, f.field, "ni");
        }

        // 1a. In a test the device's keyboard leaves the composition the test makes alone, whether it ends one, types or connects anew.
        {
            Fixture f = new Fixture(false);
            f.isolated = true;
            InputConnection keyboard = f.field.onCreateInputConnection(new EditorInfo());
            f.ic.setComposingText("ni", 1);
            keyboard.finishComposingText();
            keyboard.commitText("x", 1);
            keyboard.closeConnection();
            expect("isolated-composing", f.events, "focus", "comp:ni", "change:ni");
            f.ic.commitText("you", 1);
            expectText("isolated-committed", f.field, "you");
        }

        // 1b. The selection and the clauses of a composition come with it for an engine that reads them, and again as
        // either changes alone; the framework's own line under the whole text is no clause, nor is a caret outside.
        {
            Fixture f = new Fixture(false);
            f.detail = true;
            f.field.setValue("x", 0);
            f.field.setSelection(1);
            f.events.clear();
            SpannableString text = new SpannableString("nihon");
            text.setSpan(new UnderlineSpan(), 0, 5, 0);
            f.ic.setComposingText(text, 1);
            f.events.clear();
            f.field.setSelection(6);
            f.field.setSelection(3);
            f.field.setSelection(2, 4);
            f.field.setSelection(0);
            expect("detail-selection", f.events, "comp:nihon[5 5]", "comp:nihon[2 2]", "comp:nihon[1 3]", "comp:nihon[-1 -1]");
            f.field.setSelection(3);
            f.events.clear();
            text = new SpannableString("nihon");
            text.setSpan(new UnderlineSpan(), 0, 5, 0);
            text.setSpan(new BackgroundColorSpan(0xffc8c8f0), 0, 2, 0);
            text.setSpan(new ForegroundColorSpan(0xff112233), 0, 2, 0);
            text.setSpan(new SuggestionSpan(SuggestionSpan.FLAG_AUTO_CORRECTION), 4, 5, 0);
            text.setSpan(new SuggestionSpan(0), 0, 5, 0);
            f.ic.setComposingText(text, 1);
            expect("detail-clauses", f.events, "comp:nihon[2 2 0 2 1 " + 0xff112233 + " " + 0xffc8c8f0 + " 0 2 4 1 0 0 0 4 5 1 0 0 " + 0xff33b5e5 + "]");
            f.events.clear();
            text = new SpannableString("nihon");
            text.setSpan(new BackgroundColorSpan(0xffc8c8f0), 2, 5, 0);
            f.ic.setComposingText(text, 1);
            expect("detail-no-line", f.events, "comp:nihon[2 2 0 2 0 0 0 0 2 5 0 0 " + 0xffc8c8f0 + " 0]");
            f.events.clear();
            f.ic.finishComposingText();
            expect("detail-end", f.events, "comp:end");

            // An older engine hears of the text alone.
            f = new Fixture(false);
            f.ic.setComposingText("ni", 1);
            f.field.setSelection(1);
            expect("no-detail", f.events, "focus", "comp:ni", "change:ni");
        }

        // 1c. An event says what the field showed: a number the engine has the text of, and the text where the app set another.
        {
            Fixture f = new Fixture(false);
            f.trackShown = f.trackSelection = true;
            f.events.clear();
            f.field.setSelection(0);
            f.field.insertText("a");
            f.field.insertText("b");
            f.field.setValue("ab", 2);
            f.field.insertText("c");
            f.field.setValue("", 3);
            f.field.insertText("d");
            f.field.setValue("xyz", 4);
            f.field.setSelection(2);
            f.field.setSelection(3);
            expect("shown", f.events, "sel:0..0<1:>", "change:a<1>", "sel:1..1<2>", "change:ab<2>", "sel:2..2<3>",
                    "change:abc<3>", "sel:3..3<4>", "change:d<5:>", "sel:1..1<6>", "sel:2..2<7:xyz>", "sel:3..3<7>");
        }

        // 1d. A selection the app made in a text the user has edited since is late, and one that comes during a composition waits for its end.
        {
            Fixture f = new Fixture(false);
            f.field.setValue("hello", 0);
            f.field.select(1, 2, 1);
            if (f.field.getSelectionStart() != 1 || f.field.getSelectionEnd() != 2) throw new AssertionError("a selection in time is not taken");
            f.field.insertText("y");
            f.field.select(0, 5, 1);
            if (f.field.getSelectionStart() != 2 || f.field.getSelectionEnd() != 2) throw new AssertionError("a late selection is taken");
            f.field.select(0, 1, 2);
            if (f.field.getSelectionEnd() != 1) throw new AssertionError("a selection of the edited text is not taken");
            f = new Fixture(false);
            f.ic.setComposingText("ni", 1);
            f.field.setSelection(2);
            f.field.setValue("the app's", 1);
            f.field.select(0, 0, 2);
            if (f.field.getSelectionEnd() != 2) throw new AssertionError("a selection in a waiting value moves the caret of the composition");
        }

        // 1e. A selection held during a composition goes with the value set before it, and not with one set after it or with text edited since.
        for (String how : new String[]{"alone", "with a value", "old runtime", "before a value", "late", "edited since", "cancelled with a value"}) {
            Fixture f = new Fixture(false);
            f.trackSelection = true;
            f.ic.setComposingText("ni", 1);
            f.field.setSelection(2);
            boolean value = how.endsWith("a value") || how.equals("old runtime");
            if (value && !how.equals("before a value")) f.field.setValue("the app's", 1);
            f.field.select(0, 0, how.equals("late") ? 1 : 2);
            if (!how.equals("late")) f.field.select(1, 1, how.equals("old runtime") ? 0 : 2);
            if (how.equals("before a value")) f.field.setValue("the app's", 1);
            if (f.field.getSelectionEnd() != 2) throw new AssertionError(how + ": the caret of the composition moved");
            f.events.clear();
            if (how.equals("edited since")) f.ic.commitText("你好", 1);
            else if (how.equals("cancelled with a value")) f.ic.commitText("", 1);
            else f.ic.finishComposingText();
            f.field.flushPosted();
            expectText("held-selection " + how, f.field, how.equals("edited since") ? "你好" : value ? "the app's" : "ni");
            int want = how.equals("before a value") ? 9 : how.equals("late") || how.equals("edited since") ? 2 : 1;
            if (f.field.getSelectionStart() != want || f.field.getSelectionEnd() != want) {
                throw new AssertionError(how + ": the caret is at " + f.field.getSelectionEnd() + ", want " + want);
            }
        }

        // 2. Unreported text edit present at blur reports change before composition end and blur.
        {
            Fixture f = new Fixture(false);
            f.ic.setComposingText("ni", 1);
            f.field.getText().replace(0, 2, "ni!");
            f.field.clearFocus();
            f.field.flushPosted();
            expect("unsynced-blur", f.events, "focus", "comp:ni", "change:ni", "change:ni!", "comp:end", "blur");
            expectText("unsynced-blur", f.field, "ni!");
        }

        // 3. Stale setValue held during composition is dropped on blur; fresh setValue is applied.
        {
            Fixture f = new Fixture(false);
            f.ic.setComposingText("ni", 1);
            f.field.setValue("stale", 0);
            f.field.clearFocus();
            f.field.flushPosted();
            expect("held-stale", f.events, "focus", "comp:ni", "change:ni", "comp:end", "blur");
            expectText("held-stale", f.field, "ni");
        }
        {
            Fixture f = new Fixture(true);
            f.ic.setComposingText("ni", 1);
            f.field.setValue("fresh", f.field.count);
            f.field.clearFocus();
            f.field.flushPosted();
            expect("held-fresh", f.events, "focus", "comp:ni", "change:ni", "comp:end", "blur");
            expectText("held-fresh", f.field, "fresh");
        }

        // 3b. commitComposition keeps what was composed, applies a value held for the composition's end
        // without waiting for the keyboard, and does nothing without a composition.
        {
            Fixture f = new Fixture(false);
            f.ic.setComposingText("ni", 1);
            f.field.commitComposition();
            f.field.flushPosted();
            expect("commit-composition", f.events, "focus", "comp:ni", "change:ni", "comp:end");
            expectText("commit-composition", f.field, "ni");
            if (BaseInputConnection.getComposingSpanStart(f.field.getText()) >= 0) {
                throw new AssertionError("commit-composition: the composing span stayed");
            }
            f.field.commitComposition();
            expect("commit-composition-again", f.events, "focus", "comp:ni", "change:ni", "comp:end");
        }
        {
            Fixture f = new Fixture(true);
            f.ic.setComposingText("hao", 1);
            f.field.setValue("", f.field.count);
            f.field.commitComposition();
            f.field.flushPosted();
            expect("commit-composition-held", f.events, "focus", "comp:hao", "change:hao", "comp:end");
            expectText("commit-composition-held", f.field, "");
        }

        // 4. Blur without an active composition only reports blur.
        {
            Fixture f = new Fixture(false);
            f.field.clearFocus();
            expect("no-comp-blur", f.events, "focus", "blur");
        }

        // 5. Turning disabled while composing ends composition before blur with no duplicate end.
        {
            Fixture f = new Fixture(false);
            f.ic.setComposingText("ni", 1);
            f.configure(false, true);
            f.field.flushPosted();
            expect("disable-while-composing", f.events, "focus", "comp:ni", "change:ni", "comp:end", "blur");
            expectText("disable-while-composing", f.field, "ni");
        }

        // 6. Turning read-only while composing ends composition without blurring, and later blur emits only blur.
        {
            Fixture f = new Fixture(false);
            f.ic.setComposingText("ni", 1);
            f.configure(true, false);
            f.field.flushPosted();
            expect("readonly-while-composing", f.events, "focus", "comp:ni", "change:ni", "comp:end");
            f.field.clearFocus();
            expect("readonly-then-blur", f.events, "focus", "comp:ni", "change:ni", "comp:end", "blur");
            expectText("readonly-then-blur", f.field, "ni");
        }

        // 7. Reconfiguring a single-line input during composition (e.g. width change when a clear button
        // appears) must not repeat setSingleLine, drop the system LengthFilter, or clear the composing span.
        {
            Fixture f = new Fixture(false);
            f.configure(false, 0, false, false);
            int singleBefore = f.field.singleLineCalls;
            int filtersBefore = f.field.setFiltersCalls;
            int selBefore = f.field.setSelectionCalls;
            f.ic.setComposingText("n", 1);
            // Layout relayout re-runs configure with unchanged single-line / maxLength settings.
            f.configure(false, 0, false, false);
            if (BaseInputConnection.getComposingSpanStart(f.field.getText()) != 0
                    || BaseInputConnection.getComposingSpanEnd(f.field.getText()) != 1) {
                throw new AssertionError("reconfigure cleared composing span on API 37 single-line field");
            }
            if (f.field.singleLineCalls != singleBefore || f.field.setFiltersCalls != filtersBefore
                    || f.field.setSelectionCalls != selBefore) {
                throw new AssertionError("reconfigure redundantly reset field: singleLine="
                        + (f.field.singleLineCalls - singleBefore)
                        + " filters=" + (f.field.setFiltersCalls - filtersBefore)
                        + " selection=" + (f.field.setSelectionCalls - selBefore));
            }
            boolean hasSystemLength = false;
            for (InputFilter filter : f.field.getFilters()) {
                if (filter instanceof InputFilter.LengthFilter && ((InputFilter.LengthFilter) filter).max == 5000) {
                    hasSystemLength = true;
                }
            }
            if (!hasSystemLength) {
                throw new AssertionError("configure with maxLength=0 stripped the system single-line LengthFilter");
            }
            f.ic.setComposingText("ni", 1);
            expectText("compose-after-reconfigure", f.field, "ni");
        }

        // 8. Setting, updating and clearing app maxLength preserves system filters.
        {
            Fixture f = new Fixture(false);
            f.configure(false, 20, false, false);
            if (f.field.getFilters().length != 3) {
                throw new AssertionError("maxLength=20 filters = " + f.field.getFilters().length + ", want 3");
            }
            f.configure(false, 50, false, false);
            if (f.field.getFilters().length != 3
                    || ((InputFilter.LengthFilter) f.field.getFilters()[2]).max != 50) {
                throw new AssertionError("maxLength=50 did not replace app LengthFilter");
            }
            f.configure(false, 0, false, false);
            if (f.field.getFilters().length != 2
                    || ((InputFilter.LengthFilter) f.field.getFilters()[1]).max != 5000) {
                throw new AssertionError("maxLength=0 did not preserve system LengthFilter");
            }
        }

        // 9. Focused setValue edits Editable in place inside balanced beginBatchEdit/endBatchEdit
        // without calling setText, without the key listener's filter and MaxLength, which are
        // for the user's edits, restores the editable's filters afterward, updates known,
        // and emits no EVENT_CHANGE_TEXT.
        {
            Fixture f = new Fixture(false);
            f.field.notifyWatcherOnReplace = true;
            f.field.setValue("12345", f.field.count);
            f.field.setSelection(4); // not at end (4 < 5)
            f.configure(false, 3, false, false);

            final int[] editableFilterCalls = new int[1];
            class Listener implements KeyListener, InputFilter {
                @Override public CharSequence filter(CharSequence source, int start, int end, Spanned dest, int dstart, int dend) {
                    editableFilterCalls[0]++;
                    return "blocked";
                }
            }
            Listener editableOnly = new Listener();
            f.field.setKeyListener(editableOnly);
            InputFilter[] originalEditableFilters = new InputFilter[] {editableOnly};
            f.field.getText().setFilters(originalEditableFilters);

            int setTextBefore = f.field.setTextCalls;
            int replaceBefore = f.field.replaceCalls;
            int beginBefore = f.field.beginBatchEditCalls;
            int endBefore = f.field.endBatchEditCalls;
            List<String> eventsBefore = new ArrayList<>(f.events);

            f.field.setValue("abcdef", f.field.count);

            if (f.field.setTextCalls != setTextBefore) {
                throw new AssertionError("focused setValue unexpectedly called setText: "
                        + (f.field.setTextCalls - setTextBefore));
            }
            if (f.field.replaceCalls != replaceBefore + 1) {
                throw new AssertionError("focused setValue did not edit Editable in place: replaceCalls="
                        + (f.field.replaceCalls - replaceBefore));
            }
            if (f.field.beginBatchEditCalls != beginBefore + 1
                    || f.field.endBatchEditCalls != endBefore + 1
                    || f.field.batchEditDepth != 0
                    || f.field.lastReplaceBatchDepth != 1) {
                throw new AssertionError("focused setValue batch edit unbalanced: begin="
                        + (f.field.beginBatchEditCalls - beginBefore)
                        + " end=" + (f.field.endBatchEditCalls - endBefore)
                        + " depth=" + f.field.batchEditDepth
                        + " replaceDepth=" + f.field.lastReplaceBatchDepth);
            }
            if (editableFilterCalls[0] != 0) {
                throw new AssertionError("focused setValue ran the key listener's filter during replace");
            }
            if (f.field.getText().getFilters() != originalEditableFilters) {
                throw new AssertionError("focused setValue did not restore original editable filters");
            }
            expectText("focused-setValue-whole", f.field, "abcdef");
            if (f.field.getSelectionStart() != 4 || f.field.getSelectionEnd() != 4) {
                throw new AssertionError("focused setValue selection = ("
                        + f.field.getSelectionStart() + ", " + f.field.getSelectionEnd()
                        + "), want (4, 4)");
            }
            if (!f.events.equals(eventsBefore)) {
                throw new AssertionError("focused setValue emitted unexpected events: " + f.events);
            }
            // known must be "abcdef" (not stale "12345"):
            // a subsequent watcher notification or blur must not emit EVENT_CHANGE_TEXT.
            f.field.notifyAfterTextChanged();
            if (!f.events.equals(eventsBefore)) {
                throw new AssertionError("watcher after focused setValue emitted spurious change: " + f.events);
            }
            f.field.clearFocus();
            List<String> wantAfterBlur = new ArrayList<>(eventsBefore);
            wantAfterBlur.add("blur");
            if (!f.events.equals(wantAfterBlur)) {
                throw new AssertionError("blur after focused setValue emitted unexpected events: " + f.events);
            }
        }

        // 10. Focused setValue with selection at end moves selection to the new end,
        // and restores editable filters and batch-edit balance even if a field filter throws.
        {
            Fixture f = new Fixture(false);
            f.field.notifyWatcherOnReplace = true;
            f.configure(false, 4, false, false);
            f.field.setValue("hi", f.field.count); // selection at end (2 == 2)
            f.field.setValue("123456", f.field.count);
            expectText("focused-setValue-at-end", f.field, "123456");
            if (f.field.getSelectionStart() != 6 || f.field.getSelectionEnd() != 6) {
                throw new AssertionError("focused setValue atEnd selection = ("
                        + f.field.getSelectionStart() + ", " + f.field.getSelectionEnd()
                        + "), want (6, 6)");
            }
            expect("focused-setValue-at-end-events", f.events, "focus");

            boolean[] fails = {true};
            InputFilter[] originalEditableFilters = new InputFilter[] {
                (source, start, end, dest, dstart, dend) -> {
                    if (fails[0]) throw new IllegalStateException("filter failure");
                    return null;
                }
            };
            f.field.getText().setFilters(originalEditableFilters);
            boolean threw = false;
            try {
                f.field.setValue("boom", f.field.count);
            } catch (IllegalStateException expected) {
                threw = true;
            }
            if (!threw) {
                throw new AssertionError("expected filter exception to propagate");
            }
            if (f.field.getText().getFilters() != originalEditableFilters) {
                throw new AssertionError("focused setValue did not restore editable filters after exception");
            }
            if (f.field.batchEditDepth != 0
                    || f.field.beginBatchEditCalls != f.field.endBatchEditCalls) {
                throw new AssertionError("focused setValue left batch edit unbalanced after exception");
            }
            // applying must be cleared so subsequent user edits still report EVENT_CHANGE_TEXT.
            fails[0] = false;
            f.ic.commitText("!", 1);
            expect("after-filter-exception-user-edit", f.events, "focus", "change:123456!");
        }

        // 11. Unfocused setValue still calls setText inside balanced beginBatchEdit/endBatchEdit,
        // takes the app's text whole whatever maxLength, updates known,
        // and emits no EVENT_CHANGE_TEXT.
        {
            Fixture f = new Fixture(false);
            f.field.notifyWatcherOnReplace = true;
            f.field.setValue("12345", f.field.count);
            f.field.setSelection(4);
            f.configure(false, 3, false, false);
            f.field.clearFocus();

            int setTextBefore = f.field.setTextCalls;
            int replaceBefore = f.field.replaceCalls;
            int beginBefore = f.field.beginBatchEditCalls;
            int endBefore = f.field.endBatchEditCalls;
            List<String> eventsBefore = new ArrayList<>(f.events);

            f.field.setValue("abcdef", f.field.count);

            if (f.field.setTextCalls != setTextBefore + 1) {
                throw new AssertionError("unfocused setValue did not call setText: "
                        + (f.field.setTextCalls - setTextBefore));
            }
            if (f.field.replaceCalls != replaceBefore) {
                throw new AssertionError("unfocused setValue unexpectedly edited Editable in place: "
                        + (f.field.replaceCalls - replaceBefore));
            }
            if (f.field.beginBatchEditCalls != beginBefore + 1
                    || f.field.endBatchEditCalls != endBefore + 1
                    || f.field.batchEditDepth != 0) {
                throw new AssertionError("unfocused setValue batch edit unbalanced: begin="
                        + (f.field.beginBatchEditCalls - beginBefore)
                        + " end=" + (f.field.endBatchEditCalls - endBefore)
                        + " depth=" + f.field.batchEditDepth);
            }
            expectText("unfocused-setValue-whole", f.field, "abcdef");
            if (f.field.getSelectionStart() != 4 || f.field.getSelectionEnd() != 4) {
                throw new AssertionError("unfocused setValue selection = ("
                        + f.field.getSelectionStart() + ", " + f.field.getSelectionEnd()
                        + "), want (4, 4)");
            }
            if (!f.events.equals(eventsBefore)) {
                throw new AssertionError("unfocused setValue emitted unexpected events: " + f.events);
            }
            f.field.notifyAfterTextChanged();
            if (!f.events.equals(eventsBefore)) {
                throw new AssertionError("watcher after unfocused setValue emitted spurious change: " + f.events);
            }
        }

        checkInsertText();
    }

    /**
     * Exercises InputField.insertText (ItemInsertText) on the real Java class:
     * selection replacement with Editable.replace keeping undo filters intact,
     * collapsed caret emoji insertion and surrogate alignment, single-line vs
     * multiline newlines, MaxLength, Readonly/Disabled, empty insert, active
     * IME composition, controlled rewrite resync, and unfocused edits.
     */
    private static void checkInsertText() throws Exception {
        // 12. Selection replacement uses Editable.replace with existing editable
        // filters (such as Editor.UndoInputFilter) intact, records one undoable
        // step, emits EVENT_CHANGE_TEXT then EVENT_SELECTION_CHANGE with no
        // EVENT_KEY_PRESS or paste, and places the caret after the insertion.
        {
            Fixture f = new Fixture(false);
            f.trackSelection = true;
            f.trackKeys = true;
            f.field.notifyWatcherOnReplace = true;
            f.configure(false, 0, false, false);
            f.field.setValue("Hello world", 0);
            f.field.select(6, 11, 0);
            f.events.clear();

            final List<String> undoLog = new ArrayList<>();
            InputFilter undoRecorder = (source, start, end, dest, dstart, dend) -> {
                undoLog.add(dest.subSequence(dstart, dend).toString() + "->" + source.subSequence(start, end).toString());
                return null;
            };
            f.field.getText().setFilters(new InputFilter[] {undoRecorder});
            int replaceBefore = f.field.replaceCalls;
            int setTextBefore = f.field.setTextCalls;

            f.field.insertText("Ada");

            expectText("insertText-replace", f.field, "Hello Ada");
            if (f.field.getSelectionStart() != 9 || f.field.getSelectionEnd() != 9) {
                throw new AssertionError("insertText caret = (" + f.field.getSelectionStart()
                        + ", " + f.field.getSelectionEnd() + "), want (9, 9)");
            }
            if (f.field.replaceCalls != replaceBefore + 1 || f.field.setTextCalls != setTextBefore) {
                throw new AssertionError("insertText must use Editable.replace once without setText: replace="
                        + (f.field.replaceCalls - replaceBefore) + " setText=" + (f.field.setTextCalls - setTextBefore));
            }
            if (f.field.lastReplaceBatchDepth <= 0 || f.field.batchEditDepth != 0) {
                throw new AssertionError("insertText batch edit depth invalid: last="
                        + f.field.lastReplaceBatchDepth + " current=" + f.field.batchEditDepth);
            }
            expect("insertText-undo-filter", undoLog, "world->Ada");
            expect("insertText-events", f.events, "change:Hello Ada", "sel:9..9");

            // Controlled rewrite: app rewrites to uppercase via setValue using updated count.
            f.field.setValue("HELLO ADA", f.field.count);
            expectText("insertText-controlled-rewrite", f.field, "HELLO ADA");
        }

        // 13. Collapsed caret insertion with emoji and mid-surrogate alignment.
        {
            Fixture f = new Fixture(false);
            f.trackSelection = true;
            f.trackKeys = true;
            f.field.notifyWatcherOnReplace = true;
            f.configure(false, 0, false, false);
            f.field.setValue("Hi 👋 world", 0);
            // Offset 4 lands in the middle of 👋 (UTF-16 units 3..5); alignUTF16 advances to 5.
            f.field.select(4, 4, 0);
            f.events.clear();

            f.field.insertText(" 🎉");
            expectText("insertText-emoji", f.field, "Hi 👋 🎉 world");
            if (f.field.getSelectionStart() != 8 || f.field.getSelectionEnd() != 8) {
                throw new AssertionError("emoji caret = (" + f.field.getSelectionStart()
                        + ", " + f.field.getSelectionEnd() + "), want (8, 8)");
            }
            expect("insertText-emoji-events", f.events, "change:Hi 👋 🎉 world", "sel:8..8");
        }

        // 14. Single-line flattens CR/LF/CRLF to single spaces; multiline preserves newlines.
        {
            Fixture single = new Fixture(false);
            single.configure(false, 0, false, false);
            single.field.setValue("ab", 0);
            single.field.select(1, 1, 0);
            single.field.insertText("1\n2\r\n3\r4");
            expectText("insertText-single-line", single.field, "a1 2 3 4b");

            Fixture multi = new Fixture(false);
            multi.configure(true, 0, false, false);
            multi.field.setValue("ab", 0);
            multi.field.select(1, 1, 0);
            multi.field.insertText("1\n2");
            expectText("insertText-multiline", multi.field, "a1\n2b");
        }

        // 15. MaxLength clips on UTF-16 scalar boundaries without splitting surrogate pairs.
        {
            Fixture f = new Fixture(false);
            f.configure(false, 5, false, false);
            f.field.setValue("ab", 0);
            f.field.select(2, 2, 0);
            f.events.clear();
            // Room is 3 UTF-16 units: "12" (2) fits, "😀" (2) does not -> "ab12".
            f.field.insertText("12😀");
            expectText("insertText-maxlength-surrogate", f.field, "ab12");
            if (f.field.getSelectionStart() != 4 || f.field.getSelectionEnd() != 4) {
                throw new AssertionError("maxlength caret = " + f.field.getSelectionStart() + ", want 4");
            }
            // Room is 1 UTF-16 unit: "😀" (2) does not fit -> no-op.
            f.events.clear();
            f.field.insertText("😀");
            expectText("insertText-maxlength-full-noop", f.field, "ab12");
            expect("insertText-maxlength-noop-events", f.events);
        }

        // 16. Readonly and Disabled inputs ignore insertText without events or replace calls.
        {
            Fixture ro = new Fixture(false);
            ro.configure(false, 0, true, false);
            ro.field.setValue("locked", 0);
            ro.field.select(0, 6, 0);
            ro.events.clear();
            int before = ro.field.replaceCalls;
            ro.field.insertText("nope");
            expectText("insertText-readonly", ro.field, "locked");
            expect("insertText-readonly-events", ro.events);
            if (ro.field.replaceCalls != before) {
                throw new AssertionError("readonly insertText called replace");
            }

            Fixture dis = new Fixture(false);
            dis.configure(false, 0, false, true);
            dis.field.setValue("disabled", 0);
            dis.field.select(0, 8, 0);
            dis.events.clear();
            int disBefore = dis.field.replaceCalls;
            dis.field.insertText("nope");
            expectText("insertText-disabled", dis.field, "disabled");
            expect("insertText-disabled-events", dis.events);
            if (dis.field.replaceCalls != disBefore) {
                throw new AssertionError("disabled insertText called replace");
            }
        }

        // 17. Empty insert is a no-op at a collapsed caret and deletes a selection.
        {
            Fixture f = new Fixture(false);
            f.trackSelection = true;
            f.trackKeys = true;
            f.configure(false, 0, false, false);
            f.field.setValue("Hello world", 0);
            f.field.select(5, 5, 0);
            f.events.clear();
            f.field.insertText("");
            expectText("insertText-empty-collapsed", f.field, "Hello world");
            expect("insertText-empty-collapsed-events", f.events);

            f.field.select(5, 11, 0);
            f.field.insertText("");
            expectText("insertText-empty-selection", f.field, "Hello");
            if (f.field.getSelectionStart() != 5 || f.field.getSelectionEnd() != 5) {
                throw new AssertionError("delete selection caret = " + f.field.getSelectionStart() + ", want 5");
            }
            expect("insertText-empty-selection-events", f.events, "change:Hello", "sel:5..5");
        }

        // 18. Active IME composition is ended before insertText replaces at the caret.
        {
            Fixture f = new Fixture(false);
            f.configure(false, 0, false, false);
            f.ic.setComposingText("ni", 1);
            f.field.select(2, 2, 0);
            f.field.insertText("!");
            expectText("insertText-after-composition", f.field, "ni!");
            expect("insertText-after-composition-events", f.events, "focus", "comp:ni", "change:ni", "comp:end", "change:ni!");
        }

        // 19. Unfocused insertText updates text and selection and reports one change.
        {
            Fixture f = new Fixture(false);
            f.trackSelection = true;
            f.trackKeys = true;
            f.configure(false, 0, false, false);
            f.field.setValue("Hello world", 0);
            f.field.select(6, 11, 0);
            f.field.clearFocus();
            f.events.clear();

            f.field.insertText("Ada");
            expectText("insertText-unfocused", f.field, "Hello Ada");
            expect("insertText-unfocused-events", f.events, "change:Hello Ada", "sel:9..9");
        }

        // 20. The app's context menu replaces the system's floating toolbar and context menu while it asks, with the edit actions the field can take.
        {
            Fixture f = new Fixture(false);
            f.configure(false, 0, false, false);
            f.field.setValue("Hello world", 0);
            f.field.select(6, 11, 0);
            f.events.clear();
            f.field.startActionMode(null, android.view.ActionMode.TYPE_FLOATING);
            f.field.showContextMenu(1, 2);
            if (f.field.systemMenus != 2) throw new AssertionError("system menus without the app's = " + f.field.systemMenus);
            f.appMenu = true;
            f.field.startActionMode(null, android.view.ActionMode.TYPE_FLOATING);
            f.field.showContextMenu(1, 2);
            f.field.showContextMenu();
            if (f.field.systemMenus != 2) throw new AssertionError("system menus with the app's = " + f.field.systemMenus);
            int edits = Protocol.EDIT_CUT | Protocol.EDIT_COPY | Protocol.EDIT_UNDO | Protocol.EDIT_REDO | Protocol.EDIT_SELECT_ALL;
            expect("app-menu", f.events, "menu:" + edits, "menu:" + edits, "menu:" + edits);
            // A long click's menu stays the system's, so TextView goes on to select the word.
            f.events.clear();
            f.field.performLongClick();
            f.field.performLongClick(1, 2);
            if (f.field.systemMenus != 4) throw new AssertionError("system menus of long clicks = " + f.field.systemMenus);
            expect("long-click", f.events);
            f.field.editCommand(Protocol.EDIT_SELECT_ALL);
            if (f.field.getSelectionStart() != 0 || f.field.getSelectionEnd() != 11) {
                throw new AssertionError("Select all selected " + f.field.getSelectionStart() + ".." + f.field.getSelectionEnd());
            }
            f.configure(false, 0, true, false);
            f.events.clear();
            f.field.showContextMenu();
            expect("readonly-menu", f.events, "menu:" + (Protocol.EDIT_COPY | Protocol.EDIT_SELECT_ALL));
        }

        // The highlight is the one Go sends, and the handles its color made
        // opaque, apart from the caret.
        {
            Fixture f = new Fixture(false);
            f.configure(false, 0, false, false, 0x2563eb33);
            if (f.field.highlightColor != 0x332563eb) {
                throw new AssertionError("highlight = " + Integer.toHexString(f.field.highlightColor));
            }
            if (f.field.getTextSelectHandle().tint != 0xff2563eb || f.field.getTextSelectHandleLeft().tint != 0xff2563eb
                    || f.field.getTextSelectHandleRight().tint != 0xff2563eb) {
                throw new AssertionError("handles = " + Integer.toHexString(f.field.getTextSelectHandle().tint));
            }
            f.configure(false, 0, false, false, 0x2563eb00);
            if (f.field.getTextSelectHandleLeft().tint != 0x002563eb) {
                throw new AssertionError("a transparent color's handles = " + Integer.toHexString(f.field.getTextSelectHandleLeft().tint));
            }
        }

        // Multiline placeholder line budget matches the box's lines, at least one.
        {
            float[][] cases = {
                {20f, 20f, 1},   // one-line composer: second line ellipsizes, not peeks
                {39.6f, 20f, 2}, // whole lines in fractional points
                {30f, 20f, 1},   // half a line more is no line
                {10f, 20f, 1},   // shorter than a line still shows one
                {100f, 0f, 1},   // unknown line height
                {100.2f, 20f, 5},
            };
            for (float[] c : cases) {
                int got = InputField.hintLines(c[0], c[1]);
                int want = (int) c[2];
                if (got != want) {
                    throw new AssertionError("hintLines(" + c[0] + ", " + c[1] + ") = " + got + ", want " + want);
                }
            }
        }

        // Focused EditText passes Tab/Shift+Tab (single-line) and F1..F24 to ancestor listeners,
        // skipping when no ancestor listens or while BaseInputConnection has an active composing span.
        {
            Fixture f = new Fixture(false);
            f.configure(false, 0, false, false);
            f.consumePassedKeys = true;
            f.events.clear();
            // No ancestor listener: nothing passes.
            if (f.field.dispatchKeyEvent(new KeyEvent(KeyEvent.ACTION_DOWN, KeyEvent.KEYCODE_TAB))) {
                throw new AssertionError("Tab was consumed without an ancestor listener");
            }
            expect("no-ancestor", f.events);

            // Single-line with ancestor listener passes Tab, Shift+Tab, F5 and F13, but not Ctrl+Tab.
            f.ancestorHearsKeys = true;
            if (!f.field.dispatchKeyEvent(new KeyEvent(KeyEvent.ACTION_DOWN, KeyEvent.KEYCODE_TAB))) {
                throw new AssertionError("single-line Tab was not consumed by ancestor");
            }
            f.field.dispatchKeyEvent(new KeyEvent(KeyEvent.ACTION_DOWN, KeyEvent.KEYCODE_TAB, KeyEvent.META_SHIFT_ON));
            if (f.field.dispatchKeyEvent(new KeyEvent(KeyEvent.ACTION_DOWN, KeyEvent.KEYCODE_TAB, KeyEvent.META_CTRL_ON))) {
                throw new AssertionError("Ctrl+Tab should not pass");
            }
            f.field.dispatchKeyEvent(new KeyEvent(KeyEvent.ACTION_DOWN, KeyEvent.KEYCODE_F13));
            expect("single-line-pass", f.events, "pass:tab:down:0", "pass:tab:down:4", "pass:f13:down:0");

            // Active IME composition (both setComposingText and setComposingRegion without TextWatcher) blocks passthrough.
            f.ic.setComposingText("ni", 1);
            f.events.clear();
            if (f.field.dispatchKeyEvent(new KeyEvent(KeyEvent.ACTION_DOWN, KeyEvent.KEYCODE_TAB))
                    || f.field.dispatchKeyEvent(new KeyEvent(KeyEvent.ACTION_DOWN, KeyEvent.KEYCODE_F5))) {
                throw new AssertionError("composing field passed Tab or F5");
            }
            expect("composing-blocked", f.events);
            f.ic.commitText("你", 1);
            f.field.getText().setComposingSpan(0, 1); // raw composing span before watcher
            f.events.clear();
            if (f.field.dispatchKeyEvent(new KeyEvent(KeyEvent.ACTION_DOWN, KeyEvent.KEYCODE_F5))) {
                throw new AssertionError("raw composing span passed F5");
            }
            f.field.getText().clearComposingSpan();
            if (!f.field.dispatchKeyEvent(new KeyEvent(KeyEvent.ACTION_DOWN, KeyEvent.KEYCODE_F5))) {
                throw new AssertionError("F5 did not resume after composing span cleared");
            }
            expect("after-composing", f.events, "pass:f5:down:0");

            // Multiline field rejects Tab/Shift+Tab but passes F5 and F13.
            f.configure(true, 0, false, false);
            f.events.clear();
            if (f.field.dispatchKeyEvent(new KeyEvent(KeyEvent.ACTION_DOWN, KeyEvent.KEYCODE_TAB))
                    || f.field.dispatchKeyEvent(new KeyEvent(KeyEvent.ACTION_DOWN, KeyEvent.KEYCODE_TAB, KeyEvent.META_SHIFT_ON))) {
                throw new AssertionError("multiline field passed Tab");
            }
            if (!f.field.dispatchKeyEvent(new KeyEvent(KeyEvent.ACTION_DOWN, KeyEvent.KEYCODE_F13, KeyEvent.META_CTRL_ON))) {
                throw new AssertionError("multiline field did not pass Ctrl+F13");
            }
            expect("multiline-pass", f.events, "pass:f13:down:1");
        }

        // ReportTextCommands (flags bit 3): hardware-keyboard EditText navigation,
        // deletion, and Select All commands report EVENT_TEXT_COMMAND without
        // emitting EVENT_KEY_PRESS or running while composing/disabled/virtual-DEL.
        {
            Fixture f = new Fixture(false);
            f.trackKeys = true;
            f.configure(false, 0, false, false, 0, 1 << 3);
            f.field.setValue("abc", 0);
            f.events.clear();

            if (!f.field.onKeyDown(KeyEvent.KEYCODE_DPAD_LEFT, new KeyEvent(KeyEvent.ACTION_DOWN, KeyEvent.KEYCODE_DPAD_LEFT, KeyEvent.META_ALT_ON))) {
                throw new AssertionError("Alt+Left was not consumed");
            }
            if (!f.field.onKeyDown(KeyEvent.KEYCODE_DPAD_RIGHT, new KeyEvent(KeyEvent.ACTION_DOWN, KeyEvent.KEYCODE_DPAD_RIGHT, KeyEvent.META_CTRL_ON | KeyEvent.META_SHIFT_ON))) {
                throw new AssertionError("Ctrl+Shift+Right was not consumed");
            }
            if (!f.field.onKeyDown(KeyEvent.KEYCODE_MOVE_HOME, new KeyEvent(KeyEvent.ACTION_DOWN, KeyEvent.KEYCODE_MOVE_HOME, KeyEvent.META_CTRL_ON))) {
                throw new AssertionError("Ctrl+Home was not consumed");
            }
            if (!f.field.onKeyDown(KeyEvent.KEYCODE_DEL, new KeyEvent(KeyEvent.ACTION_DOWN, KeyEvent.KEYCODE_DEL, 0, 1))) {
                throw new AssertionError("hardware Backspace was not consumed");
            }
            if (!f.field.onKeyDown(KeyEvent.KEYCODE_DEL, new KeyEvent(KeyEvent.ACTION_DOWN, KeyEvent.KEYCODE_DEL, KeyEvent.META_ALT_ON, 1))) {
                throw new AssertionError("Alt+Backspace was not consumed");
            }
            if (!f.field.onKeyDown(KeyEvent.KEYCODE_FORWARD_DEL, new KeyEvent(KeyEvent.ACTION_DOWN, KeyEvent.KEYCODE_FORWARD_DEL, KeyEvent.META_CTRL_ON, 1))) {
                throw new AssertionError("Ctrl+Delete was not consumed");
            }
            if (!f.field.onKeyShortcut(KeyEvent.KEYCODE_A, new KeyEvent(KeyEvent.ACTION_DOWN, KeyEvent.KEYCODE_A, KeyEvent.META_CTRL_ON, 1))) {
                throw new AssertionError("Ctrl+A shortcut was not consumed");
            }
            expect("android-text-commands", f.events,
                    "cmd:moveToBeginningOfLine:",
                    "cmd:moveWordRightAndModifySelection:",
                    "cmd:moveToBeginningOfDocument:",
                    "cmd:deleteBackward:",
                    "cmd:deleteToBeginningOfLine:",
                    "cmd:deleteWordForward:",
                    "cmd:selectAll:");

            // Unmodified Backspace from a virtual keyboard stays on EditText's own path.
            f.events.clear();
            if (f.field.onKeyDown(KeyEvent.KEYCODE_DEL, new KeyEvent(KeyEvent.ACTION_DOWN, KeyEvent.KEYCODE_DEL, 0, android.view.KeyCharacterMap.VIRTUAL_KEYBOARD))) {
                throw new AssertionError("virtual keyboard Backspace should not be intercepted as text command");
            }
            expect("virtual-del", f.events, "key:Backspace");

            // Active IME composition suppresses text commands.
            f.ic.setComposingText("ni", 1);
            f.events.clear();
            if (f.field.onKeyDown(KeyEvent.KEYCODE_DPAD_LEFT, new KeyEvent(KeyEvent.ACTION_DOWN, KeyEvent.KEYCODE_DPAD_LEFT, KeyEvent.META_ALT_ON))) {
                throw new AssertionError("composing field intercepted Alt+Left");
            }
            expect("composing-no-cmd", f.events);
            f.ic.commitText("ni", 1);

            // Disabled input suppresses text commands; plain input without flag does too.
            f.configure(false, 0, false, true, 0, 1 << 3);
            f.events.clear();
            if (f.field.onKeyDown(KeyEvent.KEYCODE_MOVE_HOME, new KeyEvent(KeyEvent.ACTION_DOWN, KeyEvent.KEYCODE_MOVE_HOME, KeyEvent.META_CTRL_ON))) {
                throw new AssertionError("disabled field intercepted Ctrl+Home");
            }
            f.configure(false, 0, false, false, 0, 0);
            if (f.field.onKeyDown(KeyEvent.KEYCODE_MOVE_HOME, new KeyEvent(KeyEvent.ACTION_DOWN, KeyEvent.KEYCODE_MOVE_HOME, KeyEvent.META_CTRL_ON))) {
                throw new AssertionError("plain field intercepted Ctrl+Home");
            }
            expect("disabled-and-plain-no-cmd", f.events);
        }
    }
}
