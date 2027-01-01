//go:build (nsgodev || nsgotest || nsgocheck) && !(js && wasm)

package nsgotest_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/audio/voice"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestVoiceOpenFromAnotherGoroutine(t *testing.T) {
	type outcome struct {
		err   error
		panic any
	}
	result := make(chan outcome, 1)
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return core.View{TestID: "open", Style: core.Style{Width: core.Pt(100), Height: core.Pt(40)}, OnPress: func(core.PressEvent) {
			go func() {
				var got outcome
				defer func() {
					got.panic = recover()
					result <- got
				}()
				var sess *voice.Session
				sess, got.err = voice.Open(cx, voice.Config{})
				if got.err == nil {
					sess.Close()
				}
			}()
		}}
	})
	app.Press("id:open")
	app.Settle()
	out := <-result
	if out.panic == nil {
		t.Fatalf("voice.Open from another goroutine returned %v, want a panic naming Scope.Post", out.err)
	}
	if msg := fmt.Sprint(out.panic); !strings.Contains(msg, "Scope.Post") {
		t.Fatalf("voice.Open from another goroutine panicked with %q, want a message naming Scope.Post", msg)
	}
}
