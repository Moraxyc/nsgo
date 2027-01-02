package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/nsgo-dev/nsgo/internal/automation"
)

// nsgo mcp: an MCP server on standard input and output, so an agent drives the app nsgo dev -automation runs for the directory: the one its session file names, else one it starts with mcp's flags and stops when the client goes. Each tool is a method of package internal/automation, its input that method's params.

// mcpInstructions is what the server tells clients.
const mcpInstructions = `Drives the NSGo app of this directory as it runs under nsgo dev -automation, on macOS, Windows, Linux, Android, the web, mini programs (WeChat, QQ, Alipay and Douyin) and Apple devices and simulators (iOS, tvOS and watchOS), as a user does: native pointer, touch, accessibility and key events, the real menus and alerts.

Start with windows, then snapshot: it outlines what a window shows, an element a line, such as - button "Add" [view:12] id=add focused. Name what to act on with a selector: id:<test ID>, label:<label>, text:<text>, role:<role> <name>, or the [view:N] ref a snapshot printed; a >> b looks inside a, and >> nth=0 keeps the first match. Act with press, type, key, scroll, drag, hover, menu and alert, passing snapshot: true to see the window after the step, and wait for what work on other goroutines shows. A step answers not settled when the app kept changing for 5 seconds.

Saving a Go file rebuilds and restarts the app: status says whether it builds and its last build error, and its run count grows with each start, which makes earlier view refs stale. logs reads the app's output, reload builds and starts it again, and screenshot captures a window as a PNG. The app runs with its real data. The app may register tools and read-only resources of its own, which appear as it starts.

Each step, find and wait answers its nsgotest line, such as app.Press("id:add"), with a [view:N] ref replaced by a stable selector. To keep a flow as a regression test, call record on the app's first screen, take the steps and check the outcome before export. For example, wait for text:"Hello, Ada" after entering Ada, or use wait with gone: true for a dismissal. Export writes a Go test that go tool nsgo test replays headless.`

// mcpBridge reaches nsgo dev -automation: it sends an automation request and returns its result.
type mcpBridge interface {
	call(ctx context.Context, method string, params json.RawMessage) (json.RawMessage, *automation.Error)
}

// mcpTools are the tools nsgo mcp serves, with what each does.
var mcpTools = []struct {
	name, doc string
	add       func(*mcp.Server, mcpBridge, *mcpRecorder, string, string)
}{
	{automation.Status, "Whether the app builds, its last build error, whether it runs, and its run count", addMCPTool[automation.StatusParams]},
	{automation.Windows, "The app's windows: IDs, titles, sizes, locales, and the default one requests act on", addMCPTool[automation.WindowsParams]},
	{automation.Snapshot, "An outline of what a window shows, an element a line, with each element's view ref", addMCPTool[automation.SnapshotParams]},
	{automation.Find, "The elements a selector matches: refs, roles, names, texts, states and frames", addMCPTool[automation.FindParams]},
	{automation.Press, "Press what a selector names, as a click does; long or right with mode", addMCPTool[automation.PressParams]},
	{automation.Type, "Type into the text field a selector names, optionally clearing it first and pressing Return after", addMCPTool[automation.TypeParams]},
	{automation.Key, "Press a key or a shortcut, such as Escape or mod+k, in the focused view or a field", addMCPTool[automation.KeyParams]},
	{automation.Scroll, "Scroll the scroll view a selector names, or the one around it, by points or to an offset", addMCPTool[automation.ScrollParams]},
	{automation.Drag, "Drag from what a selector names through points given as offsets", addMCPTool[automation.DragParams]},
	{automation.Hover, "Move the mouse over what a selector names", addMCPTool[automation.HoverParams]},
	{automation.SelectTab, "Choose a tab of the system's tab bar on iOS or Android, whose tabs press does not reach, by its index", addMCPTool[automation.SelectTabParams]},
	{automation.Menu, "Choose an application menu item by its labels, such as File, New, or an item of the context menu showing", addMCPTool[automation.MenuParams]},
	{automation.Alert, "List the alerts showing, or answer one by its button's index", addMCPTool[automation.AlertParams]},
	{automation.Wait, "Wait until a selector matches a view shown, or until nothing does", addMCPTool[automation.WaitParams]},
	{automation.Screenshot, "Capture a window as a PNG", addMCPTool[automation.ScreenshotParams]},
	{automation.Logs, "The app's latest output lines", addMCPTool[automation.LogsParams]},
	{automation.Reload, "Build the app and start it again", addMCPTool[automation.ReloadParams]},
}

