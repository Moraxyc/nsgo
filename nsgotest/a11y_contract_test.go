package nsgotest_test

import (
	"fmt"
	"slices"
	"sync/atomic"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// TestCanvasNodeContractFocusTraversalAndConfinement verifies programmatic
// CanvasNode accessibility focus targeting (by ID and fallback TestID), focus
// persistence across redraws and reordering, focus clearing on node removal,
// empty/unknown ID handling, and Scope.Confine gating.
func TestCanvasNodeContractFocusTraversalAndConfinement(t *testing.T) {
	var (
		hostCanvasRef     core.Ref
		confinedCanvasRef core.Ref
		level             *core.Signal[float32]
		reordered         *core.Signal[bool]
		showSlider        *core.Signal[bool]
		confinedPressed   int
	)

	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		level = core.NewSignal(cx, float32(30))
		reordered = core.NewSignal(cx, false)
		showSlider = core.NewSignal(cx, true)

		confinedPanel := core.Dynamic(func(ccx *core.Scope) core.Node {
			ccx.Confine()
			return core.View{
				Style: core.Style{Gap: 4},
				Children: []core.Node{
					core.View{
						TestID: "confined-trigger",
						Style:  core.Style{Width: core.Pt(160), Height: core.Pt(28)},
						OnPress: func(core.PressEvent) {
							confinedPressed++
							confinedCanvasRef.SetAccessibilityFocusNode("plugin-btn")
						},
						Children: []core.Node{core.Text{Content: "Activate confined"}},
					},
					core.Canvas{
						TestID: "confined-canvas",
						Ref:    &confinedCanvasRef,
						Style:  core.Style{Width: core.Pt(200), Height: core.Pt(40)},
						Draw: func(d *core.Drawing, _ core.Size) {
							d.Node(core.CanvasNode{
								ID:     "plugin-btn",
								Bounds: core.Bounds{Origin: core.Point{X: 4, Y: 4}, Size: core.Size{Width: 120, Height: 28}},
								Role:   core.RoleButton,
								Label:  "Plugin action",
							})
						},
					},
				},
			}
		})

		return core.View{
			Style: core.Style{Padding: core.All(8), Gap: 8},
			Children: []core.Node{
				core.Canvas{
					TestID: "host-canvas",
					Ref:    &hostCanvasRef,
					Style:  core.Style{Width: core.Pt(260), Height: core.Pt(120)},
					Draw: func(d *core.Drawing, _ core.Size) {
						slider := core.CanvasNode{
							ID:        "brightness",
							Bounds:    core.Bounds{Origin: core.Point{X: 8, Y: 8}, Size: core.Size{Width: 180, Height: 28}},
							Role:      core.RoleAdjustable,
							Label:     "Brightness",
							Value:     level.Get(),
							Min:       0,
							Max:       100,
							Step:      10,
							ValueText: fmt.Sprintf("%.0f%%", level.Get()),
						}
						// Node identified solely via TestID (ID intentionally empty).
						testidOnly := core.CanvasNode{
							TestID: "reset-btn",
							Bounds: core.Bounds{Origin: core.Point{X: 8, Y: 44}, Size: core.Size{Width: 120, Height: 28}},
							Role:   core.RoleButton,
							Label:  "Reset",
						}
						if reordered.Get() {
							d.Node(testidOnly)
							if showSlider.Get() {
								d.Node(slider)
							}
						} else {
							if showSlider.Get() {
								d.Node(slider)
							}
							d.Node(testidOnly)
						}
					},
				},
				confinedPanel,
			},
		}
	}, nsgotest.Size(320, 260))

	// Focus by explicit ID.
	app.Post(func() { hostCanvasRef.SetAccessibilityFocusNode("brightness") })
	app.Settle()
	if app.AccessibilityFocus == nil || app.AccessibilityFocus.Node == nil || app.AccessibilityFocus.Node.NodeID() != "brightness" {
		t.Fatalf("AccessibilityFocus = %+v, want brightness", app.AccessibilityFocus)
	}

	// Empty ID is a no-op and must not clear existing focus.
	app.Post(func() { hostCanvasRef.SetAccessibilityFocusNode("") })
	app.Settle()
	if app.AccessibilityFocus == nil || app.AccessibilityFocus.Node == nil || app.AccessibilityFocus.Node.NodeID() != "brightness" {
		t.Fatalf("empty SetAccessibilityFocusNode cleared focus: %+v", app.AccessibilityFocus)
	}

	// Focus persists across reactive value updates and node reordering.
	app.Post(func() {
		level.Set(70)
		reordered.Set(true)
	})
	app.Settle()
	if app.AccessibilityFocus == nil || app.AccessibilityFocus.Node == nil || app.AccessibilityFocus.Node.NodeID() != "brightness" {
		t.Fatalf("focus lost after value update and reorder: %+v", app.AccessibilityFocus)
	}
	if got := app.AccessibilityFocus.Props.Value.Text; got != "70%" {
		t.Fatalf("focused node ValueText = %q, want 70%%", got)
	}

	// A confined subtree cannot steal accessibility focus without user activation.
	app.Post(func() { confinedCanvasRef.SetAccessibilityFocusNode("plugin-btn") })
	app.Settle()
	if app.AccessibilityFocus == nil || app.AccessibilityFocus.Node == nil || app.AccessibilityFocus.Node.NodeID() != "brightness" {
		t.Fatalf("unactivated confined scope stole focus: %+v", app.AccessibilityFocus)
	}

	// User input landing inside the confined subtree permits SetAccessibilityFocusNode.
	app.Press("id:confined-trigger")
	if confinedPressed != 1 {
		t.Fatalf("confined trigger press count = %d, want 1", confinedPressed)
	}
	if app.AccessibilityFocus == nil || app.AccessibilityFocus.Node == nil || app.AccessibilityFocus.Node.NodeID() != "plugin-btn" {
		t.Fatalf("activated confined scope failed to focus plugin-btn: %+v", app.AccessibilityFocus)
	}

	// Focus by TestID fallback when ID is empty.
	app.Post(func() { hostCanvasRef.SetAccessibilityFocusNode("reset-btn") })
	app.Settle()
	if app.AccessibilityFocus == nil || app.AccessibilityFocus.Node == nil || app.AccessibilityFocus.Node.NodeID() != "reset-btn" {
		t.Fatalf("TestID fallback focus = %+v, want reset-btn", app.AccessibilityFocus)
	}

	// Removing the currently focused node clears AccessibilityFocus cleanly.
	app.Post(func() { hostCanvasRef.SetAccessibilityFocusNode("brightness") })
	app.Settle()
	app.Post(func() { showSlider.Set(false) })
	app.Settle()
	if app.AccessibilityFocus != nil {
		t.Fatalf("AccessibilityFocus remained set after focused node removal: %+v", app.AccessibilityFocus)
	}

	// Focusing an unknown node ID clears/leaves focus unset without selecting another node.
	app.Post(func() { hostCanvasRef.SetAccessibilityFocusNode("does-not-exist") })
	app.Settle()
	if app.AccessibilityFocus != nil {
		t.Fatalf("unknown node ID unexpectedly focused: %+v", app.AccessibilityFocus)
	}
}

