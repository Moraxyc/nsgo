// Package logging writes NSGo's diagnostics at four levels.
//
// Set NSGO_LOG to debug, info, warn or error to choose the lowest level an
// app writes; info is the default. A platform that shows diagnostics in a
// log of its own installs a sink with SetSink, which receives each line
// with its level.
package logging

import (
	"fmt"
	"log"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
)

// Level is a diagnostic's severity.
type Level int32

const (
	Debug Level = iota
	Info
	Warn
	Error
)

// Sink receives each diagnostic its level lets through, formatted.
type Sink func(Level, string)

var (
	minimum   atomic.Int32
	sink      atomic.Pointer[Sink]
	obsMu     sync.Mutex
	observers atomic.Pointer[[]*Sink]
)

func init() {
	minimum.Store(int32(Info))
	if level, ok := ParseLevel(os.Getenv("NSGO_LOG")); ok {
		minimum.Store(int32(level))
	}
}

// ParseLevel reads debug, info, warn or error, ignoring case and spaces.
// The second result is false for any other string, including the empty one.
func ParseLevel(s string) (Level, bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "debug":
		return Debug, true
	case "info":
		return Info, true
	case "warn", "warning":
		return Warn, true
	case "error":
		return Error, true
	}
	return Info, false
}

// SetLevel sets the lowest level an app writes.
func SetLevel(level Level) { minimum.Store(int32(level)) }

// SetSink sends diagnostics to s instead of the standard logger. A nil s
// restores the standard logger. A platform calls it once, as the app starts.
func SetSink(s Sink) {
	if s == nil {
		sink.Store(nil)
		return
	}
	sink.Store(&s)
}

// AddObserver registers an additional listener that receives every diagnostic
// written through this package without displacing the primary Sink. It returns
// an idempotent function that removes the observer.
func AddObserver(s Sink) func() {
	if s == nil {
		return func() {}
	}
	p := &s
	obsMu.Lock()
	var next []*Sink
	if cur := observers.Load(); cur != nil {
		next = make([]*Sink, len(*cur)+1)
		copy(next, *cur)
		next[len(*cur)] = p
	} else {
		next = []*Sink{p}
	}
	observers.Store(&next)
	obsMu.Unlock()
	return func() {
		obsMu.Lock()
		defer obsMu.Unlock()
		cur := observers.Load()
		if cur == nil {
			return
		}
		idx := slices.Index(*cur, p)
		if idx < 0 {
			return
		}
		if len(*cur) == 1 {
			observers.Store(nil)
			return
		}
		next := make([]*Sink, 0, len(*cur)-1)
		next = append(next, (*cur)[:idx]...)
		next = append(next, (*cur)[idx+1:]...)
		observers.Store(&next)
	}
}

// Enabled reports whether an app writes a diagnostic at level.
func Enabled(level Level) bool { return level >= Level(minimum.Load()) }

// Debugf writes a diagnostic for the app's developer, such as a per-frame
// reading, when NSGO_LOG is debug or lower.
func Debugf(format string, args ...any) { output(Debug, format, args...) }

// Infof writes a diagnostic about what the app does, such as a lifecycle
// step, unless NSGO_LOG hides info.
func Infof(format string, args ...any) { output(Info, format, args...) }

// Warnf writes a diagnostic about a value the app ignores or corrects, such
// as an invalid property, unless NSGO_LOG is error.
func Warnf(format string, args ...any) { output(Warn, format, args...) }

// Errorf writes a diagnostic about a failure the app survives, such as a
// read that returns a default, at every level.
func Errorf(format string, args ...any) { output(Error, format, args...) }

func output(level Level, format string, args ...any) {
	if !Enabled(level) {
		return
	}
	var message string
	if len(args) == 0 && strings.IndexByte(format, '%') < 0 {
		message = format
	} else {
		message = fmt.Sprintf(format, args...)
	}
	if obs := observers.Load(); obs != nil {
		for _, p := range *obs {
			(*p)(level, message)
		}
	}
	if s := sink.Load(); s != nil {
		(*s)(level, message)
		return
	}
	log.Print(message)
}
