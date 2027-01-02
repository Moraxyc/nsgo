//go:build android || nsgoandroidhost

package android

import (
	"encoding/binary"
	"math"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// Send independent prepares first. The reader can shape those texts concurrently, then execute dependent measures or layouts in their original order. Old runtimes execute the same operations sequentially.
func (s *surface) pageText(measures []driver.TextMeasureRequest, layouts []driver.TextLayoutRequest, sizes []driver.Size, results []driver.TextLayout) int {
	if !s.textBatchCap.Load() || s.textCache == nil {
		return 0
	}
	total := len(measures) + len(layouts)
	if total == 0 {
		return 0
	}
	var (
		bodyArena [maxTextBatchOps * 16]byte
		prepArr   [maxTextBatchOps / 2]textBatchOp
		opsArr    [maxTextBatchOps]textBatchOp
		batchArr  [maxTextBatchOps]textBatchOp
	)
	capHint := min(total, maxTextBatchOps)
	seen := make(map[*preparedCacheEntry]bool, min(capHint, maxTextBatchOps/2))
	pending := make([]preparedText, 0, min(capHint, maxTextBatchOps/2))
	work := make([]preparedText, 0, capHint)
	indexes := make([]int, 0, capHint)
	var laid []*textLayout
	if layouts != nil {
		laid = make([]*textLayout, 0, capHint)
	}

	for start := 0; start < total; {
		clear(seen)
		pending = pending[:0]
		work = work[:0]
		indexes = indexes[:0]
		if layouts != nil {
			clear(laid)
			laid = laid[:0]
		}
		prep := prepArr[:0]
		ops := opsArr[:0]
		arenaOff := 0
		payload := 0
		next := total
		abort := false

		for i := start; i < total; i++ {
			var text driver.PreparedText
			if measures != nil {
				text = measures[i].Prepared
			} else {
				text = layouts[i].Prepared
			}
			p, ok := text.(preparedText)
			if !ok || p.s != s || !p.ready || p.entry == nil || p.entryFailed() || (layouts != nil && p.cut) {
				if measures != nil {
					next = i
					abort = true
					break
				}
				continue
			}
			if measures != nil {
				if size, found := s.textCache.lookupMeasure(p.entry, measures[i].MaxWidth); found {
					sizes[i] = size
					continue
				}
			}
			needPrep := !seen[p.entry] && p.entryNeedsPrepare()
			neededOps := 1
			if needPrep {
				neededOps = 2
			}
			if len(prep)+len(ops)+neededOps > maxTextBatchOps {
				next = i
				break
			}
			if needPrep && payload+len(p.entry.key) > maxMessage/2 {
				next = i
				if len(ops) == 0 {
					abort = true
				}
				break
			}
			id := p.entryID()
			if needPrep {
				payload += len(p.entry.key)
				seen[p.entry] = true
				pending = append(pending, p)
				prep = append(prep, textBatchOp{kind: textPrepare, body: encodePrepareOpBody(id, p.entry.key)})
			}
			work = append(work, p)
			indexes = append(indexes, i)
			if measures != nil {
				body := bodyArena[arenaOff : arenaOff+12]
				arenaOff += 12
				binary.BigEndian.PutUint32(body[0:4], id)
				binary.BigEndian.PutUint32(body[4:8], math.Float32bits(float32(measures[i].MaxWidth)))
				binary.BigEndian.PutUint32(body[8:12], p.owner)
				ops = append(ops, textBatchOp{kind: textMeasure, body: body})
			} else {
				l := &textLayout{s: s, id: s.ids.Add(1), owner: p.owner}
				laid = append(laid, l)
				body := bodyArena[arenaOff : arenaOff+16]
				arenaOff += 16
				binary.BigEndian.PutUint32(body[0:4], id)
				binary.BigEndian.PutUint32(body[4:8], l.id)
				layoutExtent := layouts[i].Size.Width
				if p.text.Style.WritingMode.IsVertical() {
					layoutExtent = layouts[i].Size.Height
				}
				binary.BigEndian.PutUint32(body[8:12], math.Float32bits(float32(layoutExtent)))
				binary.BigEndian.PutUint32(body[12:16], p.owner)
				ops = append(ops, textBatchOp{kind: textLayoutOp, body: body})
			}
		}
		if len(ops) == 0 {
			if abort {
				return next
			}
			start = next
			continue
		}
		batch := append(batchArr[:0], prep...)
		batch = append(batch, ops...)
		replies, err := s.requestTextBatch(batch)
		if err != nil {
			if isTransientTextError(err) {
				s.textCache.mu.Lock()
				for _, p := range pending {
					p.entry.maybeOnJava = true
				}
				s.textCache.mu.Unlock()
			}
			return start
		}
		for i, p := range pending {
			if replies[i].err == nil {
				s.releaseTargets(s.textCache.commitPrepared(p.entry))
			} else {
				s.textCache.mu.Lock()
				p.entry.failed = true
				s.textCache.mu.Unlock()
			}
		}
		for j, p := range work {
			i, reply := indexes[j], replies[len(prep)+j]
			if layouts != nil {
				if reply.err == nil {
					p.fillLayoutReply(laid[j], reply.bytes())
					results[i] = laid[j]
				}
				continue
			}
			if reply.err != nil {
				return i
			}
			size, ok := parseMeasureSize(reply.bytes())
			if !ok {
				return i
			}
			sizes[i] = size
			s.textCache.recordMeasure(p.entry, measures[i].MaxWidth, size)
		}
		if abort {
			return next
		}
		start = next
	}
	return total
}

func (s *surface) MeasureBatch(reqs []driver.TextMeasureRequest) ([]driver.Size, int) {
	sizes := make([]driver.Size, len(reqs))
	return sizes, s.pageText(reqs, nil, sizes, nil)
}

func (s *surface) LayoutBatch(reqs []driver.TextLayoutRequest) []driver.TextLayout {
	out := make([]driver.TextLayout, len(reqs))
	s.pageText(nil, reqs, nil, out)
	return out
}

func (o *overlay) MeasureBatch(reqs []driver.TextMeasureRequest) ([]driver.Size, int) {
	return o.s.MeasureBatch(reqs)
}

func (o *overlay) LayoutBatch(reqs []driver.TextLayoutRequest) []driver.TextLayout {
	return o.s.LayoutBatch(reqs)
}
