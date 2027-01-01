package base_test

import (
	"bytes"
	"fmt"
	"log"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
)

// TestListRowTypePoolsByKindAndNoChurn verifies base.List forwards RowType to
// core.List so heterogeneous rows pool and recycle cells by kind without
// reuse-churn warnings.
func TestListRowTypePoolsByKindAndNoChurn(t *testing.T) {
	var logBuf bytes.Buffer
	oldOut := log.Writer()
	log.SetOutput(&logBuf)
	defer log.SetOutput(oldOut)

	kindOf := func(i int) any {
		if i%5 == 0 {
			return "header"
		}
		return "item"
	}
	built := map[any]int{}
	app := startDesktop(t, func(cx *core.Scope) core.Node {
		return base.List{
			TestID:        "typed-list",
			Count:         func() int { return 200 },
			EstimatedSize: 40,
			RowType:       kindOf,
			Row: func(cx *core.Scope, r core.ListRow) core.Node {
				rt := r.Type()
				built[rt]++
				if rt != kindOf(r.Index()) {
					t.Errorf("initial row %d got type %v, want %v", r.Index(), rt, kindOf(r.Index()))
				}
				return core.View{
					Style: core.Style{Height: core.Pt(40)},
					Children: []core.Node{
						core.Text{ContentFunc: func() string {
							i := r.Index()
							if kindOf(i) != rt {
								t.Errorf("reused cell of type %v bound to row %d of type %v", rt, i, kindOf(i))
							}
							return fmt.Sprintf("%v-%d", rt, i)
						}},
					},
				}
			},
			Style: core.Style{Height: core.Pt(240)},
		}
	})

	initialHeaders, initialItems := built["header"], built["item"]
	if initialHeaders == 0 || initialItems == 0 {
		t.Fatalf("expected both header and item cells built, got %v", built)
	}

	for range 12 {
		app.Scroll("id:typed-list", 300)
		app.Settle()
	}

	if built["header"] > 10 {
		t.Fatalf("built %d header cells (initial %d), expected typed reuse", built["header"], initialHeaders)
	}
	if built["item"] > 30 {
		t.Fatalf("built %d item cells (initial %d), expected typed reuse", built["item"], initialItems)
	}
	if out := logBuf.String(); strings.Contains(out, "while reusing") {
		t.Fatalf("unexpected reuse-churn warning: %q", out)
	}
}
