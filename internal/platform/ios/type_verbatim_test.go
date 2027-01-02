//go:build ios && nsgotest

package ios

import (
	"fmt"
	"testing"
	"time"

	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestTypeKeepsTheTextGiven(t *testing.T) { checkTypedText(t, false) }

func TestTypeKeepsTheTextGivenMultiline(t *testing.T) { checkTypedText(t, true) }

// checkTypedText checks that Type leaves in a field the text it was given, whatever the software keyboard does to a user's: it corrects, capitalizes, and makes smart quotes and dashes and a period of two spaces, and put another word in place of many, as the keys of a test have no place on it. The field keeps its own traits, and the keyboard takes them again as the field takes the focus.
func checkTypedText(t *testing.T, multiline bool) {
	if OnTVForTest() {
		t.Skip("the iPhone and iPad software keyboard")
	}
	steps := []struct {
		texts []string
		caps  core.AutoCapitalize
	}{
		{texts: []string{"write a new test for it"}},
		{texts: []string{"add the env file"}},
		{texts: []string{"please check the numbers"}},
		{texts: []string{"omw to teh", " store"}},
		{texts: []string{`don't "say" it -- now...`}},
		{texts: []string{"one.  two  three"}},
		{texts: []string{"ab 12"}, caps: core.AutoCapitalizeCharacters},
		{texts: []string{"ada lovelace"}, caps: core.AutoCapitalizeWords},
	}
	values := make([]*core.Signal[string], len(steps))
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var fields []core.Node
		for i, s := range steps {
			values[i] = core.NewSignal(cx, "")
			fields = append(fields, core.Input{TestID: fmt.Sprint("field", i), Multiline: multiline, AutoCapitalize: s.caps, Value: values[i].Get, OnChange: values[i].Set,
				Style: core.Style{Height: core.Pt(32), Background: core.RGB(0xeeeeee)}})
		}
		return core.View{Style: core.Style{Padding: core.All(60), Gap: 4}, Children: fields}
	})
	for i, s := range steps {
		// The keyboard shifts for a capital some time after the field takes the focus.
		app.Focus(fmt.Sprint("id:field", i))
		time.Sleep(300 * time.Millisecond)
		want := ""
		for _, text := range s.texts {
			app.Type(fmt.Sprint("id:field", i), text)
			want += text
		}
		// The keyboard hands the last keys over some time after Type returns on a busy machine.
		var got string
		for start := time.Now(); got != want && time.Since(start) < 5*time.Second; {
			app.Post(func() { got = values[i].Get() })
			app.Settle()
		}
		if got != want {
			t.Errorf("typing %q left %q", want, got)
		}
	}

	correction := func(o objc.ID) int { return objc.Send[int](o, sel("autocorrectionType")) }
	var field, keyboard int
	app.Focus("id:field0")
	app.Settle()
	onMainSync(func() {
		for _, v := range runner.views {
			if v != nil && v.input != nil && v.input.focused {
				field, keyboard = correction(v.input.field), correction(keyboardImpl().Send(sel("textInputTraits")))
			}
		}
	})
	if field != 0 || keyboard != 0 {
		t.Errorf("after typing, the autocorrection of the field is %d and of the keyboard on its next focus %d, want 0, the default, for both", field, keyboard)
	}
}
