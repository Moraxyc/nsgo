package nsgo

import (
	"errors"
	"testing"
)

func TestPerformanceMonitorOption(t *testing.T) {
	var o options
	PerformanceMonitor()(&o)
	if !o.platform.Monitor {
		t.Fatal("PerformanceMonitor() did not set platform.Monitor = true")
	}
}

// OnError feeds Run's backend options and NewView's host options alike.
func TestOnErrorOptionAppliesToRunAndNewView(t *testing.T) {
	sentinel := errors.New("boom")
	var got error
	fn := func(err error) { got = err }
	var o options
	OnError(fn)(&o)
	if o.platform.OnError == nil {
		t.Fatal("OnError() did not set the backend's OnError")
	}
	o.platform.OnError(sentinel)
	if got != sentinel {
		t.Fatalf("Run's OnError got %v, want %v", got, sentinel)
	}
	if o.onError == nil {
		t.Fatal("OnError() did not set NewView's OnError")
	}
	got = nil
	o.onError(sentinel)
	if got != sentinel {
		t.Fatalf("NewView's OnError got %v, want %v", got, sentinel)
	}
}

// OnStopped feeds NewView's host options.
func TestOnStoppedOption(t *testing.T) {
	sentinel := errors.New("stopped")
	var got error
	var o options
	OnStopped(func(err error) { got = err })(&o)
	h := viewHostOptions(o)
	if h.OnStopped == nil {
		t.Fatal("OnStopped() did not set NewView's OnStopped")
	}
	h.OnStopped(sentinel)
	if got != sentinel {
		t.Fatalf("NewView's OnStopped got %v, want %v", got, sentinel)
	}
}
