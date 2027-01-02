package main

import (
	"context"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/nsgo-dev/nsgo/internal/tailwind"
)

// unknownClassFinding is one unknown static Tailwind class found in a Go source
// file by nsgo check.
type unknownClassFinding struct {
	File   string
	Line   int
	Column int
	Class  string
}

// checkUnknownClasses scans non-test Go files in dirs (default p.Dir) for unknown static
// Tailwind classes and reports each as a warning without failing the check.
func checkUnknownClasses(ctx context.Context, p *project, dirs ...string) {
	if p == nil || p.Dir == "" {
		return
	}
	if len(dirs) == 0 {
		dirs = []string{p.Dir}
	}
	root, err := filepath.Abs(p.Dir)
	if err != nil {
		root = p.Dir
	}
	for _, dir := range dirs {
		findings := findUnknownClasses(dir)
		absDir, err := filepath.Abs(dir)
		if err != nil {
			absDir = dir
		}
		prefix := ""
		if rel, err := filepath.Rel(root, absDir); err == nil && rel != "." {
			prefix = rel
		}
		for _, f := range findings {
			file := f.File
			if prefix != "" {
				file = filepath.ToSlash(filepath.Join(prefix, f.File))
			}
			text := fmt.Sprintf("%s:%d:%d: unknown class `%s`", file, f.Line, f.Column, f.Class)
			checkWarn(ctx, checkDiagnostic{
				Code:     "nsgo-unknown-class",
				Severity: severityWarning,
				Source:   "nsgo",
				File:     file,
				Line:     f.Line,
				Column:   f.Column,
				Message:  fmt.Sprintf("unknown class `%s`", f.Class),
			}, text)
		}
	}
}

// findUnknownClasses walks non-test Go files under dir (skipping hidden
// directories, vendor, testdata, node_modules, target and nested apps with
// their own nsgo.yaml or go.mod) and checks static Tailwind class strings
// against NSGo's Tailwind grammar, default theme and any statically declared
// app theme colors.
func findUnknownClasses(dir string) []unknownClassFinding {
	absDir, err := filepath.Abs(dir)
	if err != nil {
		absDir = dir
	}
	var goFiles []string
	_ = filepath.WalkDir(absDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if path == absDir {
				return nil
			}
			name := d.Name()
			if strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") ||
				name == "vendor" || name == "testdata" || name == "node_modules" || name == "target" {
				return filepath.SkipDir
			}
			// Skip nested apps or nested modules; each is checked on its own.
			if fileExists(filepath.Join(path, manifestFileName)) || fileExists(filepath.Join(path, "go.mod")) {
				return filepath.SkipDir
			}
			return nil
		}
		name := d.Name()
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			return nil
		}
		goFiles = append(goFiles, path)
		return nil
	})
	slices.Sort(goFiles)
	if len(goFiles) == 0 {
		return nil
	}

	type parsedFile struct {
		path      string
		rel       string
		fset      *token.FileSet
		file      *ast.File
		nsgoPkgs  map[string]string // local ident -> import path
		isNSGoPkg bool
		coreLocal string
	}

	inNSGoModule := false
	if mod, err := importPathOf(moduleRootOf(absDir)); err == nil && mod == nsgoModule {
		inNSGoModule = true
	}

	var parsed []parsedFile
	extraColors := map[string]bool{}
	for _, path := range goFiles {
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			// Leave syntax errors to go vet / gofmt.
			continue
		}
		nsgoPkgs, coreLocal := collectNSGoImports(f)
		isOwn := inNSGoModule && isNSGoUIPackageDir(absDir, path)
		if len(nsgoPkgs) == 0 && !isOwn {
			continue
		}
		relPath, err := filepath.Rel(absDir, path)
		if err != nil {
			relPath = path
		}
		relPath = filepath.ToSlash(relPath)
		collectStaticThemeColors(f, extraColors)
		parsed = append(parsed, parsedFile{
			path:      path,
			rel:       relPath,
			fset:      fset,
			file:      f,
			nsgoPkgs:  nsgoPkgs,
			isNSGoPkg: isOwn,
			coreLocal: coreLocal,
		})
	}
	if len(parsed) == 0 {
		return nil
	}

	var findings []unknownClassFinding
	for _, pf := range parsed {
		consts := collectStringConsts(pf.file)
		ast.Inspect(pf.file, func(n ast.Node) bool {
			switch node := n.(type) {
			case *ast.CompositeLit:
				if !compositeLitAllowsClassCheck(node, pf.nsgoPkgs) {
					return true
				}
				for _, elt := range node.Elts {
					kv, ok := elt.(*ast.KeyValueExpr)
					if !ok {
						continue
					}
					key, ok := kv.Key.(*ast.Ident)
					if !ok {
						continue
					}
					if isClassFieldName(key.Name) {
						checkClassExpr(pf.fset, pf.rel, kv.Value, consts, extraColors, &findings)
					} else if isClassFuncFieldName(key.Name) {
						checkClassFuncExpr(pf.fset, pf.rel, kv.Value, consts, extraColors, &findings)
					}
				}
			case *ast.AssignStmt:
				for i, lhs := range node.Lhs {
					if i >= len(node.Rhs) {
						break
					}
					sel, ok := lhs.(*ast.SelectorExpr)
					if !ok || !isClassFieldName(sel.Sel.Name) {
						continue
					}
					checkClassExpr(pf.fset, pf.rel, node.Rhs[i], consts, extraColors, &findings)
				}
			case *ast.CallExpr:
				if len(node.Args) == 0 {
					return true
				}
				if isCoreClassCall(node.Fun, pf.coreLocal, pf.isNSGoPkg && pf.file.Name.Name == "core") {
					checkClassExpr(pf.fset, pf.rel, node.Args[0], consts, extraColors, &findings)
				}
			}
			return true
		})
	}
	slices.SortFunc(findings, func(a, b unknownClassFinding) int {
		if a.File != b.File {
			return strings.Compare(a.File, b.File)
		}
		if a.Line != b.Line {
			return a.Line - b.Line
		}
		if a.Column != b.Column {
			return a.Column - b.Column
		}
		return strings.Compare(a.Class, b.Class)
	})
	return findings
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func isNSGoUIImport(imp string) bool {
	if imp == nsgoModule+"/core" || imp == nsgoModule+"/base" || imp == nsgoModule+"/ui" ||
		imp == nsgoModule+"/mobile" || imp == nsgoModule+"/desktop" || imp == nsgoModule+"/web" {
		return true
	}
	return strings.HasPrefix(imp, nsgoModule+"/base/") || strings.HasPrefix(imp, nsgoModule+"/ui/")
}

