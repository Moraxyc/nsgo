package android

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/testhost"
)

// TestInputFieldCompositionEndsBeforeBlur compiles and runs the real Android
// InputField.java on the host JVM to verify composition teardown on blur,
// disable or read-only (#1563), in-place focused setValue, and native
// Editable.replace selection replacement (InputField.insertText, #4599).
func TestInputFieldCompositionEndsBeforeBlur(t *testing.T) {
	runJavaAlgorithm(t, "inputfield", "InputFieldCheck", nil, "Protocol", "HardwareKeys", "InputField", "ComposingSpans", "SelectionColors", "NumberKeys", "NumericChars", "FileDrop")
}

// TestInputFieldEdits runs InputEditsCheck: the edits InputField takes, the
// keys and pastes it reports, and props that go back to the theme's.
func TestInputFieldEdits(t *testing.T) {
	runJavaAlgorithm(t, "inputfield", "InputEditsCheck", nil, "Protocol", "HardwareKeys", "InputField", "ComposingSpans", "SelectionColors", "NumberKeys", "NumericChars", "FileDrop")
}

// TestCaretAfterMatchesDriver runs InputField.caretAfter over every caret in
// texts an app may replace by each other, and wants driver.CaretAfter's answers.
func TestCaretAfterMatchesDriver(t *testing.T) {
	texts := []string{"", "1", "1234", "12x34", "1,234", "1294 5678", "1293 4567 8", "aaa", "aa", "AxBCD", "AXBCD", "😀", "x😀", "😀x😀", "你好", "你好😀吗"}
	var in bytes.Buffer
	var want []string
	var count uint32
	utf := func(s string) {
		units := utf16.Encode([]rune(s))
		var b []byte
		for _, u := range units { // DataInput's modified UTF-8 encodes each half of a pair by itself
			switch {
			case u < 0x80:
				b = append(b, byte(u))
			case u < 0x800:
				b = append(b, 0xC0|byte(u>>6), 0x80|byte(u&0x3F))
			default:
				b = append(b, 0xE0|byte(u>>12), 0x80|byte(u>>6&0x3F), 0x80|byte(u&0x3F))
			}
		}
		in.Write(binary.BigEndian.AppendUint16(nil, uint16(len(b))))
		in.Write(b)
	}
	for _, old := range texts {
		for _, text := range texts {
			for at := 0; at <= len(old); at++ {
				if at < len(old) && !utf8.RuneStart(old[at]) {
					continue
				}
				caret := driver.UTF16Units(old, at)
				utf(old)
				in.Write(binary.BigEndian.AppendUint32(nil, uint32(caret)))
				utf(text)
				want = append(want, fmt.Sprintf("%q at %d by %q: %d", old, caret, text, driver.CaretAfter(old, caret, text)))
				count++
			}
		}
	}
	input := append(binary.BigEndian.AppendUint32(nil, count), in.Bytes()...)
	got := strings.Fields(string(runJavaAlgorithm(t, "inputfield", "CaretCheck", input, "Protocol", "HardwareKeys", "InputField", "ComposingSpans", "SelectionColors", "NumberKeys", "NumericChars", "FileDrop")))
	if len(got) != len(want) {
		t.Fatalf("Java answered %d of %d cases", len(got), len(want))
	}
	for i, w := range want {
		if !strings.HasSuffix(w, ": "+got[i]) {
			t.Errorf("replacing %s, but Java puts the caret at %s", w, got[i])
		}
	}
}

