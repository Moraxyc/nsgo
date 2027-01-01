package contract_test

import (
	"slices"
	"sync"
	"testing"

	_ "github.com/nsgo-dev/nsgo"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestMain(m *testing.M) { nsgotest.Main(m) }

// Each contract lives in its own top-level test so single-app targets
// (iOS, tvOS, watchOS, Android, Web, HarmonyOS) run every contract in a fresh
// host process under `nsgo test -target <target> ./internal/testhost/testdata/contract`.

func TestBackendContractLifecycleAndDisposal(t *testing.T) {
	nsgotest.ContractLifecycleAndDisposal(t)
}

func TestBackendContractClippingAndHitTesting(t *testing.T) {
	nsgotest.ContractClippingAndHitTesting(t)
}

func TestBackendContractFocusAndUnmount(t *testing.T) {
	nsgotest.ContractFocusAndUnmount(t)
}

func TestBackendContractGesturesAndInput(t *testing.T) {
	nsgotest.ContractGesturesAndInput(t)
}

func TestBackendContractReturnInAReadonlyInput(t *testing.T) {
	nsgotest.ContractReturnInAReadonlyInput(t)
}

// A dialog's default action gets Return with a read-only field exactly when it does with an editable one, and never beside the field's submit.
func TestReturnInADialogsField(t *testing.T) {
	var (
		mu     sync.Mutex
		log    []string
		open   *core.Signal[bool]
		locked *core.Signal[bool]
		field  core.Ref
	)
	add := func(s string) {
		mu.Lock()
		log = append(log, s)
		mu.Unlock()
	}
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		open, locked = core.NewSignal(cx, false), core.NewSignal(cx, false)
		return core.View{Style: core.Style{FlexGrow: 1}, Children: []core.Node{
			base.Dialog{Open: open.Get, OnOpenChange: func(on bool, _ base.Reason) { open.Set(on) }, OnConfirm: func() { add("confirm") }, Children: []core.Node{
				base.Input{Ref: &field, TestID: "field", DefaultValue: "text", ReadonlyFunc: locked.Get, OnSubmit: func(s string) { add("submit " + s) },
					Style: core.Style{Width: core.Pt(200), Height: core.Pt(32)}},
			}},
		}}
	}, nsgotest.Size(320, 240))
	returns := func(readonly bool) []string {
		app.Post(func() { locked.Set(readonly); open.Set(true) })
		app.Settle()
		app.Post(field.Focus)
		app.Settle()
		if !app.Find("id:field").Focused {
			t.Fatalf("read-only %v: the field did not take the focus", readonly)
		}
		app.Key("enter")
		add("again")
		app.Key("enter")
		app.Post(func() { open.Set(false) })
		app.Settle()
		mu.Lock()
		defer mu.Unlock()
		got := log
		log = nil
		return got
	}
	editable, readonly := returns(false), returns(true)
	if want := []string{"submit text", "again", "confirm"}; !slices.Equal(editable, want) {
		t.Errorf("editable: two Returns ran %q, want %q", editable, want)
	}
	if !slices.Equal(readonly, editable) {
		t.Errorf("read-only: two Returns ran %q, want %q as an editable field", readonly, editable)
	}
}

func TestBackendContractAccessibilityParity(t *testing.T) {
	nsgotest.ContractAccessibilityParity(t)
}

func TestBackendContractDeterministicFallbacks(t *testing.T) {
	nsgotest.ContractDeterministicFallbacks(t)
}

func TestTextIMECorpusCJKPreeditCommitCancel(t *testing.T) {
	nsgotest.ContractTextIMECJKPreeditCommitCancel(t)
}

func TestTextIMECorpusEmojiAndZWJ(t *testing.T) {
	nsgotest.ContractTextIMEEmojiAndZWJ(t)
}

func TestTextIMECorpusRTLAndBiDi(t *testing.T) {
	nsgotest.ContractTextIMERTLAndBiDi(t)
}

func TestTextIMECorpusFocusLossMidComposition(t *testing.T) {
	nsgotest.ContractTextIMEFocusLossMidComposition(t)
}

func TestTextIMECorpusExternalValueUpdateMidComposition(t *testing.T) {
	nsgotest.ContractTextIMEExternalValueUpdateMidComposition(t)
}

func TestTextIMECorpusValueSetMidComposition(t *testing.T) {
	nsgotest.ContractTextIMEValueSetMidComposition(t)
}

func TestTextIMECorpusSelectionSetMidComposition(t *testing.T) {
	nsgotest.ContractTextIMESelectionSetMidComposition(t)
}

func TestTextIMECorpusWindowTeardownMidComposition(t *testing.T) {
	nsgotest.ContractTextIMEWindowTeardownMidComposition(t)
}