// TestCanvasNodeContractNameValueRoleStateUpdates verifies reactive updates to
// spoken name, hint, role, numeric range, value text, tri-state checked,
// expandable/expanded, selected, disabled, busy, and live-region properties.
func TestCanvasNodeContractNameValueRoleStateUpdates(t *testing.T) {
	var (
		label       *core.Signal[string]
		hint        *core.Signal[string]
		role        *core.Signal[core.Role]
		val         *core.Signal[float32]
		valText     *core.Signal[string]
		selected    *core.Signal[bool]
		disabled    *core.Signal[bool]
		expanded    *core.Signal[core.ExpandedState]
		checked     *core.Signal[core.CheckedState]
		busy        *core.Signal[bool]
		live        *core.Signal[core.LiveRegion]
		orientation *core.Signal[core.AccessibilityOrientation]
		stepValue   *core.Signal[float32]
	)

	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		label = core.NewSignal(cx, "Gain")
		hint = core.NewSignal(cx, "Adjust channel gain")
		role = core.NewSignal(cx, core.RoleAdjustable)
		val = core.NewSignal(cx, float32(25))
		valText = core.NewSignal(cx, "25 dB")
		selected = core.NewSignal(cx, false)
		disabled = core.NewSignal(cx, false)
		expanded = core.NewSignal(cx, core.ExpandedFalse)
		checked = core.NewSignal(cx, core.CheckedFalse)
		busy = core.NewSignal(cx, false)
		live = core.NewSignal(cx, core.LiveRegionPolite)
		orientation = core.NewSignal(cx, core.AccessibilityVertical)
		stepValue = core.NewSignal(cx, float32(0)) // 0 exercises default RangeStep (10% of range)

		return core.Canvas{
			TestID: "mixer",
			Style:  core.Style{Width: core.Pt(300), Height: core.Pt(180)},
			Draw: func(d *core.Drawing, _ core.Size) {
				d.Node(core.CanvasNode{
					ID:          "control",
					Bounds:      core.Bounds{Origin: core.Point{X: 10, Y: 10}, Size: core.Size{Width: 200, Height: 30}},
					Role:        role.Get(),
					Label:       label.Get(),
					Hint:        hint.Get(),
					Value:       val.Get(),
					Min:         0,
					Max:         100,
					Step:        stepValue.Get(),
					ValueText:   valText.Get(),
					Selected:    selected.Get(),
					Disabled:    disabled.Get(),
					Expanded:    expanded.Get(),
					Checked:     checked.Get(),
					Busy:        busy.Get(),
					Orientation: orientation.Get(),
					Live:        live.Get(),
				})
			},
		}
	}, nsgotest.Size(320, 200))

	// Verify initial semantic snapshot.
	n := app.Find("role:adjustable Gain")
	if n.Node == nil || n.Node.RangeStep() != 10 {
		t.Fatalf("default RangeStep() = %v, want 10", n.Node.RangeStep())
	}
	if n.Props.Hint != "Adjust channel gain" || n.Props.Value.Now != 25 || n.Props.Value.Text != "25 dB" {
		t.Fatalf("initial props = %+v", n.Props)
	}
	if n.Props.Orientation != core.AccessibilityVertical {
		t.Fatalf("initial orientation = %d, want vertical", n.Props.Orientation)
	}
	if !app.Exists("hint:Adjust channel gain") || !app.Exists("value:25 dB") || !app.Exists("live:polite") {
		t.Fatal("initial semantic selectors did not match")
	}
	if !app.Exists("state:collapsed") || !app.Exists("state:unchecked") {
		t.Fatal("initial collapsed/unchecked selectors did not match")
	}

	// Update every semantic dimension reactively.
	app.Post(func() {
		label.Set("Master Bus")
		hint.Set("Double-tap to toggle bus")
		role.Set(core.RoleSwitch)
		val.Set(80)
		valText.Set("80 dB")
		stepValue.Set(5)
		selected.Set(true)
		expanded.Set(core.ExpandedTrue)
		checked.Set(core.CheckedMixed)
		busy.Set(true)
		orientation.Set(core.AccessibilityHorizontal)
		live.Set(core.LiveRegionAssertive)
	})
	app.Settle()

	updated := app.Find("role:switch Master Bus")
	if updated.Node.RangeStep() != 5 {
		t.Fatalf("explicit RangeStep() = %v, want 5", updated.Node.RangeStep())
	}
	if updated.Props.Orientation != core.AccessibilityHorizontal {
		t.Fatalf("updated orientation = %d, want horizontal", updated.Props.Orientation)
	}
	if !app.Exists("hint:Double-tap to toggle bus") || !app.Exists("value:80 dB") || !app.Exists("live:assertive") {
		t.Fatal("updated hint/value/live selectors did not match")
	}
	if !app.Exists("state:selected") || !app.Exists("state:expanded") || !app.Exists("state:mixed") || !app.Exists("state:busy") {
		t.Fatal("updated state selectors (selected/expanded/mixed/busy) did not match")
	}

	// Transition to CheckedTrue + Disabled and confirm disabled state.
	app.Post(func() {
		checked.Set(core.CheckedTrue)
		disabled.Set(true)
	})
	app.Settle()
	if !app.Exists("state:checked") || !app.Exists("state:disabled") {
		t.Fatal("checked/disabled selectors did not match after transition")
	}
	if got := app.Find("id:control").Node.EffectiveActions(); got != 0 {
		t.Fatalf("disabled node EffectiveActions() = %v, want 0", got)
	}
}

