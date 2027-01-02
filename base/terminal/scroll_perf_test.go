package terminal

import (
	"errors"
	"fmt"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// scrollTo reports the scroll view at y, as the platform does while the user
// scrolls.
func (h *selectionTreeHarness) scrollTo(y float64) []*driver.MountBatch {
	v := h.ref.v
	content := v.content.GetUntracked()
	v.scrolled(core.ScrollEvent{
		Offset:      core.Point{Y: core.Points(y)},
		Size:        v.lastSize,
		ContentSize: core.Size{Width: v.lastSize.Width, Height: content},
	})
	commits, _ := h.drain()
	return commits
}

// TestScrollPerformance logs what a touchpad's scroll costs on a 1920x1080
// screen of colored CJK text: the engine's time of a frame that stays on a row
// and of one that comes to another, the canvases each records, and what
// drawing the recorded screen again takes the platform.
func TestScrollPerformance(t *testing.T) {
	h := newSelectionTreeHarness(t, nil, core.Size{Width: 1920, Height: 1080})
	v := h.ref.v
	var sb strings.Builder
	for r := range 400 {
		fmt.Fprintf(&sb, "\x1b[38;5;%dmRow%03d 中文滚动性能测试数据 0123456789 漢字かなカナ ABCDEFGHIJKLMNOPQRSTUVWXYZ\x1b[0m\r\n", 16+(r%200), r)
	}
	h.term.Feed([]byte(sb.String()))
	h.drain()

	const step = 4
	var within, across []time.Duration
	var bytes [2]uint64
	canvases := [2]int{}
	var last *driver.Drawing
	y := 100 * float64(v.cellH)
	h.scrollTo(y)
	row := h.top()
	for range 400 {
		y += step
		var m0, m1 runtime.MemStats
		runtime.ReadMemStats(&m0)
		start := time.Now()
		commits := h.scrollTo(y)
		took := time.Since(start)
		runtime.ReadMemStats(&m1)
		n, drawings := countCanvasItems(commits)
		for _, d := range drawings {
			if last == nil || len(d.Ops) > len(last.Ops) || len(d.Ops) > 100 {
				last = d
			}
		}
		i := 0
		if now := h.top(); now != row {
			row, i = now, 1
			across = append(across, took)
		} else {
			within = append(within, took)
		}
		canvases[i] += n
		bytes[i] += m1.TotalAlloc - m0.TotalAlloc
	}
	p50 := func(d []time.Duration) time.Duration { slices.Sort(d); return d[len(d)/2] }
	t.Logf("%dx%d cells, %d frames on a row: p50=%v, %d canvases, %d B a frame", v.cols, v.rows, len(within), p50(within), canvases[0], bytes[0]/uint64(len(within)))
	t.Logf("%d frames to another row: p50=%v, %d canvases, %d B a frame", len(across), p50(across), canvases[1], bytes[1]/uint64(len(across)))
	var draws []time.Duration
	for range 5 {
		start := time.Now()
		if _, err := nsgotest.Render(last, core.Size{Width: 1920, Height: 1080}, 2); errors.Is(err, nsgotest.ErrNoPlayer) {
			return
		} else if err != nil {
			t.Fatal(err)
		}
		draws = append(draws, time.Since(start))
	}
	t.Logf("drawing the screen again at 2x: p50=%v", p50(draws))
}

// top is the viewport's first row in the terminal.
func (h *selectionTreeHarness) top() int {
	h.term.mu.Lock()
	defer h.term.mu.Unlock()
	return int(h.term.term.Scrollbar().Offset)
}
