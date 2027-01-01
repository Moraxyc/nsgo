package plot

import (
	"math"

	"github.com/nsgo-dev/nsgo/core"
)

// pose is what a mark's moves go between: its shape as the app gives it.
type pose[P any] interface {
	// lerp is the pose drawn t of the way from this one to to.
	lerp(to P, t float32) P
	same(other P) bool
}

// moveState is the pose a mark moves to and, while a move runs, the one it
// moves from.
type moveState[P any] struct {
	to, from    P
	has, moving bool
}

// moves is a mark's moves from one pose to the next with Motion.Update, as
// d3's transitions of a mark's attributes: the pose it draws, the one it
// moves from while a move runs, and how far that has gone, on the
// platform's frame clock. A change while a move runs moves on from where
// the mark is drawn then: the move stops, the platform tells how far it
// had gone, and the next one starts from the pose drawn there. The pose
// updates synchronously in a memo in the same pass as the scales, so each
// mark canvas records once per data update rather than once with stale
// values and again after a user effect.
type moves[P pose[P]] struct {
	cx       *core.Scope
	shown    *core.Memo[moveVersion[P]]
	progress *core.AnimatedValue
}

type moveVersion[P pose[P]] struct {
	seq   uint64
	state moveState[P]
}

// newMoves follows what read returns, moving to each new pose. sized says
// its poses are laid out for the plot's size, so a new size moves nothing.
func newMoves[P pose[P]](cx *core.Scope, plot *plotState, sized bool, read func() (P, bool)) *moves[P] {
	return watchMoves(cx, plot, sized, nil, read)
}

// newValueMoves follows a valuePose, showing an unmatched pose at once so
// an unkeyed row-count change does not start an empty move.
func newValueMoves(cx *core.Scope, plot *plotState, read func() (valuePose, bool)) *moves[valuePose] {
	return watchMoves(cx, plot, false, valuePose.unmatched, read)
}

// watchMoves tracks a pose synchronously in a memo so render bindings read
// the new pose (and started move) in the same pass as the scales, avoiding
// extra canvas recordings.
func watchMoves[P pose[P]](cx *core.Scope, plot *plotState, sized bool, jump func(P, P) bool, read func() (P, bool)) *moves[P] {
	type target struct {
		to   P
		has  bool
		size core.Size
	}
	type midPose struct {
		gen   uint64
		from  P
		ready bool
	}
	m := &moves[P]{cx: cx, progress: core.NewAnimatedValue(cx, 1)}
	done := core.NewSignal[uint64](cx, 0)
	mid := core.NewSignalFunc(cx, midPose{}, nil)

	var (
		hasTarget     bool
		lastTarget    target
		lastSize      core.Size
		cur           moveState[P]
		seq           uint64
		gen           uint64
		anim          *core.AnimationRun
		pendingTo     P
		pendingTiming core.TimingConfig
	)

	stopAnim := func() {
		if anim != nil {
			anim.Stop()
			anim = nil
		}
	}

	startAnim := func(animGen uint64, timing core.TimingConfig) {
		stopAnim()
		m.progress.Set(0)
		cx.Run(func() {
			cx.Untrack(func() {
				anim = cx.StartAnimation(core.Timing(m.progress, 1, timing), func(finished bool) {
					if finished && gen == animGen {
						anim = nil
						done.Set(animGen)
					}
				})
			})
		})
	}

	m.shown = core.NewMemoFunc(cx, func() moveVersion[P] {
		to, ok := read()
		next := target{to: to, has: ok}
		if sized {
			next.size = plot.size.Get()
		}
		doneGen := done.Get()
		midSnap := mid.Get()

		same := hasTarget && lastTarget.has == next.has &&
			(!next.has || lastTarget.size == next.size && lastTarget.to.same(next.to))

		if same {
			if midSnap.ready && midSnap.gen == gen {
				gen++
				animGen := gen
				cur = moveState[P]{to: pendingTo, from: midSnap.from, has: true, moving: true}
				seq++
				startAnim(animGen, pendingTiming)
				return moveVersion[P]{seq: seq, state: cur}
			}
			if cur.moving && doneGen == gen {
				cur.moving = false
				cur.from = cur.to
				seq++
			}
			return moveVersion[P]{seq: seq, state: cur}
		}

		resized := hasTarget && lastSize != next.size
		hasTarget = true
		lastTarget = next
		lastSize = next.size
		gen++
		curGen := gen

		if !next.has {
			if cur.moving {
				stopAnim()
				m.progress.Stop()
				m.progress.Set(1)
			}
			if cur.has {
				cur = moveState[P]{}
				seq++
			}
			return moveVersion[P]{seq: seq, state: cur}
		}

		timing := plot.updateTiming()
		if !cur.has || timing == nil || resized || jump != nil && jump(cur.to, next.to) {
			if cur.moving {
				stopAnim()
				m.progress.Stop()
				m.progress.Set(1)
			}
			cur = moveState[P]{to: next.to, has: true}
			seq++
			return moveVersion[P]{seq: seq, state: cur}
		}

		if !cur.moving {
			cur = moveState[P]{to: next.to, from: cur.to, has: true, moving: true}
			seq++
			startAnim(curGen, *timing)
			return moveVersion[P]{seq: seq, state: cur}
		}

		// Interrupt an in-flight move: stop it, read its displayed progress,
		// and start the next move from that interpolated pose.
		prevFrom, prevTo := cur.from, cur.to
		pendingTo = next.to
		pendingTiming = *timing
		stopAnim()
		m.progress.Stop()
		cx.Run(func() {
			cx.Untrack(func() {
				m.progress.Read(cx, func(t float64) {
					if gen == curGen {
						mid.Set(midPose{gen: curGen, from: prevFrom.lerp(prevTo, float32(t)), ready: true})
					}
				})
			})
		})
		return moveVersion[P]{seq: seq, state: cur}
	}, func(a, b moveVersion[P]) bool { return a.seq == b.seq })
	return m
}