// TestCanvasNodeContractActionsAndPressFallback verifies role-inferred actions,
// explicit action bitmasks, OnAccessibilityAction dispatch, center-point press
// fallback when OnAccessibilityAction is unset, and disabled-node rejection.
func TestCanvasNodeContractActionsAndPressFallback(t *testing.T) {
	var (
		receivedActions []core.CanvasActionEvent
		fallbackPresses []core.Point
	)

	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return core.View{
			Style: core.Style{Padding: core.All(10), Gap: 10},
			Children: []core.Node{
				core.Canvas{
					TestID: "action-canvas",
					Style:  core.Style{Width: core.Pt(240), Height: core.Pt(160)},
					Draw: func(d *core.Drawing, _ core.Size) {
						d.Node(core.CanvasNode{
							ID:     "spin",
							Bounds: core.Bounds{Origin: core.Point{X: 0, Y: 0}, Size: core.Size{Width: 100, Height: 24}},
							Role:   core.RoleSpinButton,
							Label:  "Quantity",
							Min:    1, Max: 10, Value: 3,
						})
						d.Node(core.CanvasNode{
							ID:     "sheet",
							Bounds: core.Bounds{Origin: core.Point{X: 0, Y: 30}, Size: core.Size{Width: 100, Height: 24}},
							Role:   core.RoleDialog,
							Label:  "Confirm",
						})
						d.Node(core.CanvasNode{
							ID:      "custom",
							Bounds:  core.Bounds{Origin: core.Point{X: 0, Y: 60}, Size: core.Size{Width: 100, Height: 24}},
							Role:    core.RoleGroup,
							Label:   "Timeline",
							Actions: core.CanvasActionActivate | core.CanvasActionScroll | core.CanvasActionDismiss,
						})
						d.Node(core.CanvasNode{
							ID:       "off",
							Bounds:   core.Bounds{Origin: core.Point{X: 0, Y: 90}, Size: core.Size{Width: 100, Height: 24}},
							Role:     core.RoleButton,
							Label:    "Disabled",
							Disabled: true,
							Actions:  core.CanvasActionActivate,
						})
					},
					OnAccessibilityAction: func(ev core.CanvasActionEvent) {
						receivedActions = append(receivedActions, ev)
					},
				},
				core.Canvas{
					TestID: "fallback-canvas",
					Style:  core.Style{Width: core.Pt(240), Height: core.Pt(80)},
					Draw: func(d *core.Drawing, _ core.Size) {
						d.Node(core.CanvasNode{
							ID:     "bar-a",
							Bounds: core.Bounds{Origin: core.Point{X: 20, Y: 10}, Size: core.Size{Width: 60, Height: 40}},
							Role:   core.RoleButton,
							Label:  "Bar A",
						})
					},
					OnPress: func(ev core.PressEvent) {
						fallbackPresses = append(fallbackPresses, ev.Position)
					},
				},
			},
		}
	}, nsgotest.Size(300, 300))

	// Verify inferred actions for RoleSpinButton, RoleDialog, explicit mask, and Disabled.
	spin := app.Find("id:spin")
	if !spin.Node.HasAction(core.ActionIncrement) || !spin.Node.HasAction(core.ActionDecrement) || spin.Node.HasAction(core.ActionActivate) {
		t.Fatalf("spin EffectiveActions = %v, want increment|decrement", spin.Node.EffectiveActions())
	}
	sheet := app.Find("id:sheet")
	if !sheet.Node.HasAction(core.ActionDismiss) || sheet.Node.HasAction(core.ActionActivate) {
		t.Fatalf("dialog EffectiveActions = %v, want dismiss only", sheet.Node.EffectiveActions())
	}
	off := app.Find("id:off")
	if off.Node.EffectiveActions() != 0 || len(off.Props.ActionList()) != 0 {
		t.Fatalf("disabled node actions = %v / %+v, want empty", off.Node.EffectiveActions(), off.Props.ActionList())
	}

	// Execute standard and explicit actions through nsgotest.
	app.AccessibilityAction("id:spin", core.ActionIncrement)
	app.AccessibilityAction("id:spin", core.ActionDecrement)
	app.AccessibilityAction("id:sheet", core.ActionDismiss)
	app.AccessibilityAction("id:custom", core.ActionActivate)
	app.AccessibilityAction("id:custom", core.ActionScroll)
	app.AccessibilityAction("id:custom", core.ActionDismiss)

	wantActions := []core.CanvasActionEvent{
		{NodeID: "spin", Action: core.ActionIncrement},
		{NodeID: "spin", Action: core.ActionDecrement},
		{NodeID: "sheet", Action: core.ActionDismiss},
		{NodeID: "custom", Action: core.ActionActivate},
		{NodeID: "custom", Action: core.ActionScroll},
		{NodeID: "custom", Action: core.ActionDismiss},
	}
	if !slices.Equal(receivedActions, wantActions) {
		t.Fatalf("receivedActions = %+v, want %+v", receivedActions, wantActions)
	}

	// Without OnAccessibilityAction, ActionActivate falls back to pressing at the node's center.
	app.AccessibilityAction("id:bar-a", core.ActionActivate)
	if len(fallbackPresses) != 1 {
		t.Fatalf("fallback press count = %d, want 1", len(fallbackPresses))
	}
	wantCenter := core.Point{X: 50, Y: 30}
	if fallbackPresses[0] != wantCenter {
		t.Fatalf("fallback press position = %+v, want %+v", fallbackPresses[0], wantCenter)
	}
}

