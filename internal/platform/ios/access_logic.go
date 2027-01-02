package ios

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/nsgo-dev/nsgo/desktop/locales"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

// This file builds on every system, so tests check UIKit's accessibility mapping on any host.

// headingLevel returns the UIAccessibilityTextAttributeHeadingLevel value ([1, 6]) for a levelled heading, or 0 for none.
func headingLevel(p *driver.ViewProps) int {
	if p.Role != driver.RoleHeader || p.Level <= 0 {
		return 0
	}
	return min(p.Level, 6)
}

// editorTraits adds the input's role and action traits onto the native editor's own traits.
func editorTraits(base uint64, p *driver.ViewProps, searchField, adjustable uint64) uint64 {
	if p.Role == driver.RoleSearchField {
		base |= searchField
	}
	if p.Role == driver.RoleSpinButton || p.HasAction(driver.ActionIncrement) || p.HasAction(driver.ActionDecrement) {
		base |= adjustable
	}
	return base
}

// spokenValue is the value VoiceOver reads: the value's text, else a range's percentage, then the checked, expanded, current, invalid and level states.
func spokenValue(p *driver.ViewProps) string {
	return spokenValueIn(p, "")
}

// spokenValueIn is spokenValue with any localized state words in lang.
func spokenValueIn(p *driver.ViewProps, lang string) string {
	var parts []string
	val := p.Value
	switch {
	case val.Text != "":
		parts = append(parts, val.Text)
	case val.IsRange() && !val.NoNow:
		parts = append(parts, fmt.Sprintf("%g%%", math.Round(float64((val.Now-val.Min)/(val.Max-val.Min)*100))))
	}
	return strings.Join(append(parts, spokenStatesIn(p, lang)...), locales.In(lang).SpokenSeparator())
}

// spokenStates are the states VoiceOver reads after a value, which UIKit has no traits for.
func spokenStates(p *driver.ViewProps) []string {
	return spokenStatesIn(p, "")
}

func spokenStatesIn(p *driver.ViewProps, lang string) []string {
	m := locales.In(lang)
	var parts []string
	switch p.Role {
	case driver.RoleCheckbox, driver.RoleSwitch, driver.RoleRadio, driver.RoleMenuItemCheckbox, driver.RoleMenuItemRadio:
		switch {
		case p.Indeterminate:
			parts = append(parts, m.StatePartiallyChecked())
		case p.Checked || p.Selected:
			parts = append(parts, "1")
		default:
			parts = append(parts, "0")
		}
	}
	if p.Level > 0 && p.Role != driver.RoleHeader {
		parts = append(parts, m.StateLevel(strconv.Itoa(p.Level)))
	}
	if p.Expandable {
		if p.Expanded {
			parts = append(parts, m.StateExpanded())
		} else {
			parts = append(parts, m.StateCollapsed())
		}
	}
	if cur := locales.CurrentState(lang, p.Current); cur != "" {
		parts = append(parts, cur)
	}
	// UIKit has no trait for it, so it is spoken, as a partial check is.
	if p.Invalid {
		parts = append(parts, m.StateInvalid())
	}
	return parts
}

// editorValue is what VoiceOver reads as an input's value: the editor's own, its text, then the input's value text when it differs, such as a multiple combobox's chosen items, and its states, such as a combobox's expanded state.
func editorValue(own string, p *driver.ViewProps) string {
	return editorValueIn(own, p, "")
}

func editorValueIn(own string, p *driver.ViewProps, lang string) string {
	var parts []string
	if own != "" {
		parts = append(parts, own)
	}
	if t := p.Value.Text; t != "" && t != own {
		parts = append(parts, t)
	}
	return strings.Join(append(parts, spokenStatesIn(p, lang)...), locales.In(lang).SpokenSeparator())
}

// activeDescendantAnnouncement returns the VoiceOver announcement text when
// activeID changes to a new mounted option whose label was not already spoken
// by an explicit ItemAnnounce in the same batch.
func activeDescendantAnnouncement(activeID, prevActiveID driver.NodeID, targetLabel string, batchAnnounced map[string]bool) string {
	if activeID == 0 || activeID == prevActiveID || targetLabel == "" || batchAnnounced[targetLabel] {
		return ""
	}
	return targetLabel
}

// treeOrderedChild describes a direct child view candidate for UIKit's
// accessibilityElements array.
type treeOrderedChild[ID comparable] struct {
	nodeID  driver.NodeID
	element ID
	visible bool
}

// treeOrderedElements builds a container's UIKit accessibilityElements list
// when order is a valid non-empty permutation of children's nodeIDs (matching
// driver.InTreeOrder), keeping visible hosted controls ahead of visible child
// subviews (including non-element container subviews so VoiceOver traverses
// into their accessible descendants). It returns (nil, false) when the
// container should delegate to super or return nil.
func treeOrderedElements[ID comparable](isElement, hasCustomNodes bool, hosted []ID, children []treeOrderedChild[ID], order []driver.NodeID) ([]ID, bool) {
	if isElement || hasCustomNodes || len(order) == 0 || len(order) != len(children) {
		return nil, false
	}
	byID := make(map[driver.NodeID]int, len(children))
	for i, c := range children {
		if _, dup := byID[c.nodeID]; dup {
			return nil, false
		}
		byID[c.nodeID] = i
	}
	out := make([]ID, 0, len(hosted)+len(children))
	out = append(out, hosted...)
	for _, id := range order {
		idx, ok := byID[id]
		if !ok {
			return nil, false
		}
		delete(byID, id)
		if children[idx].visible {
			out = append(out, children[idx].element)
		}
	}
	return out, true
}
