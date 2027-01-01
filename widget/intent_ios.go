//go:build ios

package widget

import (
	"encoding/json"
	"sync"

	"github.com/ebitengine/purego"
)

var intentListening sync.Once

// listenIntents has the library report intents (widgets/Intents.swift), which it keeps until then: the one that started the app in the background waits for it.
func listenIntents() {
	intentListening.Do(func() {
		lib, err := kit()
		if err != nil {
			return
		}
		listen, err := purego.Dlsym(lib, "nsgo_intent_listen")
		if err != nil {
			return
		}
		var reply func(run int64, text string, failed int32)
		purego.RegisterLibFunc(&reply, lib, "nsgo_intent_answer")
		purego.SyscallN(listen, purego.NewCallback(func(run int64, id, values, language uintptr) {
			in := Intent{ID: cString(id), Language: cString(language)}
			_ = json.Unmarshal([]byte(cString(values)), &in.Values)
			go func() {
				text, err := answerIntent(in)
				if err != nil {
					reply(run, err.Error(), 1)
					return
				}
				reply(run, text, 0)
			}()
		}))
	})
}
