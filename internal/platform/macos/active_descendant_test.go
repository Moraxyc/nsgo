//go:build darwin && !ios

package macos

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/ebitengine/purego/objc"
	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/engine"
	"github.com/nsgo-dev/nsgo/internal/platform/apple"
)

func TestNativeActiveDescendantAndControls(t *testing.T) {
	if os.Getenv("NSGO_TEST_ACTIVE_DESCENDANT_PROCESS") != t.Name() {
		cmd := exec.Command(os.Args[0], "-test.run=^"+t.Name()+"$", "-test.v", "-test.timeout=30s")
		cmd.Env = append(os.Environ(), "NSGO_TEST_ACTIVE_DESCENDANT_PROCESS="+t.Name())
		if out, err := cmd.CombinedOutput(); err != nil || !bytes.Contains(out, []byte("\nPASS\n")) {
			t.Fatalf("native active-descendant test (%v):\n%s", err, out)
		}
		return
	}
	onMain(func() {
		loadAppKit()
		announceName := apple.GoString(apple.Global(appKitPath, "NSAccessibilityAnnouncementRequestedNotification"))
		var announced []string
		prevAxPost := axPost
		axPost = func() func(element, name, info objc.ID) {
			return func(element, name, info objc.ID) {
				if apple.GoString(name) == announceName && info != 0 {
					if msg := info.Send(sel("objectForKey:"), apple.Global(appKitPath, "NSAccessibilityAnnouncementKey")); msg != 0 {
						announced = append(announced, apple.GoString(msg))
					}
				}
			}
		}
		defer func() { axPost = prevAxPost }()

		s := &surface{views: make([]*view, 8)}
		makeView := func(id driver.NodeID, props driver.ViewProps) *view {
			v := &view{id: id, kind: driver.KindView, surface: s, native: objc.ID(classView).Send(selNew)}
			s.views[id] = v
			views[v.native] = v
			v.setProps(&props)
			return v
		}
		freeView := func(v *view) {
			delete(views, v.native)
			s.views[v.id] = nil
			v.native.Send(selRelease)
		}

		listbox := makeView(1, driver.ViewProps{Role: driver.RoleListbox, Label: "Suggestions"})
		defer freeView(listbox)
		status := makeView(2, driver.ViewProps{Role: driver.RoleStatus, Label: "2 results"})
		defer freeView(status)
		opt0 := makeView(3, driver.ViewProps{Role: driver.RoleOption, Label: "Alpha"})
		defer freeView(opt0)
		opt1 := makeView(4, driver.ViewProps{Role: driver.RoleOption, Label: "Alpine"})
		defer freeView(opt1)

		// Standard View combobox trigger.
		trigger := makeView(5, driver.ViewProps{Role: driver.RoleCombobox, Label: "Fruit"})
		defer freeView(trigger)
		controls := []driver.NodeID{listbox.id, status.id}
		trigger.setProps(&driver.ViewProps{
			Role:             driver.RoleCombobox,
			Label:            "Fruit",
			ActiveDescendant: opt0.id,
			Controls:         &controls,
		})
		if got := trigger.native.Send(sel("accessibilityAttributeValue:"), apple.NSString(axAttrActiveElement)); got != opt0.native {
			t.Fatalf("view AXActiveElement = %v, want %v", got, opt0.native)
		}
		linked := trigger.native.Send(sel("accessibilityLinkedUIElements"))
		if objc.Send[int](linked, sel("count")) != 2 ||
			linked.Send(sel("objectAtIndex:"), 0) != listbox.native ||
			linked.Send(sel("objectAtIndex:"), 1) != status.native {
			t.Fatalf("view accessibilityLinkedUIElements did not preserve [listbox status]")
		}
		if len(announced) != 1 || announced[0] != "Alpha" {
			t.Fatalf("view announcements = %v, want [Alpha]", announced)
		}
		trigger.setProps(&driver.ViewProps{Role: driver.RoleCombobox, Label: "Fruit"})
		if got := trigger.native.Send(sel("accessibilityAttributeValue:"), apple.NSString(axAttrActiveElement)); got != 0 {
			t.Fatalf("cleared view AXActiveElement = %v, want 0", got)
		}
		if got := trigger.native.Send(sel("accessibilityLinkedUIElements")); objc.Send[int](got, sel("count")) != 0 {
			t.Fatalf("cleared view accessibilityLinkedUIElements count = %d, want 0", objc.Send[int](got, sel("count")))
		}

		// Both single-line and multiline inputs.
		for _, multiline := range []bool{false, true} {
			announced = nil
			field := &view{id: 6, kind: driver.KindInput, surface: s, native: objc.ID(classInput).Send(selNew), input: &input{}}
			s.views[6] = field
			views[field.native] = field
			field.setEditor(multiline, false)
			el := field.accessElement()

			field.setProps(&driver.ViewProps{
				Role:             driver.RoleCombobox,
				Label:            "Search",
				ActiveDescendant: opt0.id,
				Controls:         &controls,
			})
			if got := el.Send(sel("accessibilityAttributeValue:"), apple.NSString(axAttrActiveElement)); got != opt0.native {
				t.Errorf("multiline %v: AXActiveElement = %v, want %v", multiline, got, opt0.native)
			}
			linked := el.Send(sel("accessibilityLinkedUIElements"))
			if objc.Send[int](linked, sel("count")) != 2 ||
				linked.Send(sel("objectAtIndex:"), 0) != listbox.native ||
				linked.Send(sel("objectAtIndex:"), 1) != status.native {
				t.Errorf("multiline %v: accessibilityLinkedUIElements mismatch", multiline)
			}
			if len(announced) != 1 || announced[0] != "Alpha" {
				t.Errorf("multiline %v: announcements = %v, want [Alpha]", multiline, announced)
			}

			// Move active descendant to opt1.
			field.setProps(&driver.ViewProps{
				Role:             driver.RoleCombobox,
				Label:            "Search",
				ActiveDescendant: opt1.id,
				Controls:         &controls,
			})
			if got := el.Send(sel("accessibilityAttributeValue:"), apple.NSString(axAttrActiveElement)); got != opt1.native {
				t.Errorf("multiline %v: updated AXActiveElement = %v, want %v", multiline, got, opt1.native)
			}
			if len(announced) != 2 || announced[1] != "Alpine" {
				t.Errorf("multiline %v: announcements = %v, want [Alpha Alpine]", multiline, announced)
			}

			// Batch-level ItemAnnounce deduplication prevents double speaking.
			s.batchAnnounced = map[string]bool{"Alpha": true}
			field.setProps(&driver.ViewProps{
				Role:             driver.RoleCombobox,
				Label:            "Search",
				ActiveDescendant: opt0.id,
				Controls:         &controls,
			})
			s.batchAnnounced = nil
			if len(announced) != 2 {
				t.Errorf("multiline %v: duplicate announcement emitted: %v", multiline, announced)
			}

			// Clearing on popup close leaves zero stale refs and emits no announcement.
			field.setProps(&driver.ViewProps{Role: driver.RoleCombobox, Label: "Search"})
			if got := el.Send(sel("accessibilityAttributeValue:"), apple.NSString(axAttrActiveElement)); got != 0 {
				t.Errorf("multiline %v: cleared AXActiveElement = %v, want 0", multiline, got)
			}
			if got := el.Send(sel("accessibilityLinkedUIElements")); objc.Send[int](got, sel("count")) != 0 {
				t.Errorf("multiline %v: cleared accessibilityLinkedUIElements count = %d, want 0", multiline, objc.Send[int](got, sel("count")))
			}
			if len(announced) != 2 {
				t.Errorf("multiline %v: clearing emitted announcement: %v", multiline, announced)
			}

			delete(views, field.native)
			delete(views, field.input.field)
			delete(views, field.input.host)
			field.native.Send(selRelease)
			s.views[6] = nil
		}

		// Focused row-holding containers (RoleListbox, RoleTree) delegate AXFocusedUIElement
		// and AXFocused to their active descendant and post focused-element notifications
		// without moving keyboard firstResponder off the container.
		focusName := apple.GoString(apple.Global(appKitPath, "NSAccessibilityFocusedUIElementChangedNotification"))
		for _, role := range []driver.Role{driver.RoleListbox, driver.RoleTree} {
			rowRole := driver.RoleOption
			if role == driver.RoleTree {
				rowRole = driver.RoleTreeItem
			}
			announced = nil
			var focusedEvents []objc.ID
			axPost = func() func(element, name, info objc.ID) {
				return func(element, name, info objc.ID) {
					switch apple.GoString(name) {
					case focusName:
						focusedEvents = append(focusedEvents, element)
					case announceName:
						if info != 0 {
							if msg := info.Send(sel("objectForKey:"), apple.Global(appKitPath, "NSAccessibilityAnnouncementKey")); msg != 0 {
								announced = append(announced, apple.GoString(msg))
							}
						}
					}
				}
			}

			win := objc.ID(apple.Class("NSWindow")).Send(selAlloc).Send(sel("initWithContentRect:styleMask:backing:defer:"),
				apple.Rect(0, 0, 320, 240), uint(0), uint(2), false)
			win.Send(sel("setReleasedWhenClosed:"), false)
			holder := makeView(5, driver.ViewProps{Role: role, Label: "Rows", Focusable: true})
			r0 := makeView(6, driver.ViewProps{Role: rowRole, Label: "Row 1", NoFocus: true})
			r1 := makeView(7, driver.ViewProps{Role: rowRole, Label: "Row 2", NoFocus: true})
			holder.native.Send(selAddSubview, r0.native)
			holder.native.Send(selAddSubview, r1.native)
			win.Send(sel("contentView")).Send(selAddSubview, holder.native)
			if !objc.Send[bool](win, selMakeFirstResponer, holder.native) {
				t.Fatalf("role %v: failed to make holder firstResponder", role)
			}

			if got := win.Send(sel("accessibilityFocusedUIElement")); got != holder.native {
				t.Fatalf("role %v initial AXFocusedUIElement = %v, want holder %v", role, got, holder.native)
			}

			holder.setProps(&driver.ViewProps{Role: role, Label: "Rows", Focusable: true, ActiveDescendant: r0.id})
			if got := win.Send(sel("accessibilityFocusedUIElement")); got != r0.native {
				t.Fatalf("role %v active r0 AXFocusedUIElement = %v, want %v", role, got, r0.native)
			}
			if got := win.Send(sel("firstResponder")); got != holder.native {
				t.Fatalf("role %v firstResponder moved to %v, want holder %v", role, got, holder.native)
			}
			if !objc.Send[bool](r0.native, sel("isAccessibilityFocused")) || objc.Send[bool](holder.native, sel("isAccessibilityFocused")) {
				t.Fatalf("role %v isAccessibilityFocused: r0=%v holder=%v, want true/false", role,
					objc.Send[bool](r0.native, sel("isAccessibilityFocused")), objc.Send[bool](holder.native, sel("isAccessibilityFocused")))
			}
			if len(focusedEvents) != 1 || focusedEvents[0] != r0.native {
				t.Fatalf("role %v focus events after r0 = %v, want [%v]", role, focusedEvents, r0.native)
			}
			if len(announced) != 0 {
				t.Fatalf("role %v emitted duplicate announcement alongside focus event: %v", role, announced)
			}

			holder.setProps(&driver.ViewProps{Role: role, Label: "Rows", Focusable: true, ActiveDescendant: r1.id})
			if got := win.Send(sel("accessibilityFocusedUIElement")); got != r1.native {
				t.Fatalf("role %v active r1 AXFocusedUIElement = %v, want %v", role, got, r1.native)
			}
			if !objc.Send[bool](r1.native, sel("isAccessibilityFocused")) || objc.Send[bool](r0.native, sel("isAccessibilityFocused")) {
				t.Fatalf("role %v isAccessibilityFocused: r1=%v r0=%v, want true/false", role,
					objc.Send[bool](r1.native, sel("isAccessibilityFocused")), objc.Send[bool](r0.native, sel("isAccessibilityFocused")))
			}
			if len(focusedEvents) != 2 || focusedEvents[1] != r1.native {
				t.Fatalf("role %v focus events after r1 = %v, want [r0 r1]", role, focusedEvents)
			}

			holder.setProps(&driver.ViewProps{Role: role, Label: "Rows", Focusable: true})
			if got := win.Send(sel("accessibilityFocusedUIElement")); got != holder.native {
				t.Fatalf("role %v cleared AXFocusedUIElement = %v, want holder %v", role, got, holder.native)
			}
			if objc.Send[bool](r1.native, sel("isAccessibilityFocused")) {
				t.Fatalf("role %v cleared r1 isAccessibilityFocused = true, want false", role)
			}
			if len(focusedEvents) != 3 || focusedEvents[2] != holder.native {
				t.Fatalf("role %v focus events after clear = %v, want [r0 r1 holder]", role, focusedEvents)
			}

			win.Send(sel("close"))
			freeView(r1)
			freeView(r0)
			freeView(holder)
		}
	})
}

