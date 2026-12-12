package main

import (
	"strings"
	"testing"
)

// single_instance: strict reaches the backend through the linker, and nsgo.yaml takes no other value.
func TestSingleInstanceStrict(t *testing.T) {
	const flag = "-X github.com/nsgo-dev/nsgo/internal/backend.singleInstance=strict"
	p := &project{Name: "App", ID: "com.example.app"}
	if flags := p.ldflags(); strings.Contains(flags, "singleInstance") {
		t.Errorf("ldflags %s set singleInstance for an app without single_instance", flags)
	}
	p.SingleInstance = "strict"
	if flags := p.ldflags(); !strings.Contains(flags, flag) {
		t.Errorf("ldflags %s lack %s", flags, flag)
	}

	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{"nsgo.yaml": "name: App\nsingle_instance: strict\n"})
	if p, err := load(dir); err != nil || p.SingleInstance != "strict" {
		t.Errorf("single_instance: strict loads as (%q, %v)", p.SingleInstance, err)
	}
	dir = t.TempDir()
	writeFiles(t, dir, map[string]string{"nsgo.yaml": "name: App\nsingle_instance: yes\n"})
	if _, err := load(dir); err == nil || !strings.Contains(err.Error(), "single_instance") {
		t.Errorf("single_instance: yes loads with %v, want an error naming single_instance", err)
	}
}
