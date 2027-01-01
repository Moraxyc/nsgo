package harmonyos

import "github.com/nsgo-dev/nsgo/internal/driver"

// clipsetArgs returns the bridge.Call("clipset", ...) arguments for an
// ItemSetClipboard mount item: plain text, request id, and optional HTML
// (empty when unset).
func clipsetArgs(it *driver.MountItem) []any {
	return []any{it.Value, int(it.Count), it.HTML()}
}
