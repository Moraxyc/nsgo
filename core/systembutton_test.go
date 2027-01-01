package core

import (
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// TestSystemButtonProps sends UIKit's button what its look needs: a symbol beside its icon, no room at its end, and semibold text for the large prominent one alone.
func TestSystemButtonProps(t *testing.T) {
	for name, c := range map[string]struct {
		button   SystemButton
		symbol   any
		flush    bool
		semibold bool
	}{
		"zero":            {SystemButton{Text: "Go"}, nil, false, false},
		"symbol":          {SystemButton{Text: "Share", Symbol: "square.and.arrow.up"}, "square.and.arrow.up", false, false},
		"flush":           {SystemButton{Text: "main", Variant: SystemButtonPlain, FlushEnd: true}, nil, true, false},
		"large":           {SystemButton{Text: "Later", Size: "large"}, nil, false, false},
		"prominent":       {SystemButton{Text: "Go", Variant: SystemButtonProminent}, nil, false, false},
		"large prominent": {SystemButton{Text: "Build", Variant: SystemButtonProminent, Size: "large"}, nil, false, true},
	} {
		c.button.TestID = "button"
		h := newHost(t, Size{Width: 300, Height: 300}, nil)
		h.tree.SetEnvironment(Environment{OS: OSIOS, Idiom: IdiomPhone})
		h.tree.Mount(func(*Scope) Node { return c.button })
		b := h.commit()
		id := h.find("button").id
		var props map[string]any
		for _, it := range b.Items {
			if it.Kind == driver.ItemNative && it.ID == id {
				props = it.Native().Props
			}
		}
		if props["symbol"] != c.symbol || props["flushEnd"] != c.flush || props["semibold"] != c.semibold {
			t.Errorf("%s: %v", name, props)
		}
	}
}
