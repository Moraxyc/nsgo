//go:build android || nsgoandroidhost

package android

import (
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/engine"
)

// answerViewDrag queues an EventViewDrag carrying a request ID before returning
// to the pipe reader so ordering with later drag events is preserved while text
// replies stay free, and answers with extViewDragReply once the engine has
// decided the drop proposal.
func (s *surface) answerViewDrag(target *engine.Engine, from, request uint32, ev driver.Event) {
	answer := target.DispatchViewDragAsync(ev)
	go func() {
		timer := time.NewTimer(2 * time.Second)
		defer timer.Stop()
		select {
		case proposal := <-answer:
			s.sendViewDragReply(from, request, proposal)
		case <-timer.C:
		}
	}()
}

// sendViewDragReply writes extViewDragReply with the target surface, request
// ID and ViewDragProposal byte. A runtime without extended messages never asks.
func (s *surface) sendViewDragReply(surface, request uint32, proposal driver.ViewDragProposal) {
	_ = s.sendExtended(extViewDragReply, func(w *writer) {
		w.u32(surface)
		w.u32(request)
		w.byte(byte(proposal))
	})
}
