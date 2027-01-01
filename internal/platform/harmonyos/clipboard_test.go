package harmonyos

import (
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestClipsetArgs(t *testing.T) {
	tests := []struct {
		name     string
		item     driver.MountItem
		wantText string
		wantID   int
		wantHTML string
	}{
		{
			name:     "plain text only",
			item:     driver.MountItem{Kind: driver.ItemSetClipboard, Value: "hello"},
			wantText: "hello",
			wantID:   0,
			wantHTML: "",
		},
		{
			name:     "plain text with request id",
			item:     driver.MountItem{Kind: driver.ItemSetClipboard, Count: 7, Value: "hello"},
			wantText: "hello",
			wantID:   7,
			wantHTML: "",
		},
		{
			name:     "plain text and html",
			item:     driver.MountItem{Kind: driver.ItemSetClipboard, Count: 11, Value: "Hello", Payload: "<b>Hello</b>"},
			wantText: "Hello",
			wantID:   11,
			wantHTML: "<b>Hello</b>",
		},
		{
			name:     "empty html string",
			item:     driver.MountItem{Kind: driver.ItemSetClipboard, Count: 12, Value: "plain", Payload: ""},
			wantText: "plain",
			wantID:   12,
			wantHTML: "",
		},
		{
			name:     "non-string payload ignored",
			item:     driver.MountItem{Kind: driver.ItemSetClipboard, Count: 13, Value: "plain", Payload: 42},
			wantText: "plain",
			wantID:   13,
			wantHTML: "",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := clipsetArgs(&tc.item)
			if len(got) != 3 {
				t.Fatalf("len(clipsetArgs) = %d, want 3 (%v)", len(got), got)
			}
			text, okText := got[0].(string)
			id, okID := got[1].(int)
			html, okHTML := got[2].(string)
			if !okText || !okID || !okHTML {
				t.Fatalf("clipsetArgs types = [%T %T %T], want [string int string]", got[0], got[1], got[2])
			}
			if text != tc.wantText || id != tc.wantID || html != tc.wantHTML {
				t.Fatalf("clipsetArgs = (%q, %d, %q), want (%q, %d, %q)", text, id, html, tc.wantText, tc.wantID, tc.wantHTML)
			}
		})
	}
}
