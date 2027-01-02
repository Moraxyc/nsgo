package moduletest

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// TestGoFixInlineForwarders checks the forwarding declarations that keep a renamed or moved public API for one minor release: each exported //go:fix inline declaration in a public package carries a Deprecated: paragraph and has a shape go fix inlines (docs/architecture/api-stability.md#renames-and-moves).
func TestGoFixInlineForwarders(t *testing.T) {
	snap, err := loadModuleSnapshot()
	if err != nil {
		t.Fatalf("load module snapshot: %v", err)
	}
	fset := token.NewFileSet()
	for _, d := range snap.dirs {
		rel, ok := inModule(d.importPath)
		if !ok || !publicPackage(rel) {
			continue
		}
		for _, info := range snap.entries[d.dir] {
			if strings.HasSuffix(info.Name(), "_test.go") {
				continue
			}
			path := filepath.Join(d.dir, info.Name())
			src := snap.files[path]
			if fileIsBuildIgnored(src) || !strings.Contains(string(src), "//go:fix inline") {
				continue
			}
			f, err := parser.ParseFile(fset, path, src, parser.ParseComments)
			if err != nil {
				t.Fatalf("parse %s: %v", path, err)
			}
			for _, p := range goFixInlineProblems(fset, f) {
				t.Error(p)
			}
		}
	}
}