func isNSGoUIPackageDir(root, file string) bool {
	rel, err := filepath.Rel(root, filepath.Dir(file))
	if err != nil {
		return false
	}
	rel = filepath.ToSlash(rel)
	switch rel {
	case "core", "base", "ui", "mobile", "desktop", "web":
		return true
	}
	return strings.HasPrefix(rel, "base/") || strings.HasPrefix(rel, "ui/")
}

func collectNSGoImports(f *ast.File) (nsgoPkgs map[string]string, coreLocal string) {
	nsgoPkgs = map[string]string{}
	for _, imp := range f.Imports {
		path, err := strconv.Unquote(imp.Path.Value)
		if err != nil || !isNSGoUIImport(path) {
			continue
		}
		local := ""
		if imp.Name != nil {
			if imp.Name.Name == "_" || imp.Name.Name == "." {
				if path == nsgoModule+"/core" && imp.Name.Name == "." {
					coreLocal = "."
				}
				nsgoPkgs[imp.Name.Name] = path
				continue
			}
			local = imp.Name.Name
		} else {
			local = path[strings.LastIndexByte(path, '/')+1:]
		}
		nsgoPkgs[local] = path
		if path == nsgoModule+"/core" {
			coreLocal = local
		}
	}
	return nsgoPkgs, coreLocal
}

// compositeLitAllowsClassCheck reports whether a composite literal's type can
// hold NSGo Tailwind class fields: NSGo UI types, unqualified local types, or
// untyped element literals; explicit types from unrelated imported packages
// (such as asn1.RawValue) are skipped.
func compositeLitAllowsClassCheck(lit *ast.CompositeLit, nsgoPkgs map[string]string) bool {
	if lit.Type == nil {
		return true
	}
	sel, ok := lit.Type.(*ast.SelectorExpr)
	if !ok {
		return true
	}
	pkg, ok := sel.X.(*ast.Ident)
	if !ok {
		return true
	}
	_, known := nsgoPkgs[pkg.Name]
	return known
}

func isClassFieldName(name string) bool {
	return name == "Class" || (len(name) > len("Class") && strings.HasSuffix(name, "Class"))
}

func isClassFuncFieldName(name string) bool {
	return name == "ClassFunc" || (len(name) > len("ClassFunc") && strings.HasSuffix(name, "ClassFunc"))
}

func isCoreClassCall(fun ast.Expr, coreLocal string, inCorePkg bool) bool {
	switch fn := fun.(type) {
	case *ast.SelectorExpr:
		switch fn.Sel.Name {
		case "Box", "PropClass":
			if id, ok := fn.X.(*ast.Ident); ok && coreLocal != "" && id.Name == coreLocal {
				return true
			}
		case "SetClass":
			return true
		}
	case *ast.Ident:
		if (inCorePkg || coreLocal == ".") && (fn.Name == "Box" || fn.Name == "PropClass") {
			return true
		}
	}
	return false
}

func collectStringConsts(f *ast.File) map[string]string {
	consts := map[string]string{}
	for _, decl := range f.Decls {
		gd, ok := decl.(*ast.GenDecl)
		if !ok || gd.Tok != token.CONST {
			continue
		}
		for _, spec := range gd.Specs {
			vs, ok := spec.(*ast.ValueSpec)
			if !ok {
				continue
			}
			for i, name := range vs.Names {
				if i >= len(vs.Values) {
					break
				}
				if s, ok := staticStringValue(vs.Values[i], consts); ok {
					consts[name.Name] = s
				}
			}
		}
	}
	return consts
}

