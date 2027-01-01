package harmonyos

import (
	"slices"

	"github.com/nsgo-dev/nsgo/desktop/locales"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/viewtree"
)

// harmonyAccess is the accessibility state sent to Index.ets in op "vp".
type harmonyAccess struct {
	label    string
	desc     string
	disabled bool
	level    string
	group    bool
}

// harmonyAccessOf maps ViewProps to ArkUI's accessibilityText,
// accessibilityDescription, enabled, accessibilityLevel and accessibilityGroup.
func harmonyAccessOf(p *driver.ViewProps) harmonyAccess {
	return harmonyAccessOfIn(p, "")
}

func harmonyAccessOfIn(p *driver.ViewProps, lang string) harmonyAccess {
	return harmonyAccessFor(p, lang, false)
}

func harmonyAccessFor(p *driver.ViewProps, lang string, covered bool) harmonyAccess {
	if p == nil {
		p = &driver.ZeroViewProps
	}
	m := locales.In(lang)
	desc := p.HelpText()
	say := func(state string) {
		if desc != "" {
			desc += m.SpokenSeparator()
		}
		desc += state
	}
	if cur := locales.CurrentState(lang, p.Current); cur != "" {
		say(cur)
	}
	if p.Invalid {
		say(m.StateInvalid())
	}
	level := "auto"
	group := false
	switch {
	case p.ElementsHidden || covered:
		level = "no-hide-descendants"
	case p.Accessible == driver.AccessibleNo:
		level = "no"
	case p.Accessible == driver.AccessibleYes || p.LabelFor != 0:
		level = "yes"
		group = true
	}
	return harmonyAccess{
		label:    p.Label,
		desc:     desc,
		disabled: p.Disabled,
		level:    level,
		group:    group,
	}
}

func touchParent(n *touchNode) *touchNode     { return n.parent }
func touchChildren(n *touchNode) []*touchNode { return n.children }

// newestModal returns the last visible modal in tree order, or nil.
func (s *touchScene) newestModal() *touchNode {
	if s == nil || s.modalCount == 0 {
		return nil
	}
	root := s.nodes[s.root]
	if root == nil {
		return nil
	}
	var modal *touchNode
	var find func(n *touchNode)
	find = func(n *touchNode) {
		if n == nil || n.viewStyle().Hidden {
			return
		}
		if n.kind == driver.KindModal {
			modal = n
		}
		for _, c := range n.children {
			find(c)
		}
	}
	find(root)
	return modal
}

// isAccessCovered reports whether node id is currently covered by a modal.
func (s *touchScene) isAccessCovered(id driver.NodeID) bool {
	if s == nil {
		return false
	}
	if n := s.nodes[id]; n != nil {
		return n.accessCovered
	}
	return false
}

// coverAccess updates which outermost nodes the newest visible modal covers
// and invokes onChange for every live node whose covered state changed.
func (s *touchScene) coverAccess(onChange func(id driver.NodeID, covered bool)) {
	if s == nil || (s.modalCount == 0 && len(s.accessCovers) == 0) {
		return
	}
	was := s.accessCovers
	s.accessCovers = nil
	if modal := s.newestModal(); modal != nil {
		viewtree.Covered(modal, touchParent, touchChildren, func(n *touchNode) {
			s.accessCovers = append(s.accessCovers, n)
		})
	}
	for _, n := range was {
		n.accessCovered = false
	}
	for _, n := range s.accessCovers {
		n.accessCovered = true
		if !slices.Contains(was, n) && onChange != nil {
			onChange(n.id, true)
		}
	}
	for _, n := range was {
		if !n.accessCovered && !n.deleted && onChange != nil {
			onChange(n.id, false)
		}
	}
}
