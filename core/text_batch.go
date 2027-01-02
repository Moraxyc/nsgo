package core

import (
	"sync"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/layout"
)

type measureBatchScratch struct {
	reqs []driver.TextMeasureRequest
	keys []measureBatchEntry
	seen map[measureBatchKey]struct{}
}

type layoutBatchScratch struct {
	boxes []Bounds
	reqs  []driver.TextLayoutRequest
}

const maxBatchScratchCap = 1024

var (
	measureBatchPool = sync.Pool{New: func() any { return &measureBatchScratch{} }}
	layoutBatchPool  = sync.Pool{New: func() any { return &layoutBatchScratch{} }}
)

func putMeasureBatchScratch(s *measureBatchScratch) {
	if cap(s.reqs) > maxBatchScratchCap {
		s.reqs = nil
	} else {
		clear(s.reqs)
		s.reqs = s.reqs[:0]
	}
	if cap(s.keys) > maxBatchScratchCap {
		s.keys = nil
	} else {
		s.keys = s.keys[:0]
	}
	if len(s.seen) > maxBatchScratchCap {
		s.seen = nil
	} else if s.seen != nil {
		clear(s.seen)
	}
	measureBatchPool.Put(s)
}

func putLayoutBatchScratch(s *layoutBatchScratch) {
	if cap(s.boxes) > maxBatchScratchCap {
		s.boxes = nil
	} else {
		s.boxes = s.boxes[:0]
	}
	if cap(s.reqs) > maxBatchScratchCap {
		s.reqs = nil
	} else {
		clear(s.reqs)
		s.reqs = s.reqs[:0]
	}
	layoutBatchPool.Put(s)
}

type measureBatchKey struct {
	hash  uint64
	width float32
	auto  bool
}

type measureBatchEntry struct {
	hash  uint64
	width Points
}

