package widget

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
)

func TestOnIntent(t *testing.T) {
	defer OnIntent(nil)
	OnIntent(func(_ context.Context, in Intent) (string, error) {
		if in.ID != "count" {
			return "", errors.New("unknown")
		}
		return "3 of " + in.Values["list"], nil
	})
	if text, err := answerIntent(Intent{ID: "count", Values: map[string]string{"list": "mail"}}); err != nil || text != "3 of mail" {
		t.Fatalf("answer = %q, %v", text, err)
	}
	if _, err := answerIntent(Intent{ID: "other"}); err == nil {
		t.Fatal("the error was lost")
	}
}

// TestIntentEnds checks that a handler that ignores its context does not keep the system waiting.
func TestIntentEnds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		defer OnIntent(nil)
		stop := make(chan struct{})
		OnIntent(func(context.Context, Intent) (string, error) { <-stop; return "late", nil })
		if text, err := answerIntent(Intent{}); text != "" || !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("answer = %q, %v", text, err)
		}
		close(stop)
	})
}
