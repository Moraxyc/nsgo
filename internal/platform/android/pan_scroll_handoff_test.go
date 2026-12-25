package android

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/testhost"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestPanScrollHandoffCapabilityBitAndJavaSync(t *testing.T) {
	if capPanScrollHandoff == 0 || capPanScrollHandoff&(capPanScrollHandoff-1) != 0 {
		t.Fatalf("capPanScrollHandoff %d is not a single bit", capPanScrollHandoff)
	}
	if capPanScrollHandoff&(capFolderWrite|capNotificationImage) != 0 {
		t.Fatalf("capPanScrollHandoff %d collides with seventh capability bits", capPanScrollHandoff)
	}

	testhost.RequireSource(t)
	proto, err := os.ReadFile(filepath.Join("java", "dev", "oneo", "nsgo", "Protocol.java"))
	if err != nil {
		t.Fatal(err)
	}
	re := regexp.MustCompile(`CAP_PAN_SCROLL_HANDOFF\s*=\s*(\d+)`)
	m := re.FindSubmatch(proto)
	if m == nil || string(m[1]) != strconv.Itoa(capPanScrollHandoff) {
		t.Fatalf("Protocol.java CAP_PAN_SCROLL_HANDOFF = %q, want %d", m, capPanScrollHandoff)
	}

	viewBytes, err := os.ReadFile(filepath.Join("java", "dev", "oneo", "nsgo", "NsgoView.java"))
	if err != nil {
		t.Fatal(err)
	}
	view := string(viewBytes)

	if !regexp.MustCompile(`d\.writeByte\([^;]*Protocol\.CAP_PAN_SCROLL_HANDOFF[^;]*\);\s*(//[^\n]*\n\s*)*DynamicColors\.write\(getContext\(\), d\);`).MatchString(view) {
		t.Fatal("NsgoView.java does not advertise Protocol.CAP_PAN_SCROLL_HANDOFF on the seventh capability byte before DynamicColors.write")
	}
	if !regexp.MustCompile(`n\.scrollTarget\s*=\s*in\.readInt\(\);\s*int\s+handoffFlags\s*=\s*in\.readUnsignedByte\(\);\s*n\.panScrollHandoff\s*=\s*Protocol\.flag\(handoffFlags,\s*0\);\s*n\.panScrollHandoffUp\s*=\s*Protocol\.flag\(handoffFlags,\s*1\);`).MatchString(view) {
		t.Fatal("NsgoView.java props() does not read n.panScrollHandoff and n.panScrollHandoffUp immediately after n.scrollTarget")
	}
	for _, want := range []string{
		"findHandoffScroll(",
		"trackHandoffPan(",
		"handoffOwnsDisallow(",
		"handoffScroll.claimingDisallow",
		"dispatchHandoffScroll(",
		"afterDispatch(",
		"gestures.forget(n);",
		"gestures.forgetScroll(n.scroller);",
	} {
		if !strings.Contains(view, want) {
			t.Errorf("NsgoView.java missing expected handoff wiring %q", want)
		}
	}
}

func TestPanScrollHandoffEnvironmentCapabilities(t *testing.T) {
	for _, tc := range []struct {
		name    string
		seventh []byte
		want    bool
	}{
		{"legacy sixth byte only", []byte{capScrollTarget}, false},
		{"seventh byte folderWrite only", []byte{capScrollTarget, capFolderWrite}, false},
		{"seventh byte with panScrollHandoff", []byte{capScrollTarget, capFolderWrite | capPanScrollHandoff}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var w writer
			writeBaseEnvironment(&w, "en-US")
			w.byte(1)
			for range 4 {
				w.str("")
			}
			w.byte(capExtendedMessages)
			w.flags(false)
			w.str("")
			w.byte(0) // fourth
			w.byte(0) // fifth
			w.byte(0) // orientation
			w.byte(0) // accessibility
			w.byte(0) // other audio
			w.buf = append(w.buf, tc.seventh...)

			r := reader{w.buf}
			_, _, _ = readEnvironmentCapabilities(&r)
			_ = readFifthCapabilities(&r)
			_ = readInterfaceOrientation(&r)
			readAccessibilityFlags(&r, &driver.Environment{})
			_ = readAudioEnvironmentTail(&r)
			sixth := readSixthCapabilities(&r)
			seventh := readSeventhCapabilities(&r)
			if sixth&capScrollTarget == 0 {
				t.Fatalf("sixth = %d, want capScrollTarget", sixth)
			}
			if got := seventh&capPanScrollHandoff != 0; got != tc.want {
				t.Fatalf("seventh&capPanScrollHandoff = %v, want %v (seventh=%d)", got, tc.want, seventh)
			}
		})
	}
}

