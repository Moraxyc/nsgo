package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/build"
	"go/format"
	"go/parser"
	"go/token"
	"io"
	"os"
	pathpkg "path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/nsgo-dev/nsgo/internal/automation"
)

// nsgo mcp records the steps an agent takes and exports them as an nsgotest test. The app's agent answers each step with its nsgotest line (package nsgotest's automation_record.go); the recorder keeps them here, in the tool, as the app starts again on every save and would lose them.

// mcpRecorded are the methods whose lines a recording keeps: the steps, and find and wait, which assert what they found.
var mcpRecorded = []string{automation.Press, automation.Type, automation.Key, automation.Scroll, automation.Drag, automation.Hover, automation.SelectTab, automation.Menu, automation.Alert, automation.Wait, automation.Find}

// mcpRecorder keeps the lines of the steps an agent took while recording.
type mcpRecorder struct {
	// dir is the app's main package, which an exported test is written beside.
	dir    string
	bridge mcpBridge

	mu    sync.Mutex
	on    bool
	steps []recordedStep
	// main is the main window, the oldest windows lists, as the first step recorded left it, whose size and locale the exported test starts the app in; sized is set once it was asked for.
	main  automation.Window
	sized bool
	// run is status's run count as recording started, 0 when status did not answer.
	run int
	// last is when the last step recorded ended, or recording started.
	last time.Time
	// now is the clock steps are timed by, time.Now when nil.
	now func() time.Time
}

// recordedStep is a step's line, what it could not keep, and the time the live app ran before it since the step before ended, or recording started.
type recordedStep struct {
	line, note string
	gap        time.Duration
}

func (r *mcpRecorder) clock() time.Time {
	if r.now != nil {
		return r.now()
	}
	return time.Now()
}

// take keeps the line of method's result, a step's that succeeded and started at started, while recording.
func (r *mcpRecorder) take(ctx context.Context, method string, result json.RawMessage, started time.Time) {
	if !slices.Contains(mcpRecorded, method) {
		return
	}
	var step struct{ Line, Note string }
	if json.Unmarshal(result, &step) != nil || step.Line == "" {
		return
	}
	r.mu.Lock()
	if !r.on {
		r.mu.Unlock()
		return
	}
	r.steps = append(r.steps, recordedStep{step.Line, step.Note, started.Sub(r.last)})
	r.last = r.clock()
	ask := !r.sized
	r.sized = true
	r.mu.Unlock()
	if !ask {
		return
	}
	var ws automation.WindowsResult
	if data, err := r.bridge.call(ctx, automation.Windows, nil); err == nil && json.Unmarshal(data, &ws) == nil && len(ws.Windows) > 0 {
		r.mu.Lock()
		r.main = ws.Windows[0]
		r.mu.Unlock()
	}
}

// runCount is status's run count, 0 when it does not answer.
func (r *mcpRecorder) runCount(ctx context.Context) int {
	var s automation.StatusResult
	if data, err := r.bridge.call(ctx, automation.Status, nil); err == nil && json.Unmarshal(data, &s) == nil {
		return s.Run
	}
	return 0
}

// record starts recording afresh, or stops it.
func (r *mcpRecorder) record(ctx context.Context, p automation.RecordParams) (string, error) {
	if p.Stop {
		r.mu.Lock()
		defer r.mu.Unlock()
		if !r.on {
			return "", errors.New("not recording: record starts it")
		}
		r.on = false
		return fmt.Sprintf("stopped recording with %d steps: export writes them as a test", len(r.steps)), nil
	}
	run := r.runCount(ctx)
	r.mu.Lock()
	defer r.mu.Unlock()
	r.on, r.steps, r.main, r.sized, r.run, r.last = true, nil, automation.Window{}, false, run, r.clock()
	return "Recording successful steps, finds and waits until record with stop. A find by ID replays the lookup only. To check a changed value, wait for the expected text or state before export.", nil
}