// TestInsertTextProtocolMatchesDriver verifies that Protocol.java's
// ITEM_INSERT_TEXT constant matches driver.ItemInsertText and that
// NsgoView.java dispatches it to InputField.insertText.
func TestInsertTextProtocolMatchesDriver(t *testing.T) {
	testhost.RequireSource(t)

	protoBytes, err := os.ReadFile(filepath.Join("java", "dev", "oneo", "nsgo", "Protocol.java"))
	if err != nil {
		t.Fatal(err)
	}
	re := regexp.MustCompile(`static final int ITEM_INSERT_TEXT = (\d+);`)
	m := re.FindSubmatch(protoBytes)
	if m == nil {
		t.Fatal("Protocol.java missing ITEM_INSERT_TEXT")
	}
	got, err := strconv.Atoi(string(m[1]))
	if err != nil || got != int(driver.ItemInsertText) {
		t.Fatalf("Protocol.java ITEM_INSERT_TEXT = %q, want %d", string(m[1]), int(driver.ItemInsertText))
	}

	viewBytes, err := os.ReadFile(filepath.Join("java", "dev", "oneo", "nsgo", "NsgoView.java"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(viewBytes), "case Protocol.ITEM_INSERT_TEXT:") {
		t.Fatal("NsgoView.java does not handle Protocol.ITEM_INSERT_TEXT")
	}
}

// TestEditCommandProtocolMatchesDriver verifies that Protocol.java's
// ITEM_EDIT_COMMAND and EDIT_* constants match the driver's and that
// NsgoView.java dispatches it to InputField.editCommand.
func TestEditCommandProtocolMatchesDriver(t *testing.T) {
	testhost.RequireSource(t)
	protoBytes, err := os.ReadFile(filepath.Join("java", "dev", "oneo", "nsgo", "Protocol.java"))
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]int{
		"ITEM_CLEAR_TEXT_SELECTION": int(driver.ItemClearTextSelection),
		"ITEM_EDIT_COMMAND":         int(driver.ItemEditCommand), "ITEM_COMMIT_COMPOSITION": int(driver.ItemCommitComposition),
		"EDIT_CUT": int(driver.EditCut), "EDIT_COPY": int(driver.EditCopy), "EDIT_PASTE": int(driver.EditPaste),
		"EDIT_SELECT_ALL": int(driver.EditSelectAll), "EDIT_UNDO": int(driver.EditUndo), "EDIT_REDO": int(driver.EditRedo),
	} {
		m := regexp.MustCompile(`static final int ` + name + ` = (\d+);`).FindSubmatch(protoBytes)
		if m == nil {
			t.Errorf("Protocol.java missing %s", name)
			continue
		}
		if got, _ := strconv.Atoi(string(m[1])); got != want {
			t.Errorf("Protocol.java %s = %d, want %d", name, got, want)
		}
	}
	viewBytes, err := os.ReadFile(filepath.Join("java", "dev", "oneo", "nsgo", "NsgoView.java"))
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range []string{"ITEM_CLEAR_TEXT_SELECTION", "ITEM_EDIT_COMMAND", "ITEM_COMMIT_COMPOSITION"} {
		if !strings.Contains(string(viewBytes), "case Protocol."+item+":") {
			t.Fatalf("NsgoView.java does not handle Protocol.%s", item)
		}
	}
}

func TestClearTextSelectionHandshakeBackwardsCompatibility(t *testing.T) {
	// Older prebuilt classes.dex does not advertise featClearTextSelection.
	oldFeatures := supportedProtocolFeatures &^ featClearTextSelection
	repOld, err := negotiateHandshake(protocolVersion, protocolMinVersion, supportedProtocolFeatures, handshakeRequest{
		ProtocolVersion:     2,
		MinSupportedVersion: 1,
		EngineID:            "legacy-dex",
		Features:            oldFeatures,
	})
	if err != nil {
		t.Fatalf("negotiateHandshake with older classes.dex failed: %v", err)
	}
	if repOld.NegotiatedFeatures&featClearTextSelection != 0 {
		t.Fatal("featClearTextSelection negotiated despite peer not advertising it")
	}

	// Rebuilt runtime advertising featClearTextSelection negotiates it on v2.
	repNew, err := negotiateHandshake(protocolVersion, protocolMinVersion, supportedProtocolFeatures, handshakeRequest{
		ProtocolVersion:     2,
		MinSupportedVersion: 1,
		EngineID:            "current-dex",
		Features:            supportedProtocolFeatures,
	})
	if err != nil {
		t.Fatalf("negotiateHandshake with current runtime failed: %v", err)
	}
	if repNew.NegotiatedFeatures&featClearTextSelection == 0 {
		t.Fatal("featClearTextSelection not negotiated when both peers advertise it")
	}
}

// TestReadComposition reads what ComposingSpans.describe writes in the event's data: ARGB colors become the engine's, and a detail cut short keeps what came whole.
func TestReadComposition(t *testing.T) {
	caret := driver.TextRange{Start: 2, End: 2}
	red, blue := int32(-65536), int32(-0x7fffff01) // 0xffff0000 and 0x800000ff
	for detail, want := range map[string]driver.Event{
		"":      {},
		"2 2":   {CompositionSelection: caret, HasCompositionSelection: true},
		"-1 -1": {},
		"0 0":   {HasCompositionSelection: true},
		"2 x":   {},
		fmt.Sprintf("2 2 0 3 1 %d 0 %d 3 5 0 0 0 0", red, blue): {CompositionSelection: caret, HasCompositionSelection: true, Clauses: []driver.CompositionClause{
			{Range: driver.TextRange{Start: 0, End: 3}, Color: 0xff0000ff, LineColor: 0x0000ff80},
			{Range: driver.TextRange{Start: 3, End: 5}, Underline: driver.CompositionUnderlineNone},
		}},
		"2 2 0 3 1 0 0 0 3": {CompositionSelection: caret, HasCompositionSelection: true, Clauses: []driver.CompositionClause{{Range: driver.TextRange{Start: 0, End: 3}}}},
	} {
		var got driver.Event
		readComposition(&got, detail)
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%q: %+v, want %+v", detail, got, want)
		}
	}
}
