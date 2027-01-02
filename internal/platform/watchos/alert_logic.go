package watchos

import (
	"fmt"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// watchAlerts tracks pending watchOS alerts keyed by AlertConfig.ID until
// Host.swift (or testSurface.Answer / AnswerInput) answers each one exactly once.
type watchAlerts struct {
	pending map[uint32]*driver.AlertConfig
}

func (a *watchAlerts) show(w *writer, cfg *driver.AlertConfig) {
	if a.pending == nil {
		a.pending = map[uint32]*driver.AlertConfig{}
	}
	a.pending[cfg.ID] = cfg
	if w != nil {
		w.alert(cfg)
	}
}

func (a *watchAlerts) actions(id uint32) ([]driver.AlertAction, bool) {
	cfg, ok := a.pending[id]
	if !ok {
		return nil, false
	}
	return cfg.Actions, true
}

// validateAnswer checks that alert id is pending and can be answered with
// index (and typed text when non-nil), returning the text to dispatch and
// whether the alert showed a text field.
func (a *watchAlerts) validateAnswer(id uint32, index int, typed *string) (string, bool, error) {
	cfg, ok := a.pending[id]
	if !ok {
		return "", false, fmt.Errorf("no alert %d shows", id)
	}
	if typed != nil && cfg.Input == nil {
		return "", false, fmt.Errorf("alert %d shows no text field", id)
	}
	if index < -1 || index >= len(cfg.Actions) {
		return "", false, fmt.Errorf("the alert has no button %d", index)
	}
	text := ""
	shown := cfg.Input != nil
	switch {
	case typed != nil:
		text = *typed
	case shown:
		text = cfg.Input.Value
	}
	if driver.AlertDisabled(cfg, index, text) {
		return "", false, fmt.Errorf("button %d of alert %d is disabled while its field is empty", index, id)
	}
	return text, shown, nil
}

func (a *watchAlerts) answer(id uint32, index int32, text string, finished bool, dispatch func(driver.Event)) bool {
	cfg, ok := a.pending[id]
	if !ok {
		return false
	}
	delete(a.pending, id)
	shown := finished && cfg.Input != nil
	if !shown {
		text = ""
	}
	if dispatch != nil {
		dispatch(driver.Event{Kind: driver.EventAlert, Count: id, Index: int(index), Text: text, Finished: shown})
	}
	return true
}
