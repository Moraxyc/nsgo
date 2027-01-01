package dev.oneo.nsgo;

/** Maps NSGo's accessibility roles and states to Android's AccessibilityNodeInfo class names, localized role descriptions, checkable states and state descriptions. Pure Java so JVM tests can verify every role and state against Go's protocol and locale catalog without an Android runtime. */
final class Accessibility {
    static final class Description {
        final String className;
        final String roleDescription;
        final boolean heading;
        final boolean checkable;
        final boolean checked;
        final String stateDescription;

        Description(String className, String roleDescription, boolean heading,
                boolean checkable, boolean checked, String stateDescription) {
            this.className = className;
            this.roleDescription = roleDescription;
            this.heading = heading;
            this.checkable = checkable;
            this.checked = checked;
            this.stateDescription = stateDescription;
        }
    }

    private Accessibility() {}

    /** Whether a view of role is a row or holds rows, one of which may have the context menu asked for on it (driver.Role's IsRow and HoldsRows). */
    static boolean hasRows(int role) {
        switch (role) {
            case Protocol.ROLE_OPTION: case Protocol.ROLE_TREE_ITEM: case Protocol.ROLE_ROW: case Protocol.ROLE_CELL:
            case Protocol.ROLE_LISTBOX: case Protocol.ROLE_TREE: case Protocol.ROLE_GRID: case Protocol.ROLE_TREE_GRID: case Protocol.ROLE_TABLE:
                return true;
            default:
                return false;
        }
    }

    /**
     * A custom editor's document as its field reports it (core.Input.AccessibilityDocument):
     * its text, its selection in UTF-16 units of it, and runs placing parts of it on the
     * views that show them, five ints each: the run's start and end in the text, its view's
     * node, and the range of that view's text, as driver.AccessibilityRun.
     */
    static final class Document {
        final String text;
        final int start, end;
        final int[] runs;

        Document(String text, int start, int end, int[] runs) {
            this.text = text;
            this.start = start;
            this.end = end;
            this.runs = runs;
        }

        /** Reads what writeDocument in protocol.go writes: null for none. */
        static Document read(java.io.DataInputStream in) throws java.io.IOException {
            if (in.readUnsignedByte() == 0) return null;
            String text = Protocol.readString(in);
            int start = in.readInt(), end = in.readInt();
            int[] runs = new int[in.readInt() * 5];
            for (int i = 0; i < runs.length; i++) runs[i] = in.readInt();
            return new Document(text, start, end, runs);
        }

        static boolean same(Document a, Document b) {
            if (a == null || b == null) return a == b;
            return a.text.equals(b.text) && a.start == b.start && a.end == b.end && java.util.Arrays.equals(a.runs, b.runs);
        }

        /** The view's offset of the document's offset in run i: one for one when both are as long, else its start or end. */
        private int at(int i, int offset) {
            int start = runs[i], end = runs[i + 1], from = runs[i + 3], to = runs[i + 4];
            if (end - start == to - from) return from + offset - start;
            return offset > start ? to : from;
        }

        /**
         * Where the document's range from start to end shows, in order, as
         * driver.AccessibilityDocument.Pieces: three ints each, a view's node
         * and the range of its text. An empty range gives the caret's one
         * piece, in the run after it when it stands between two.
         */
        int[] pieces(int start, int end) {
            if (start > end) {
                int t = start;
                start = end;
                end = t;
            }
            if (start == end) {
                int found = -1;
                for (int i = 0; i + 4 < runs.length; i += 5) {
                    if (runs[i] <= start && start < runs[i + 1]) {
                        found = i;
                        break;
                    }
                    if (runs[i] <= start && start == runs[i + 1]) found = i;
                }
                if (found < 0) return new int[0];
                int o = at(found, start);
                return new int[] {runs[found + 2], o, o};
            }
            int[] out = new int[0];
            int n = 0;
            for (int i = 0; i + 4 < runs.length; i += 5) {
                if (runs[i] >= end || runs[i + 1] <= start) continue;
                int from = runs[i + 3], to = runs[i + 4];
                if (runs[i + 1] - runs[i] == to - from) {
                    from = at(i, Math.max(start, runs[i]));
                    to = at(i, Math.min(end, runs[i + 1]));
                }
                if (n > 0 && out[n - 3] == runs[i + 2] && out[n - 1] == from) {
                    out[n - 1] = to;
                    continue;
                }
                if (n + 3 > out.length) out = java.util.Arrays.copyOf(out, Math.max(6, out.length * 2));
                out[n] = runs[i + 2];
                out[n + 1] = from;
                out[n + 2] = to;
                n += 3;
            }
            return java.util.Arrays.copyOf(out, n);
        }
    }

