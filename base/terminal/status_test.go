package terminal

import (
	"encoding/base64"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestTerminalProgramStatusQueryReply(t *testing.T) {
	conn := newRecordingConn()
	term := protocolTerminal(t, Options{Conn: conn})
	term.Feed([]byte("\x1b]7501;?\x07"))
	want := "\x1b]7501;?:states=idle,working,done,blocked,error:kinds=permission,question,auth\x07"
	var got string
	deadline := time.Now().Add(5 * time.Second)
	for got != want && time.Now().Before(deadline) {
		got += conn.take()
		time.Sleep(time.Millisecond)
	}
	if got != want {
		t.Fatalf("support reply = %q, want %q", got, want)
	}
}

func TestTerminalProgramStatusReports(t *testing.T) {
	var mu sync.Mutex
	var got []ProgramStatus
	var term *Terminal
	term = protocolTerminal(t, Options{
		OnProgramStatus: func(s ProgramStatus) {
			// Calling Terminal methods inside OnProgramStatus must not deadlock.
			_ = term.Modes()
			mu.Lock()
			got = append(got, s)
			mu.Unlock()
		},
	})
	title := base64.StdEncoding.EncodeToString([]byte("Plan"))
	message := base64.StdEncoding.EncodeToString([]byte("Apply 3 changes?"))
	term.Feed([]byte("\x1b]7501;state=blocked:kind=permission:progress=40:id=build:app=terraform:title=" + title + ":msg=" + message + "\x07"))
	term.Feed([]byte("\x1b]7501;state=working:progress=15\x07"))
	term.Feed([]byte("\x1b]7501;state=blocked:kind=question\x07"))
	term.Feed([]byte("\x1b]7501;state=blocked:kind=auth\x07"))
	term.Feed([]byte("\x1b]7501;state=done:app=cargo\x07"))
	term.Feed([]byte("\x1b]7501;state=error\x07"))
	term.Feed([]byte("\x1b]7501;state=idle\x07"))
	term.Feed([]byte("\x1b]7501;state=clear:id=build\x07"))

	want := []ProgramStatus{
		{State: ProgramStatusBlocked, Kind: ProgramStatusKindPermission, Progress: 40, ID: "build", App: "terraform", Title: "Plan", Message: "Apply 3 changes?"},
		{State: ProgramStatusWorking, Progress: 15},
		{State: ProgramStatusBlocked, Kind: ProgramStatusKindQuestion, Progress: -1},
		{State: ProgramStatusBlocked, Kind: ProgramStatusKindAuth, Progress: -1},
		{State: ProgramStatusDone, Progress: -1, App: "cargo"},
		{State: ProgramStatusError, Progress: -1},
		{State: ProgramStatusIdle, Progress: -1},
		{State: ProgramStatusClear, Progress: -1, ID: "build"},
	}
	mu.Lock()
	defer mu.Unlock()
	if len(got) != len(want) {
		t.Fatalf("got %d status reports, want %d:\n%+v", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("report %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestTerminalProgressReports(t *testing.T) {
	type event struct {
		state    ProgressState
		progress int
	}
	var mu sync.Mutex
	var got []event
	var term *Terminal
	term = protocolTerminal(t, Options{
		OnProgress: func(state ProgressState, progress int) {
			// Calling Terminal methods inside OnProgress must not deadlock.
			_ = term.Text()
			mu.Lock()
			got = append(got, event{state, progress})
			mu.Unlock()
		},
	})
	term.Feed([]byte("\x1b]9;4;1;50\x07\x1b]9;4;0\x07\x1b]9;4;2;25\x07\x1b]9;4;3\x07\x1b]9;4;4;75\x07"))
	want := []event{
		{ProgressSet, 50},
		{ProgressRemove, -1},
		{ProgressError, 25},
		{ProgressIndeterminate, -1},
		{ProgressPaused, 75},
	}
	mu.Lock()
	defer mu.Unlock()
	if len(got) != len(want) {
		t.Fatalf("got %d progress reports, want %d: %+v", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("progress %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestTerminalResetReportsAndClearsState(t *testing.T) {
	var mu sync.Mutex
	var events []string
	var titles, dirs []string
	var lastTitle, lastDir string
	var term *Terminal
	record := func(s string) {
		mu.Lock()
		events = append(events, s)
		mu.Unlock()
	}
	term = protocolTerminal(t, Options{
		OnTitle: func(title string) {
			mu.Lock()
			titles = append(titles, title)
			mu.Unlock()
			record("title")
		},
		OnDir: func(dir string) {
			mu.Lock()
			dirs = append(dirs, dir)
			mu.Unlock()
			record("dir")
		},
		OnProgress: func(state ProgressState, progress int) {
			record("progress")
		},
		OnProgramStatus: func(s ProgramStatus) {
			if s.State == ProgramStatusClear {
				record("status:clear")
			} else {
				record("status")
			}
		},
		OnReset: func() {
			// Calling Terminal methods inside OnReset must not deadlock,
			// and the cleared state is already visible.
			lastTitle, lastDir = term.Title(), term.Dir()
			_ = term.Text()
			record("reset")
		},
	})
	term.Feed([]byte("\x1b]0;demo\x07\x1b]7;file://host/tmp/demo\x07\x1b]7501;state=working:app=cargo:progress=40\x07\x1b]9;4;1;40\x07"))
	mu.Lock()
	events = append(events[:0], "ris")
	mu.Unlock()
	term.Feed([]byte("\x1bc"))

	if title, dir := term.Title(), term.Dir(); title != "" || dir != "" {
		t.Fatalf("after RIS Title() = %q, Dir() = %q, want empty", title, dir)
	}
	mu.Lock()
	if lastTitle != "" || lastDir != "" {
		t.Errorf("in OnReset Title() = %q, Dir() = %q, want empty", lastTitle, lastDir)
	}
	// A full reset reports progress removal first, then program status
	// clear, then reset.
	iProgress, iStatus, iReset := -1, -1, -1
	for i, e := range events {
		switch e {
		case "progress":
			iProgress = i
		case "status:clear":
			iStatus = i
		case "reset":
			iReset = i
		}
	}
	if iProgress < 0 || iStatus < 0 || iReset < 0 || !(iProgress < iStatus && iStatus < iReset) {
		t.Fatalf("reset event order = %v, want progress, status:clear, reset", events)
	}
	if len(titles) != 1 || titles[0] != "demo" || len(dirs) != 1 || dirs[0] != "/tmp/demo" {
		t.Errorf("callbacks before reset: titles=%q dirs=%q", titles, dirs)
	}
	mu.Unlock()

	// After RIS, reporting the previous directory again fires OnDir.
	term.Feed([]byte("\x1b]7;file://host/tmp/demo\x07"))
	mu.Lock()
	defer mu.Unlock()
	if len(dirs) != 2 || dirs[1] != "/tmp/demo" {
		t.Errorf("OnDir after RIS = %q, want the directory again", dirs)
	}
	if got := strings.Join(titles, "|"); got != "demo" {
		t.Errorf("OnTitle duplicated the cleared title: %q", got)
	}
}
