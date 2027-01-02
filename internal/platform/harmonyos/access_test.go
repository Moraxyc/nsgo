package harmonyos

import (
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestHarmonyAccessResolvedLabelsAndStates(t *testing.T) {
	// Visible label with projected disabled and invalid states.
	label := harmonyAccessOf(&driver.ViewProps{
		Role:       driver.RoleText,
		Label:      "Email",
		LabelFor:   2,
		LabelPress: true,
		Disabled:   true,
		Invalid:    true,
	})
	if label.label != "Email" || label.desc != "invalid data" || !label.disabled || label.level != "yes" || !label.group {
		t.Fatalf("label access = %+v", label)
	}

	// Control named by LabelledBy with description, hint, disabled and invalid.
	ids := []driver.NodeID{1}
	field := harmonyAccessOf(&driver.ViewProps{
		Role:        driver.RoleTextField,
		Label:       "Email",
		LabelledBy:  &ids,
		Description: "Work address",
		Hint:        "Enter email",
		Disabled:    true,
		Invalid:     true,
	})
	if field.label != "Email" || field.desc != "Work address. Enter email, invalid data" || !field.disabled || field.level != "auto" || field.group {
		t.Fatalf("field access = %+v", field)
	}

	// Hidden and non-accessible nodes.
	hidden := harmonyAccessOf(&driver.ViewProps{
		Label:          "Tooltip",
		Accessible:     driver.AccessibleNo,
		ElementsHidden: true,
	})
	if hidden.level != "no-hide-descendants" || hidden.group {
		t.Fatalf("hidden access = %+v", hidden)
	}

	nonAcc := harmonyAccessOf(&driver.ViewProps{
		Accessible: driver.AccessibleNo,
	})
	if nonAcc.level != "no" || nonAcc.group {
		t.Fatalf("non-accessible access = %+v", nonAcc)
	}

	// Grouped AccessibleYes container.
	grouped := harmonyAccessOf(&driver.ViewProps{
		Accessible: driver.AccessibleYes,
		Label:      "Profile card",
	})
	if grouped.level != "yes" || !grouped.group || grouped.label != "Profile card" {
		t.Fatalf("grouped access = %+v", grouped)
	}

	// Cleared props restore defaults.
	cleared := harmonyAccessOf(&driver.ViewProps{})
	if cleared != (harmonyAccess{level: "auto"}) {
		t.Fatalf("cleared access = %+v", cleared)
	}

	// Current item state appends localized current phrase to description.
	curEn := harmonyAccessOfIn(&driver.ViewProps{Label: "Page 2", Current: driver.AccessibilityCurrentPage}, "en")
	if curEn.desc != "current page" {
		t.Fatalf("en current page desc = %q, want current page", curEn.desc)
	}
	invalidZh := harmonyAccessOfIn(&driver.ViewProps{Label: "Email", Hint: "Next", Invalid: true}, "zh-Hans")
	if invalidZh.desc != "Next，数据无效" {
		t.Fatalf("zh-Hans invalid desc = %q", invalidZh.desc)
	}
	curZh := harmonyAccessOfIn(&driver.ViewProps{Label: "Pay", Hint: "Next", Current: driver.AccessibilityCurrentStep}, "zh-Hans")
	if curZh.desc != "Next，当前步骤" {
		t.Fatalf("zh-Hans current step desc = %q, want Next，当前步骤", curZh.desc)
	}
}

func TestHarmonyAccessModalCover(t *testing.T) {
	// Covering a view forces no-hide-descendants and clears group, even for nil
	// or AccessibleYes props; uncovering restores prior level and group while
	// preserving explicit ElementsHidden.
	for _, tc := range []struct {
		name      string
		props     *driver.ViewProps
		wantLevel string
		wantGroup bool
	}{
		{"nil", nil, "auto", false},
		{"default", &driver.ViewProps{Label: "Body"}, "auto", false},
		{"grouped", &driver.ViewProps{Accessible: driver.AccessibleYes, Label: "Card"}, "yes", true},
		{"non-accessible", &driver.ViewProps{Accessible: driver.AccessibleNo}, "no", false},
		{"explicit-hidden", &driver.ViewProps{ElementsHidden: true}, "no-hide-descendants", false},
	} {
		gotCovered := harmonyAccessFor(tc.props, "", true)
		if gotCovered.level != "no-hide-descendants" || gotCovered.group {
			t.Fatalf("%s covered = %+v, want level no-hide-descendants, group false", tc.name, gotCovered)
		}
		gotUncovered := harmonyAccessFor(tc.props, "", false)
		if gotUncovered.level != tc.wantLevel || gotUncovered.group != tc.wantGroup {
			t.Fatalf("%s uncovered = %+v, want level %q group %v", tc.name, gotUncovered, tc.wantLevel, tc.wantGroup)
		}
	}

	// Build tree:
	//   root(1)
	//     page(2) -> explicitHidden(3)
	//     holder(4) -> beside(5), modal(6) -> modalChild(7), popup(8)
	//     sheet(9) -> sheetChild(10)
	s := newTouchScene(nil)
	s.applyBatch(&driver.MountBatch{Root: 1, Items: []driver.MountItem{
		{Kind: driver.ItemCreate, ID: 1, View: driver.KindView},
		{Kind: driver.ItemCreate, ID: 2, View: driver.KindView},
		{Kind: driver.ItemCreate, ID: 3, View: driver.KindView},
		{Kind: driver.ItemCreate, ID: 4, View: driver.KindView},
		{Kind: driver.ItemCreate, ID: 5, View: driver.KindView},
		{Kind: driver.ItemInsert, ID: 2, Parent: 1},
		{Kind: driver.ItemInsert, ID: 3, Parent: 2},
		{Kind: driver.ItemInsert, ID: 4, Parent: 1},
		{Kind: driver.ItemInsert, ID: 5, Parent: 4},
	}})

	changes := map[driver.NodeID]bool{}
	record := func(id driver.NodeID, covered bool) { changes[id] = covered }
	s.coverAccess(record)
	if len(changes) != 0 {
		t.Fatalf("without modal, changes = %v, want empty", changes)
	}

	// Open modal(6) inside holder(4) with popup(8) after it and sheet(9) above holder(4).
	s.applyBatch(&driver.MountBatch{Items: []driver.MountItem{
		{Kind: driver.ItemCreate, ID: 6, View: driver.KindModal},
		{Kind: driver.ItemCreate, ID: 7, View: driver.KindView},
		{Kind: driver.ItemCreate, ID: 8, View: driver.KindView},
		{Kind: driver.ItemCreate, ID: 9, View: driver.KindView},
		{Kind: driver.ItemCreate, ID: 10, View: driver.KindView},
		{Kind: driver.ItemInsert, ID: 6, Parent: 4},
		{Kind: driver.ItemInsert, ID: 7, Parent: 6},
		{Kind: driver.ItemInsert, ID: 8, Parent: 4},
		{Kind: driver.ItemInsert, ID: 9, Parent: 1},
		{Kind: driver.ItemInsert, ID: 10, Parent: 9},
	}})
	s.coverAccess(record)
	if len(changes) != 2 || !changes[2] || !changes[5] {
		t.Fatalf("open modal changes = %v, want {2:true, 5:true}", changes)
	}
	for _, id := range []driver.NodeID{2, 5} {
		if !s.isAccessCovered(id) {
			t.Fatalf("node %d should be covered", id)
		}
	}
	for _, id := range []driver.NodeID{1, 4, 6, 7, 8, 9, 10} {
		if s.isAccessCovered(id) {
			t.Fatalf("node %d (ancestor, modal, inside or above modal) should not be covered", id)
		}
	}

	// Hiding the modal uncovers background views.
	clear(changes)
	s.applyBatch(&driver.MountBatch{Items: []driver.MountItem{
		{Kind: driver.ItemViewStyle, ID: 6, ViewStyle: &driver.ViewStyle{Hidden: true}},
	}})
	s.coverAccess(record)
	if len(changes) != 2 || changes[2] || changes[5] {
		t.Fatalf("hide modal changes = %v, want {2:false, 5:false}", changes)
	}

	// Showing the modal again re-covers background views.
	clear(changes)
	s.applyBatch(&driver.MountBatch{Items: []driver.MountItem{
		{Kind: driver.ItemViewStyle, ID: 6, ViewStyle: &driver.ViewStyle{Hidden: false}},
	}})
	s.coverAccess(record)
	if len(changes) != 2 || !changes[2] || !changes[5] {
		t.Fatalf("reshow modal changes = %v, want {2:true, 5:true}", changes)
	}

	// Opening a second modal(11) inside sheet(9) covers holder(4) and page(2),
	// uncovering beside(5) directly since its ancestor holder(4) now hides it.
	clear(changes)
	s.applyBatch(&driver.MountBatch{Items: []driver.MountItem{
		{Kind: driver.ItemCreate, ID: 11, View: driver.KindModal},
		{Kind: driver.ItemInsert, ID: 11, Parent: 9},
	}})
	s.coverAccess(record)
	if !changes[4] || !changes[10] || changes[5] {
		t.Fatalf("second modal changes = %v, want 4:true, 10:true, 5:false", changes)
	}
	if _, changed2 := changes[2]; changed2 {
		t.Fatalf("node 2 remained covered and should not emit change: %v", changes)
	}

	// Deleting second modal(11) restores coverage to modal(6).
	clear(changes)
	s.applyBatch(&driver.MountBatch{Items: []driver.MountItem{
		{Kind: driver.ItemDelete, ID: 11},
	}})
	s.coverAccess(record)
	if changes[4] || changes[10] || !changes[5] {
		t.Fatalf("close second modal changes = %v, want 4:false, 10:false, 5:true", changes)
	}

	// Deleting a covered view(5) and closing modal(6) restores only surviving page(2).
	clear(changes)
	s.applyBatch(&driver.MountBatch{Items: []driver.MountItem{
		{Kind: driver.ItemDelete, ID: 5},
		{Kind: driver.ItemDelete, ID: 6},
	}})
	s.coverAccess(record)
	if len(changes) != 1 || changes[2] {
		t.Fatalf("close modal changes = %v, want {2:false} only", changes)
	}
	if s.isAccessCovered(2) {
		t.Fatal("node 2 should no longer be covered")
	}
}