    /**
     * Maps each child node ID to its 0..N-1 rank in treeOrder when treeOrder is a
     * non-empty permutation of childIds (matching driver.InTreeOrder), or returns
     * null when treeOrder is empty or no longer names exactly childIds.
     */
    static java.util.HashMap<Integer, Integer> treeOrderRanks(int[] childIds, int[] treeOrder) {
        if (childIds == null || treeOrder == null || treeOrder.length == 0 || treeOrder.length != childIds.length) {
            return null;
        }
        java.util.HashMap<Integer, Integer> ranks = new java.util.HashMap<>(treeOrder.length * 2);
        for (int i = 0; i < treeOrder.length; i++) {
            if (ranks.put(treeOrder[i], i) != null) return null;
        }
        boolean[] matched = new boolean[treeOrder.length];
        for (int id : childIds) {
            Integer r = ranks.get(id);
            if (r == null || matched[r]) return null;
            matched[r] = true;
        }
        return ranks;
    }

    /** Returns the word Go sent for Protocol.SPOKEN_* index i, or null if unavailable. */
    static String spokenWord(String[] spoken, int index) {
        if (spoken == null || index < 0 || index >= spoken.length) return null;
        String word = spoken[index];
        return word == null || word.isEmpty() ? null : word;
    }

    /** Appends part, unless null or empty, to TalkBack's state description with the localized separator. */
    static void appendState(StringBuilder state, String part, String[] spoken) {
        if (part == null || part.isEmpty()) return;
        if (state.length() > 0) {
            String separator = spokenWord(spoken, Protocol.SPOKEN_SEPARATOR);
            state.append(separator != null ? separator : ", ");
        }
        state.append(part);
    }

    /** Returns the localized level phrase for Protocol.SPOKEN_* index i with level substituted, or null if unavailable. */
    static String spokenLevel(String[] spoken, int index, int level) {
        String pattern = spokenWord(spoken, index);
        return pattern != null ? pattern.replace("{level}", Integer.toString(level)) : null;
    }

    /** Returns the localized spoken state word for View.AccessibilityCurrent, or null when unset. */
    static String spokenCurrent(String[] spoken, int current) {
        switch (current) {
            case Protocol.CURRENT_TRUE: return spokenWord(spoken, Protocol.SPOKEN_CURRENT);
            case Protocol.CURRENT_PAGE: return spokenWord(spoken, Protocol.SPOKEN_CURRENT_PAGE);
            case Protocol.CURRENT_STEP: return spokenWord(spoken, Protocol.SPOKEN_CURRENT_STEP);
            case Protocol.CURRENT_LOCATION: return spokenWord(spoken, Protocol.SPOKEN_CURRENT_LOCATION);
            case Protocol.CURRENT_DATE: return spokenWord(spoken, Protocol.SPOKEN_CURRENT_DATE);
            case Protocol.CURRENT_TIME: return spokenWord(spoken, Protocol.SPOKEN_CURRENT_TIME);
            default: return null;
        }
    }

    /** Computes the Android accessibility class, role description, check state and state description for a node; fieldText is the text of the node's input, or null, which valueText is not repeated as, and level is View.AccessibilityLevel (0 for none). */
    static Description describe(int role, boolean isField, String fieldText, boolean checked, boolean mixed,
            boolean pressed, boolean busy, boolean expandable, boolean expanded, int level,
            String valueText, String[] spoken) {
        return describe(role, isField, fieldText, checked, mixed, pressed, busy, expandable, expanded, level,
                Protocol.CURRENT_NONE, valueText, spoken);
    }