func TestWriteViewPropsPanScrollHandoffGated(t *testing.T) {
	propsFalse := driver.ViewProps{ScrollTarget: 42, PanScrollHandoff: false}
	propsTrue := driver.ViewProps{ScrollTarget: 42, PanScrollHandoff: true}
	propsBoth := driver.ViewProps{ScrollTarget: 42, PanScrollHandoff: true, PanScrollHandoffUp: true}

	var legacy, stOnly, modernFalse, modernTrue, modernBoth, handoffOnly writer
	writeViewPropsCaps(&legacy, &propsTrue, false, false)
	writeViewPropsCaps(&stOnly, &propsTrue, true, false)
	writeViewPropsCaps(&modernFalse, &propsFalse, true, true)
	writeViewPropsCaps(&modernTrue, &propsTrue, true, true)
	writeViewPropsCaps(&modernBoth, &propsBoth, true, true)
	writeViewPropsCaps(&handoffOnly, &propsTrue, false, true)

	if len(stOnly.buf) != len(legacy.buf)+4 {
		t.Fatalf("stOnly len = %d, want legacy (%d) + 4", len(stOnly.buf), len(legacy.buf))
	}
	if len(modernFalse.buf) != len(stOnly.buf)+1 {
		t.Fatalf("modernFalse len = %d, want stOnly (%d) + 1", len(modernFalse.buf), len(stOnly.buf))
	}
	if len(modernTrue.buf) != len(stOnly.buf)+1 {
		t.Fatalf("modernTrue len = %d, want stOnly (%d) + 1", len(modernTrue.buf), len(stOnly.buf))
	}
	if len(modernBoth.buf) != len(stOnly.buf)+1 {
		t.Fatalf("modernBoth len = %d, want stOnly (%d) + 1", len(modernBoth.buf), len(stOnly.buf))
	}
	if got := modernFalse.buf[len(stOnly.buf)]; got != 0 {
		t.Fatalf("encoded PanScrollHandoff=false = %d, want 0", got)
	}
	if got := modernTrue.buf[len(stOnly.buf)]; got != 1 {
		t.Fatalf("encoded PanScrollHandoff=true = %d, want 1", got)
	}
	if got := modernBoth.buf[len(stOnly.buf)]; got != 3 {
		t.Fatalf("encoded PanScrollHandoff+Up = %d, want 3", got)
	}
	if len(handoffOnly.buf) != len(legacy.buf)+1 || handoffOnly.buf[len(legacy.buf)] != 1 {
		t.Fatalf("handoffOnly len=%d tail=%v, want len %d tail 1", len(handoffOnly.buf), handoffOnly.buf[len(legacy.buf):], len(legacy.buf)+1)
	}
}

func TestCoreViewPanScrollHandoffMountsOnViewProps(t *testing.T) {
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return core.View{
			TestID:             "sheet-panel",
			PanScrollHandoff:   true,
			PanScrollHandoffUp: true,
			PanActivation:      core.PanActivation{ActiveOffsetY: 8, FailOffsetX: 12},
			OnPan:              func(core.PanEvent) {},
			Children: []core.Node{
				core.Scroll{
					Children: []core.Node{
						core.View{Style: core.Style{Height: core.Pt(800)}},
					},
				},
			},
		}
	})
	panel := app.Find("id:sheet-panel")
	if panel == nil {
		t.Fatal("sheet-panel not mounted")
	}
	if !panel.Props.PanScrollHandoff || !panel.Props.PanScrollHandoffUp {
		t.Fatalf("mounted sheet-panel PanScrollHandoff=%v PanScrollHandoffUp=%v, want both true", panel.Props.PanScrollHandoff, panel.Props.PanScrollHandoffUp)
	}
}

func TestPanScrollHandoffScrollingDriverCheck(t *testing.T) {
	runScrollCheck(t, "PanScrollHandoffCheck")
}

func TestPanScrollHandoffScrollsToTopBeforeDismissingSheet(t *testing.T) {
	panScrollHandoffNative(t)
}
