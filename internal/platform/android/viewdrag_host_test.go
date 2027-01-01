//go:build android || nsgoandroidhost

package android

import (
	"bufio"
	"os"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/engine"
)

type noopViewDragPlatform struct {
	core.ApproxTextEngine
	ids chan driver.NodeID
}

func (p *noopViewDragPlatform) Mount(b *driver.MountBatch) {
	for _, it := range b.Items {
		if it.Kind == driver.ItemEvents && it.Events.Has(driver.EventViewDrag) {
			select {
			case p.ids <- it.ID:
			default:
			}
		}
	}
}
func (*noopViewDragPlatform) RequestFrame()             {}
func (*noopViewDragPlatform) SubmitGPU(driver.GPUFrame) {}

// TestAnswerViewDragSendsExtendedProposal checks that answerViewDrag queries
// the engine asynchronously and writes extViewDragReply with the tree's
// Accept, Forbidden, and Cancel proposals.
func TestAnswerViewDragSendsExtendedProposal(t *testing.T) {
	pr, pw, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer pr.Close()
	defer pw.Close()

	s := &surface{out: pw}
	s.extendedMessages.Store(true)

	plat := &noopViewDragPlatform{ids: make(chan driver.NodeID, 1)}
	eng := engine.Start(plat, func(*core.Scope) core.Node {
		return core.View{Children: []core.Node{
			core.View{Style: core.Style{Height: core.Pt(40)}, DragValue: "film"},
			core.View{Style: core.Style{Height: core.Pt(40)},
				CanDrop: func(v any) bool { return v == "film" },
				OnDrop:  func(core.DragEvent) {}},
			core.View{Style: core.Style{Height: core.Pt(40)},
				CanDrop: func(any) bool { return false },
				OnDrop:  func(core.DragEvent) {}},
			core.View{Style: core.Style{Height: core.Pt(80)}},
		}}
	}, engine.Options{Size: driver.Size{Width: 200, Height: 200}})
	t.Cleanup(eng.Close)
	eng.Sync()
	srcID := <-plat.ids

	in := bufio.NewReader(pr)
	readReply := func() (surf, req uint32, prop driver.ViewDragProposal) {
		kind, payload, err := readMessage(in)
		if err != nil {
			t.Fatalf("readMessage: %v", err)
		}
		if kind != msgExtended || len(payload) != 10 || payload[0] != extViewDragReply {
			t.Fatalf("unexpected message kind=%d payload=%v", kind, payload)
		}
		r := reader{buf: payload[1:]}
		return r.u32(), r.u32(), driver.ViewDragProposal(r.byte())
	}

	eng.Dispatch(driver.Event{Kind: driver.EventViewDrag, ID: srcID, Phase: driver.GestureBegan, Point: driver.Point{X: 20, Y: 20}})
	cases := []struct {
		req  uint32
		y    driver.Points
		want driver.ViewDragProposal
	}{
		{1, 60, driver.ViewDragAccept},
		{2, 100, driver.ViewDragForbidden},
		{3, 160, driver.ViewDragCancel},
	}
	for _, tc := range cases {
		s.answerViewDrag(eng, 0, tc.req, driver.Event{
			Kind:  driver.EventViewDrag,
			ID:    srcID,
			Count: tc.req,
			Phase: driver.GestureChanged,
			Point: driver.Point{X: 20, Y: tc.y},
		})
		surf, req, prop := readReply()
		if surf != 0 || req != tc.req || prop != tc.want {
			t.Fatalf("reply = (surf=%d, req=%d, prop=%v), want (0, %d, %v)", surf, req, prop, tc.req, tc.want)
		}
	}
}