// export answers the recording as a test's source, the notes on its steps first, and writes it to p.File when given.
func (r *mcpRecorder) export(ctx context.Context, p automation.ExportParams) (string, error) {
	r.mu.Lock()
	steps, win, started := slices.Clone(r.steps), r.main, r.run
	r.mu.Unlock()
	if len(steps) == 0 {
		return "", errors.New("nothing recorded: record, take steps, then export")
	}
	var notes []string
	for i, s := range steps {
		if s.note != "" {
			notes = append(notes, fmt.Sprintf("step %d: %s", i+1, s.note))
		}
	}
	if run := r.runCount(ctx); started > 0 && run > 0 && run != started {
		notes = append(notes, "the app restarted while recording: steps before the restart acted on the app as it was, which the test starts afresh")
	}
	dir, err := filepath.Abs(r.dir)
	if err != nil {
		return "", err
	}
	var path string
	if p.File != "" {
		if path, err = exportPath(dir, p.File, p.Overwrite); err != nil {
			return "", err
		}
	}
	src, err := exportTest(dir, p, steps, win)
	if err != nil {
		return "", err
	}
	var out strings.Builder
	if len(notes) > 0 {
		out.WriteString("notes:\n")
		for _, n := range notes {
			out.WriteString("- " + n + "\n")
		}
		out.WriteString("\n")
	}
	out.Write(src)
	if path != "" {
		if err := writeExport(path, src, p.Overwrite); err != nil {
			return "", err
		}
		fmt.Fprintf(&out, "\nwritten to %s: run it with go tool nsgo test -run '^%s$'\n", path, testName(p.Name))
	}
	return out.String(), nil
}

// writeExport writes src to path: a new file, or with overwrite one renamed over what is there, which replaces a symbolic link put at path since exportPath checked it instead of writing through it.
func writeExport(path string, src []byte, overwrite bool) error {
	if !overwrite {
		// O_EXCL fails on any file at path, a symbolic link too.
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if err != nil {
			return err
		}
		_, err = f.Write(src)
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".nsgo-export-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	_, err = f.Write(src)
	if err == nil {
		err = f.Chmod(0o644)
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp, path)
	}
	if err != nil {
		os.Remove(tmp)
	}
	return err
}