// batchMeasureTexts pre-measures dirty texts under root whose wrapping width
// can be resolved from their container chain, amortizing cross-thread text
// handoffs when the platform implements driver.TextBatcher. Any text whose
// final width differs during layout.Compute falls back cleanly to normal
// measurement without affecting layout results.
func (t *Tree) batchMeasureTexts(root *node, space Size, fill bool) {
	if t.textBatcher == nil || root == nil {
		return
	}
	sc := measureBatchPool.Get().(*measureBatchScratch)
	defer putMeasureBatchScratch(sc)
	reqs := sc.reqs[:0]
	keys := sc.keys[:0]
	seen := sc.seen
	enqueue := func(tn *textNode, width Points) {
		if !tn.resolved || t.measures.Has(tn.hash, width) {
			return
		}
		k := measureBatchKey{hash: tn.hash}
		if width.IsAuto() {
			k.auto = true
		} else {
			k.width = float32(width)
		}
		if seen == nil {
			seen = make(map[measureBatchKey]struct{}, 16)
		} else if _, dup := seen[k]; dup {
			return
		}
		p := tn.ensurePrepared()
		if p == nil {
			return
		}
		seen[k] = struct{}{}
		reqs = append(reqs, driver.TextMeasureRequest{Prepared: p, MaxWidth: width})
		keys = append(keys, measureBatchEntry{hash: tn.hash, width: width})
	}

	var collect func(n *node, parentInnerW float32, parentHasW, parentPassesW, forceSubtree, alsoAuto bool, overrideW float32, hasOverrideW bool)
	collect = func(n *node, parentInnerW float32, parentHasW, parentPassesW, forceSubtree, alsoAuto bool, overrideW float32, hasOverrideW bool) {
		if n.deleted {
			return
		}
		ls := n.Style()
		if ls.Display == layout.DisplayNone {
			return
		}
		isRoot := n == root
		if !isRoot && ls.Position == layout.PositionAbsolute {
			// Out-of-flow boxes only have a trivially predictable width when
			// sized in fixed points.
			if ls.Size.Width.Unit != layout.UnitPx {
				return
			}
			parentHasW = false
			parentPassesW = false
		}

		padL, _ := resolveLayoutLen(ls.Padding.Left, parentInnerW, parentHasW)
		padR, _ := resolveLayoutLen(ls.Padding.Right, parentInnerW, parentHasW)
		borderL, _ := resolveLayoutLen(ls.Border.Left, parentInnerW, parentHasW)
		borderR, _ := resolveLayoutLen(ls.Border.Right, parentInnerW, parentHasW)
		marginL, _ := resolveLayoutLen(ls.Margin.Left, parentInnerW, parentHasW)
		marginR, _ := resolveLayoutLen(ls.Margin.Right, parentInnerW, parentHasW)

		pbH := padL + padR + borderL + borderR
		gutterX := float32(0)
		if ls.Overflow.Y == layout.OverflowScroll {
			gutterX = ls.ScrollbarWidth
		}
		insetH := pbH + gutterX
		boxAdj := float32(0)
		if ls.BoxSizing == layout.ContentBox {
			boxAdj = pbH
		}

		minW, hasMinW := resolveLayoutLen(ls.MinSize.Width, parentInnerW, parentHasW)
		if hasMinW {
			minW += boxAdj
		}
		maxW, hasMaxW := resolveLayoutLen(ls.MaxSize.Width, parentInnerW, parentHasW)
		if hasMaxW {
			maxW += boxAdj
		}
		styleW, hasStyleW := resolveLayoutLen(ls.Size.Width, parentInnerW, parentHasW)
		if hasStyleW {
			styleW += boxAdj
		}

		var outerW float32
		hasOuterW := false
		switch {
		case isRoot && fill:
			outerW = float32(space.Width)
			hasOuterW = true
		case hasOverrideW:
			outerW = max(clampOptF32(overrideW, minW, hasMinW, maxW, hasMaxW), pbH)
			hasOuterW = true
		case hasStyleW:
			outerW = max(clampOptF32(styleW, minW, hasMinW, maxW, hasMaxW), pbH)
			hasOuterW = true
		case parentHasW && parentPassesW:
			avail := max(parentInnerW-(marginL+marginR), 0)
			outerW = max(clampOptF32(avail, minW, hasMinW, maxW, hasMaxW), pbH)
			hasOuterW = true
		}

		innerW := max(outerW-insetH, 0)
		if tn := n.text; tn != nil {
			if tn.noWrap {
				enqueue(tn, Auto)
			} else if tn.writingMode.IsVertical() {
				if alsoAuto {
					enqueue(tn, Auto)
				}
			} else {
				if alsoAuto {
					enqueue(tn, Auto)
				}
				if hasOuterW {
					enqueue(tn, Points(innerW))
				}
			}
			return
		}

		if !n.layoutDirty && !forceSubtree {
			return
		}
		widthChanged := hasOuterW && (n.lstate == nil || n.unroundedLayout().Size.Width != outerW)
		childForce := forceSubtree || widthChanged

		kids := n.flatChildren()
		if len(kids) == 0 {
			return
		}

		switch ls.Display {
		case layout.DisplayBlock, layout.DisplayFlowRoot:
			for _, c := range kids {
				if c.layoutDirty || childForce {
					collect(c, innerW, hasOuterW, hasOuterW, childForce, alsoAuto, 0, false)
				}
			}
		case layout.DisplayFlex:
			if ls.FlexDirection == layout.Column || ls.FlexDirection == layout.ColumnReverse {
				passesW := hasOuterW && ls.FlexWrap == layout.NoWrap
				for _, c := range kids {
					if c.layoutDirty || childForce {
						collect(c, innerW, hasOuterW, passesW, childForce, alsoAuto, 0, false)
					}
				}
				return
			}
			// Single-line Row: resolve flex-grow shares when all siblings have
			// definite widths (common for e.g. [Avatar] [MessageColumn FlexGrow:1]).
			var (
				rowGrowOK bool
				growTotal float32
				remW      float32
			)
			if hasOuterW && ls.FlexWrap == layout.NoWrap {
				gapW, _ := resolveLayoutLen(ls.Gap.Width, innerW, true)
				var (
					fixedSum float32
					inFlow   int
					ok       = true
				)
				for _, c := range kids {
					if c.deleted {
						continue
					}
					cs := c.Style()
					if cs.Display == layout.DisplayNone || cs.Position == layout.PositionAbsolute || cs.Position == layout.PositionFixed {
						continue
					}
					inFlow++
					mL, _ := resolveLayoutLen(cs.Margin.Left, innerW, true)
					mR, _ := resolveLayoutLen(cs.Margin.Right, innerW, true)
					fixedSum += mL + mR
					if cs.FlexGrow > 0 && (cs.FlexBasis.Unit == layout.UnitUnset || cs.FlexBasis.Unit == layout.UnitAuto || cs.FlexBasis.Unit == layout.UnitPx || cs.FlexBasis.Unit == layout.UnitPercent) {
						if bw, hasBW := resolveLayoutLen(cs.FlexBasis, innerW, true); hasBW {
							fixedSum += bw
						} else if sw, hasSW := resolveLayoutLen(cs.Size.Width, innerW, true); hasSW {
							fixedSum += sw
						}
						growTotal += cs.FlexGrow
						continue
					}
					if sw, hasSW := resolveLayoutLen(cs.Size.Width, innerW, true); hasSW {
						if cs.BoxSizing == layout.ContentBox {
							pL, _ := resolveLayoutLen(cs.Padding.Left, innerW, true)
							pR, _ := resolveLayoutLen(cs.Padding.Right, innerW, true)
							bL, _ := resolveLayoutLen(cs.Border.Left, innerW, true)
							bR, _ := resolveLayoutLen(cs.Border.Right, innerW, true)
							sw += pL + pR + bL + bR
						}
						fixedSum += sw
						continue
					}
					ok = false
					break
				}
				if ok && growTotal > 0 {
					if inFlow > 1 {
						fixedSum += gapW * float32(inFlow-1)
					}
					remW = max(innerW-fixedSum, 0)
					rowGrowOK = true
				}
			}
			for _, c := range kids {
				if !c.layoutDirty && !childForce {
					continue
				}
				var ow float32
				hasOW := false
				childAuto := alsoAuto
				if rowGrowOK {
					cs := c.Style()
					if cs.Display != layout.DisplayNone && cs.Position != layout.PositionAbsolute && cs.Position != layout.PositionFixed && cs.FlexGrow > 0 {
						base := float32(0)
						hasDefiniteBasis := false
						if bw, hasBW := resolveLayoutLen(cs.FlexBasis, innerW, true); hasBW {
							base = bw
							hasDefiniteBasis = true
						} else if sw, hasSW := resolveLayoutLen(cs.Size.Width, innerW, true); hasSW {
							base = sw
							hasDefiniteBasis = true
						}
						// When FlexBasis is auto, flexbox first probes the item's
						// max-content width (Auto) before resolving to its grown width.
						if !hasDefiniteBasis {
							childAuto = true
						}
						ow = base + remW*(cs.FlexGrow/growTotal)
						hasOW = true
					}
				}
				collect(c, innerW, hasOuterW, false, childForce, childAuto, ow, hasOW)
			}
		default:
			for _, c := range kids {
				if c.layoutDirty || childForce {
					collect(c, innerW, hasOuterW, false, childForce, alsoAuto, 0, false)
				}
			}
		}
	}

	parentHasW := fill || (space.Width > 0 && space.Width < attachmentSpace)
	collect(root, float32(space.Width), parentHasW, parentHasW, false, false, 0, false)
	sc.reqs, sc.keys, sc.seen = reqs, keys, seen
	if len(reqs) <= 1 {
		return
	}
	var sizes []Size
	var completed int
	if t.measures.Timing {
		started := time.Now()
		sizes, completed = t.textBatcher.MeasureBatch(reqs)
		t.measures.RecordTypeset(time.Since(started))
	} else {
		sizes, completed = t.textBatcher.MeasureBatch(reqs)
	}
	t.measures.Measures += uint64(completed)
	for i := 0; i < completed && i < len(sizes); i++ {
		t.measures.Put(keys[i].hash, keys[i].width, sizes[i])
	}
}