// TestCanvasNodeContractLiveRegionAnnouncements verifies the shared
// driver.CanvasLiveChanges contract across reactive canvas frames: initial
// mount silence, polite and assertive announcements, numeric range LiveText
// fallback, reorder stability by NodeID, unnamed index matching, and silent
// node addition/removal.
func TestCanvasNodeContractLiveRegionAnnouncements(t *testing.T) {
	var (
		score     *core.Signal[int]
		alertText *core.Signal[string]
		progress  *core.Signal[float32]
		reordered *core.Signal[bool]
		showExtra *core.Signal[bool]
	)

	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		score = core.NewSignal(cx, 10)
		alertText = core.NewSignal(cx, "OK")
		progress = core.NewSignal(cx, float32(20))
		reordered = core.NewSignal(cx, false)
		showExtra = core.NewSignal(cx, false)

		return core.Canvas{
			TestID: "live-canvas",
			Style:  core.Style{Width: core.Pt(260), Height: core.Pt(160)},
			Draw: func(d *core.Drawing, _ core.Size) {
				scoreNode := core.CanvasNode{
					ID:        "score",
					Bounds:    core.Bounds{Origin: core.Point{X: 0, Y: 0}, Size: core.Size{Width: 120, Height: 24}},
					Role:      core.RoleStatus,
					Label:     "Score",
					ValueText: fmt.Sprintf("%d", score.Get()),
					Live:      core.LiveRegionPolite,
				}
				alertNode := core.CanvasNode{
					ID:        "alert",
					Bounds:    core.Bounds{Origin: core.Point{X: 0, Y: 28}, Size: core.Size{Width: 120, Height: 24}},
					Role:      core.RoleAlert,
					Label:     "System",
					ValueText: alertText.Get(),
					Live:      core.LiveRegionAssertive,
				}
				progressNode := core.CanvasNode{
					ID:     "progress",
					Bounds: core.Bounds{Origin: core.Point{X: 0, Y: 56}, Size: core.Size{Width: 120, Height: 24}},
					Role:   core.RoleProgressBar,
					Label:  "Download",
					Min:    0, Max: 100, Value: progress.Get(),
					Live: core.LiveRegionPolite,
				}
				silentNode := core.CanvasNode{
					ID:        "silent",
					Bounds:    core.Bounds{Origin: core.Point{X: 0, Y: 84}, Size: core.Size{Width: 120, Height: 24}},
					Role:      core.RoleText,
					Label:     "Static",
					ValueText: fmt.Sprintf("%d", score.Get()),
					Live:      core.LiveRegionNone,
				}

				if reordered.Get() {
					d.Node(alertNode)
					d.Node(scoreNode)
				} else {
					d.Node(scoreNode)
					d.Node(alertNode)
				}
				d.Node(progressNode)
				d.Node(silentNode)
				if showExtra.Get() {
					d.Node(core.CanvasNode{
						ID:        "extra",
						Bounds:    core.Bounds{Origin: core.Point{X: 0, Y: 112}, Size: core.Size{Width: 120, Height: 24}},
						Role:      core.RoleStatus,
						Label:     "Bonus",
						ValueText: "Active",
						Live:      core.LiveRegionPolite,
					})
				}
			},
		}
	}, nsgotest.Size(300, 200))

	snapshotNodes := func() []driver.CanvasNode {
		c := app.Find("id:live-canvas")
		if c.Drawing == nil {
			t.Fatal("live-canvas has nil Drawing")
		}
		return slices.Clone(c.Drawing.Nodes)
	}

	frame0 := snapshotNodes()
	// Initial mount (empty prev) must not emit spurious change announcements.
	if got := driver.CanvasLiveChanges(nil, frame0); len(got) != 0 {
		t.Fatalf("initial mount announcements = %+v, want none", got)
	}

	// Update polite score, assertive alert, numeric range progress, and silent node.
	app.Post(func() {
		score.Set(25)
		alertText.Set("Low battery")
		progress.Set(55)
	})
	app.Settle()
	frame1 := snapshotNodes()
	changes1 := driver.CanvasLiveChanges(frame0, frame1)
	want1 := []driver.CanvasLiveAnnouncement{
		{Index: 0, Text: "Score, 25", Live: driver.LiveRegionPolite},
		{Index: 1, Text: "System, Low battery", Live: driver.LiveRegionAssertive},
		{Index: 2, Text: "Download, 55", Live: driver.LiveRegionPolite},
	}
	if !slices.Equal(changes1, want1) {
		t.Fatalf("frame0->frame1 live changes = %+v, want %+v", changes1, want1)
	}

	// Reordering nodes and adding a new live node without changing existing text emits zero diffs.
	app.Post(func() {
		reordered.Set(true)
		showExtra.Set(true)
	})
	app.Settle()
	frame2 := snapshotNodes()
	if got := driver.CanvasLiveChanges(frame1, frame2); len(got) != 0 {
		t.Fatalf("reorder + new live node emitted unexpected changes: %+v", got)
	}

	// Updating score after reorder still tracks it by NodeID at its new index (1).
	app.Post(func() { score.Set(40) })
	app.Settle()
	frame3 := snapshotNodes()
	want3 := []driver.CanvasLiveAnnouncement{
		{Index: 1, Text: "Score, 40", Live: driver.LiveRegionPolite},
	}
	if got := driver.CanvasLiveChanges(frame2, frame3); !slices.Equal(got, want3) {
		t.Fatalf("post-reorder live changes = %+v, want %+v", got, want3)
	}
}