// between is a place moving from from to to with the move that runs.
func (m *moves[P]) between(from, to float32) num { return lerpNum(m.progress, from, to) }

// now is what it draws.
func (m *moves[P]) now() moveState[P] { return m.shown.Get().state }

// left is how much of the move that runs is left, 0 at rest.
func (m *moves[P]) left() core.AnimatedNode {
	return core.Sub(core.Constant(1), m.progress)
}

// valuePose is the values a mark places along its scales, a few per row in
// the plot's units, what Motion.Update moves between, so that a new size
// moves nothing and a new domain moves the mark with the scales. Rows are
// stored flat (stride floats per row) to avoid per-row slice allocations.
// Rows are matched by key where keys holds one per row (a row's x on a
// linear scale), else by index; NaN is no value.
type valuePose struct {
	keys   []float64
	stride int
	data   []float64
}

func (p valuePose) numRows() int {
	if p.stride <= 0 {
		return 0
	}
	return len(p.data) / p.stride
}

func (p valuePose) row(i int) []float64 {
	off := i * p.stride
	return p.data[off : off+p.stride]
}

func (p valuePose) same(o valuePose) bool {
	if p.stride != o.stride || len(p.data) != len(o.data) || len(p.keys) != len(o.keys) {
		return false
	}
	for i, k := range p.keys {
		ok := o.keys[i]
		if k != ok && !(math.IsNaN(k) && math.IsNaN(ok)) {
			return false
		}
	}
	for i, v := range p.data {
		ov := o.data[i]
		if v != ov && !(math.IsNaN(v) && math.IsNaN(ov)) {
			return false
		}
	}
	return true
}

// unmatched reports whether no rows of p can match to's rows: unkeyed poses
// with different row counts, or a switch between keyed and unkeyed rows.
func (p valuePose) unmatched(to valuePose) bool {
	if p.keys == nil && to.keys == nil {
		return p.numRows() != to.numRows()
	}
	return p.keys == nil || to.keys == nil
}

// match is the row of p that row of to moves from, -1 for none: the row
// of its key, or of its index where rows have no keys and as many rows.
func (p valuePose) match(to valuePose) func(row int) int {
	if p.unmatched(to) {
		return func(int) int { return -1 }
	}
	if to.keys == nil {
		return func(row int) int { return row }
	}
	at := make(map[float64]int, len(p.keys))
	for i, k := range p.keys {
		if !math.IsNaN(k) {
			at[k] = i
		}
	}
	return func(row int) int {
		if row < len(to.keys) {
			if i, ok := at[to.keys[row]]; ok {
				return i
			}
		}
		return -1
	}
}

func (p valuePose) lerp(to valuePose, t float32) valuePose {
	from := p.match(to)
	f := float64(t)
	n := to.numRows()
	stride := to.stride
	data := make([]float64, len(to.data))
	copy(data, to.data)
	if p.stride == stride && stride > 0 {
		for row := range n {
			if i := from(row); i >= 0 {
				dstOff := row * stride
				srcOff := i * stride
				for j := range stride {
					a, b := p.data[srcOff+j], to.data[dstOff+j]
					if isFinite(a) && isFinite(b) {
						data[dstOff+j] = a + float64((b-a)*f)
					}
				}
			}
		}
	}
	return valuePose{keys: to.keys, stride: stride, data: data}
}