// TestListArrowKeysMoveVoiceOverFocus mounts a real base.List in an NSWindow,
// focuses the list, and verifies that arrowing through rows updates
// AXFocusedUIElement, AXFocused, and NSAccessibilityFocusedUIElementChangedNotification
// to each reached row while keeping keyboard firstResponder on the list (#7844).
func TestListArrowKeysMoveVoiceOverFocus(t *testing.T) {
	if os.Getenv("NSGO_TEST_ACTIVE_DESCENDANT_PROCESS") != t.Name() {
		cmd := exec.Command(os.Args[0], "-test.run=^"+t.Name()+"$", "-test.v", "-test.timeout=30s")
		cmd.Env = append(os.Environ(), "NSGO_TEST_ACTIVE_DESCENDANT_PROCESS="+t.Name())
		if out, err := cmd.CombinedOutput(); err != nil || !bytes.Contains(out, []byte("\nPASS\n")) {
			t.Fatalf("native list VoiceOver focus test (%v):\n%s", err, out)
		}
		return
	}
	onMain(func() {
		loadAppKit()
		focusName := apple.GoString(apple.Global(appKitPath, "NSAccessibilityFocusedUIElementChangedNotification"))
		var focusLabels []string
		prevAxPost := axPost
		axPost = func() func(element, name, info objc.ID) {
			return func(element, name, info objc.ID) {
				if apple.GoString(name) == focusName && element != 0 {
					if v := views[element]; v != nil {
						focusLabels = append(focusLabels, v.spokenLabel())
					}
				}
			}
		}
		defer func() { axPost = prevAxPost }()

		win := objc.ID(classWindow).Send(selAlloc).Send(sel("initWithContentRect:styleMask:backing:defer:"),
			apple.Rect(0, 0, 320, 240), uint(styleTitled), uint(2), false)
		win.Send(sel("setReleasedWhenClosed:"), false)
		s := newSurface(Options{Width: 320, Height: 240}, false)
		s.window = win
		win.Send(sel("setContentView:"), s.native)
		defer s.destroy()

		name := func(i int) string { return fmt.Sprintf("Row %d", i+1) }
		s.engine = engine.Start(s, func(cx *core.Scope) core.Node {
			return base.List{
				TestID:        "rows",
				Label:         "Rows",
				Count:         func() int { return 6 },
				Selection:     base.NewSelection(cx, false),
				RowLabel:      name,
				EstimatedSize: 32,
				Row: func(cx *core.Scope, row core.ListRow) core.Node {
					return core.Text{ContentFunc: func() string { return name(row.Index()) }}
				},
				Style:     core.Style{Width: core.Pt(320), Height: core.Pt(240)},
				ItemStyle: core.Style{Height: core.Pt(32)},
			}
		}, engine.Options{Size: driver.Size{Width: 320, Height: 240}, Environment: core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}})
		s.engine.Sync()
		s.applyQueued()

		var listView *view
		for _, v := range s.views {
			if v != nil && v.viewProps().TestID == "rows" {
				listView = v
				break
			}
		}
		if listView == nil {
			t.Fatal("base.List view not found")
		}
		listView.focus()
		if got := win.Send(sel("firstResponder")); got != listView.native {
			t.Fatalf("firstResponder = %v, want listView %v", got, listView.native)
		}
		s.engine.Sync()
		s.applyQueued()

		pressKey := func(key string) {
			t.Helper()
			deadline := time.Now().Add(3 * time.Second)
			for {
				for _, b := range s.keys {
					if b.Key == key {
						s.engine.Dispatch(driver.Event{Kind: driver.EventKey, Count: b.ID})
						s.engine.Sync()
						s.applyQueued()
						return
					}
				}
				if time.Now().After(deadline) {
					t.Fatalf("key binding %q not registered", key)
				}
				s.engine.Sync()
				s.applyQueued()
				time.Sleep(10 * time.Millisecond)
			}
		}

		for _, want := range []string{"Row 1", "Row 2"} {
			pressKey("down")
			focused := win.Send(sel("accessibilityFocusedUIElement"))
			fv := views[focused]
			if fv == nil || fv.spokenLabel() != want {
				got := ""
				if fv != nil {
					got = fv.spokenLabel()
				}
				t.Fatalf("after down AXFocusedUIElement = %q (%v), want %q", got, focused, want)
			}
			if !objc.Send[bool](focused, sel("isAccessibilityFocused")) {
				t.Fatalf("%q: isAccessibilityFocused = false, want true", want)
			}
			if !objc.Send[bool](focused, sel("isAccessibilitySelected")) {
				t.Fatalf("%q: isAccessibilitySelected = false, want true", want)
			}
			if got := win.Send(sel("firstResponder")); got != listView.native {
				t.Fatalf("after down firstResponder = %v, want listView %v", got, listView.native)
			}
		}
		if len(focusLabels) < 2 || focusLabels[len(focusLabels)-2] != "Row 1" || focusLabels[len(focusLabels)-1] != "Row 2" {
			t.Fatalf("focus notifications = %v, want trailing [Row 1 Row 2]", focusLabels)
		}
	})
}