// TestCanvasNodeContractGeometryUpdatesAndHitTesting verifies that dynamic
// Bounds updates propagate to CanvasNode frames and that center-point
// activation fallback hits the updated coordinates across sibling nodes.
func TestCanvasNodeContractGeometryUpdatesAndHitTesting(t *testing.T) {
	var (
		boxA   *core.Signal[core.Bounds]
		boxB   *core.Signal[core.Bounds]
		clicks []core.Point
	)

	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		boxA = core.NewSignal(cx, core.Bounds{Origin: core.Point{X: 10, Y: 10}, Size: core.Size{Width: 60, Height: 30}})
		boxB = core.NewSignal(cx, core.Bounds{Origin: core.Point{X: 100, Y: 10}, Size: core.Size{Width: 80, Height: 40}})

		return core.Canvas{
			TestID: "chart",
			Style:  core.Style{Width: core.Pt(300), Height: core.Pt(200)},
			Draw: func(d *core.Drawing, _ core.Size) {
				d.Node(core.CanvasNode{
					ID:     "series-a",
					Bounds: boxA.Get(),
					Role:   core.RoleButton,
					Label:  "Series A",
				})
				d.Node(core.CanvasNode{
					ID:     "series-b",
					Bounds: boxB.Get(),
					Role:   core.RoleButton,
					Label:  "Series B",
				})
			},
			OnPress: func(ev core.PressEvent) {
				clicks = append(clicks, ev.Position)
			},
		}
	}, nsgotest.Size(320, 220))

	if got := app.Find("id:series-a").Frame; got != (core.Bounds{Origin: core.Point{X: 10, Y: 10}, Size: core.Size{Width: 60, Height: 30}}) {
		t.Fatalf("initial series-a frame = %+v", got)
	}

	app.AccessibilityAction("id:series-a", core.ActionActivate)
	app.AccessibilityAction("id:series-b", core.ActionActivate)

	// Move and resize both nodes and verify bounds + center-point activation follow.
	movedA := core.Bounds{Origin: core.Point{X: 40, Y: 80}, Size: core.Size{Width: 100, Height: 50}}
	movedB := core.Bounds{Origin: core.Point{X: 160, Y: 90}, Size: core.Size{Width: 120, Height: 60}}
	app.Post(func() {
		boxA.Set(movedA)
		boxB.Set(movedB)
	})
	app.Settle()

	if got := app.Find("id:series-a").Frame; got != movedA {
		t.Fatalf("updated series-a frame = %+v, want %+v", got, movedA)
	}
	if got := app.Find("id:series-b").Frame; got != movedB {
		t.Fatalf("updated series-b frame = %+v, want %+v", got, movedB)
	}

	app.AccessibilityAction("id:series-a", core.ActionActivate)
	app.AccessibilityAction("id:series-b", core.ActionActivate)

	wantClicks := []core.Point{
		{X: 40, Y: 25},   // initial series-a center (10+30, 10+15)
		{X: 140, Y: 30},  // initial series-b center (100+40, 10+20)
		{X: 90, Y: 105},  // moved series-a center (40+50, 80+25)
		{X: 220, Y: 120}, // moved series-b center (160+60, 90+30)
	}
	if !slices.Equal(clicks, wantClicks) {
		t.Fatalf("center-point fallback clicks = %+v, want %+v", clicks, wantClicks)
	}
}

