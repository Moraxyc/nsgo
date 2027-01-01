package core

import (
	"fmt"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestCommitChecksBelongToTheirGraph(t *testing.T) {
	for _, checked := range []bool{false, true, false, true} {
		t.Run(fmt.Sprint(checked), func(t *testing.T) {
			t.Parallel()
			root := NewRoot(RootOptions{CheckCommits: checked})
			defer root.Dispose()
			tree := NewTree(root, ApproxTextEngine{})
			tree.Resize(Size{Width: 200, Height: 100}, Geometry{})
			tree.Mount(func(*Scope) Node {
				return View{Style: Style{Width: Pt(40), Height: Pt(20)}}
			})
			tree.Commit()
			// Deliberately bypass the dirty marks. Only this graph's full-layout diagnostic can find the missed width change.
			tree.view.children[0].style.Width = Pt(80)
			tree.changed = true
			defer func() {
				r := recover()
				if checked && (r == nil || !strings.Contains(fmt.Sprint(r), "commit")) {
					t.Errorf("checked graph missed an unmarked change: %v", r)
				} else if !checked && r != nil {
					t.Errorf("unchecked graph ran the diagnostic: %v", r)
				}
			}()
			tree.Commit()
		})
	}
}

func TestCommitChecksValidateMountBatchPayloads(t *testing.T) {
	root := NewRoot(RootOptions{CheckCommits: true})
	defer root.Dispose()
	tree := NewTree(root, ApproxTextEngine{})
	tree.Resize(Size{Width: 200, Height: 100}, Geometry{})
	tree.Mount(func(*Scope) Node {
		return View{Style: Style{Width: Pt(40), Height: Pt(20)}}
	})
	tree.Commit()

	// Inject a mismatched Kind/Payload command and confirm CheckCommits rejects the batch.
	tree.commands = append(tree.commands, driver.MountItem{
		Kind:    driver.ItemAlert,
		Payload: &driver.ScrollConfig{},
	})
	tree.changed = true
	defer func() {
		r := recover()
		if r == nil || !strings.Contains(fmt.Sprint(r), "invalid mount batch") {
			t.Fatalf("expected invalid mount batch panic, got %v", r)
		}
	}()
	tree.Commit()
}

type observedTestView struct {
	onScope func(*Scope)
	observe func(bool)
	build   func(*Scope) Node
}

func (v observedTestView) Render(cx *Scope) Node {
	if v.onScope != nil {
		v.onScope(cx)
	}
	cx.ObserveWork(v.observe)
	return v.build(cx)
}

func TestCheckCommitDoesNotChargeObserveWork(t *testing.T) {
	t.Parallel()
	root := NewRoot(RootOptions{CheckCommits: true})
	defer root.Dispose()
	tree := NewTree(root, ApproxTextEngine{})
	tree.Resize(Size{Width: 400, Height: 200}, Geometry{})

	colorA := NewSignal(root, RGB(0x112233))
	widthA := NewSignal(root, Pt(20))
	textB := NewSignal(root, "beta")

	var scopeA *Scope
	var eventsA, eventsB []bool
	tree.Mount(func(*Scope) Node {
		return View{
			Style: Style{Width: Pt(400), Height: Pt(200), Direction: Row},
			Children: []Node{
				observedTestView{
					onScope: func(cx *Scope) { scopeA = cx },
					observe: func(active bool) { eventsA = append(eventsA, active) },
					build: func(*Scope) Node {
						return View{
							StyleFunc: func() Style {
								return Style{
									Width: Pt(200), Height: Pt(100),
									FlexShrink: NoShrink, Overflow: Hidden,
									Background: colorA.Get(),
								}
							},
							Children: []Node{
								View{StyleFunc: func() Style {
									return Style{Width: widthA.Get(), Height: Pt(20)}
								}},
							},
						}
					},
				},
				observedTestView{
					observe: func(active bool) { eventsB = append(eventsB, active) },
					build: func(*Scope) Node {
						return View{
							Style: Style{Width: Pt(200), Height: Pt(100), FlexShrink: NoShrink, Overflow: Hidden},
							Children: []Node{
								Text{ContentFunc: textB.Get},
							},
						}
					},
				},
			},
		}
	})
	tree.Commit()

	// Non-layout mutation in scope A (needLayout = false in checkCommit).
	eventsA, eventsB = nil, nil
	colorA.Set(RGB(0x445566))
	tree.Commit()
	if len(eventsA) == 0 {
		t.Fatal("expected scope A to record work on color change")
	}
	if len(eventsB) != 0 {
		t.Fatalf("untouched scope B observed work on scope A color change: %v", eventsB)
	}

	// Layout-boundary mutation in scope A (needLayout = true in checkCommit).
	eventsA, eventsB = nil, nil
	widthA.Set(Pt(80))
	tree.Commit()
	if tree.layoutRuns == 0 {
		t.Fatal("expected scope A width change to trigger layout")
	}
	if len(eventsA) == 0 {
		t.Fatal("expected scope A to record work on layout change")
	}
	if len(eventsB) != 0 {
		t.Fatalf("untouched scope B observed work on scope A layout change: %v", eventsB)
	}

	// Direct checkCommit calls must not charge any scope, with or without layout.
	eventsA, eventsB = nil, nil
	tree.checkCommit(false)
	tree.checkCommit(true)
	if len(eventsA) != 0 || len(eventsB) != 0 {
		t.Fatalf("checkCommit invoked observers: A=%v B=%v", eventsA, eventsB)
	}

	// An observer already active when checkCommit enters is paused for the verification pass and resumed afterward.
	eventsA, eventsB = nil, nil
	end := scopeA.BeginWork()
	if end == nil {
		t.Fatal("expected BeginWork to activate scope A")
	}
	eventsA = nil
	tree.checkCommit(true)
	if len(eventsA) != 2 || eventsA[0] != false || eventsA[1] != true {
		t.Fatalf("active scope A during checkCommit = %v, want [false true]", eventsA)
	}
	if len(eventsB) != 0 {
		t.Fatalf("untouched scope B observed work during active checkCommit: %v", eventsB)
	}
	end()
	if tree.rt.activeWork != nil || tree.rt.workSuspended {
		t.Fatalf("work state not restored: active=%v suspended=%v", tree.rt.activeWork != nil, tree.rt.workSuspended)
	}

	// Work observation remains intact for subsequent commits after checkCommit.
	eventsA, eventsB = nil, nil
	textB.Set("beta updated")
	tree.Commit()
	if len(eventsB) == 0 {
		t.Fatal("expected scope B to record work after checkCommit")
	}
	if len(eventsA) != 0 {
		t.Fatalf("untouched scope A observed work on scope B change: %v", eventsA)
	}
}

func TestCheckCommitSkipsRegionsAndHiddenSubtreesAndCatchesBypassedMutations(t *testing.T) {
	t.Parallel()

	build := func(t *testing.T) (*Tree, *Signal[int], *Ref, *Ref, *Ref) {
		t.Helper()
		root := NewRoot(RootOptions{CheckCommits: true})
		t.Cleanup(root.Dispose)
		tree := NewTree(root, ApproxTextEngine{})
		tree.Resize(Size{Width: 400, Height: 300}, Geometry{})
		tick := NewSignal(root, 0)
		var rowRef, hiddenContainerRef, labeledRef Ref
		rows := []int{0, 1, 2, 3, 4}
		rowStyle := Style{Height: Pt(24), Background: RGB(0x223344)}
		tree.Mount(func(cx *Scope) Node {
			return View{
				Style: Style{Width: Pt(400), Height: Pt(300)},
				Children: []Node{
					View{
						Style: Style{Width: Pt(20), Height: Pt(20)},
						StyleFunc: func() Style {
							return Style{Background: RGB(uint32(0x112200 + tick.Get()%64))}
						},
					},
					Each(func() []int { return rows }, func(v int) any { return v }, func(cx *Scope, item func() int, _ func() int) Node {
						idx := item()
						var ref *Ref
						if idx == 2 {
							ref = &rowRef
						}
						var hidRef *Ref
						if idx == 1 {
							hidRef = &hiddenContainerRef
						}
						var lblRef *Ref
						if idx == 3 {
							lblRef = &labeledRef
						}
						return View{
							Ref:   ref,
							Style: rowStyle,
							Children: []Node{
								Text{Ref: lblRef, Content: fmt.Sprintf("row %d", idx), Label: fmt.Sprintf("label %d", idx), Style: Style{FontSize: 12}},
								View{
									Ref:   hidRef,
									Style: Style{Display: DisplayNone},
									Children: []Node{
										Text{Content: "collapsed detail", Style: Style{FontSize: 11}},
									},
								},
							},
						}
					}),
				},
			}
		})
		tree.Commit()
		return tree, tick, &rowRef, &hiddenContainerRef, &labeledRef
	}

	t.Run("NonLayoutCommitWithEachAndDisplayNoneSkipsLayout", func(t *testing.T) {
		tree, tick, _, _, _ := build(t)
		tick.Set(1)
		b := tree.Commit()
		if b == nil {
			t.Fatal("expected MountBatch on background color change")
		}
		if tree.layoutRuns != 0 {
			t.Fatalf("layoutRuns = %d on non-layout commit with Each + DisplayNone, want 0", tree.layoutRuns)
		}
	})

	expectMissedPanic := func(t *testing.T, fn func()) {
		t.Helper()
		defer func() {
			r := recover()
			if r == nil || !strings.Contains(fmt.Sprint(r), "commit missed") {
				t.Fatalf("expected commit missed panic, got %v", r)
			}
		}()
		fn()
	}

	t.Run("CatchesBypassedSharedStyleWidthMutation", func(t *testing.T) {
		tree, _, rowRef, _, _ := build(t)
		rowRef.n.style.Width = Pt(123)
		tree.changed = true
		expectMissedPanic(t, func() { tree.Commit() })
	})

	t.Run("CatchesBypassedSharedStyleBackgroundMutation", func(t *testing.T) {
		tree, _, rowRef, _, _ := build(t)
		rowRef.n.style.Background = RGB(0xff00ff)
		tree.changed = true
		expectMissedPanic(t, func() { tree.Commit() })
	})

	t.Run("CatchesBypassedDisplayNoneUnhideMutation", func(t *testing.T) {
		tree, _, _, hiddenContainerRef, _ := build(t)
		hiddenContainerRef.n.style.Display = DisplayFlex
		tree.changed = true
		expectMissedPanic(t, func() { tree.Commit() })
	})

	t.Run("CatchesBypassedPropsLabelMutation", func(t *testing.T) {
		tree, _, _, _, labeledRef := build(t)
		labeledRef.n.props.Label = "tampered"
		tree.changed = true
		expectMissedPanic(t, func() { tree.Commit() })
	})
}
