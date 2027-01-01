package widget

import (
	"context"
	"sync"
	"time"
)

// Intent is a run of one of nsgo.yaml's intents that has no link: Siri, the Shortcuts app, Spotlight or the Action button asks the app.
type Intent struct {
	// ID is the intent's id in nsgo.yaml.
	ID string
	// Values are the texts of its parameters, by name.
	Values map[string]string
	// Language is the one of the app's languages that the system shows it in, for an answer before the app has views.
	Language string
}

// intentTime is how long an intent may take: the system gives up on one after about half a minute.
const intentTime = 25 * time.Second

var intents struct {
	sync.Mutex
	answer func(context.Context, Intent) (string, error)
}

// OnIntent runs fn for each intent and gives its text back to the system, which shows it, says it and hands it to the shortcut's next action; an error shows as what went wrong. Set it in main, before nsgo.Run: iOS starts the app in the background for an intent, without its views. fn runs on a goroutine of its own, and ctx ends when the system stops waiting. Only iOS 16 and later runs intents; elsewhere fn is never called.
func OnIntent(fn func(ctx context.Context, in Intent) (string, error)) {
	intents.Lock()
	intents.answer = fn
	intents.Unlock()
	listenIntents()
}

// answerIntent runs the app's handler for in.
func answerIntent(in Intent) (string, error) {
	intents.Lock()
	fn := intents.answer
	intents.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), intentTime)
	defer cancel()
	type result struct {
		text string
		err  error
	}
	done := make(chan result, 1)
	go func() {
		text, err := fn(ctx, in)
		done <- result{text, err}
	}()
	select {
	case r := <-done:
		return r.text, r.err
	case <-ctx.Done():
		return "", ctx.Err()
	}
}