func TestGoFixInlineProblems(t *testing.T) {
	cases := []struct {
		name, src string
		want      int
	}{
		{"function", "// Deprecated: Use Frame.\n//\n//go:fix inline\nfunc Bounds() int { return Frame() }", 0},
		{"statement call", "// Deprecated: Use Close.\n//\n//go:fix inline\nfunc Stop(x int) { Close(x) }", 0},
		{"method", "// Deprecated: Use Send.\n//\n//go:fix inline\nfunc (t *T) Write(b []byte) bool { return t.Send(b) }", 0},
		{"moved function", "// Deprecated: Use updater.SetChannel.\n//\n//go:fix inline\nfunc SetChannel(s string) { updater.SetChannel(s) }", 0},
		{"receiver as argument", "// Deprecated: Use Use.\n//\n//go:fix inline\nfunc (t *T) Put(b []byte) bool { return Use(t, b) }", 0},
		{"variadic", "// Deprecated: Use Join.\n//\n//go:fix inline\nfunc Cat(sep string, s ...string) string { return Join(sep, s...) }", 0},
		{"generic", "// Deprecated: Use Map.\n//\n//go:fix inline\nfunc Apply[T any](v []T, f func(T) T) []T { return Map[T](v, f) }", 0},
		{"config struct", "// Deprecated: Use New.\n//\n//go:fix inline\nfunc Old(w int, f Format, x Features) int { return New(w, Config{Format: f, Features: new(x)}) }", 0},
		{"moved config struct", "// Deprecated: Use p.New.\n//\n//go:fix inline\nfunc Old(f Format) int { return p.New(p.Config{Format: f}) }", 0},
		{"config struct drops a parameter", "// Deprecated: Use New.\n//\n//go:fix inline\nfunc Old(w, h int) int { return New(Config{Width: w}) }", 1},
		{"config struct reordered", "// Deprecated: Use New.\n//\n//go:fix inline\nfunc Old(w, h int) int { return New(Config{Height: h, Width: w}) }", 1},
		{"config struct takes an address", "// Deprecated: Use New.\n//\n//go:fix inline\nfunc Old(x Features) int { return New(Config{Features: &x}) }", 1},
		{"config struct with a constant", "// Deprecated: Use New.\n//\n//go:fix inline\nfunc Old(w int) int { return New(Config{Width: w, Height: height}) }", 1},
		{"unkeyed config struct", "// Deprecated: Use New.\n//\n//go:fix inline\nfunc Old(w int) int { return New(Config{w}) }", 1},
		{"unexported config struct", "// Deprecated: Use New.\n//\n//go:fix inline\nfunc Old(w int) int { return New(config{Width: w}) }", 1},
		{"unexported config field", "// Deprecated: Use New.\n//\n//go:fix inline\nfunc Old(w int) int { return New(Config{width: w}) }", 1},
		{"parameter twice", "// Deprecated: Use New.\n//\n//go:fix inline\nfunc Old(x int) int { return New(x, x) }", 1},
		{"parameter dropped", "// Deprecated: Use New.\n//\n//go:fix inline\nfunc Old(x, y int) int { return New(x) }", 1},
		{"parameters reordered", "// Deprecated: Use New.\n//\n//go:fix inline\nfunc Old(x, y int) int { return New(y, x) }", 1},
		{"parameter in expression", "// Deprecated: Use New.\n//\n//go:fix inline\nfunc Old(x int) int { return New(x + 1) }", 1},
		{"parameter as callee", "// Deprecated: Use Do.\n//\n//go:fix inline\nfunc Old(x T) { x.Do() }", 1},
		{"blank parameter", "// Deprecated: Use New.\n//\n//go:fix inline\nfunc Old(_ int) int { return New() }", 1},
		{"unnamed receiver", "// Deprecated: Use New.\n//\n//go:fix inline\nfunc (T) Old() int { return New() }", 1},
		{"receiver twice", "// Deprecated: Use Send.\n//\n//go:fix inline\nfunc (t *T) Write() bool { return t.Send(t) }", 1},
		{"variadic not spread", "// Deprecated: Use Join.\n//\n//go:fix inline\nfunc Cat(s ...string) string { return Join(s) }", 1},
		{"spread without variadic", "// Deprecated: Use Join.\n//\n//go:fix inline\nfunc Cat(s []string) string { return Join(s...) }", 1},
		{"unexported function", "// Deprecated: Use Frame.\n//\n//go:fix inline\nfunc Bounds(v int) int { return frame(v) }", 1},
		{"unexported method", "// Deprecated: Use Send.\n//\n//go:fix inline\nfunc (t *T) Write(b []byte) bool { return t.send(b) }", 1},
		{"unexported moved function", "// Deprecated: Use updater.SetChannel.\n//\n//go:fix inline\nfunc SetChannel(s string) { updater.setChannel(s) }", 1},
		{"unexported generic", "// Deprecated: Use Map.\n//\n//go:fix inline\nfunc Apply[T any](v []T) []T { return apply[T](v) }", 1},
		{"unexported constant", "// Deprecated: Use ButtonDanger.\n//\n//go:fix inline\nconst Danger = buttonDanger", 1},
		{"unexported alias", "// Deprecated: Use Composition.\n//\n//go:fix inline\ntype Preedit = composition", 1},
		{"constant", "// Deprecated: Use ButtonDanger.\n//\n//go:fix inline\nconst Danger = ButtonDanger", 0},
		{"constant group", "// Deprecated: Use the Button names.\n//\n//go:fix inline\nconst (\n\tDanger = ButtonDanger\n\tPrimary = ui.ButtonPrimary\n)", 0},
		{"alias", "// Deprecated: Use Composition.\n//\n//go:fix inline\ntype Preedit = Composition", 0},
		{"alias in group", "type (\n\t// Deprecated: Use Composition.\n\t//\n\t//go:fix inline\n\tPreedit = Composition\n)", 0},
		{"no directive", "func Frame() int { return 1 }", 0},
		{"unexported", "//go:fix inline\nfunc ptr[T any](v T) *T { return new(v) }", 0},
		{"not deprecated", "//go:fix inline\nfunc Bounds() int { return Frame() }", 1},
		{"two statements", "// Deprecated: Use ParsePublic.\n//\n//go:fix inline\nfunc DecodePublic(s string) (K, error) {\n\tk, err := ParsePublic(s)\n\treturn k.Raw(), err\n}", 1},
		{"no call", "// Deprecated: Use 1.\n//\n//go:fix inline\nfunc One() int { return 1 }", 1},
		{"literal constant", "// Deprecated: Use Two.\n//\n//go:fix inline\nconst Two = 2", 1},
		{"defined type", "// Deprecated: Use Composition.\n//\n//go:fix inline\ntype Preedit Composition", 1},
		{"variable", "// Deprecated: Use Default.\n//\n//go:fix inline\nvar Std = Default", 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			fset := token.NewFileSet()
			f, err := parser.ParseFile(fset, "x.go", "package x\n\n"+c.src+"\n", parser.ParseComments)
			if err != nil {
				t.Fatal(err)
			}
			if got := goFixInlineProblems(fset, f); len(got) != c.want {
				t.Errorf("problems = %q, want %d", got, c.want)
			}
		})
	}
}