func collectStaticThemeColors(f *ast.File, out map[string]bool) {
	ast.Inspect(f, func(n ast.Node) bool {
		switch node := n.(type) {
		case *ast.CallExpr:
			if sel, ok := node.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "SetColor" && len(node.Args) >= 1 {
				if lit, ok := node.Args[0].(*ast.BasicLit); ok && lit.Kind == token.STRING {
					if name, err := strconv.Unquote(lit.Value); err == nil && name != "" {
						out[name] = true
					}
				}
			}
		case *ast.CompositeLit:
			for _, elt := range node.Elts {
				kv, ok := elt.(*ast.KeyValueExpr)
				if !ok {
					continue
				}
				if key, ok := kv.Key.(*ast.Ident); ok && key.Name == "Colors" {
					if m, ok := kv.Value.(*ast.CompositeLit); ok {
						for _, me := range m.Elts {
							if mkv, ok := me.(*ast.KeyValueExpr); ok {
								if lit, ok := mkv.Key.(*ast.BasicLit); ok && lit.Kind == token.STRING {
									if name, err := strconv.Unquote(lit.Value); err == nil && name != "" {
										out[name] = true
									}
								}
							}
						}
					}
				}
			}
		}
		return true
	})
}

func checkClassFuncExpr(fset *token.FileSet, rel string, expr ast.Expr, consts map[string]string, extraColors map[string]bool, out *[]unknownClassFinding) {
	fl, ok := expr.(*ast.FuncLit)
	if !ok || fl.Body == nil {
		return
	}
	ast.Inspect(fl.Body, func(n ast.Node) bool {
		if n != fl {
			if _, nested := n.(*ast.FuncLit); nested {
				return false
			}
		}
		ret, ok := n.(*ast.ReturnStmt)
		if !ok || len(ret.Results) != 1 {
			return true
		}
		checkClassExpr(fset, rel, ret.Results[0], consts, extraColors, out)
		return true
	})
}

func checkClassExpr(fset *token.FileSet, rel string, expr ast.Expr, consts map[string]string, extraColors map[string]bool, out *[]unknownClassFinding) {
	if lit, ok := expr.(*ast.BasicLit); ok && lit.Kind == token.STRING {
		s, err := strconv.Unquote(lit.Value)
		if err != nil || s == "" {
			return
		}
		checkClassLiteral(fset, rel, lit, s, extraColors, out)
		return
	}
	s, ok := staticStringValue(expr, consts)
	if !ok || s == "" {
		return
	}
	pos := fset.Position(expr.Pos())
	for _, cls := range tailwind.UnknownClassesWithColors(s, extraColors) {
		*out = append(*out, unknownClassFinding{
			File:   rel,
			Line:   pos.Line,
			Column: pos.Column,
			Class:  cls,
		})
	}
}

func staticStringValue(expr ast.Expr, consts map[string]string) (string, bool) {
	switch e := expr.(type) {
	case *ast.BasicLit:
		if e.Kind != token.STRING {
			return "", false
		}
		s, err := strconv.Unquote(e.Value)
		return s, err == nil
	case *ast.Ident:
		s, ok := consts[e.Name]
		return s, ok
	case *ast.BinaryExpr:
		if e.Op != token.ADD {
			return "", false
		}
		l, ok1 := staticStringValue(e.X, consts)
		r, ok2 := staticStringValue(e.Y, consts)
		return l + r, ok1 && ok2
	case *ast.ParenExpr:
		return staticStringValue(e.X, consts)
	}
	return "", false
}

// checkClassLiteral reports each unknown class in lit with the exact line and
// column of that token inside the literal when lit is a plain string literal.
func checkClassLiteral(fset *token.FileSet, rel string, lit *ast.BasicLit, decoded string, extraColors map[string]bool, out *[]unknownClassFinding) {
	basePos := fset.Position(lit.Pos())
	raw := lit.Value
	simple := len(raw) >= 2 && (raw[0] == '`' || (raw[0] == '"' && !strings.ContainsRune(raw, '\\')))
	i := 0
	for i < len(decoded) {
		for i < len(decoded) && unicode.IsSpace(rune(decoded[i])) {
			i++
		}
		if i >= len(decoded) {
			break
		}
		start := i
		for i < len(decoded) && !unicode.IsSpace(rune(decoded[i])) {
			i++
		}
		tok := decoded[start:i]
		if tailwind.CheckToken(tok, extraColors) {
			continue
		}
		line, col := basePos.Line, basePos.Column
		if simple {
			line, col = advancePosition(basePos.Line, basePos.Column+1, decoded[:start])
		}
		*out = append(*out, unknownClassFinding{
			File:   rel,
			Line:   line,
			Column: col,
			Class:  tok,
		})
	}
}

func advancePosition(line, col int, prefix string) (int, int) {
	for _, r := range prefix {
		if r == '\n' {
			line++
			col = 1
		} else {
			col++
		}
	}
	return line, col
}
