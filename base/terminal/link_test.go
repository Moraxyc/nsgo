package terminal

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/png"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/base/terminal/internal/vt"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func pathTerminal(t *testing.T) *Terminal {
	t.Helper()
	term, err := New(Options{Conn: newRecordingConn()})
	if err != nil {
		if !vt.Supported {
			t.Skip(err)
		}
		t.Fatal(err)
	}
	t.Cleanup(func() { term.Close() })
	return term
}

func directoryURL(path string) string {
	name := filepath.ToSlash(path)
	if !strings.HasPrefix(name, "/") {
		name = "/" + name
	}
	return (&url.URL{Scheme: "file", Path: name}).String()
}

func TestFindPath(t *testing.T) {
	if runtime.GOOS == "js" {
		t.Skip("paths require a local filesystem")
	}
	dir := t.TempDir()
	// Windows creates last for last., so there the dot ends the link.
	last, lastLine, lastCol := "last.", 12, 3
	if runtime.GOOS == "windows" {
		last, lastLine, lastCol = "last", 0, 0
	}
	if err := os.Mkdir(filepath.Join(dir, "sub"), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"sub/in.go", "file.go", "LICENSE", "a b.txt", "路径.txt", "last.", ".hidden"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("witness"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		text, at, name string
		line, col      int
	}{
		{"see ./file.go", "file", "file.go", 0, 0},
		{"(file.go:12:4),", "file", "file.go", 12, 4},
		{"file.go:42:7: undefined: foo", "file", "file.go", 42, 7},
		{"file.go:42", "file", "file.go", 42, 0},
		{"file.go:42:", "file", "file.go", 42, 0},
		{"'a b.txt:9:2'", "b.txt", "a b.txt", 9, 2},
		{"last.:12:3", "last", last, lastLine, lastCol},
		{"file.go.:12:3", "file", "file.go", 0, 0},
		{"see file.go.", "file", "file.go", 0, 0},
		{"see file.go...", "file", "file.go", 0, 0},
		{"file.go:12:3.", "file", "file.go", 12, 3},
		{"'file.go '", "file", "", 0, 0},
		{"see sub.", "sub", "sub", 0, 0},
		{"sub/in.go", "in", "sub/in.go", 0, 0},
		{"sub./in.go", "in", "", 0, 0},
		{"...", ".", "..", 0, 0}, // the parent folder, before a full stop
		{"NUL", "N", "", 0, 0},
		{"file.go:0:3", "file", "file.go", 0, 0},
		{"file.go:12:0", "file", "file.go", 12, 0},
		{"file.go:99999999999999999999999:3", "file", "file.go", 0, 0},
		{"see LICENSE", "LIC", "LICENSE", 0, 0},
		{"'a b.txt'", "b.txt", "a b.txt", 0, 0},
		{"\"a b.txt\"", "a b", "a b.txt", 0, 0},
		{"[路径.txt]", "路径", "路径.txt", 0, 0},
		{"last.", "last", last, 0, 0},
		{".hidden", "hidden", ".hidden", 0, 0},
		{filepath.Join(dir, "file.go"), "file.go", "file.go", 0, 0},
		{directoryURL(filepath.Join(dir, "a b.txt")), "b.txt", "a b.txt", 0, 0},
		{directoryURL(filepath.Join(dir, "file.go")) + ":15:8", "file.go", "file.go", 15, 8},
		{"missing.go", "missing", "", 0, 0},
		{"file.go:12:4", "12", "", 0, 0},
		{"(file.go)", ")", "", 0, 0},
		{"https://example.com/file.go", "file.go", "", 0, 0},
		{"file://remote.invalid" + filepath.ToSlash(filepath.Join(dir, "file.go")), "file.go", "", 0, 0},
	} {
		start, end, got, line, col := findPath(c.text, strings.Index(c.text, c.at), dir)
		want := ""
		if c.name != "" {
			want = filepath.Join(dir, c.name)
		}
		if got != want || line != c.line || col != c.col {
			t.Errorf("findPath(%q at %q) = (%q, %d, %d) [%d:%d], want (%q, %d, %d)", c.text, c.at, got, line, col, start, end, want, c.line, c.col)
		}
	}
	if got := existingPath(".", dir); got != dir {
		t.Errorf("directory: %q", got)
	}
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	if got := existingPath("~/file.go", t.TempDir()); got != filepath.Join(dir, "file.go") {
		t.Errorf("home: %q", got)
	}
}

func TestWindowsNames(t *testing.T) {
	for path, want := range map[string]bool{
		`C:\src\file.go`: true, `C:\src\.hidden`: true, `C:\src\a b.txt`: true, `C:\`: true, `\\host\share\file.go`: true,
		`C:\src\file.go.`: false, `C:\src\file.go `: false, `C:\src.\file.go`: false, `C:\src\...`: false,
		`C:\src\NUL`: false, `C:\src\nul.txt`: false, `C:\src\con`: false, `C:\src\COM1:`: false, `C:\com¹\x`: false, `C:\src\CONIN$`: false,
		`C:\src\console`: true, `C:\src\COM10`: true, `C:\src\com`: true, `C:\src\null.go`: true,
		`\\.\NUL`: false, `\\.\pipe\name`: false, `\\?\C:\src\last.`: true, `\\?\pipe\name`: false, `\\?\`: false,
	} {
		if got := windowsNames(path); got != want {
			t.Errorf("windowsNames(%q) = %v", path, got)
		}
	}
}

func TestPathUsesShellDirectory(t *testing.T) {
	if runtime.GOOS == "js" {
		t.Skip("paths require a local filesystem")
	}
	term := pathTerminal(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "file.go"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	term.Resize(20, 4)
	term.Feed([]byte("\x1b]7;" + directoryURL(dir) + "\x07\x1b[2J\x1b[H./file.go"))
	term.mu.Lock()
	got := term.linkAt(3, 0)
	term.mu.Unlock()
	if got.path != filepath.Join(dir, "file.go") || got.url != directoryURL(got.path) {
		t.Fatalf("OSC 7 path: %+v", got)
	}
	term.Feed([]byte("\x1b]7;file://remote.invalid" + filepath.ToSlash(dir) + "\x07"))
	term.mu.Lock()
	got = term.linkAt(3, 0)
	term.mu.Unlock()
	if got.url != "" {
		t.Errorf("remote directory became local: %+v", got)
	}
	term.Feed([]byte("\x1b]7;" + directoryURL(t.TempDir()) + "\x07"))
	term.mu.Lock()
	got = term.linkAt(3, 0)
	term.mu.Unlock()
	if got.url != "" {
		t.Errorf("old working directory remained in use: %+v", got)
	}
	// A local shell without OSC 7 starts in Options.Dir. A Conn without a
	// local directory report has no local fallback.
	term.Feed([]byte("\x1b]7;\x07"))
	term.mu.Lock()
	connection := term.opts.Conn
	term.opts.Dir, term.opts.Conn = dir, nil
	if got := term.linkAt(3, 0); got.path != filepath.Join(dir, "file.go") {
		t.Errorf("initial shell directory: %+v", got)
	}
	term.opts.Conn = connection
	if got := term.linkAt(3, 0); got.url != "" {
		t.Errorf("remote connection used local fallback: %+v", got)
	}
	term.mu.Unlock()
}

func TestViewOpensPaths(t *testing.T) {
	if runtime.GOOS == "js" {
		t.Skip("paths require a local filesystem")
	}
	term := pathTerminal(t)
	dir := t.TempDir()
	file := filepath.Join(dir, "路径")
	if err := os.WriteFile(file, []byte("terminal path witness"), 0o600); err != nil {
		t.Fatal(err)
	}
	ref := &Ref{}
	env := core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}
	if runtime.GOOS == "windows" {
		env.OS = core.OSWindows
	} else if runtime.GOOS == "linux" {
		env.OS = core.OSLinux
	}
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return View{Terminal: term, Ref: ref, TestID: "term", Style: core.Style{Width: core.Pct(100), Height: core.Pct(100)}}
	}, nsgotest.Size(640, 360), nsgotest.Environment(env))
	app.WaitUntil(5*time.Second, func() bool { return ref.v != nil && ref.v.cols > 20 })
	term.Feed([]byte("\x1b]7;" + directoryURL(dir) + "\x07\x1b[2J\x1b[H路径\r\nnot-a-file\r\nhttps://example.com"))
	app.Settle()
	v := ref.v
	at := func(col, row int) core.Point {
		return core.Point{X: core.Points(v.padX + (float32(col)+0.5)*v.cellW), Y: core.Points(v.padY + (float32(row)+0.5)*v.cellH)}
	}
	mods := core.Modifiers{Control: true}
	if runtime.GOOS == "darwin" {
		mods = core.Modifiers{Platform: true}
	}
	click := func(col, row int, held core.Modifiers) {
		app.PressAtWith("id:term-screen", at(col, row), held)
		app.Settle()
	}
	click(3, 0, core.Modifiers{})
	if len(app.OpenedFiles) != 0 {
		t.Fatal("plain click opened a path")
	}
	click(3, 0, mods)
	app.WaitUntil(3*time.Second, func() bool { return len(app.OpenedFiles) == 1 })
	if app.OpenedFiles[0].Path != file {
		t.Fatalf("opened file %q, want %q", app.OpenedFiles[0].Path, file)
	}
	click(3, 1, mods)
	if len(app.OpenedFiles) != 1 {
		t.Fatal("nonexistent path opened")
	}
	app.Post(func() {
		v.pressDown(core.PressEvent{Position: at(3, 0), Modifiers: mods, Clicks: 1})
		v.pressUp(core.PressEvent{Position: at(3, 1), Modifiers: mods, Clicks: 1})
	})
	app.Settle()
	if len(app.OpenedFiles) != 1 {
		t.Fatal("release outside the path opened it")
	}
	click(3, 2, mods)
	app.WaitUntil(3*time.Second, func() bool { return len(app.OpenedURLs) == 1 })
	if app.OpenedURLs[0] != "https://example.com" {
		t.Fatalf("URL changed: %v", app.OpenedURLs)
	}
	t.Logf("opened file=%s URL=%s", filepath.Base(app.OpenedFiles[0].Path), app.OpenedURLs[0])
}

func TestWrappedPathAndFileHyperlink(t *testing.T) {
	if runtime.GOOS == "js" {
		t.Skip("paths require a local filesystem")
	}
	term := pathTerminal(t)
	dir := t.TempDir()
	name := strings.Repeat("x", 25) + ".txt"
	file := filepath.Join(dir, name)
	if err := os.WriteFile(file, nil, 0600); err != nil {
		t.Fatal(err)
	}
	term.Resize(20, 4)
	term.Feed([]byte("\x1b]7;" + directoryURL(dir) + "\x07\x1b[2J\x1b[H" + name + "\r\n\x1b]8;;" + directoryURL(file) + "\x1b\\named\x1b]8;;\x1b\\"))
	term.mu.Lock()
	defer term.mu.Unlock()
	for _, at := range [][2]int{{3, 0}, {3, 1}, {2, 2}} {
		got := term.linkAt(at[0], at[1])
		if got.path != file {
			t.Errorf("path at %v: %+v", at, got)
		}
		if at[1] < 2 && len(got.spans) != 2 {
			t.Errorf("wrapped path spans: %+v", got.spans)
		}
	}
}

func TestPathWideCells(t *testing.T) {
	if runtime.GOOS == "js" {
		t.Skip("paths require a local filesystem")
	}
	term := pathTerminal(t)
	dir := t.TempDir()
	file := filepath.Join(dir, "路径")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	term.Resize(20, 4)
	term.Feed([]byte("\x1b]7;" + directoryURL(dir) + "\x07\x1b[2J\x1b[H路径"))
	term.mu.Lock()
	defer term.mu.Unlock()
	for col := range 4 {
		got := term.linkAt(col, 0)
		if got.path != file || len(got.spans) != 1 || got.spans[0] != (linkSpan{0, 0, 3}) {
			t.Errorf("wide path at %d: %+v", col, got)
		}
	}
}

func TestLinkHighlightControl(t *testing.T) {
	if runtime.GOOS == "js" {
		t.Skip("local path test requires a local filesystem")
	}
	dir := t.TempDir()
	file := filepath.Join(dir, "local.go")
	if err := os.WriteFile(file, []byte("package p\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	env := core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}
	mods := core.Modifiers{Platform: true}

	for _, disable := range []bool{false, true} {
		name := "enabled"
		if disable {
			name = "disabled"
		}
		t.Run(name, func(t *testing.T) {
			term := pathTerminal(t)
			ref := &Ref{}
			app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
				return View{
					Terminal: term, Ref: ref, TestID: "term", NoLinkHighlight: disable,
					Style: core.Style{Width: core.Pct(100), Height: core.Pct(100)},
				}
			}, nsgotest.Size(640, 320), nsgotest.Environment(env))
			app.WaitUntil(5*time.Second, func() bool { return ref.v != nil && ref.v.cols > 30 })

			// Row 0: OSC 8 hyperlink; Row 1: detected URL; Row 2: local file path; Row 3: program SGR underline.
			term.Feed([]byte(
				"\x1b[?25l\x1b]7;" + directoryURL(dir) + "\x07\x1b[2J\x1b[H" +
					"\x1b]8;;https://osc8.example\x1b\\osc8link\x1b]8;;\x1b\\\r\n" +
					"https://plain.example/path\r\n" +
					"./local.go\r\n" +
					"\x1b[4msgr-under\x1b[0m",
			))
			app.Settle()

			v := ref.v
			at := func(col, row int) core.Point {
				return core.Point{
					X: core.Points(v.padX + (float32(col)+0.5)*v.cellW),
					Y: core.Points(float64(v.padY+(float32(row)+0.5)*v.cellH) + v.scrollY),
				}
			}
			hasUnderlineOnRow := func(row int) bool {
				ink := terminalCanvas(t, app)
				top := v.padY + float32(row)*v.cellH
				for _, op := range ink.Drawing.Ops {
					if op.Kind == driver.DrawRect && op.H == 1 && op.W > 1 && op.Y >= top+v.cellH/2 && op.Y <= top+v.cellH+2 {
						return true
					}
				}
				return false
			}
			hover := func(col, row int, held core.Modifiers) {
				app.Post(func() { v.mouseMove(core.MouseEvent{Position: at(col, row), Modifiers: held}) })
				app.Settle()
			}

			// Program SGR underline on row 3 is always drawn regardless of NoLinkHighlight.
			if !hasUnderlineOnRow(3) {
				t.Fatal("program SGR underline on row 3 was not drawn")
			}

			// Check hover underline (both plain hover and modifier-held hover) for all 3 link kinds.
			for _, tc := range []struct {
				kind string
				col  int
				row  int
			}{
				{"osc8", 2, 0},
				{"url", 4, 1},
				{"path", 3, 2},
			} {
				for _, held := range []core.Modifiers{{}, mods} {
					hover(tc.col, tc.row, held)
					got := hasUnderlineOnRow(tc.row)
					want := !disable
					if got != want {
						t.Errorf("%s (held=%+v): underline drawn=%v, want %v", tc.kind, held, got, want)
					}
				}
			}

			// Modifier-click activation remains independent and opens all 3 link kinds even when highlighting is disabled.
			app.PressAtWith("id:term-screen", at(2, 0), mods)
			app.PressAtWith("id:term-screen", at(4, 1), mods)
			app.PressAtWith("id:term-screen", at(3, 2), mods)
			app.WaitUntil(3*time.Second, func() bool { return len(app.OpenedURLs) == 2 && len(app.OpenedFiles) == 1 })
			if app.OpenedURLs[0] != "https://osc8.example" || app.OpenedURLs[1] != "https://plain.example/path" {
				t.Errorf("opened URLs = %v", app.OpenedURLs)
			}
			if app.OpenedFiles[0].Path != file {
				t.Errorf("opened file = %q, want %q", app.OpenedFiles[0].Path, file)
			}
		})
	}
}

func TestViewOnOpenLink(t *testing.T) {
	if runtime.GOOS == "js" {
		t.Skip("local path test requires a local filesystem")
	}
	dir := t.TempDir()
	file := filepath.Join(dir, "file.go")
	if err := os.WriteFile(file, []byte("package p\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	fileURL := directoryURL(file)
	env := core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}
	mods := core.Modifiers{Platform: true}

	term := pathTerminal(t)
	ref := &Ref{}
	var seen []Link
	handle := func(l Link) bool {
		seen = append(seen, l)
		// Handle paths with a position and the OSC 8 URL; fall back for the rest.
		return l.Line > 0 || l.URL == "https://osc8.example"
	}
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return View{
			Terminal:   term,
			Ref:        ref,
			TestID:     "term",
			OnOpenLink: handle,
			Style:      core.Style{Width: core.Pct(100), Height: core.Pct(100)},
		}
	}, nsgotest.Size(640, 360), nsgotest.Environment(env))
	app.WaitUntil(5*time.Second, func() bool { return ref.v != nil && ref.v.cols > 30 })

	// Row 0: path with :line:col (handled)
	// Row 1: path with :line only (handled)
	// Row 2: plain path without position (unhandled -> Scope.OpenFile)
	// Row 3: OSC 8 HTTP hyperlink (handled -> suppresses Scope.OpenURL)
	// Row 4: text URL (unhandled -> Scope.OpenURL)
	// Row 5: OSC 8 file:// hyperlink (unhandled -> Scope.OpenFile)
	term.Feed([]byte(
		"\x1b]7;" + directoryURL(dir) + "\x07\x1b[2J\x1b[H" +
			"file.go:12:3: undefined: foo\r\n" +
			"file.go:7\r\n" +
			"file.go\r\n" +
			"\x1b]8;;https://osc8.example\x1b\\osc8link\x1b]8;;\x1b\\\r\n" +
			"https://fallback.example/doc\r\n" +
			"\x1b]8;;" + fileURL + "\x1b\\named\x1b]8;;\x1b\\",
	))
	app.Settle()

	v := ref.v
	at := func(col, row int) core.Point {
		return core.Point{
			X: core.Points(v.padX + (float32(col)+0.5)*v.cellW),
			Y: core.Points(float64(v.padY+(float32(row)+0.5)*v.cellH) + v.scrollY),
		}
	}
	click := func(col, row int, held core.Modifiers) {
		app.PressAtWith("id:term-screen", at(col, row), held)
		app.Settle()
	}

	// Plain click without modifier does not invoke OnOpenLink.
	click(2, 0, core.Modifiers{})
	if len(seen) != 0 {
		t.Fatalf("plain click invoked OnOpenLink: %+v", seen)
	}

	// Clicking on the :12:3 suffix keeps the same hit-testing as before (outside the link).
	click(9, 0, mods)
	if len(seen) != 0 {
		t.Fatalf("click on position suffix invoked OnOpenLink: %+v", seen)
	}

	// Pressing on one line's reference and releasing on another line's reference does not activate.
	app.Post(func() {
		v.pressDown(core.PressEvent{Position: at(2, 0), Modifiers: mods, Clicks: 1})
		v.pressUp(core.PressEvent{Position: at(2, 1), Modifiers: mods, Clicks: 1})
	})
	app.Settle()
	if len(seen) != 0 {
		t.Fatalf("release on a different line reference invoked OnOpenLink: %+v", seen)
	}

	// Row 0: handled path with :line:col suppresses Scope.OpenFile.
	click(2, 0, mods)
	if len(seen) != 1 || seen[0] != (Link{URL: fileURL, Path: file, Line: 12, Column: 3}) {
		t.Fatalf("row 0 link = %+v", seen)
	}
	if len(app.OpenedFiles) != 0 || len(app.OpenedURLs) != 0 {
		t.Fatalf("handled path fell back: files=%v urls=%v", app.OpenedFiles, app.OpenedURLs)
	}

	// Row 1: handled path with :line only.
	click(2, 1, mods)
	if len(seen) != 2 || seen[1] != (Link{URL: fileURL, Path: file, Line: 7, Column: 0}) {
		t.Fatalf("row 1 link = %+v", seen)
	}
	if len(app.OpenedFiles) != 0 {
		t.Fatalf("handled :line path fell back: %v", app.OpenedFiles)
	}

	// Row 2: unhandled path without position falls back to Scope.OpenFile.
	click(2, 2, mods)
	app.WaitUntil(3*time.Second, func() bool { return len(app.OpenedFiles) == 1 })
	if len(seen) != 3 || seen[2] != (Link{URL: fileURL, Path: file}) {
		t.Fatalf("row 2 link = %+v", seen)
	}
	if app.OpenedFiles[0].Path != file {
		t.Fatalf("fallback opened file = %q, want %q", app.OpenedFiles[0].Path, file)
	}

	// Row 3: handled OSC 8 URL suppresses Scope.OpenURL.
	click(2, 3, mods)
	if len(seen) != 4 || seen[3] != (Link{URL: "https://osc8.example"}) {
		t.Fatalf("row 3 link = %+v", seen)
	}
	if len(app.OpenedURLs) != 0 {
		t.Fatalf("handled OSC 8 URL fell back: %v", app.OpenedURLs)
	}

	// Row 4: unhandled text URL falls back to Scope.OpenURL.
	click(4, 4, mods)
	app.WaitUntil(3*time.Second, func() bool { return len(app.OpenedURLs) == 1 })
	if len(seen) != 5 || seen[4] != (Link{URL: "https://fallback.example/doc"}) {
		t.Fatalf("row 4 link = %+v", seen)
	}
	if app.OpenedURLs[0] != "https://fallback.example/doc" {
		t.Fatalf("fallback opened URL = %q", app.OpenedURLs[0])
	}

	// Row 5: OSC 8 file:// hyperlink passes resolved Path and falls back to Scope.OpenFile.
	click(2, 5, mods)
	app.WaitUntil(3*time.Second, func() bool { return len(app.OpenedFiles) == 2 })
	if len(seen) != 6 || seen[5] != (Link{URL: fileURL, Path: file}) {
		t.Fatalf("row 5 link = %+v", seen)
	}
	if app.OpenedFiles[1].Path != file {
		t.Fatalf("OSC 8 file fallback = %q, want %q", app.OpenedFiles[1].Path, file)
	}
}

// linkSchemeCases are the links linkSchemeApp shows, one to a row.
var linkSchemeCases = []struct {
	url   string
	plain bool // plain detected URL instead of OSC 8 hyperlink
	label string
}{
	{url: "https://nsgo.dev", label: "site"},
	{url: "HTTPS://example.com/docs", label: "upper"},
	{url: "mailto:ada@nsgo.dev", label: "mail"},
	{url: "tel:+15550100", label: "phone"},
	{url: "smb://attacker.example/share/x", label: "share"},
	{url: `search-ms:query=invoice&crumb=location:\\attacker.example\share`, label: "invoice"},
	{url: "ms-msdt:/id", label: "diag"},
	{url: "ms-officecmd:foo", label: "office"},
	{url: "javascript:alert(1)", label: "script"},
	{url: "file:///nonexistent/secret.txt", label: "file"},
	{url: "slack://channel", label: "chat"},
	{url: "ftp://files.example/archive.tar.gz", plain: true},
}

// defaultSchemeLinks are those of linkSchemeCases a view opens by default.
var defaultSchemeLinks = []string{
	"https://nsgo.dev",
	"HTTPS://example.com/docs",
	"mailto:ada@nsgo.dev",
	"tel:+15550100",
}

// linkSchemeApp shows linkSchemeCases, and returns the modifiers that open a link.
func linkSchemeApp(t *testing.T, linkSchemes []string, onOpen func(Link) bool) (*nsgotest.App, *Ref, core.Modifiers) {
	t.Helper()
	var screen strings.Builder
	screen.WriteString("\x1b[2J\x1b[H")
	for i, c := range linkSchemeCases {
		if i > 0 {
			screen.WriteString("\r\n")
		}
		if c.plain {
			screen.WriteString(c.url)
		} else {
			screen.WriteString("\x1b]8;;" + c.url + "\x1b\\" + c.label + "\x1b]8;;\x1b\\")
		}
	}
	term := pathTerminal(t)
	ref := &Ref{}
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return View{
			Terminal:    term,
			Ref:         ref,
			TestID:      "term",
			LinkSchemes: linkSchemes,
			OnOpenLink:  onOpen,
			Style:       core.Style{Width: core.Pct(100), Height: core.Pct(100)},
		}
	}, nsgotest.Size(640, 360), nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}))
	app.WaitUntil(5*time.Second, func() bool { return ref.v != nil && ref.v.cols > 40 && ref.v.rows >= len(linkSchemeCases) })
	term.Feed([]byte(screen.String()))
	app.Settle()
	if foreignKeys(app, ref) {
		return app, ref, core.Modifiers{Control: true}
	}
	return app, ref, core.Modifiers{Platform: true}
}

func linkPoint(v *view, col, row int) core.Point {
	return core.Point{
		X: core.Points(v.padX + (float32(col)+0.5)*v.cellW),
		Y: core.Points(float64(v.padY+(float32(row)+0.5)*v.cellH) + v.scrollY),
	}
}

func TestViewLinkSchemeAllowlist(t *testing.T) {
	app, ref, mods := linkSchemeApp(t, nil, nil)
	v := ref.v

	// Refused OSC 8 schemes do not highlight or arm when OnOpenLink is unset.
	for _, row := range []int{4, 5, 8} {
		app.Post(func() { v.mouseMove(core.MouseEvent{Position: linkPoint(v, 1, row), Modifiers: mods}) })
		app.Settle()
		if v.link.url != "" || v.linkOn.GetUntracked() {
			t.Fatalf("row %d (%q) armed or highlighted by default: link=%+v armed=%v", row, linkSchemeCases[row].url, v.link, v.linkOn.GetUntracked())
		}
	}

	for row := range linkSchemeCases {
		app.PressAtWith("id:term-screen", linkPoint(v, 1, row), mods)
		app.Settle()
	}
	if !slices.Equal(app.OpenedURLs, defaultSchemeLinks) {
		t.Errorf("default OpenedURLs = %v, want %v", app.OpenedURLs, defaultSchemeLinks)
	}
}

func TestOnOpenLinkSeesRefusedSchemesWithoutOpening(t *testing.T) {
	var seen []string
	app, ref, mods := linkSchemeApp(t, nil, func(l Link) bool {
		seen = append(seen, l.URL)
		return false
	})
	v := ref.v
	for row := range linkSchemeCases {
		app.PressAtWith("id:term-screen", linkPoint(v, 1, row), mods)
		app.Settle()
	}
	var wantSeen []string
	for _, c := range linkSchemeCases {
		wantSeen = append(wantSeen, c.url)
	}
	if !slices.Equal(seen, wantSeen) {
		t.Errorf("OnOpenLink URLs = %v, want %v", seen, wantSeen)
	}
	if !slices.Equal(app.OpenedURLs, defaultSchemeLinks) {
		t.Errorf("fallback OpenedURLs = %v, want %v", app.OpenedURLs, defaultSchemeLinks)
	}
}

func TestLinkSchemesOptInCannotReenableRefused(t *testing.T) {
	app, ref, mods := linkSchemeApp(t, []string{"slack", "ftp", "javascript", "search-ms", "ms-msdt", "ms-officecmd", "file"}, nil)
	v := ref.v
	for row := range linkSchemeCases {
		app.PressAtWith("id:term-screen", linkPoint(v, 1, row), mods)
		app.Settle()
	}
	wantOptIn := append(slices.Clone(defaultSchemeLinks),
		"slack://channel",
		"ftp://files.example/archive.tar.gz",
	)
	if !slices.Equal(app.OpenedURLs, wantOptIn) {
		t.Errorf("LinkSchemes OpenedURLs = %v, want %v", app.OpenedURLs, wantOptIn)
	}
}

func TestWindowsDrive(t *testing.T) {
	for _, path := range []string{`C:\a`, `z:\a b\c`, `\\?\D:\a`} {
		if !windowsDrive(path) {
			t.Errorf("%s is not on a drive", path)
		}
	}
	for _, path := range []string{``, `C:`, `C:a`, `\a`, `1:\a`, `\\host\share\f`, `\\?\UNC\host\share\f`, `\\?\GLOBALROOT\Device\Mup\host\share`, `\\.\UNC\host\share`,
		`\\.\C:\a`, `\??\UNC\host\share`, `\??\C:\a`, `\\wsl$\Ubuntu\f`, `\\wsl.localhost\Ubuntu\f`, `\\localhost\C$\a`} {
		if windowsDrive(path) {
			t.Errorf("%s is on a drive", path)
		}
	}
}

// TestExistingPathNetwork checks that only files on drives are found. Its shares
// are this machine's own.
func TestExistingPathNetwork(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("paths of Windows")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "f"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	host := `localhost\` + strings.Replace(dir, ":", "$", 1)
	slashed := filepath.ToSlash(host)
	for _, raw := range []string{`\\` + host + `\f`, `//` + slashed + `/f`, `\/` + slashed + `\f`, `file:////` + slashed + `/f`, `\\?\UNC\` + host + `\f`, `//?/UNC/` + slashed + `/f`,
		`\??\UNC\` + host + `\f`, `/??/UNC/` + slashed + `/f`, `\\.\UNC\` + host + `\f`, `\\?\GLOBALROOT\Device\Mup\` + host + `\f`} {
		if got := existingPath(raw, dir); got != "" {
			t.Errorf("%s is %s", raw, got)
		}
	}
	if got := existingPath("f", `\\`+host); got != "" {
		t.Errorf("a name in a directory of a share is %s", got)
	}
	if got := existingPath("f", dir); got != filepath.Join(dir, "f") {
		t.Errorf("a name in a directory is %q", got)
	}
	for name, to := range map[string]string{"near": dir, "up": `..\` + filepath.Base(dir), "far": `\\` + host} {
		if err := os.Symlink(to, filepath.Join(dir, name)); err != nil {
			t.Skip(err) // needs a right or the developer mode
		}
		if got := existingPath(name+`\f`, dir); (got != "") != (name != "far") {
			t.Errorf("through the link %s to %s: %q", name, to, got)
		}
	}
}

// TestImageFileOnDrive sends a terminal a picture by its path with the drive's
// letter, which shows it, and without the letter, which does not.
func TestImageFileOnDrive(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("paths of Windows")
	}
	var picture bytes.Buffer
	if err := png.Encode(&picture, image.NewRGBA(image.Rect(0, 0, 4, 4))); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "picture.png")
	if err := os.WriteFile(file, picture.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	term := newTerminal(t, Options{Conn: newRecordingConn()})
	term.mu.Lock()
	term.term.SetImageMediums(os.TempDir()) // as a local program's terminal does
	term.mu.Unlock()
	for id, path := range []string{file, strings.TrimPrefix(file, filepath.VolumeName(file))} {
		term.write(fmt.Appendf(nil, "\x1b_Ga=t,i=%d,f=100,t=f;%s\x1b\\", id+1, base64.StdEncoding.EncodeToString([]byte(path))))
		term.mu.Lock()
		_, shown := term.term.Image(uint32(id + 1))
		term.mu.Unlock()
		if want := id == 0; shown != want {
			t.Errorf("%s: shown is %t, want %t", path, shown, want)
		}
	}
}