func resolveLayoutLen(l layout.Length, basis float32, hasBasis bool) (float32, bool) {
	switch l.Unit {
	case layout.UnitPx:
		return l.Value, true
	case layout.UnitPercent:
		if hasBasis {
			return basis * l.Value, true
		}
	}
	return 0, false
}

func clampOptF32(v, minV float32, hasMin bool, maxV float32, hasMax bool) float32 {
	if hasMax && v > maxV {
		v = maxV
	}
	if hasMin && v < minV {
		v = minV
	}
	return v
}

// batchLayoutTexts pre-lays out dirty text nodes under root that the upcoming
// emit walk will send, populating tn.pending so emitText reuses them without
// per-node cross-thread round-trips.
func (t *Tree) batchLayoutTexts(root *node) {
	if t.textBatcher == nil || root == nil {
		return
	}
	sc := layoutBatchPool.Get().(*layoutBatchScratch)
	defer putLayoutBatchScratch(sc)
	var nodesBuf [128]*node
	nodes := nodesBuf[:0]
	boxes := sc.boxes[:0]
	reqs := sc.reqs[:0]
	made := t.views.made

	var collect func(n *node)
	collect = func(n *node) {
		self := n.dirty || t.fullRound
		if !self && !n.dirtyKids {
			return
		}
		if self {
			if !n.created {
				made++
			}
			if tn := n.text; tn != nil && tn.resolved && tn.pending == nil &&
				(tn.resent || tn.box != tn.sentBox) &&
				!tn.fit && (tn.fitState == nil || tn.fitState.fitted == nil) {
				if box, ok := t.batchTextBox(tn); ok {
					if t.tryReuseSharedLayout(tn, box) {
						return
					}
					if p := tn.ensurePrepared(); p != nil {
						nodes = append(nodes, n)
						boxes = append(boxes, box)
						reqs = append(reqs, driver.TextLayoutRequest{Prepared: p, Size: box.Size})
					}
				}
			}
		}
		kids := n.nativeChildrenWith(t.hasStacked)
		for _, c := range kids {
			if !c.created && t.wouldHoldView(n, c, made) {
				continue
			}
			if c.dirty || c.dirtyKids || t.fullRound {
				collect(c)
			}
		}
	}
	collect(root)
	sc.boxes, sc.reqs = boxes, reqs
	t.applyLayoutBatch(nodes, boxes, reqs)
}

