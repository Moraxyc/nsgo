//go:build js && wasm

package harmonyos

import (
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/webstyle"
)

func TestInputOpSerializesSelectionAndCaretColorsAndResets(t *testing.T) {
	m := &mounter{views: map[driver.NodeID]*view{4: {id: 4, kind: driver.KindInput}}}
	opaque := driver.RGB(0x2563eb)
	translucent := driver.RGBA(0x2563eb, 0.4)
	red := driver.RGB(0xff0000)

	steps := []struct {
		name       string
		cfg        driver.InputConfig
		wantCaret  string
		wantSelect string
	}{
		{
			name:       "caret and opaque selection color",
			cfg:        driver.InputConfig{CaretColor: red, SelectionColor: opaque},
			wantCaret:  webstyle.Color(red),
			wantSelect: "rgba(37,99,235,0.2)",
		},
		{
			name:       "translucent selection color drives highlight and fallback caret",
			cfg:        driver.InputConfig{SelectionColor: translucent},
			wantCaret:  webstyle.Color(translucent),
			wantSelect: webstyle.Color(translucent),
		},
		{
			name:       "transparent selection color hides highlight and fallback caret",
			cfg:        driver.InputConfig{SelectionColor: driver.Transparent},
			wantCaret:  webstyle.Color(driver.Transparent),
			wantSelect: webstyle.Color(driver.Transparent),
		},
		{
			name:       "HideCaret hides caret while keeping selection highlight",
			cfg:        driver.InputConfig{CaretColor: red, SelectionColor: opaque, HideCaret: true},
			wantCaret:  webstyle.Color(driver.Transparent),
			wantSelect: "rgba(37,99,235,0.2)",
		},
		{
			name:       "reset back to platform defaults",
			cfg:        driver.InputConfig{},
			wantCaret:  "",
			wantSelect: "",
		},
	}

	for _, step := range steps {
		t.Run(step.name, func(t *testing.T) {
			m.input(4, &step.cfg)
			ops := opsNamed(t, m, "in")
			if len(ops) != 1 || len(ops[0]) != 29 {
				t.Fatalf("in ops = %v, want one 29-element op", ops)
			}
			if ops[0][27] != step.wantCaret || ops[0][28] != step.wantSelect {
				t.Errorf("in colors = (%v, %v), want (%q, %q)",
					ops[0][27], ops[0][28], step.wantCaret, step.wantSelect)
			}
		})
	}
}

func TestViewPropsOpSerializesTextSelectionColorsAndResets(t *testing.T) {
	m := &mounter{views: map[driver.NodeID]*view{
		2: {id: 2, kind: driver.KindView},
		3: {id: 3, kind: driver.KindText, parent: 2},
	}}
	b := &driver.MountBatch{}
	opaque := driver.RGB(0x2563eb)
	translucent := driver.RGBA(0x2563eb, 0.4)

	steps := []struct {
		name       string
		id         driver.NodeID
		props      driver.ViewProps
		wantArea   bool
		wantMode   float64
		wantResp   bool
		wantSelect string
		wantHandle string
	}{
		{
			name:     "selection area container",
			id:       2,
			props:    driver.ViewProps{SelectionArea: true},
			wantArea: true,
		},
		{
			name:       "selectable text with opaque SelectionColor",
			id:         3,
			props:      driver.ViewProps{Selectable: driver.SelectableOn, SelectionColor: opaque, Current: driver.AccessibilityCurrentPage},
			wantMode:   float64(driver.SelectableOn),
			wantSelect: "rgba(37,99,235,0.2)",
			wantHandle: webstyle.Color(opaque),
		},
		{
			name:       "selectable text with translucent SelectionColor",
			id:         3,
			props:      driver.ViewProps{Selectable: driver.SelectableOn, SelectionColor: translucent, Current: driver.AccessibilityCurrentPage},
			wantMode:   float64(driver.SelectableOn),
			wantSelect: webstyle.Color(translucent),
			wantHandle: webstyle.Color(opaque),
		},
		{
			name:       "selectable text with transparent SelectionColor hides highlight and handles",
			id:         3,
			props:      driver.ViewProps{Selectable: driver.SelectableOn, SelectionColor: driver.Transparent},
			wantMode:   float64(driver.SelectableOn),
			wantSelect: webstyle.Color(driver.Transparent),
			wantHandle: webstyle.Color(driver.Transparent),
		},
		{
			name:     "touch responder blocks selection",
			id:       2,
			props:    driver.ViewProps{SelectionArea: true, TouchResponder: true},
			wantArea: true,
			wantResp: true,
		},
		{
			name:       "reset back to platform defaults",
			id:         3,
			props:      driver.ViewProps{},
			wantMode:   float64(driver.SelectableAuto),
			wantSelect: "",
			wantHandle: "",
		},
	}

	for _, step := range steps {
		t.Run(step.name, func(t *testing.T) {
			p := step.props
			m.item(b, &driver.MountItem{Kind: driver.ItemViewProps, ID: step.id, ViewProps: &p})
			ops := opsNamed(t, m, "vp")
			if len(ops) != 1 || len(ops[0]) != 14 {
				t.Fatalf("vp ops = %v, want one 14-element op", ops)
			}
			vp := ops[0]
			if vp[9] != step.wantArea || vp[10] != step.wantMode || vp[11] != step.wantResp ||
				vp[12] != step.wantSelect || vp[13] != step.wantHandle {
				t.Errorf("vp selection fields = (%v, %v, %v, %v, %v), want (%v, %v, %v, %q, %q)",
					vp[9], vp[10], vp[11], vp[12], vp[13],
					step.wantArea, step.wantMode, step.wantResp, step.wantSelect, step.wantHandle)
			}
		})
	}

	// Changing language re-emits vp for Current views with selection fields intact.
	m.item(b, &driver.MountItem{
		Kind: driver.ItemViewProps,
		ID:   3,
		ViewProps: &driver.ViewProps{
			Selectable:     driver.SelectableOn,
			SelectionColor: opaque,
			Current:        driver.AccessibilityCurrentPage,
		},
	})
	_ = opsNamed(t, m, "vp")
	m.item(b, &driver.MountItem{Kind: driver.ItemDirection, Language: "zh-CN"})
	ops := opsNamed(t, m, "vp")
	if len(ops) != 1 || len(ops[0]) != 14 || ops[0][10] != float64(driver.SelectableOn) ||
		ops[0][12] != "rgba(37,99,235,0.2)" || ops[0][13] != webstyle.Color(opaque) {
		t.Fatalf("language change re-emitted vp = %v", ops)
	}
}
