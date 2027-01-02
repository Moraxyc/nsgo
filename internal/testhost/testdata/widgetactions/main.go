// Command widgetactions verifies real presses of a system widget's buttons, whether the app runs or not.
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/nsgo-dev/nsgo"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/widget"
)

const id = "dev.nsgo.widgetactions"

var (
	mu     sync.Mutex
	viewed atomic.Bool
)

// record appends a line to the app's log, which outlives its processes, and returns how many presses it holds.
func record(format string, args ...any) int {
	mu.Lock()
	defer mu.Unlock()
	dir := core.AppDirs(id).Data
	if err := os.MkdirAll(dir, 0o755); err != nil {
		panic(err)
	}
	path := filepath.Join(dir, "presses.log")
	data, _ := os.ReadFile(path)
	data = fmt.Appendf(data, "%s pid=%d "+format+"\n", append([]any{time.Now().Format("15:04:05.000"), os.Getpid()}, args...)...)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		panic(err)
	}
	return strings.Count(string(data), " press ")
}

// row is one row of a list: its name and a button whose action only it has.
func row(i int, color uint32) widget.View {
	return widget.Row{Style: widget.Style{FillWidth: true, Gap: 8}, Children: []widget.View{
		widget.Text{Content: fmt.Sprintf("Row %d", i)},
		widget.Spacer{},
		widget.Button{Action: fmt.Sprintf("row/%d?#é", i), Style: widget.Style{Background: widget.RGB(color), Padding: core.All(6)}, Children: []widget.View{
			widget.Text{Content: "Press", Style: widget.Style{Color: widget.RGB(0xffffff)}}}},
	}}
}

func show(n int, last string) {
	head := widget.Text{Content: fmt.Sprintf("%d: %s", n, last)}
	small := widget.Column{Style: widget.Style{FillWidth: true, FillHeight: true, Gap: 6}, Children: []widget.View{head, row(1, 0xc02020), row(2, 0x208040)}}
	large := widget.Column{Style: widget.Style{FillWidth: true, FillHeight: true, Gap: 6}, Children: []widget.View{head,
		row(1, 0xc02020), row(2, 0x208040), row(3, 0x2040b0), row(4, 0x806020),
		widget.Button{Action: "slow", Style: widget.Style{Background: widget.RGB(0x602080), Padding: core.All(6)}, Children: []widget.View{
			widget.Text{Content: "Slow", Style: widget.Style{Color: widget.RGB(0xffffff)}}}},
	}}
	if err := widget.Update("actions", widget.Entry{View: small, Families: map[widget.Family]widget.View{widget.Large: large}}); err != nil {
		record("update failed: %v", err)
	}
}

func main() {
	show(record("main"), "started")
	widget.OnAction(func(p widget.ActivityPress) {
		n := record("press action=%s activity=%v view=%v", p.Action, p.Activity != nil, viewed.Load())
		if p.Action == "slow" {
			time.Sleep(20 * time.Second)
			record("slow ended")
		}
		show(n, p.Action)
	})
	nsgo.Run(func(cx *core.Scope) core.Node {
		viewed.Store(true)
		record("view")
		return core.View{Style: core.Style{Padding: core.All(48)}, Children: []core.Node{core.Text{Content: "Press the widget's buttons."}}}
	})
}