// goFixInlineProblems lists the exported //go:fix inline declarations in f that lack a Deprecated: paragraph or that go fix would not inline: it inlines a function at every call only when the call reduces to its body without a binding or a function literal, which a body of one call that passes its receiver and parameters on once each, in order, as bare names or as fields of a config struct guarantees (go fix leaves Old(f()) alone when Old's body is New(x, x)), a constant only when it names another, and a type only when it is an alias.
func goFixInlineProblems(fset *token.FileSet, f *ast.File) []string {
	var problems []string
	report := func(pos token.Pos, format string, args ...any) {
		problems = append(problems, fmt.Sprintf("%s: "+format, append([]any{fset.Position(pos)}, args...)...))
	}
	for _, decl := range f.Decls {
		switch decl := decl.(type) {
		case *ast.FuncDecl:
			if !hasGoFixInline(decl.Doc) || !decl.Name.IsExported() {
				continue
			}
			if !hasDeprecated(decl.Doc) {
				report(decl.Pos(), "//go:fix inline func %s has no Deprecated: paragraph naming its replacement", decl.Name.Name)
			}
			if !forwardsOneCall(decl) {
				report(decl.Pos(), "//go:fix inline func %s must be one call of its replacement passing its receiver and parameters once each, in order, as they are or as fields of an exported config struct, which go fix inlines at every call; any other body leaves some callers to break", decl.Name.Name)
			} else if !namesExported(callee(decl)) {
				report(decl.Pos(), "//go:fix inline func %s must call an exported replacement, as go fix does not inline a body naming an unexported identifier into another package", decl.Name.Name)
			}
		case *ast.GenDecl:
			group := hasGoFixInline(decl.Doc)
			for _, spec := range decl.Specs {
				switch spec := spec.(type) {
				case *ast.ValueSpec:
					if !group && !hasGoFixInline(spec.Doc) || !spec.Names[0].IsExported() {
						continue
					}
					name := spec.Names[0].Name
					if !hasDeprecated(decl.Doc) && !hasDeprecated(spec.Doc) {
						report(spec.Pos(), "//go:fix inline %s %s has no Deprecated: paragraph naming its replacement", decl.Tok, name)
					}
					if decl.Tok != token.CONST {
						report(spec.Pos(), "//go:fix inline var %s: go fix inlines only functions, constants and type aliases", name)
						continue
					}
					if len(spec.Values) != len(spec.Names) || slices.ContainsFunc(spec.Values, func(v ast.Expr) bool { return !isName(v) || !namesExported(v) }) {
						report(spec.Pos(), "//go:fix inline const %s must name another exported constant", name)
					}
				case *ast.TypeSpec:
					if !group && !hasGoFixInline(spec.Doc) || !spec.Name.IsExported() {
						continue
					}
					if !hasDeprecated(decl.Doc) && !hasDeprecated(spec.Doc) {
						report(spec.Pos(), "//go:fix inline type %s has no Deprecated: paragraph naming its replacement", spec.Name.Name)
					}
					if !spec.Assign.IsValid() {
						report(spec.Pos(), "//go:fix inline type %s must be an alias (type %s = ...)", spec.Name.Name, spec.Name.Name)
					} else if !namesExported(spec.Type) {
						report(spec.Pos(), "//go:fix inline type %s must alias an exported type", spec.Name.Name)
					}
				}
			}
		}
	}
	return problems
}

func hasGoFixInline(doc *ast.CommentGroup) bool {
	return doc != nil && slices.ContainsFunc(doc.List, func(c *ast.Comment) bool { return strings.TrimSpace(c.Text) == "//go:fix inline" })
}

func hasDeprecated(doc *ast.CommentGroup) bool {
	if doc == nil {
		return false
	}
	for line := range strings.SplitSeq(doc.Text(), "\n") {
		if strings.HasPrefix(line, "Deprecated: ") {
			return true
		}
	}
	return false
}