// newMCPServer returns the MCP server answering through b for the app in dir, which an exported test is written beside.
func newMCPServer(b mcpBridge, dir string) (*mcp.Server, *mcpAppTools) {
	s := mcp.NewServer(&mcp.Implementation{Name: "nsgo", Version: toolVersion()}, &mcp.ServerOptions{
		Instructions: mcpInstructions,
		Capabilities: &mcp.ServerCapabilities{
			Resources: &mcp.ResourceCapabilities{ListChanged: true},
		},
	})
	rec := &mcpRecorder{dir: dir, bridge: b}
	for _, t := range mcpTools {
		t.add(s, b, rec, t.name, t.doc)
	}
	addRecordTools(s, rec)
	appTools := &mcpAppTools{server: s, bridge: b}
	s.AddReceivingMiddleware(appTools.receive)
	return s, appTools
}

// addMCPTool adds the tool of method, whose input is the method's params In; rec keeps the line of a step that succeeds.
func addMCPTool[In any](s *mcp.Server, b mcpBridge, rec *mcpRecorder, method, doc string) {
	mcp.AddTool(s, &mcp.Tool{Name: method, Description: doc}, func(ctx context.Context, _ *mcp.CallToolRequest, in In) (*mcp.CallToolResult, any, error) {
		params, err := json.Marshal(in)
		if err != nil {
			return nil, nil, err
		}
		started := rec.clock()
		result, aerr := b.call(ctx, method, params)
		if aerr != nil {
			return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: aerr.Error()}}}, nil, nil
		}
		rec.take(ctx, method, result, started)
		return mcpResult(method, result), nil, nil
	})
}

// mcpResult is a method's result as a tool's: a screenshot as an image, an outline as its text, a step as what it left and its nsgotest line, and the rest as JSON, a find's and an alert's line with it.
func mcpResult(method string, result json.RawMessage) *mcp.CallToolResult {
	text := func(s string) *mcp.CallToolResult {
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: s}}}
	}
	switch method {
	case automation.Screenshot:
		var r automation.ScreenshotResult
		if json.Unmarshal(result, &r) == nil {
			return &mcp.CallToolResult{Content: []mcp.Content{
				&mcp.ImageContent{Data: r.PNG, MIMEType: "image/png"},
				&mcp.TextContent{Text: fmt.Sprintf("%d×%d pixels", r.Width, r.Height)},
			}}
		}
	case automation.Snapshot:
		var r automation.SnapshotResult
		if json.Unmarshal(result, &r) == nil {
			return text(fmt.Sprintf("window %d\n%s", r.Window, r.Text))
		}
	case automation.Press, automation.Type, automation.Key, automation.Scroll, automation.Drag, automation.Hover, automation.SelectTab, automation.Menu, automation.Wait:
		var r automation.StepResult
		if json.Unmarshal(result, &r) == nil {
			s := "done"
			if !r.Settled {
				s = "done; the app was still changing 5 seconds later"
			}
			if r.Line != "" {
				s += "\n" + r.Line
			}
			if r.Note != "" {
				s += "\nnote: " + r.Note
			}
			if r.Snapshot != "" {
				s += "\n\n" + r.Snapshot
			}
			return text(s)
		}
	}
	var out bytes.Buffer
	if json.Indent(&out, result, "", "  ") != nil {
		return text(string(result))
	}
	return text(out.String())
}

// serveMCP serves MCP on standard input and output for the app in p.Dir, with args, mcp's arguments, for the nsgo dev -automation it starts when none runs.
func serveMCP(ctx context.Context, p *project, args []string) error {
	// The transport owns standard output: whatever else prints goes to standard error.
	stdout := os.Stdout
	os.Stdout = os.Stderr
	defer func() { os.Stdout = stdout }()
	b := &sessionBridge{dir: p.Dir, args: args}
	defer b.stop()
	if _, live := b.live(); !live {
		if err := b.start(); err != nil {
			return err
		}
	}
	s, appTools := newMCPServer(b, p.Dir)
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go appTools.watch(ctx)
	return s.Run(ctx, &mcp.IOTransport{Reader: os.Stdin, Writer: stdout})
}

// sessionBridge reaches the nsgo dev -automation the session file in dir names, starting one with args when none runs.
type sessionBridge struct {
	dir  string
	args []string

	// startCommand overrides how start builds the nsgo dev -automation child in tests.
	startCommand func() (*exec.Cmd, error)

	mu      sync.Mutex
	child   *exec.Cmd
	done    chan struct{}
	err     error
	stopped bool
}

// sessionWait is how long a tool waits for nsgo dev -automation to write its session before it answers that the app is not up yet.
const sessionWait = 90 * time.Second

// live returns the session of a running nsgo dev -automation for the directory.
func (b *sessionBridge) live() (*automationSession, bool) {
	s, err := readSession(b.dir)
	if err != nil || !sessionLive(s) {
		return nil, false
	}
	return s, true
}

