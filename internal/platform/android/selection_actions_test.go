package android

import (
	"bytes"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// A runtime that reads a selection area's own actions gets those a menu shows at the end of the view props, the defaults' included, and one built before gets the props it knows.
func TestSelectionActionsAreWrittenOnceNegotiated(t *testing.T) {
	actions := []driver.SelectionAction{{Name: "quote", Label: "Quote"}, {Name: "nameless"}, {Label: "Unnamed"}, {Name: "share", Label: "Share"}}
	encode := func(p driver.ViewProps, capable bool) []byte {
		w := writer{selectionActions: capable}
		writeViewPropsWithCurrent(&w, &p, true, true, true, true, true, true)
		return w.buf
	}
	area := driver.ViewProps{SelectionArea: true, SelectionActions: &actions}
	plain := area
	plain.SelectionActions = nil
	old, capable := encode(area, false), encode(area, true)
	if !bytes.Equal(old, encode(plain, false)) {
		t.Error("an older runtime is sent the actions")
	}
	if !bytes.HasPrefix(capable, old) {
		t.Fatal("the actions change the props before them")
	}
	var want writer
	want.u32(2)
	for _, s := range []string{"quote", "Quote", "share", "Share"} {
		want.str(s)
	}
	if got := capable[len(old):]; !bytes.Equal(got, want.buf) {
		t.Errorf("wrote %q, want %q", got, want.buf)
	}
	outside := area
	outside.SelectionArea = false
	if got := encode(outside, true)[len(encode(outside, false)):]; !bytes.Equal(got, []byte{0, 0, 0, 0}) {
		t.Errorf("a view that is no selection area is sent %q", got)
	}
}