    /** Computes the Android accessibility class, role description, check state and state description for a node, including View.AccessibilityCurrent (Protocol.CURRENT_*). */
    static Description describe(int role, boolean isField, String fieldText, boolean checked, boolean mixed,
            boolean pressed, boolean busy, boolean expandable, boolean expanded, int level, int current,
            String valueText, String[] spoken) {
        String className = null;
        int spokenRole = -1;
        boolean heading = false;
        boolean checkable = false;
        switch (role) {
            case Protocol.ROLE_BUTTON: className = "android.widget.Button"; break;
            case Protocol.ROLE_LINK: spokenRole = Protocol.SPOKEN_LINK; break;
            case Protocol.ROLE_HEADER: heading = true; break;
            case Protocol.ROLE_IMAGE: className = "android.widget.ImageView"; break;
            case Protocol.ROLE_CHECKBOX: className = "android.widget.CheckBox"; checkable = true; break;
            case Protocol.ROLE_SWITCH: className = "android.widget.Switch"; checkable = true; break;
            case Protocol.ROLE_RADIO: className = "android.widget.RadioButton"; checkable = true; break;
            case Protocol.ROLE_TAB: spokenRole = Protocol.SPOKEN_TAB; break;
            case Protocol.ROLE_TEXT: className = "android.widget.TextView"; break;
            case Protocol.ROLE_TEXT_FIELD: className = "android.widget.EditText"; break;
            // An edit text still, which TalkBack edits as one, named a search box.
            case Protocol.ROLE_SEARCH_FIELD: className = "android.widget.EditText"; spokenRole = Protocol.SPOKEN_SEARCH_BOX; break;
            // An edit text when mounted on an input, which TalkBack edits as one, named a spin button.
            case Protocol.ROLE_SPIN_BUTTON:
                if (isField) className = "android.widget.EditText";
                spokenRole = Protocol.SPOKEN_SPIN_BUTTON;
                break;
            case Protocol.ROLE_STATUS: spokenRole = Protocol.SPOKEN_STATUS; break;
            case Protocol.ROLE_RADIO_GROUP: className = "android.widget.RadioGroup"; break;
            case Protocol.ROLE_TAB_LIST: className = "android.widget.TabWidget"; break;
            case Protocol.ROLE_MENU: spokenRole = Protocol.SPOKEN_MENU; break;
            case Protocol.ROLE_MENU_ITEM: spokenRole = Protocol.SPOKEN_MENU_ITEM; break;
            case Protocol.ROLE_MENU_ITEM_CHECKBOX:
                className = "android.widget.CheckBox";
                spokenRole = Protocol.SPOKEN_MENU_ITEM;
                checkable = true;
                break;
            case Protocol.ROLE_MENU_ITEM_RADIO:
                className = "android.widget.RadioButton";
                spokenRole = Protocol.SPOKEN_MENU_ITEM;
                checkable = true;
                break;
            case Protocol.ROLE_DIALOG: spokenRole = Protocol.SPOKEN_DIALOG; break;
            case Protocol.ROLE_ALERT: spokenRole = Protocol.SPOKEN_ALERT; break;
            case Protocol.ROLE_ADJUSTABLE: className = "android.widget.SeekBar"; break;
            case Protocol.ROLE_PROGRESS_BAR: className = "android.widget.ProgressBar"; break;
            case Protocol.ROLE_TABLE: spokenRole = Protocol.SPOKEN_TABLE; break;
            case Protocol.ROLE_GRID: spokenRole = Protocol.SPOKEN_GRID; break;
            case Protocol.ROLE_TREE_GRID: spokenRole = Protocol.SPOKEN_TREE_GRID; break;
            case Protocol.ROLE_ROW: spokenRole = Protocol.SPOKEN_ROW; break;
            case Protocol.ROLE_COLUMN_HEADER: spokenRole = Protocol.SPOKEN_COLUMN_HEADER; heading = true; break;
            case Protocol.ROLE_ROW_HEADER: spokenRole = Protocol.SPOKEN_ROW_HEADER; heading = true; break;
            case Protocol.ROLE_CELL: spokenRole = Protocol.SPOKEN_CELL; break;
            case Protocol.ROLE_LISTBOX: spokenRole = Protocol.SPOKEN_LIST_BOX; break;
            case Protocol.ROLE_OPTION: spokenRole = Protocol.SPOKEN_OPTION; break;
            // Editable comboboxes stay EditText so TalkBack edits them as text fields.
            case Protocol.ROLE_COMBOBOX:
                if (isField) className = "android.widget.EditText";
                spokenRole = Protocol.SPOKEN_COMBO_BOX;
                break;
            case Protocol.ROLE_GROUP: spokenRole = Protocol.SPOKEN_GROUP; break;
            case Protocol.ROLE_REGION: spokenRole = Protocol.SPOKEN_REGION; break;
            case Protocol.ROLE_NAVIGATION: spokenRole = Protocol.SPOKEN_NAVIGATION; break;
            case Protocol.ROLE_TREE: spokenRole = Protocol.SPOKEN_TREE; break;
            case Protocol.ROLE_TREE_ITEM: spokenRole = Protocol.SPOKEN_TREE_ITEM; break;
            case Protocol.ROLE_TOOLBAR: spokenRole = Protocol.SPOKEN_TOOLBAR; break;
            default: break;
        }
        String roleDescription = role == Protocol.ROLE_HEADER && level > 0
                ? spokenLevel(spoken, Protocol.SPOKEN_HEADING_LEVEL, level) : spokenWord(spoken, spokenRole);
        StringBuilder state = new StringBuilder();
        boolean isChecked = checkable && checked && !mixed;
        if (checkable && mixed) {
            // The checked state has no mixed value before API 36, so describe it.
            appendState(state, spokenWord(spoken, Protocol.SPOKEN_PARTIALLY_CHECKED), spoken);
        }
        if (pressed) {
            appendState(state, spokenWord(spoken, Protocol.SPOKEN_PRESSED), spoken);
        }
        if (level > 0 && role != Protocol.ROLE_HEADER) {
            appendState(state, spokenLevel(spoken, Protocol.SPOKEN_LEVEL, level), spoken);
        }
        if (expandable) {
            appendState(state, spokenWord(spoken, expanded ? Protocol.SPOKEN_EXPANDED : Protocol.SPOKEN_COLLAPSED), spoken);
        }
        if (busy) {
            appendState(state, spokenWord(spoken, Protocol.SPOKEN_BUSY), spoken);
        }
        appendState(state, spokenCurrent(spoken, current), spoken);
        if (valueText != null && !valueText.isEmpty() && !valueText.equals(fieldText)) {
            appendState(state, valueText, spoken);
        }
        String stateDescription = state.length() > 0 ? state.toString() : null;
        return new Description(className, roleDescription, heading, checkable, isChecked, stateDescription);
    }
}
