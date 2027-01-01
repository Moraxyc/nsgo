//go:build js && wasm

package harmonyos

import (
	"encoding/json"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// TestViewPropsAndAccessibilityLabelOps verifies the vp and al argument layouts
// read by Index.ets: vp carries [id, testID, pointer, label, desc, disabled, level, group]
// and al carries [id, label].
func TestViewPropsAndAccessibilityLabelOps(t *testing.T) {
	m := &mounter{views: map[driver.NodeID]*view{}}
	b := &driver.MountBatch{}
	m.item(b, &driver.MountItem{
		Kind: driver.ItemViewProps,
		ID:   3,
		ViewProps: &driver.ViewProps{
			TestID:   "email-label",
			Label:    "Email",
			Hint:     "Required",
			LabelFor: 4,
			Disabled: true,
			Invalid:  true,
		},
	})
	m.item(b, &driver.MountItem{
		Kind:  driver.ItemAccessibilityLabel,
		ID:    3,
		Value: "Work email",
	})
	var got [][]any
	if err := json.Unmarshal(m.o.bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("ops = %v, want 2", got)
	}
	vp := got[0]
	if len(vp) != 14 || vp[0] != "vp" || vp[1] != float64(3) || vp[2] != "email-label" ||
		vp[4] != "Email" || vp[5] != "Required, invalid data" || vp[6] != true ||
		vp[7] != "yes" || vp[8] != true || vp[9] != false || vp[10] != float64(0) ||
		vp[11] != false || vp[12] != "" || vp[13] != "" {
		t.Fatalf("vp op = %v", vp)
	}
	al := got[1]
	if len(al) != 3 || al[0] != "al" || al[1] != float64(3) || al[2] != "Work email" {
		t.Fatalf("al op = %v", al)
	}
}

func TestScrollConfigSendsBehavior(t *testing.T) {
	m := &mounter{views: map[driver.NodeID]*view{}, scene: newTouchScene(nil)}
	b := &driver.MountBatch{}
	m.item(b, &driver.MountItem{Kind: driver.ItemScrollConfig, ID: 1, Payload: &driver.ScrollConfig{Behavior: driver.ScrollBehavior{NoScroll: true, Paging: true}}})
	var ops [][]any
	if err := json.Unmarshal(m.o.bytes(), &ops); err != nil {
		t.Fatal(err)
	}
	if len(ops) != 1 || len(ops[0]) != 13 || ops[0][11] != true || ops[0][12] != true {
		t.Errorf("a scroll view that pages and does not scroll wrote %v", ops)
	}
}

func TestModalHidesCoveredViewsFromScreenReader(t *testing.T) {
	type vpState struct {
		label string
		level string
		group bool
	}
	state := map[driver.NodeID]vpState{}
	var batchOps [][]any
	s := &surface{submitFn: func(ops []byte) {
		var got [][]any
		if err := json.Unmarshal(ops, &got); err != nil {
			t.Fatal(err)
		}
		batchOps = append(batchOps, got...)
		for _, op := range got {
			if len(op) < 2 {
				continue
			}
			id := driver.NodeID(op[1].(float64))
			switch op[0] {
			case "vp":
				state[id] = vpState{
					label: op[4].(string),
					level: op[7].(string),
					group: op[8].(bool),
				}
			case "al":
				cur := state[id]
				cur.label = op[2].(string)
				state[id] = cur
			}
		}
	}}
	m := newMounter(s)
	s.m = m

	// Mount root(1) with background plain(2), grouped card(3), explicit hidden(4),
	// holder(5) -> beside(6).
	m.mount(&driver.MountBatch{Root: 1, Items: []driver.MountItem{
		{Kind: driver.ItemCreate, ID: 1, View: driver.KindView},
		{Kind: driver.ItemCreate, ID: 2, View: driver.KindView},
		{Kind: driver.ItemCreate, ID: 3, View: driver.KindView},
		{Kind: driver.ItemCreate, ID: 4, View: driver.KindView},
		{Kind: driver.ItemCreate, ID: 5, View: driver.KindView},
		{Kind: driver.ItemCreate, ID: 6, View: driver.KindView},
		{Kind: driver.ItemInsert, ID: 2, Parent: 1},
		{Kind: driver.ItemInsert, ID: 3, Parent: 1},
		{Kind: driver.ItemInsert, ID: 4, Parent: 1},
		{Kind: driver.ItemInsert, ID: 5, Parent: 1},
		{Kind: driver.ItemInsert, ID: 6, Parent: 5},
		{Kind: driver.ItemViewProps, ID: 3, ViewProps: &driver.ViewProps{Accessible: driver.AccessibleYes, Label: "Card"}},
		{Kind: driver.ItemAccessibilityLabel, ID: 3, Value: "Card updated"},
		{Kind: driver.ItemViewProps, ID: 4, ViewProps: &driver.ViewProps{ElementsHidden: true}},
		{Kind: driver.ItemViewProps, ID: 6, ViewProps: &driver.ViewProps{Accessible: driver.AccessibleNo}},
	}})

	// Open modal(7) with content(8) inside holder(5), and a sheet(9) above holder(5).
	batchOps = nil
	m.mount(&driver.MountBatch{Items: []driver.MountItem{
		{Kind: driver.ItemCreate, ID: 7, View: driver.KindModal},
		{Kind: driver.ItemCreate, ID: 8, View: driver.KindView},
		{Kind: driver.ItemCreate, ID: 9, View: driver.KindView},
		{Kind: driver.ItemInsert, ID: 7, Parent: 5},
		{Kind: driver.ItemInsert, ID: 8, Parent: 7},
		{Kind: driver.ItemInsert, ID: 9, Parent: 1},
		{Kind: driver.ItemViewProps, ID: 8, ViewProps: &driver.ViewProps{Label: "Dialog body"}},
		{Kind: driver.ItemViewProps, ID: 9, ViewProps: &driver.ViewProps{Label: "Sheet above"}},
	}})

	for _, id := range []driver.NodeID{2, 3, 4, 6} {
		if got := state[id]; got.level != "no-hide-descendants" || got.group {
			t.Fatalf("covered node %d = %+v, want no-hide-descendants / group=false", id, got)
		}
	}
	if state[3].label != "Card updated" {
		t.Fatalf("covered node 3 label = %q, want %q", state[3].label, "Card updated")
	}
	for _, id := range []driver.NodeID{8, 9} {
		if got := state[id]; got.level != "auto" {
			t.Fatalf("reachable node %d = %+v, want auto", id, got)
		}
	}
	if _, hiddenAncestor := state[5]; hiddenAncestor {
		t.Fatalf("modal ancestor 5 should not be hidden: %+v", state[5])
	}

	// Updating ViewProps on covered node 3 while modal is open keeps it hidden.
	m.mount(&driver.MountBatch{Items: []driver.MountItem{
		{Kind: driver.ItemViewProps, ID: 3, ViewProps: &driver.ViewProps{Accessible: driver.AccessibleYes, Label: "Card fresh"}},
	}})
	if got := state[3]; got.level != "no-hide-descendants" || got.group || got.label != "Card fresh" {
		t.Fatalf("updated covered node 3 = %+v", got)
	}

	// Close modal(7): background views restore, explicit ElementsHidden(4) stays hidden.
	batchOps = nil
	m.mount(&driver.MountBatch{Items: []driver.MountItem{
		{Kind: driver.ItemDelete, ID: 8},
		{Kind: driver.ItemDelete, ID: 7},
	}})

	if got := state[2]; got.level != "auto" || got.group {
		t.Fatalf("restored node 2 = %+v, want auto", got)
	}
	if got := state[3]; got.level != "yes" || !got.group || got.label != "Card fresh" {
		t.Fatalf("restored node 3 = %+v, want yes/group=true/Card fresh", got)
	}
	if got := state[6]; got.level != "no" || got.group {
		t.Fatalf("restored node 6 = %+v, want no", got)
	}
	if got := state[4]; got.level != "no-hide-descendants" {
		t.Fatalf("explicit ElementsHidden node 4 = %+v, want no-hide-descendants", got)
	}
	for _, op := range batchOps {
		if op[0] == "vp" && driver.NodeID(op[1].(float64)) == 4 {
			t.Fatalf("explicit ElementsHidden node 4 emitted redundant vp op on modal close: %v", op)
		}
	}
}
