// Package scroll holds core's programmatic scroll-command tracker. It belongs
// to core's reconciler subsystem and depends only on internal/driver, with no
// package initializers.
package scroll

import (
	"slices"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

const (
	// MaxPending bounds unacknowledged programmatic scrolls retained per
	// scrollable view when a backend drops or delays acknowledgements.
	MaxPending = 64
	// CompactCap is the backing-array capacity above which drained or mostly
	// drained pending slices are released or shrunk.
	CompactCap = 16
)

// Pending is one programmatic scroll command sent to the platform and not yet
// acknowledged in a scroll report.
type Pending struct {
	N        uint32
	To       bool
	Animated bool
	Point    driver.Point
	Before   driver.Point
}

// Tracker tracks a scrollable view's predicted offset and bounded backlog of
// unacknowledged programmatic scroll commands across uint32 sequence wraparound.
type Tracker struct {
	// Offset is the last reported offset with unacknowledged instant/relative
	// scroll commands replayed over it.
	Offset driver.Point
	// Epoch, when non-nil, is incremented whenever the tracker's offset or
	// pending command state changes so Tree.surfaceBounds can invalidate
	// cached page origins without scanning scroll views.
	Epoch *uint64
	// issued counts ItemScrollTo and ItemScrollBy commands sent; applied is the
	// latest sequence number acknowledged by the platform.
	issued  uint32
	applied uint32
	pending []Pending
	// cullTarget, when hasCullTarget is true, overrides Offset for culling
	// while a desktop Home/End jump or edge pin is mounting destination rows.
	cullTarget    driver.Point
	hasCullTarget bool
}

// CullOffset returns the scroll offset culling should observe: the pending
// edge target when set, otherwise Offset.
func (st *Tracker) CullOffset() driver.Point {
	if st.hasCullTarget {
		return st.cullTarget
	}
	return st.Offset
}

// SetCullTarget sets or clears the pending destination offset observed by
// culling before the native scroll view moves.
func (st *Tracker) SetCullTarget(p driver.Point, active bool) {
	st.cullTarget = p
	st.hasCullTarget = active
}

// Issued returns the latest issued command sequence number.
func (st *Tracker) Issued() uint32 { return st.issued }

// Applied returns the latest platform-acknowledged command sequence number.
func (st *Tracker) Applied() uint32 { return st.applied }

// PendingLen returns the number of unacknowledged scroll commands tracked.
func (st *Tracker) PendingLen() int { return len(st.pending) }

// Settled reports whether every issued scroll command has been acknowledged.
func (st *Tracker) Settled() bool { return len(st.pending) == 0 }

func (st *Tracker) bumpEpoch() {
	if st.Epoch != nil {
		*st.Epoch++
	}
}

// Issue records a programmatic scroll command sent to the platform.
func (st *Tracker) Issue(to, animated bool, p driver.Point) {
	st.bumpEpoch()
	st.issued++
	cmd := Pending{N: st.issued, To: to, Animated: animated, Point: p, Before: st.Offset}
	if len(st.pending) >= MaxPending {
		st.pending[0] = mergePending(st.pending[0], st.pending[1])
		copy(st.pending[1:], st.pending[2:])
		st.pending[len(st.pending)-1] = cmd
		// Keep the unacknowledged window well inside modular int32 half-space.
		if uint32(st.issued-st.applied) >= 1<<30 {
			st.applied = st.pending[0].N - 1
		}
	} else {
		st.pending = append(st.pending, cmd)
	}
	switch {
	case !to:
		st.Offset.X += p.X
		st.Offset.Y += p.Y
	case !animated:
		st.Offset = p
	}
}

// CancelLast undoes the most recently issued pending scroll when its unsent
// command is dropped before commit.
func (st *Tracker) CancelLast() {
	last := len(st.pending) - 1
	if last < 0 {
		return
	}
	st.Offset = st.pending[last].Before
	st.pending[last] = Pending{}
	st.pending = st.pending[:last]
	st.issued--
	st.bumpEpoch()
	if len(st.pending) == 0 && cap(st.pending) > CompactCap {
		st.pending = nil
	}
}

// Reset clears pending commands and resets sequence counters for a fresh
// native view epoch (such as Remount), leaving Offset intact.
func (st *Tracker) Reset() {
	clear(st.pending)
	st.pending = nil
	st.issued = 0
	st.applied = 0
	st.bumpEpoch()
}

// UpdateLastTo updates the target point of the most recent pending ScrollTo
// entry when an unsent ScrollTo is shifted by a pending ScrollBy before commit.
func (st *Tracker) UpdateLastTo(p driver.Point) bool {
	for k := len(st.pending) - 1; k >= 0; k-- {
		if st.pending[k].To {
			st.pending[k].Point = p
			st.bumpEpoch()
			return true
		}
	}
	return false
}

// LastTo returns the target point of the most recent unacknowledged ScrollTo
// command, if any.
func (st *Tracker) LastTo() (driver.Point, bool) {
	for _, v := range slices.Backward(st.pending) {
		if v.To {
			return v.Point, true
		}
	}
	return driver.Point{}, false
}

// HasAnimatedUpTo reports whether any unacknowledged command at or before
// serial applied is animated.
func (st *Tracker) HasAnimatedUpTo(applied uint32) bool {
	for i := range st.pending {
		if seqAtMost(st.pending[i].N, applied) && st.pending[i].Animated {
			return true
		}
	}
	return false
}

// Report records an offset reported by the platform after applying commands up
// to serial applied. Out-of-order reports preceding Applied or stale reports
// exceeding Issued are ignored and return false.
func (st *Tracker) Report(p driver.Point, applied uint32) bool {
	if seqBefore(applied, st.applied) || seqAfter(applied, st.issued) {
		return false
	}
	st.applied = applied
	k := 0
	for k < len(st.pending) && seqAtMost(st.pending[k].N, st.applied) {
		k++
	}
	st.compactPending(k)
	for i := range st.pending {
		s := &st.pending[i]
		s.Before = p
		switch {
		case !s.To:
			p.X += s.Point.X
			p.Y += s.Point.Y
		case !s.Animated:
			p = s.Point
		}
	}
	st.Offset = p
	st.bumpEpoch()
	return true
}

// ReplayVisible replays unacknowledged instant and relative scroll commands
// over the base offset before the first pending command, clamping instant
// ScrollTo targets via clampTo when provided.
func (st *Tracker) ReplayVisible(clampTo func(current, target driver.Point) driver.Point) driver.Point {
	if len(st.pending) == 0 {
		return st.Offset
	}
	p := st.pending[0].Before
	for _, cmd := range st.pending {
		switch {
		case !cmd.To:
			p.X += cmd.Point.X
			p.Y += cmd.Point.Y
		case !cmd.Animated && clampTo != nil:
			p = clampTo(p, cmd.Point)
		}
	}
	return p
}

// compactPending drops the first k acknowledged entries, zeroing vacated slots
// and shrinking oversized backing arrays so peak memory does not linger.
func (st *Tracker) compactPending(k int) {
	if k <= 0 {
		return
	}
	if k >= len(st.pending) {
		clear(st.pending)
		if cap(st.pending) > CompactCap {
			st.pending = nil
		} else {
			st.pending = st.pending[:0]
		}
		return
	}
	n := copy(st.pending, st.pending[k:])
	clear(st.pending[n:])
	st.pending = st.pending[:n]
	if cap(st.pending) > CompactCap && n <= CompactCap/2 {
		shrunk := make([]Pending, n)
		copy(shrunk, st.pending)
		st.pending = shrunk
	}
}

// seqBefore reports whether serial a precedes b in modular uint32 space.
func seqBefore(a, b uint32) bool { return int32(a-b) < 0 }

// seqAtMost reports whether serial a precedes or equals b in modular uint32 space.
func seqAtMost(a, b uint32) bool { return int32(a-b) <= 0 }

// seqAfter reports whether serial a follows b in modular uint32 space.
func seqAfter(a, b uint32) bool { return int32(a-b) > 0 }

// mergePending composes two consecutive unacknowledged scroll commands
// (a followed by b) into one entry with identical replay semantics over any
// platform-reported base offset, keeping a.Before and b.N.
func mergePending(a, b Pending) Pending {
	out := Pending{N: b.N, Before: a.Before}
	switch {
	case b.To && !b.Animated:
		out.To = true
		out.Point = b.Point
	case !b.To:
		switch {
		case !a.To:
			out.Point = driver.Point{X: a.Point.X + b.Point.X, Y: a.Point.Y + b.Point.Y}
		case !a.Animated:
			out.To = true
			out.Point = driver.Point{X: a.Point.X + b.Point.X, Y: a.Point.Y + b.Point.Y}
		default:
			out.Point = b.Point
		}
	default:
		// b is an animated ScrollTo (a replay no-op): preserve a's replay effect.
		out.To = a.To
		out.Animated = a.Animated
		if a.To && a.Animated {
			out.Point = b.Point
		} else {
			out.Point = a.Point
		}
	}
	return out
}
