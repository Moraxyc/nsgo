package viewtree

import (
	"slices"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

type tabNode struct {
	id       driver.NodeID
	parent   *tabNode
	tabAfter driver.NodeID
	children []*tabNode
}

func walkTabTree(root *tabNode) []*tabNode {
	var out []*tabNode
	var walk func(n *tabNode)
	walk = func(n *tabNode) {
		out = append(out, n)
		for _, c := range n.children {
			walk(c)
		}
	}
	walk(root)
	return out
}

func tabNodeIDs(nodes []*tabNode) []driver.NodeID {
	out := make([]driver.NodeID, len(nodes))
	for i, n := range nodes {
		out[i] = n.id
	}
	return out
}

func orderTabNodes(views []*tabNode) []*tabNode {
	return TabOrder(views,
		func(n *tabNode) driver.NodeID { return n.id },
		func(n *tabNode) *tabNode { return n.parent },
		func(n *tabNode) driver.NodeID { return n.tabAfter },
	)
}

func addTabNode(parent *tabNode, id, tabAfter driver.NodeID) *tabNode {
	n := &tabNode{id: id, parent: parent, tabAfter: tabAfter}
	if parent != nil {
		parent.children = append(parent.children, n)
	}
	return n
}

func TestTabOrderWithoutTabAfter(t *testing.T) {
	root := addTabNode(nil, 1, 0)
	addTabNode(root, 2, 0)
	addTabNode(root, 3, 0)
	raw := walkTabTree(root)
	got := orderTabNodes(raw)
	if !slices.Equal(tabNodeIDs(got), []driver.NodeID{1, 2, 3}) {
		t.Fatalf("got %v, want [1 2 3]", tabNodeIDs(got))
	}
}

func TestTabOrderSplicesPopoverAfterTriggerChild(t *testing.T) {
	// root(1) -> before(2), trigger(3) -> label(4), after(5), popover(6, TabAfter=4) -> [pop1(7), pop2(8)]
	root := addTabNode(nil, 1, 0)
	addTabNode(root, 2, 0)
	trigger := addTabNode(root, 3, 0)
	addTabNode(trigger, 4, 0)
	addTabNode(root, 5, 0)
	pop := addTabNode(root, 6, 4)
	addTabNode(pop, 7, 0)
	addTabNode(pop, 8, 0)

	got := orderTabNodes(walkTabTree(root))
	want := []driver.NodeID{1, 2, 3, 4, 6, 7, 8, 5}
	if !slices.Equal(tabNodeIDs(got), want) {
		t.Fatalf("got %v, want %v", tabNodeIDs(got), want)
	}
}

func TestTabOrderNestedAndSharedPredecessorOverlays(t *testing.T) {
	// root(1) -> trigger(2), after(3), pop1(4, TabAfter=2) -> [p1a(5), inner(6)], pop2(7, TabAfter=2) -> [p2a(8)], pop3(9, TabAfter=6) -> [p3a(10)]
	root := addTabNode(nil, 1, 0)
	addTabNode(root, 2, 0)
	addTabNode(root, 3, 0)
	pop1 := addTabNode(root, 4, 2)
	addTabNode(pop1, 5, 0)
	addTabNode(pop1, 6, 0)
	pop2 := addTabNode(root, 7, 2)
	addTabNode(pop2, 8, 0)
	pop3 := addTabNode(root, 9, 6)
	addTabNode(pop3, 10, 0)

	got := orderTabNodes(walkTabTree(root))
	want := []driver.NodeID{1, 2, 4, 5, 6, 9, 10, 7, 8, 3}
	if !slices.Equal(tabNodeIDs(got), want) {
		t.Fatalf("got %v, want %v", tabNodeIDs(got), want)
	}
}

func TestTabOrderMissingAndCyclicTargetsPreserveAllViews(t *testing.T) {
	// Missing target falls back to the end in tree order; self-cycle and mutual cycle never drop or duplicate views.
	root := addTabNode(nil, 1, 0)
	addTabNode(root, 2, 0)
	missing := addTabNode(root, 3, 999)
	addTabNode(missing, 4, 0)
	self := addTabNode(root, 5, 6)
	addTabNode(self, 6, 0)
	cycA := addTabNode(root, 7, 10)
	addTabNode(cycA, 8, 0)
	cycB := addTabNode(root, 9, 8)
	addTabNode(cycB, 10, 0)

	raw := walkTabTree(root)
	got := orderTabNodes(raw)
	if len(got) != len(raw) {
		t.Fatalf("len(got) = %d, want %d (%v)", len(got), len(raw), tabNodeIDs(got))
	}
	want := []driver.NodeID{1, 2, 3, 4, 5, 6, 7, 8, 9, 10}
	if !slices.Equal(tabNodeIDs(got), want) {
		t.Fatalf("got %v, want %v", tabNodeIDs(got), want)
	}
}