// TestCanvasNodeContractDynamicLifecycleAndTeardown verifies dynamic node
// addition/removal, full Canvas unmount/remount clearing AccessibilityFocus and
// isolating handlers, and deterministic Scope.Cleanup teardown.
func TestCanvasNodeContractDynamicLifecycleAndTeardown(t *testing.T) {
	var (
		rootCleaned atomic.Int32
		mountPhase  *core.Signal[int]
		nodeIDs     *core.Signal[[]string]
		canvasRef1  core.Ref
		canvasRef2  core.Ref
		v1Actions   int
		v2Actions   int
	)

	// Registered before Start so it runs after Start's teardown closes the app.
	t.Cleanup(func() {
		if got := rootCleaned.Load(); got != 1 {
			t.Errorf("root Scope.Cleanup ran %d times on teardown, want 1", got)
		}
	})

	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		cx.Cleanup(func() { rootCleaned.Add(1) })
		mountPhase = core.NewSignal(cx, 1)
		nodeIDs = core.NewSignalFunc(cx, []string{"n1", "n2"}, slices.Equal)

		return core.View{
			Style: core.Style{Padding: core.All(8)},
			Children: []core.Node{
				core.Show{
					When: func() bool { return mountPhase.Get() == 1 },
					Then: func(*core.Scope) core.Node {
						return core.Canvas{
							TestID: "dynamic-canvas",
							Ref:    &canvasRef1,
							Style:  core.Style{Width: core.Pt(240), Height: core.Pt(140)},
							Draw: func(d *core.Drawing, _ core.Size) {
								for i, id := range nodeIDs.Get() {
									d.Node(core.CanvasNode{
										ID:     id,
										Bounds: core.Bounds{Origin: core.Point{X: 0, Y: core.Points(i * 30)}, Size: core.Size{Width: 120, Height: 24}},
										Role:   core.RoleButton,
										Label:  "Item " + id,
									})
								}
							},
							OnAccessibilityAction: func(core.CanvasActionEvent) { v1Actions++ },
						}
					},
				},
				core.Show{
					When: func() bool { return mountPhase.Get() == 2 },
					Then: func(*core.Scope) core.Node {
						return core.Canvas{
							TestID: "replacement-canvas",
							Ref:    &canvasRef2,
							Style:  core.Style{Width: core.Pt(240), Height: core.Pt(140)},
							Draw: func(d *core.Drawing, _ core.Size) {
								d.Node(core.CanvasNode{
									ID:     "n1",
									Bounds: core.Bounds{Origin: core.Point{X: 0, Y: 0}, Size: core.Size{Width: 120, Height: 24}},
									Role:   core.RoleButton,
									Label:  "Replaced n1",
								})
							},
							OnAccessibilityAction: func(core.CanvasActionEvent) { v2Actions++ },
						}
					},
				},
			},
		}
	}, nsgotest.Size(280, 180))

	if !app.Exists("id:n1") || !app.Exists("id:n2") {
		t.Fatal("initial canvas nodes n1 and n2 not found")
	}

	// Add n3 and remove n1 dynamically.
	app.Post(func() { nodeIDs.Set([]string{"n2", "n3"}) })
	app.Settle()
	if app.Exists("id:n1") {
		t.Fatal("removed canvas node n1 still exists")
	}
	if !app.Exists("id:n2") || !app.Exists("id:n3") {
		t.Fatal("updated canvas nodes n2 and n3 not found")
	}

	// Focus n2, then unmount the entire canvas: focus must clear and no nodes remain.
	app.Post(func() { canvasRef1.SetAccessibilityFocusNode("n2") })
	app.Settle()
	if app.AccessibilityFocus == nil || app.AccessibilityFocus.Node == nil || app.AccessibilityFocus.Node.NodeID() != "n2" {
		t.Fatalf("focus before canvas unmount = %+v, want n2", app.AccessibilityFocus)
	}

	app.Post(func() { mountPhase.Set(0) })
	app.Settle()
	if app.Exists("id:dynamic-canvas") || app.Exists("id:n2") || app.Exists("id:n3") {
		t.Fatal("unmounted canvas or its child nodes remained visible")
	}
	if app.AccessibilityFocus != nil {
		t.Fatalf("AccessibilityFocus persisted after canvas unmount: %+v", app.AccessibilityFocus)
	}

	// Remount a replacement canvas reusing node ID "n1": old handler must never fire.
	app.Post(func() { mountPhase.Set(2) })
	app.Settle()
	app.Post(func() { canvasRef2.SetAccessibilityFocusNode("n1") })
	app.Settle()
	if app.AccessibilityFocus == nil || app.AccessibilityFocus.Node == nil || app.AccessibilityFocus.Props.Label != "Replaced n1" {
		t.Fatalf("replacement canvas focus = %+v, want Replaced n1", app.AccessibilityFocus)
	}
	app.AccessibilityAction("id:n1", core.ActionActivate)
	if v1Actions != 0 || v2Actions != 1 {
		t.Fatalf("action counts after canvas replacement: v1=%d v2=%d, want 0 and 1", v1Actions, v2Actions)
	}
}
