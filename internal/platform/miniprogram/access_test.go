package miniprogram

import (
	"encoding/json"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestAccessibilityOpsExposeLabelsStatesAndUpdates(t *testing.T) {
	h := &fakeHost{}
	m := newMounter(h)
	ids := []driver.NodeID{2}
	m.mount(&driver.MountBatch{Root: 1, Items: []driver.MountItem{
		{Kind: driver.ItemCreate, ID: 1, View: driver.KindView},
		{Kind: driver.ItemCreate, ID: 2, View: driver.KindText},
		{Kind: driver.ItemCreate, ID: 3, View: driver.KindInput},
		{Kind: driver.ItemInsert, ID: 2, Parent: 1},
		{Kind: driver.ItemInsert, ID: 3, Parent: 1},
		// Visible label with LabelPress, resolved name and projected disabled/invalid.
		{Kind: driver.ItemViewProps, ID: 2, ViewProps: &driver.ViewProps{
			Role:       driver.RoleText,
			Label:      "Email",
			LabelFor:   3,
			LabelPress: true,
			Disabled:   true,
			Invalid:    true,
		}},
		{Kind: driver.ItemEvents, ID: 2, Events: 1 << driver.EventPress},
		// Control with resolved LabelledBy name, hint, disabled and invalid.
		{Kind: driver.ItemViewProps, ID: 3, ViewProps: &driver.ViewProps{
			Role:        driver.RoleTextField,
			Label:       "Email",
			LabelledBy:  &ids,
			Description: "Work email",
			Hint:        "Required",
			Disabled:    true,
			Invalid:     true,
		}},
	}})

	axOps := h.ops("ax")
	if len(axOps) != 2 {
		t.Fatalf("ax ops = %v, want 2", axOps)
	}
	var labelOp []any
	if err := json.Unmarshal([]byte(axOps[0]), &labelOp); err != nil {
		t.Fatal(err)
	}
	labelProps := labelOp[1].(map[string]any)
	if labelProps["l"] != "Email" || labelProps["d"] != true || labelProps["inv"] != true {
		t.Fatalf("label ax = %v", labelProps)
	}
	if _, hasRole := labelProps["r"]; hasRole {
		t.Fatalf("visible label must not infer button role: %v", labelProps)
	}

	var fieldOp []any
	if err := json.Unmarshal([]byte(axOps[1]), &fieldOp); err != nil {
		t.Fatal(err)
	}
	fieldProps := fieldOp[1].(map[string]any)
	if fieldProps["l"] != "Email" || fieldProps["h"] != "Work email. Required" || fieldProps["d"] != true || fieldProps["inv"] != true {
		t.Fatalf("field ax = %v", fieldProps)
	}

	// Reactive label update via ItemAccessibilityLabel emits an updated ax op.
	m.mount(&driver.MountBatch{Items: []driver.MountItem{
		{Kind: driver.ItemAccessibilityLabel, ID: 3, Value: "Personal email"},
	}})
	axOps = h.ops("ax")
	if len(axOps) != 3 {
		t.Fatalf("after ItemAccessibilityLabel, ax ops = %v, want 3", axOps)
	}
	var updated []any
	if err := json.Unmarshal([]byte(axOps[2]), &updated); err != nil {
		t.Fatal(err)
	}
	if updated[1].(map[string]any)["l"] != "Personal email" {
		t.Fatalf("updated ax = %v", updated)
	}

	// Clearing all accessibility props sends null so attributes are removed.
	m.mount(&driver.MountBatch{Items: []driver.MountItem{
		{Kind: driver.ItemViewProps, ID: 2, ViewProps: &driver.ViewProps{}},
	}})
	axOps = h.ops("ax")
	if len(axOps) != 4 || axOps[3] != "[2,null]" {
		t.Fatalf("cleared ax ops = %v, want [2,null]", axOps)
	}
}

func TestAccessibilityHiddenAndNonAccessibleNodes(t *testing.T) {
	h := &fakeHost{}
	m := newMounter(h)
	m.mount(&driver.MountBatch{Root: 1, Items: []driver.MountItem{
		{Kind: driver.ItemCreate, ID: 1, View: driver.KindView},
		{Kind: driver.ItemCreate, ID: 2, View: driver.KindView},
		{Kind: driver.ItemCreate, ID: 3, View: driver.KindView},
		{Kind: driver.ItemCreate, ID: 4, View: driver.KindView},
		{Kind: driver.ItemViewProps, ID: 1, ViewProps: &driver.ViewProps{}},
		{Kind: driver.ItemViewProps, ID: 2, ViewProps: &driver.ViewProps{
			Accessible:     driver.AccessibleNo,
			ElementsHidden: true,
		}},
		{Kind: driver.ItemViewProps, ID: 3, ViewProps: &driver.ViewProps{
			Accessible: driver.AccessibleNo,
		}},
		{Kind: driver.ItemViewProps, ID: 4, ViewProps: &driver.ViewProps{
			Accessible: driver.AccessibleYes,
			Label:      "Grouped card",
		}},
	}})

	// Node 1 has no accessibility props so emits no ax op.
	axOps := h.ops("ax")
	if len(axOps) != 3 {
		t.Fatalf("ax ops = %v, want 3 (nodes 2, 3, 4)", axOps)
	}
	var op2, op3, op4 []any
	_ = json.Unmarshal([]byte(axOps[0]), &op2)
	_ = json.Unmarshal([]byte(axOps[1]), &op3)
	_ = json.Unmarshal([]byte(axOps[2]), &op4)

	p2 := op2[1].(map[string]any)
	if p2["hd"] != true || p2["r"] != "presentation" {
		t.Fatalf("hidden node ax = %v", p2)
	}
	p3 := op3[1].(map[string]any)
	if p3["r"] != "presentation" || p3["hd"] != nil {
		t.Fatalf("non-accessible node ax = %v", p3)
	}
	p4 := op4[1].(map[string]any)
	if p4["r"] != "group" || p4["l"] != "Grouped card" {
		t.Fatalf("grouped node ax = %v", p4)
	}
}

// A text marked not accessible hides its drawn text without hiding its attachment children.
func TestAccessibilityNonAccessibleText(t *testing.T) {
	h := &fakeHost{}
	m := newMounter(h)
	m.mount(&driver.MountBatch{Root: 1, Items: []driver.MountItem{
		{Kind: driver.ItemCreate, ID: 1, View: driver.KindView},
		{Kind: driver.ItemCreate, ID: 2, View: driver.KindText},
		{Kind: driver.ItemInsert, ID: 2, Parent: 1},
		{Kind: driver.ItemViewProps, ID: 2, ViewProps: &driver.ViewProps{
			Role:       driver.RoleText,
			Accessible: driver.AccessibleNo,
		}},
	}})
	axOps := h.ops("ax")
	if len(axOps) != 1 {
		t.Fatalf("ax ops = %v, want 1", axOps)
	}
	var op []any
	if err := json.Unmarshal([]byte(axOps[0]), &op); err != nil {
		t.Fatal(err)
	}
	props := op[1].(map[string]any)
	if props["nt"] != true || props["hd"] != nil || props["r"] != nil {
		t.Fatalf("non-accessible text ax = %v", props)
	}
}

// TestAccessibilityOrientation sends a view's orientation for its
// aria-orientation, and nothing without one.
func TestAccessibilityOrientation(t *testing.T) {
	h := &fakeHost{}
	m := newMounter(h)
	m.mount(&driver.MountBatch{Root: 1, Items: []driver.MountItem{
		{Kind: driver.ItemCreate, ID: 1, View: driver.KindView},
		{Kind: driver.ItemViewProps, ID: 1, ViewProps: &driver.ViewProps{Role: driver.RoleAdjustable, Orientation: driver.AccessibilityVertical}},
		{Kind: driver.ItemViewProps, ID: 1, ViewProps: &driver.ViewProps{Role: driver.RoleAdjustable}},
	}})
	axOps := h.ops("ax")
	if len(axOps) != 2 {
		t.Fatalf("ax ops = %v, want 2", axOps)
	}
	for i, want := range []any{"vertical", nil} {
		var op []any
		if err := json.Unmarshal([]byte(axOps[i]), &op); err != nil {
			t.Fatal(err)
		}
		if got := op[1].(map[string]any)["or"]; got != want {
			t.Errorf("op %d: or = %v, want %v", i, got, want)
		}
	}
}

func TestAccessibilityCurrent(t *testing.T) {
	h := &fakeHost{}
	m := newMounter(h)
	steps := []struct {
		cur  driver.AccessibilityCurrent
		want any
	}{
		{driver.AccessibilityCurrentTrue, "true"},
		{driver.AccessibilityCurrentPage, "page"},
		{driver.AccessibilityCurrentStep, "step"},
		{driver.AccessibilityCurrentLocation, "location"},
		{driver.AccessibilityCurrentDate, "date"},
		{driver.AccessibilityCurrentTime, "time"},
		{driver.AccessibilityCurrentNone, nil},
	}
	items := []driver.MountItem{{Kind: driver.ItemCreate, ID: 1, View: driver.KindView}}
	for _, s := range steps {
		items = append(items, driver.MountItem{
			Kind:      driver.ItemViewProps,
			ID:        1,
			ViewProps: &driver.ViewProps{Role: driver.RoleLink, Current: s.cur},
		})
	}
	m.mount(&driver.MountBatch{Root: 1, Items: items})
	axOps := h.ops("ax")
	if len(axOps) != len(steps) {
		t.Fatalf("ax ops = %v, want %d", axOps, len(steps))
	}
	for i, s := range steps {
		var op []any
		if err := json.Unmarshal([]byte(axOps[i]), &op); err != nil {
			t.Fatal(err)
		}
		if got := op[1].(map[string]any)["cur"]; got != s.want {
			t.Errorf("step %d (%v): cur = %v, want %v", i, s.cur, got, s.want)
		}
	}
}

func TestModalHidesCoveredViewsFromScreenReaders(t *testing.T) {
	h := &fakeHost{}
	m := newMounter(h)

	// Replay every emitted ax op into the host's current ax map per node.
	axState := func() map[driver.NodeID]map[string]any {
		t.Helper()
		state := map[driver.NodeID]map[string]any{}
		for _, raw := range h.ops("ax") {
			var op []any
			if err := json.Unmarshal([]byte(raw), &op); err != nil {
				t.Fatal(err)
			}
			id := driver.NodeID(op[0].(float64))
			if op[1] == nil {
				delete(state, id)
			} else {
				state[id] = op[1].(map[string]any)
			}
		}
		return state
	}

	// Build root(1) with:
	// - plain background view(2) (no initial ViewProps)
	// - labeled button(3)
	// - explicitly hidden view(4) (ElementsHidden: true)
	// - non-accessible text(5) (nt: true)
	// - holder(6) -> beside(7)
	m.mount(&driver.MountBatch{Root: 1, Items: []driver.MountItem{
		{Kind: driver.ItemCreate, ID: 1, View: driver.KindView},
		{Kind: driver.ItemCreate, ID: 2, View: driver.KindView},
		{Kind: driver.ItemCreate, ID: 3, View: driver.KindView},
		{Kind: driver.ItemCreate, ID: 4, View: driver.KindView},
		{Kind: driver.ItemCreate, ID: 5, View: driver.KindText},
		{Kind: driver.ItemCreate, ID: 6, View: driver.KindView},
		{Kind: driver.ItemCreate, ID: 7, View: driver.KindView},
		{Kind: driver.ItemInsert, ID: 2, Parent: 1},
		{Kind: driver.ItemInsert, ID: 3, Parent: 1},
		{Kind: driver.ItemInsert, ID: 4, Parent: 1},
		{Kind: driver.ItemInsert, ID: 5, Parent: 1},
		{Kind: driver.ItemInsert, ID: 6, Parent: 1},
		{Kind: driver.ItemInsert, ID: 7, Parent: 6},
		{Kind: driver.ItemViewProps, ID: 3, ViewProps: &driver.ViewProps{Role: driver.RoleButton, Label: "Save"}},
		{Kind: driver.ItemViewProps, ID: 4, ViewProps: &driver.ViewProps{ElementsHidden: true}},
		{Kind: driver.ItemViewProps, ID: 5, ViewProps: &driver.ViewProps{Role: driver.RoleText, Accessible: driver.AccessibleNo}},
		{Kind: driver.ItemViewProps, ID: 7, ViewProps: &driver.ViewProps{Label: "Beside"}},
	}})

	// Open modal(8) inside holder(6) with modalContent(9) inside it,
	// popup(10) after modal(8) inside holder(6), and sheet(11) above holder(6).
	m.mount(&driver.MountBatch{Items: []driver.MountItem{
		{Kind: driver.ItemCreate, ID: 8, View: driver.KindModal},
		{Kind: driver.ItemCreate, ID: 9, View: driver.KindView},
		{Kind: driver.ItemCreate, ID: 10, View: driver.KindView},
		{Kind: driver.ItemCreate, ID: 11, View: driver.KindView},
		{Kind: driver.ItemInsert, ID: 8, Parent: 6},
		{Kind: driver.ItemInsert, ID: 9, Parent: 8},
		{Kind: driver.ItemInsert, ID: 10, Parent: 6},
		{Kind: driver.ItemInsert, ID: 11, Parent: 1},
		{Kind: driver.ItemViewProps, ID: 9, ViewProps: &driver.ViewProps{Label: "Dialog"}},
		{Kind: driver.ItemViewProps, ID: 10, ViewProps: &driver.ViewProps{Label: "Popup above"}},
		{Kind: driver.ItemViewProps, ID: 11, ViewProps: &driver.ViewProps{Label: "Sheet above"}},
	}})

	st := axState()
	for _, id := range []driver.NodeID{2, 3, 4, 5, 7} {
		if st[id]["hd"] != true {
			t.Fatalf("covered node %d ax = %v, want hd:true", id, st[id])
		}
	}
	if st[5]["nt"] != nil {
		t.Fatalf("covered non-accessible text 5 ax = %v, want nt omitted while hd:true", st[5])
	}
	for _, id := range []driver.NodeID{1, 6, 8, 9, 10, 11} {
		if st[id]["hd"] != nil {
			t.Fatalf("reachable node %d (ancestor, modal, inside or above) ax = %v, want not hidden", id, st[id])
		}
	}

	// Updating props/label on a covered view while the modal is open keeps hd:true.
	m.mount(&driver.MountBatch{Items: []driver.MountItem{
		{Kind: driver.ItemAccessibilityLabel, ID: 3, Value: "Saved"},
		{Kind: driver.ItemViewProps, ID: 7, ViewProps: &driver.ViewProps{Label: "Beside updated"}},
	}})
	st = axState()
	if st[3]["hd"] != true || st[3]["l"] != "Saved" {
		t.Fatalf("updated covered node 3 ax = %v, want l:Saved and hd:true", st[3])
	}
	if st[7]["hd"] != true || st[7]["l"] != "Beside updated" {
		t.Fatalf("updated covered node 7 ax = %v, want l:Beside updated and hd:true", st[7])
	}

	// Hiding modal(8) uncovers background views; showing it again re-covers them.
	m.mount(&driver.MountBatch{Items: []driver.MountItem{
		{Kind: driver.ItemViewStyle, ID: 8, ViewStyle: &driver.ViewStyle{Hidden: true}},
	}})
	st = axState()
	if st[2] != nil || st[3]["hd"] != nil || st[7]["hd"] != nil {
		t.Fatalf("hidden modal should uncover 2, 3, 7: 2=%v 3=%v 7=%v", st[2], st[3], st[7])
	}
	if st[4]["hd"] != true {
		t.Fatalf("explicit ElementsHidden node 4 should remain hidden: %v", st[4])
	}
	m.mount(&driver.MountBatch{Items: []driver.MountItem{
		{Kind: driver.ItemViewStyle, ID: 8, ViewStyle: &driver.ViewStyle{Hidden: false}},
	}})
	st = axState()
	if st[2]["hd"] != true || st[3]["hd"] != true || st[7]["hd"] != true {
		t.Fatalf("reshown modal should re-cover 2, 3, 7: 2=%v 3=%v 7=%v", st[2], st[3], st[7])
	}

	// Closing modal(8) restores background views and keeps explicit ElementsHidden hidden.
	beforeClose := len(h.ops("ax"))
	m.mount(&driver.MountBatch{Items: []driver.MountItem{
		{Kind: driver.ItemDelete, ID: 9},
		{Kind: driver.ItemDelete, ID: 8},
	}})
	st = axState()
	if st[2] != nil {
		t.Fatalf("restored plain node 2 ax = %v, want cleared (null)", st[2])
	}
	if st[3]["hd"] != nil || st[3]["r"] != "button" || st[3]["l"] != "Saved" {
		t.Fatalf("restored node 3 ax = %v, want button Saved without hd", st[3])
	}
	if st[5]["hd"] != nil || st[5]["nt"] != true {
		t.Fatalf("restored non-accessible text 5 ax = %v, want nt:true without hd", st[5])
	}
	if st[7]["hd"] != nil || st[7]["l"] != "Beside updated" {
		t.Fatalf("restored node 7 ax = %v, want Beside updated without hd", st[7])
	}
	if st[4]["hd"] != true {
		t.Fatalf("explicit ElementsHidden node 4 ax = %v, want hd:true preserved", st[4])
	}
	for _, raw := range h.ops("ax")[beforeClose:] {
		var op []any
		_ = json.Unmarshal([]byte(raw), &op)
		if driver.NodeID(op[0].(float64)) == 4 {
			t.Fatalf("explicit ElementsHidden node 4 emitted redundant ax op on modal close: %s", raw)
		}
	}
}
