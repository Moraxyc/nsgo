package miniprogram

import "github.com/nsgo-dev/nsgo/internal/driver"

// alertShowsInput reports whether a mini program's showModal can show c's text
// field: action sheets (and alerts of more than two actions, which use
// showActionSheet) have no field, and mini-program modals have no password
// masking, so AlertInput.Secure shows the alert without its field.
func alertShowsInput(c *driver.AlertConfig) bool {
	return c != nil && c.Input != nil && !c.Input.Secure && !c.Sheet && len(c.Actions) <= 2
}

// modalAlertOptions builds the WeChat-shaped showModal option map for alert c
// and reports whether an editable input field is requested.
func modalAlertOptions(c *driver.AlertConfig, actions []driver.AlertAction, confirm, other int) (map[string]any, bool) {
	opts := map[string]any{
		"title":       c.Title,
		"content":     c.Message,
		"showCancel":  other >= 0,
		"confirmText": actions[confirm].Label,
	}
	if actions[confirm].Role == driver.AlertDestructive {
		opts["confirmColor"] = "#FA5151"
	}
	if other >= 0 {
		opts["cancelText"] = actions[other].Label
	}
	editable := alertShowsInput(c)
	if editable {
		opts["editable"] = true
		opts["placeholderText"] = c.Input.Placeholder
		// WeChat, QQ and Douyin show content inside the editable input box, so
		// place the starting value in content and fold Message into title when set.
		opts["content"] = c.Input.Value
		if c.Message != "" {
			if c.Title == "" {
				opts["title"] = c.Message
			} else {
				opts["title"] = c.Title + "\n" + c.Message
			}
		}
	}
	return opts, editable
}