// batchLayoutFastTexts pre-lays out eligible fast-path text nodes in one batch
// before commitFastTexts emits them.
func (t *Tree) batchLayoutFastTexts(fast []*node) {
	if t.textBatcher == nil || len(fast) <= 1 {
		return
	}
	sc := layoutBatchPool.Get().(*layoutBatchScratch)
	defer putLayoutBatchScratch(sc)
	var nodesBuf [128]*node
	nodes := nodesBuf[:0]
	boxes := sc.boxes[:0]
	reqs := sc.reqs[:0]
	for _, n := range fast {
		tn := n.text
		if tn == nil || !tn.resolved || tn.pending != nil || (!tn.resent && tn.box == tn.sentBox) {
			continue
		}
		if tn.fit || (tn.fitState != nil && tn.fitState.fitted != nil) {
			continue
		}
		if box, ok := t.batchTextBox(tn); ok {
			if t.tryReuseSharedLayout(tn, box) {
				continue
			}
			if p := tn.ensurePrepared(); p != nil {
				nodes = append(nodes, n)
				boxes = append(boxes, box)
				reqs = append(reqs, driver.TextLayoutRequest{Prepared: p, Size: box.Size})
			}
		}
	}
	sc.boxes, sc.reqs = boxes, reqs
	t.applyLayoutBatch(nodes, boxes, reqs)
}

// batchTextBox computes the content box layoutText will lay tn out in when its
// required measurements are already cached, or reports false so layoutText runs
// individually.
func (t *Tree) batchTextBox(tn *textNode) (Bounds, bool) {
	box := tn.box
	if f := tn.alignV.fraction(); f > 0 {
		if !t.measures.Has(tn.hash, box.Size.Width) {
			return Bounds{}, false
		}
		if h := tn.size(box.Size.Width).Height; h < box.Size.Height {
			box.Origin.Y += f * (box.Size.Height - h)
			box.Size.Height = h
		}
	}
	if tn.noWrap {
		if !t.measures.Has(tn.hash, Auto) {
			return Bounds{}, false
		}
		box.Size.Width = max(box.Size.Width, ceil(tn.size(Auto).Width, t.ratio))
	}
	return box, true
}

func (t *Tree) tryReuseSharedLayout(tn *textNode, box Bounds) bool {
	if !t.canShareLayout(tn) {
		return false
	}
	shared := t.measures.LaidOut(tn.hash, box.Size, &tn.text, t.textColorAtDraw)
	if shared == nil {
		return false
	}
	text := &tn.text
	tn.noteLaidHit()
	tn.setLaid(box.Size, shared)
	tn.pending = &driver.TextContent{
		Text: text.Text, Layout: shared, Content: box, Style: text.Style, Spans: text.Spans, Shadow: text.Shadow,
		MaxLines: text.MaxLines, Ellipsize: text.Ellipsize,
	}
	return true
}

func (t *Tree) canShareLayout(tn *textNode) bool { return tn.shares() }

func (t *Tree) applyLayoutBatch(nodes []*node, boxes []Bounds, reqs []driver.TextLayoutRequest) {
	if len(reqs) <= 1 {
		return
	}
	var layouts []driver.TextLayout
	if t.measures.Timing {
		started := time.Now()
		layouts = t.textBatcher.LayoutBatch(reqs)
		t.measures.RecordTypeset(time.Since(started))
	} else {
		layouts = t.textBatcher.LayoutBatch(reqs)
	}
	for i, n := range nodes {
		if i >= len(layouts) || layouts[i] == nil {
			continue
		}
		tn := n.text
		text := &tn.text
		if sl, ok := layouts[i].(driver.SharedTextLayout); ok && t.canShareLayout(tn) {
			tn.noteLaidMiss(false)
			t.measures.PutLaid(tn.hash, boxes[i].Size, text, sl)
			tn.setLaid(boxes[i].Size, sl)
		}
		tn.pending = &driver.TextContent{
			Text: text.Text, Layout: layouts[i], Content: boxes[i], Style: text.Style, Spans: text.Spans, Shadow: text.Shadow,
			MaxLines: text.MaxLines, Ellipsize: text.Ellipsize,
		}
	}
}