// forwardsOneCall reports whether decl's body is one call whose operands are exactly its receiver and parameters, each a bare name used once and in order, or a field of an exported struct literal that sets nothing else (configFields), with a variadic parameter passed on as x...: go fix leaves a call whose arguments would need a binding, such as Old(f()) when Old uses x twice, drops it or reorders it.
func forwardsOneCall(decl *ast.FuncDecl) bool {
	body := decl.Body
	if body == nil || len(body.List) != 1 {
		return false
	}
	var call *ast.CallExpr
	switch s := body.List[0].(type) {
	case *ast.ExprStmt:
		call, _ = s.X.(*ast.CallExpr)
	case *ast.ReturnStmt:
		if len(s.Results) == 1 {
			call, _ = s.Results[0].(*ast.CallExpr)
		}
	}
	if call == nil {
		return false
	}
	var names []string
	if decl.Recv != nil {
		names = fieldNames(decl.Recv)
		if names == nil {
			return false
		}
	}
	params := fieldNames(decl.Type.Params)
	if params == nil {
		return false
	}
	names = append(names, params...)
	var operands []ast.Expr
	for _, arg := range call.Args {
		operands = append(operands, configFields(arg)...)
	}
	if sel, ok := call.Fun.(*ast.SelectorExpr); ok && decl.Recv != nil {
		if id, ok := sel.X.(*ast.Ident); ok && id.Name == names[0] {
			operands = append([]ast.Expr{sel.X}, operands...)
		}
	}
	if len(operands) != len(names) {
		return false
	}
	for i, op := range operands {
		if id, ok := op.(*ast.Ident); !ok || id.Name != names[i] {
			return false
		}
	}
	variadic := false
	if fields := decl.Type.Params.List; len(fields) > 0 {
		_, variadic = fields[len(fields)-1].Type.(*ast.Ellipsis)
	}
	if variadic != call.Ellipsis.IsValid() {
		return false
	}
	uses := map[string]int{}
	ast.Inspect(call, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.SelectorExpr:
			ast.Inspect(n.X, func(n ast.Node) bool {
				if id, ok := n.(*ast.Ident); ok {
					uses[id.Name]++
				}
				return true
			})
			return false
		case *ast.Ident:
			uses[n.Name]++
		}
		return true
	})
	return !slices.ContainsFunc(names, func(name string) bool { return uses[name] != 1 })
}

// configFields returns what arg, a literal of an exported struct with every field keyed and exported, sets its fields to, or arg itself when it is anything else. A field that points takes new(x), whose operand counts as x: go fix inlines it, where &x would need x bound to a variable.
func configFields(arg ast.Expr) []ast.Expr {
	lit, ok := arg.(*ast.CompositeLit)
	if !ok || !isName(lit.Type) || !namesExported(lit.Type) {
		return []ast.Expr{arg}
	}
	var values []ast.Expr
	for _, el := range lit.Elts {
		kv, ok := el.(*ast.KeyValueExpr)
		if !ok || !isName(kv.Key) || !namesExported(kv.Key) {
			return []ast.Expr{arg}
		}
		value := kv.Value
		if call, ok := value.(*ast.CallExpr); ok && len(call.Args) == 1 {
			if id, ok := call.Fun.(*ast.Ident); ok && id.Name == "new" {
				value = call.Args[0]
			}
		}
		values = append(values, value)
	}
	return values
}

// fieldNames lists fields' names in order, or nil when one is unnamed or blank, as a forwarder would then drop an argument; an empty list gives an empty, non-nil slice.
func fieldNames(fields *ast.FieldList) []string {
	names := []string{}
	for _, f := range fields.List {
		if len(f.Names) == 0 {
			return nil
		}
		for _, n := range f.Names {
			if n.Name == "_" {
				return nil
			}
			names = append(names, n.Name)
		}
	}
	return names
}

// callee returns the function a forwarder's single call names, which forwardsOneCall has checked is there.
func callee(decl *ast.FuncDecl) ast.Expr {
	switch s := decl.Body.List[0].(type) {
	case *ast.ExprStmt:
		return s.X.(*ast.CallExpr).Fun
	case *ast.ReturnStmt:
		return s.Results[0].(*ast.CallExpr).Fun
	}
	return nil
}

// namesExported reports whether e, a name, a qualified name, a method selector or an instantiation of one, ends in an exported identifier; any other expression passes, as the shape checks judge it.
func namesExported(e ast.Expr) bool {
	switch x := e.(type) {
	case *ast.IndexExpr:
		return namesExported(x.X)
	case *ast.IndexListExpr:
		return namesExported(x.X)
	case *ast.Ident:
		return x.IsExported()
	case *ast.SelectorExpr:
		return x.Sel.IsExported()
	}
	return true
}

func isName(e ast.Expr) bool {
	switch e := e.(type) {
	case *ast.Ident:
		return true
	case *ast.SelectorExpr:
		_, ok := e.X.(*ast.Ident)
		return ok
	}
	return false
}