// start starts nsgo dev -automation with the bridge's arguments, its output on standard error.
func (b *sessionBridge) start() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.stopped {
		return errors.New("nsgo mcp stopped")
	}
	if b.child != nil {
		select {
		case <-b.done:
		default:
			return nil
		}
	}
	var cmd *exec.Cmd
	if b.startCommand != nil {
		var err error
		cmd, err = b.startCommand()
		if err != nil {
			return fmt.Errorf("starting nsgo dev -automation: %w", err)
		}
	} else {
		exe, err := os.Executable()
		if err != nil {
			return err
		}
		cmd = exec.Command(exe, append([]string{"dev", "-automation"}, b.args...)...)
		cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
	}
	prepareChildProcess(cmd)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("starting nsgo dev -automation: %w", err)
	}
	done := make(chan struct{})
	b.child, b.done, b.err = cmd, done, nil
	go func() {
		err := cmd.Wait()
		b.mu.Lock()
		if b.done == done {
			b.err = err
		}
		b.mu.Unlock()
		close(done)
	}()
	return nil
}

// stop stops the nsgo dev the bridge started, as Control+C does.
func (b *sessionBridge) stop() {
	b.mu.Lock()
	b.stopped = true
	cmd, done := b.child, b.done
	b.child, b.done = nil, nil
	b.mu.Unlock()
	if cmd == nil {
		return
	}
	stopChildProcess(cmd, done)
}

// session returns the running session, waiting while the nsgo dev the bridge started comes up.
// When the bridge's own child has exited, the first call clears it and reports the exit status
// unless restartOnEnded is true (reload), in which case it starts a fresh child immediately.
func (b *sessionBridge) session(ctx context.Context, restartOnEnded bool) (*automationSession, bool, *automation.Error) {
	deadline := time.Now().Add(sessionWait)
	started := false
	for {
		if s, ok := b.live(); ok {
			return s, started, nil
		}
		b.mu.Lock()
		done := b.done
		var exited bool
		var exitErr error
		if done != nil {
			select {
			case <-done:
				exited = true
				exitErr = b.err
				// Clear the finished child so a subsequent call (or reload immediately) starts a new one.
				b.child, b.done, b.err = nil, nil, nil
			default:
			}
		}
		b.mu.Unlock()
		if exited {
			if !restartOnEnded || started {
				return nil, false, automation.Errorf(automation.NoApp, "nsgo dev -automation ended (%v): its output is on standard error", exitErr)
			}
			if err := b.start(); err != nil {
				return nil, false, automation.Errorf(automation.NoApp, "%v", err)
			}
			started = true
			continue
		}
		if done == nil {
			if err := b.start(); err != nil {
				return nil, false, automation.Errorf(automation.NoApp, "%v", err)
			}
			started = true
			continue
		}
		if time.Now().After(deadline) {
			return nil, false, automation.Errorf(automation.NoApp, "nsgo dev -automation has not come up after %v: it may still be building", sessionWait)
		}
		select {
		case <-ctx.Done():
			return nil, false, automation.Errorf(automation.NoApp, "%v", ctx.Err())
		case <-done:
		case <-time.After(200 * time.Millisecond):
		}
	}
}

func (b *sessionBridge) call(ctx context.Context, method string, params json.RawMessage) (json.RawMessage, *automation.Error) {
	var s *automationSession
	if method == automation.ListAppTools || method == automation.ListAppResources {
		// Listing tools or resources never starts a session or waits for one to start.
		var err error
		s, err = readSession(b.dir)
		if err != nil {
			return nil, automation.Errorf(automation.NoApp, "no automation session: %v", err)
		}
	} else {
		var restarted bool
		var err *automation.Error
		s, restarted, err = b.session(ctx, method == automation.Reload)
		if err != nil {
			return nil, err
		}
		if method == automation.Reload && restarted {
			// The fresh nsgo dev -automation is already building and starting the app.
			method = automation.Status
		}
	}
	body, _ := json.Marshal(automation.Request{ID: 1, Method: method, Params: params})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.URL+"/_nsgo/automation", bytes.NewReader(body))
	if err != nil {
		return nil, automation.Errorf(automation.Failed, "%v", err)
	}
	req.Header.Set("Authorization", "Bearer "+s.Token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, automation.Errorf(automation.Timeout, "%v", ctx.Err())
		}
		return nil, automation.Errorf(automation.NoApp, "nsgo dev -automation does not answer: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, automation.Errorf(automation.NoApp, "nsgo dev -automation refused the request: %s", resp.Status)
	}
	var a automation.Answer
	if err := json.NewDecoder(resp.Body).Decode(&a); err != nil {
		return nil, automation.Errorf(automation.Failed, "nsgo dev -automation's answer: %v", err)
	}
	if a.Error != nil {
		return nil, a.Error
	}
	return a.Result, nil
}
