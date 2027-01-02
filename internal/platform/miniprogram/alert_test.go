package miniprogram

import (
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestAlertShowsInputAndModalOptions(t *testing.T) {
	t.Run("plain-input-with-message-and-default-value", func(t *testing.T) {
		cfg := &driver.AlertConfig{
			ID:      1,
			Title:   "Rename",
			Message: "Name the trip",
			Input:   &driver.AlertInput{Value: "Trip", Placeholder: "Name", Required: true},
			Actions: []driver.AlertAction{{Label: "Cancel", Role: driver.AlertCancel}, {Label: "Save"}},
		}
		if !alertShowsInput(cfg) {
			t.Fatal("alertShowsInput = false, want true")
		}
		opts, editable := modalAlertOptions(cfg, cfg.Actions, 1, 0)
		if !editable {
			t.Fatal("editable = false, want true")
		}
		if got := opts["editable"]; got != true {
			t.Fatalf("editable opt = %v, want true", got)
		}
		if got := opts["title"]; got != "Rename\nName the trip" {
			t.Fatalf("title = %q, want %q", got, "Rename\nName the trip")
		}
		if got := opts["content"]; got != "Trip" {
			t.Fatalf("content = %q, want %q", got, "Trip")
		}
		if got := opts["placeholderText"]; got != "Name" {
			t.Fatalf("placeholderText = %q, want %q", got, "Name")
		}
		if got := opts["showCancel"]; got != true {
			t.Fatalf("showCancel = %v, want true", got)
		}
		if got := opts["confirmText"]; got != "Save" {
			t.Fatalf("confirmText = %q, want Save", got)
		}
		if got := opts["cancelText"]; got != "Cancel" {
			t.Fatalf("cancelText = %q, want Cancel", got)
		}
	})

	t.Run("message-without-title", func(t *testing.T) {
		cfg := &driver.AlertConfig{
			ID:      2,
			Message: "Enter nickname",
			Input:   &driver.AlertInput{Placeholder: "Nickname"},
			Actions: []driver.AlertAction{{Label: "OK"}},
		}
		opts, editable := modalAlertOptions(cfg, cfg.Actions, 0, -1)
		if !editable {
			t.Fatal("editable = false, want true")
		}
		if got := opts["title"]; got != "Enter nickname" {
			t.Fatalf("title = %q, want %q", got, "Enter nickname")
		}
		if got := opts["content"]; got != "" {
			t.Fatalf("content = %q, want empty", got)
		}
	})

	t.Run("secure-input-omits-editable-field", func(t *testing.T) {
		cfg := &driver.AlertConfig{
			ID:      3,
			Title:   "Unlock",
			Message: "Enter password",
			Input:   &driver.AlertInput{Value: "hunter2", Placeholder: "Password", Required: true, Secure: true},
			Actions: []driver.AlertAction{{Label: "Cancel", Role: driver.AlertCancel}, {Label: "Unlock"}},
		}
		if alertShowsInput(cfg) {
			t.Fatal("alertShowsInput = true for Secure input, want false")
		}
		opts, editable := modalAlertOptions(cfg, cfg.Actions, 1, 0)
		if editable {
			t.Fatal("editable = true for Secure input, want false")
		}
		if _, has := opts["editable"]; has {
			t.Fatalf("secure modal unexpectedly set editable: %+v", opts)
		}
		if got := opts["content"]; got != "Enter password" {
			t.Fatalf("content = %q, want message", got)
		}
	})

	t.Run("sheet-and-many-actions-omit-input", func(t *testing.T) {
		sheetCfg := &driver.AlertConfig{ID: 4, Title: "Share", Sheet: true, Input: &driver.AlertInput{}}
		if alertShowsInput(sheetCfg) {
			t.Fatal("alertShowsInput = true for Sheet, want false")
		}
		manyCfg := &driver.AlertConfig{
			ID:    5,
			Title: "Pick",
			Input: &driver.AlertInput{Value: "Trip"},
			Actions: []driver.AlertAction{
				{Label: "Cancel", Role: driver.AlertCancel},
				{Label: "Copy"},
				{Label: "Save"},
			},
		}
		if alertShowsInput(manyCfg) {
			t.Fatal("alertShowsInput = true for >2 actions, want false")
		}
	})
}
