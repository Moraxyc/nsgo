package driver_test

import (
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestVerticalUpright(t *testing.T) {
	upright := []rune{'月', '華', '渡', '口', '（', '）', '「', '」', 'ー', '、', '。', 'あ', 'カ', '한'}
	for _, r := range upright {
		if !driver.VerticalUpright(r) {
			t.Errorf("VerticalUpright(%q / U+%04X) = false, want true", r, r)
		}
	}
	rotated := []rune{'A', 'z', '0', '9', ' ', '-', '(', ')', '.', ','}
	for _, r := range rotated {
		if driver.VerticalUpright(r) {
			t.Errorf("VerticalUpright(%q / U+%04X) = true, want false", r, r)
		}
	}
}

func TestVerticalRuns(t *testing.T) {
	s := "月華（ー）NSGo 2026渡口"
	runs := driver.VerticalRuns(s)
	want := []struct {
		text    string
		upright bool
	}{
		{"月華（ー）", true},
		{"NSGo 2026", false},
		{"渡口", true},
	}
	if len(runs) != len(want) {
		t.Fatalf("len(runs) = %d, want %d (%+v)", len(runs), len(want), runs)
	}
	for i, w := range want {
		got := s[runs[i].Start:runs[i].End]
		if got != w.text || runs[i].Upright != w.upright {
			t.Errorf("run[%d] = (%q, upright=%v), want (%q, upright=%v)", i, got, runs[i].Upright, w.text, w.upright)
		}
	}
}