// exportPath is where file, a bare name ending in _test.go, goes in dir: never through a symbolic link, which could point out of the project, and over a file only with overwrite.
func exportPath(dir, file string, overwrite bool) (string, error) {
	if filepath.Base(file) != file || strings.HasPrefix(file, ".") || !strings.HasSuffix(file, "_test.go") || strings.ContainsAny(file, `/\`) {
		return "", fmt.Errorf("file %q: give a file name ending in _test.go, without a directory: the test goes beside the app's main package", file)
	}
	if !buildsEverywhere(file) {
		return "", fmt.Errorf("file %q: go test leaves out a file whose name starts with _, and builds one ending in a system or architecture, such as _windows_test.go, for that one alone: name the file another way", file)
	}
	path := filepath.Join(dir, file)
	info, err := os.Lstat(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return path, nil
	case err != nil:
		return "", err
	case info.Mode()&os.ModeSymlink != 0:
		return "", fmt.Errorf("%s is a symbolic link: the test is written only to a file of the project's own", path)
	case !info.Mode().IsRegular():
		return "", fmt.Errorf("%s is not a file", path)
	case !overwrite:
		return "", fmt.Errorf("%s exists: pass overwrite to replace it, or name another file", path)
	}
	return path, nil
}

// buildsEverywhere reports whether go builds file, a test file's name, for every system and architecture: whether go/build matches it for a system and an architecture none names, which a name ending in _windows or _arm64 does not, nor one go leaves out.
func buildsEverywhere(file string) bool {
	ctx := build.Default
	ctx.GOOS, ctx.GOARCH, ctx.BuildTags, ctx.ToolTags, ctx.ReleaseTags = "none", "none", nil, nil, nil
	// The name alone: the file need not exist yet, and what it holds is the export's.
	ctx.OpenFile = func(string) (io.ReadCloser, error) { return io.NopCloser(strings.NewReader("package p\n")), nil }
	ok, err := ctx.MatchFile(".", file)
	return err == nil && ok
}

// testName is name, or TestRecorded, the name DevTools' recorder gives its test.
func testName(name string) string {
	if name == "" {
		return "TestRecorded"
	}
	return name
}

// exportTest returns the test of steps as a formatted Go file of dir's package, which starts the app at win's size and in its locale.
func exportTest(dir string, p automation.ExportParams, steps []recordedStep, win automation.Window) ([]byte, error) {
	name := testName(p.Name)
	if rest, ok := strings.CutPrefix(name, "Test"); !ok || !token.IsIdentifier(name) || rest != "" && unicode.IsLower(first(rest)) {
		return nil, fmt.Errorf("test name %q: go test runs a function named Test, or Test followed by a name not starting in lower case", name)
	}
	pkg, err := readMainPackage(dir, p.File)
	if err != nil {
		return nil, err
	}
	if slices.Contains(pkg.tests, name) {
		return nil, fmt.Errorf("the package's tests already declare %s: name the test another way", name)
	}
	root := pkg.root
	if p.Root != "" {
		root, err = pkg.rootFrom(p.Root, p.App)
		if err != nil {
			return nil, err
		}
	} else if root.err != nil {
		return nil, root.err
	}

	var body strings.Builder
	start := "Start"
	if root.app {
		start = "StartApp"
	}
	fmt.Fprintf(&body, "app := nsgotest.%s(t, %s", start, root.expr)
	if win.Width > 0 && win.Height > 0 {
		fmt.Fprintf(&body, ", nsgotest.Size(%s, %s)", strconv.FormatFloat(win.Width, 'g', -1, 64), strconv.FormatFloat(win.Height, 'g', -1, 64))
	}
	// Text selectors name text in the locale the app ran in, which a test's headless platform would otherwise report as its own default. Locale sets it alone: Environment would replace the rest of the test's default environment too.
	if win.Locale != "" {
		fmt.Fprintf(&body, ", nsgotest.Locale(%s)", strconv.Quote(win.Locale))
	}
	// The live app keeps alerts until the agent answers them; a test's would answer them with their default at its next step.
	body.WriteString(", nsgotest.PendingAlerts())\n")
	for i, s := range steps {
		if err := checkLine(s.line); err != nil {
			return nil, fmt.Errorf("step %d's line %q: %v", i+1, s.line, err)
		}
		// The live app's timers and background work ran while the agent chose its next step; a test's clock moves only as its steps move it, so it moves as far, or a find of what a timer showed would find nothing yet.
		if d := advanceFor(s.gap); d > 0 {
			fmt.Fprintf(&body, "app.Advance(%s) // as long as the live app ran before the next step\n", durationExpr(d))
		}
		if s.note != "" {
			body.WriteString("// " + strings.Join(strings.Fields(s.note), " ") + "\n")
		}
		body.WriteString(s.line + "\n")
	}
	fn := fmt.Sprintf("// %s replays the steps an agent took through nsgo mcp.\nfunc %s(t *testing.T) {\n%s}\n", name, name, body.String())

	imports := []string{`"testing"`, ""}
	used, err := packagesUsed(fn)
	if err != nil {
		return nil, err
	}
	if used["time"] {
		imports = slices.Insert(imports, 1, `"time"`)
	}
	if used["core"] {
		imports = append(imports, `"github.com/nsgo-dev/nsgo/core"`)
	}
	imports = append(imports, `"github.com/nsgo-dev/nsgo/nsgotest"`)
	// The root's own imports may name core or time, which the scan of fn above has already imported, as fn holds the root: Go refuses a name imported twice.
	for spec := range strings.SplitSeq(root.imp, "\n") {
		if spec != "" && !slices.Contains(imports, spec) {
			imports = append(imports, spec)
		}
	}
	var src bytes.Buffer
	fmt.Fprintf(&src, "package %s\n\nimport (\n%s\n)\n\n", pkg.name, strings.Join(imports, "\n"))
	if !pkg.testMain {
		src.WriteString("// TestMain gives the platform the main thread under nsgo test -target.\nfunc TestMain(m *testing.M) { nsgotest.Main(m) }\n\n")
	}
	src.WriteString(fn)
	return format.Source(src.Bytes())
}

// minGap is the least time between steps an exported test advances its clock by: less is the agent's own pace, no wait the app's work needs.
const minGap = 100 * time.Millisecond

// advanceFor is how far an exported test advances its clock for gap: the gap rounded up to minGap, so what came due in it comes due, or 0 for one shorter than minGap.
func advanceFor(gap time.Duration) time.Duration {
	if gap < minGap {
		return 0
	}
	return (gap + minGap - 1) / minGap * minGap
}

// durationExpr is d, whole milliseconds, as a constant expression of package time.
func durationExpr(d time.Duration) string {
	if d%time.Second == 0 {
		return fmt.Sprintf("%d*time.Second", d/time.Second)
	}
	return fmt.Sprintf("%d*time.Millisecond", d/time.Millisecond)
}

func first(s string) rune {
	r, _ := utf8.DecodeRuneInString(s)
	return r
}

// checkLine checks that line, which the app answered, is statements and nothing more: no declaration of its own around the function it goes in.
func checkLine(line string) error {
	f, err := parser.ParseFile(token.NewFileSet(), "", "package p\nfunc _() {\n"+line+"\n}\n", parser.SkipObjectResolution)
	if err != nil {
		return err
	}
	if len(f.Decls) != 1 {
		return errors.New("not statements alone")
	}
	return nil
}

// packagesUsed reports which names fn, a function's source, selects from, such as time of time.Second: a parsed selector, never a string's text.
func packagesUsed(fn string) (map[string]bool, error) {
	f, err := parser.ParseFile(token.NewFileSet(), "", "package p\n"+fn, parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	used := map[string]bool{}
	ast.Inspect(f, func(n ast.Node) bool {
		if sel, ok := n.(*ast.SelectorExpr); ok {
			if id, ok := sel.X.(*ast.Ident); ok {
				used[id.Name] = true
			}
		}
		return true
	})
	return used, nil
}

// mainPackage is what an exported test needs of the app's main package.
type mainPackage struct {
	name string
	// tests are the functions the directory's test files declare, either package's; testMain is set when one declares TestMain.
	tests    []string
	testMain bool
	// root is what the package's nsgo.Run runs.
	root testRoot
	// imports are the non-test files' imports by the name they are used by, as an import spec.
	imports map[string]string
	// names are what the non-test files declare at package level.
	names map[string]bool
}

// testRoot is the expression a test starts: app is set for the app's function, started with StartApp; imp is the import specs it needs, a line each; err says why none was found.
type testRoot struct {
	expr string
	app  bool
	imp  string
	err  error
}

// readMainPackage reads dir's package, leaving out skip, the file an export replaces.
func readMainPackage(dir, skip string) (*mainPackage, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	fset := token.NewFileSet()
	pkg := &mainPackage{imports: map[string]string{}, names: map[string]bool{}}
	var files []*ast.File
	for _, e := range entries {
		n := e.Name()
		if e.IsDir() || !strings.HasSuffix(n, ".go") || strings.HasPrefix(n, ".") || strings.HasPrefix(n, "_") || n == skip {
			continue
		}
		path := filepath.Join(dir, n)
		if info, err := os.Stat(path); err != nil || !info.Mode().IsRegular() {
			// Not a file go builds, such as a link to nothing.
			continue
		}
		test := strings.HasSuffix(n, "_test.go")
		f, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
		if err != nil {
			return nil, err
		}
		if test {
			for _, d := range f.Decls {
				if fd, ok := d.(*ast.FuncDecl); ok && fd.Recv == nil {
					pkg.tests = append(pkg.tests, fd.Name.Name)
					pkg.testMain = pkg.testMain || fd.Name.Name == "TestMain"
				}
			}
			continue
		}
		files = append(files, f)
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("%s has no Go files", dir)
	}
	for _, f := range files {
		for _, imp := range f.Imports {
			if local, spec := importName(imp); local != "_" && local != "." {
				pkg.imports[local] = spec
			}
		}
		for _, d := range f.Decls {
			switch d := d.(type) {
			case *ast.FuncDecl:
				if d.Recv == nil {
					pkg.names[d.Name.Name] = true
				}
			case *ast.GenDecl:
				for _, sp := range d.Specs {
					switch sp := sp.(type) {
					case *ast.ValueSpec:
						for _, n := range sp.Names {
							pkg.names[n.Name] = true
						}
					case *ast.TypeSpec:
						pkg.names[sp.Name.Name] = true
					}
				}
			}
		}
	}
	pkg.name = files[0].Name.Name
	pkg.root = findRoot(files)
	return pkg, nil
}

// nsgoPath is the import path of package nsgo, whose Run an app's main calls.
const nsgoPath = "github.com/nsgo-dev/nsgo"

// findRoot returns what the files' nsgo.Run runs: a function of the package, started with Start when it returns a view and StartApp when it is the app's function, a variable, which a TSX app's Root is, or another package's name, as examples/embedded's app.App is, which counts as a view: only the package's own files are read, so export's app param says it is the app's function.
func findRoot(files []*ast.File) testRoot {
	funcs := map[string]*ast.FuncType{}
	vars := map[string]*ast.ValueSpec{}
	for _, f := range files {
		for _, d := range f.Decls {
			switch d := d.(type) {
			case *ast.FuncDecl:
				if d.Recv == nil {
					funcs[d.Name.Name] = d.Type
				}
			case *ast.GenDecl:
				if d.Tok == token.VAR {
					for _, s := range d.Specs {
						for _, n := range s.(*ast.ValueSpec).Names {
							vars[n.Name] = s.(*ast.ValueSpec)
						}
					}
				}
			}
		}
	}
	var roots []testRoot
	for _, f := range files {
		nsgo := ""
		imports := map[string]string{}
		for _, imp := range f.Imports {
			local, spec := importName(imp)
			if path, _ := strconv.Unquote(imp.Path.Value); path == nsgoPath {
				nsgo = local
			}
			imports[local] = spec
		}
		if nsgo == "" || nsgo == "_" || nsgo == "." {
			continue
		}
		ast.Inspect(f, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || len(call.Args) == 0 {
				return true
			}
			fun := call.Fun
			switch x := fun.(type) {
			case *ast.IndexExpr:
				fun = x.X
			case *ast.IndexListExpr:
				fun = x.X
			}
			sel, ok := fun.(*ast.SelectorExpr)
			if !ok || sel.Sel.Name != "Run" {
				return true
			}
			if id, ok := sel.X.(*ast.Ident); !ok || id.Name != nsgo {
				return true
			}
			roots = append(roots, rootOf(call.Args[0], funcs, vars, imports))
			return true
		})
	}
	if len(roots) == 0 {
		return testRoot{err: errors.New("no nsgo.Run found in the package: pass root, the expression the test starts, and app when it is the app's function")}
	}
	for _, r := range roots[1:] {
		if r != roots[0] {
			return testRoot{err: errors.New("the package's files run different things with nsgo.Run: pass root, the expression the test starts, and app when it is the app's function")}
		}
	}
	return roots[0]
}

// importName is the name a file uses imp by and the import spec that gives an exported test the same name: imp's own name, or else the name its package is assumed to have, as goimports assumes it, written out when it is not the path's last element (github.com/x/ui/v2 is ui, github.com/x/go-ui ui, gopkg.in/yaml.v3 yaml).
func importName(imp *ast.ImportSpec) (local, spec string) {
	if imp.Name != nil {
		return imp.Name.Name, imp.Name.Name + " " + imp.Path.Value
	}
	path, _ := strconv.Unquote(imp.Path.Value)
	base := pathpkg.Base(path)
	name := base
	if rest, ok := strings.CutPrefix(name, "v"); ok {
		if _, err := strconv.Atoi(rest); err == nil && pathpkg.Dir(path) != "." {
			name = pathpkg.Base(pathpkg.Dir(path))
		}
	}
	name = strings.TrimPrefix(name, "go-")
	if i := strings.IndexFunc(name, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_' }); i >= 0 {
		name = name[:i]
	}
	if name == base {
		return name, imp.Path.Value
	}
	return name, name + " " + imp.Path.Value
}

// rootOf is the root arg, nsgo.Run's argument, names.
func rootOf(arg ast.Expr, funcs map[string]*ast.FuncType, vars map[string]*ast.ValueSpec, imports map[string]string) testRoot {
	unknown := testRoot{err: errors.New("nsgo.Run runs neither a function nor a variable the export can name: pass root, the expression the test starts, and app when it is the app's function")}
	switch x := arg.(type) {
	case *ast.Ident:
		if ft, ok := funcs[x.Name]; ok {
			return testRoot{expr: x.Name, app: !returns(ft)}
		}
		if spec, ok := vars[x.Name]; ok {
			app := false
			if ft, ok := spec.Type.(*ast.FuncType); ok {
				app = !returns(ft)
			} else if i := slices.IndexFunc(spec.Names, func(n *ast.Ident) bool { return n.Name == x.Name }); i < len(spec.Values) {
				if lit, ok := spec.Values[i].(*ast.FuncLit); ok {
					app = !returns(lit.Type)
				}
			}
			return testRoot{expr: x.Name, app: app}
		}
	case *ast.SelectorExpr:
		if pkg, ok := x.X.(*ast.Ident); ok && imports[pkg.Name] != "" {
			// Another package's declaration is not read, so it is taken for a root view.
			return testRoot{expr: pkg.Name + "." + x.Sel.Name, imp: imports[pkg.Name]}
		}
	}
	return unknown
}

func returns(ft *ast.FuncType) bool { return ft.Results != nil && len(ft.Results.List) > 0 }

// rootFrom is the root expr names, as export's root param gives it, with the imports of the packages it selects from: refused when it selects from a name neither the package nor expr declares nor the package's files import, which the exported test could not build with.
func (pkg *mainPackage) rootFrom(expr string, app bool) (testRoot, error) {
	e, err := parser.ParseExpr(expr)
	if err != nil {
		return testRoot{}, fmt.Errorf("root %q: %v", expr, err)
	}
	declared := declaredIn(e)
	var specs []string
	var unknown error
	ast.Inspect(e, func(n ast.Node) bool {
		sel, ok := n.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		id, ok := sel.X.(*ast.Ident)
		switch {
		case !ok || declared[id.Name] || pkg.names[id.Name]:
		case pkg.imports[id.Name] != "":
			if spec := pkg.imports[id.Name]; !slices.Contains(specs, spec) {
				specs = append(specs, spec)
			}
		case unknown == nil:
			unknown = fmt.Errorf("root %q selects from %s, which the package neither declares nor imports by that name: name the root as the package's own files do", expr, id.Name)
		}
		return true
	})
	if unknown != nil {
		return testRoot{}, unknown
	}
	return testRoot{expr: expr, app: app, imp: strings.Join(specs, "\n")}, nil
}

// declaredIn are the names e declares itself, such as a function literal's parameters and variables.
func declaredIn(e ast.Expr) map[string]bool {
	names := map[string]bool{}
	add := func(ids ...*ast.Ident) {
		for _, id := range ids {
			names[id.Name] = true
		}
	}
	ast.Inspect(e, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.Field:
			add(n.Names...)
		case *ast.ValueSpec:
			add(n.Names...)
		case *ast.TypeSpec:
			add(n.Name)
		case *ast.AssignStmt:
			if n.Tok == token.DEFINE {
				for _, l := range n.Lhs {
					if id, ok := l.(*ast.Ident); ok {
						add(id)
					}
				}
			}
		case *ast.RangeStmt:
			if n.Tok == token.DEFINE {
				for _, l := range []ast.Expr{n.Key, n.Value} {
					if id, ok := l.(*ast.Ident); ok {
						add(id)
					}
				}
			}
		}
		return true
	})
	return names
}

// addRecordTools adds the tools nsgo mcp answers itself: record and export.
func addRecordTools(s *mcp.Server, rec *mcpRecorder) {
	text := func(out string, err error) (*mcp.CallToolResult, any, error) {
		if err != nil {
			return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: err.Error()}}}, nil, nil
		}
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: out}}}, nil, nil
	}
	mcp.AddTool(s, &mcp.Tool{Name: automation.Record, Description: "Start recording the steps taken, afresh, to export them as an nsgotest test, or stop with stop. The test starts the app afresh with empty storage, so start on the app's first screen (reload first otherwise)"},
		func(ctx context.Context, _ *mcp.CallToolRequest, in automation.RecordParams) (*mcp.CallToolResult, any, error) {
			return text(rec.record(ctx, in))
		})
	mcp.AddTool(s, &mcp.Tool{Name: automation.Export, Description: "The steps recorded as a Go test, nsgotest calls with stable selectors that go tool nsgo test replays headless, after the notes on what a step could not keep; with file, also written beside the app's main package"},
		func(ctx context.Context, _ *mcp.CallToolRequest, in automation.ExportParams) (*mcp.CallToolResult, any, error) {
			return text(rec.export(ctx, in))
		})
}
