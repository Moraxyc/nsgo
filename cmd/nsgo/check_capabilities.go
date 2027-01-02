package main

import (
	"context"
	_ "embed"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"

	"go.yaml.in/yaml/v3"
)

//go:embed platform-capabilities.yaml
var embeddedPlatformCapabilitiesYAML []byte

// canonicalCapabilityTargets matches platform-capabilities.yaml's 12 targets in
// canonical reporting order.
var canonicalCapabilityTargets = []string{
	"macos",
	"ios",
	"tvos",
	"watchos",
	"android",
	"windows",
	"linux",
	"web",
	"tui",
	"miniprogram",
	"minigame",
	"harmonyos",
}

type platformCapabilitiesManifest struct {
	Version int                             `yaml:"version"`
	Targets map[string]platformTargetSpec   `yaml:"targets"`
	Domains map[string]capabilityDomainSpec `yaml:"domains"`
	Symbols []capabilitySymbolSpec          `yaml:"symbols"`
}

type platformTargetSpec struct {
	Package   string `yaml:"package"`
	Maturity  string `yaml:"maturity"`
	Mechanism string `yaml:"mechanism"`
}

type capabilityDomainSpec struct {
	Summary   string                            `yaml:"summary"`
	Contract  string                            `yaml:"contract"`
	ViewKinds []string                          `yaml:"view_kinds"`
	Items     []string                          `yaml:"items"`
	Targets   map[string]capabilityTargetStatus `yaml:"targets"`
}

type capabilityTargetStatus struct {
	Status   string `yaml:"status"`
	Notes    string `yaml:"notes"`
	Fallback string `yaml:"fallback"`
}

type capabilitySymbolSpec struct {
	Package  string            `yaml:"package"`
	Symbol   string            `yaml:"symbol"`
	Member   string            `yaml:"member"`
	Kind     string            `yaml:"kind"`
	Domain   string            `yaml:"domain"`
	Item     string            `yaml:"item"`
	ViewKind string            `yaml:"view_kind"`
	Guards   []string          `yaml:"guards"`
	Targets  map[string]string `yaml:"targets"`
	Notes    string            `yaml:"notes"`
}

type capabilityRule struct {
	capabilitySymbolSpec
	label           string
	effectiveStatus map[string]string
}

type capabilityIndex struct {
	mappedPkgs    map[string]bool
	typesByPkg    map[string]map[string]*capabilityRule
	funcsByPkg    map[string]map[string]*capabilityRule
	methodsByType map[string]map[string]*capabilityRule
	fieldsByType  map[string]map[string]*capabilityRule
}

var loadCapabilityIndex = sync.OnceValues(func() (*capabilityIndex, error) {
	return parseCapabilityIndex(embeddedPlatformCapabilitiesYAML)
})

func parseCapabilityIndex(data []byte) (*capabilityIndex, error) {
	var manifest platformCapabilitiesManifest
	if err := yaml.Unmarshal(data, &manifest); err != nil {
		return nil, err
	}
	idx := &capabilityIndex{
		mappedPkgs:    map[string]bool{},
		typesByPkg:    map[string]map[string]*capabilityRule{},
		funcsByPkg:    map[string]map[string]*capabilityRule{},
		methodsByType: map[string]map[string]*capabilityRule{},
		fieldsByType:  map[string]map[string]*capabilityRule{},
	}
	for _, sym := range manifest.Symbols {
		domain, ok := manifest.Domains[sym.Domain]
		if !ok {
			continue
		}
		eff := make(map[string]string, len(canonicalCapabilityTargets))
		for _, t := range canonicalCapabilityTargets {
			status := domain.Targets[t].Status
			if override, has := sym.Targets[t]; has {
				status = override
			}
			eff[t] = status
		}
		label := sym.Package + "." + sym.Symbol
		if sym.Member != "" {
			label += "." + sym.Member
		}
		rule := &capabilityRule{
			capabilitySymbolSpec: sym,
			label:                label,
			effectiveStatus:      eff,
		}
		idx.mappedPkgs[sym.Package] = true
		switch sym.Kind {
		case "type":
			if idx.typesByPkg[sym.Package] == nil {
				idx.typesByPkg[sym.Package] = map[string]*capabilityRule{}
			}
			idx.typesByPkg[sym.Package][sym.Symbol] = rule
		case "func":
			if idx.funcsByPkg[sym.Package] == nil {
				idx.funcsByPkg[sym.Package] = map[string]*capabilityRule{}
			}
			idx.funcsByPkg[sym.Package][sym.Symbol] = rule
		case "method":
			owner := sym.Package + "." + sym.Symbol
			if idx.methodsByType[owner] == nil {
				idx.methodsByType[owner] = map[string]*capabilityRule{}
			}
			idx.methodsByType[owner][sym.Member] = rule
		case "field":
			owner := sym.Package + "." + sym.Symbol
			if idx.fieldsByType[owner] == nil {
				idx.fieldsByType[owner] = map[string]*capabilityRule{}
			}
			idx.fieldsByType[owner][sym.Member] = rule
		}
	}
	return idx, nil
}

// capTargetEnv describes one configured build target mapped to its canonical
// capability target name and Go build-constraint environment.
type capTargetEnv struct {
	canonical string
	goos      string
	goarch    string
	tags      []string
}

// capabilityFinding is one static platform-capability warning emitted by nsgo check.
type capabilityFinding struct {
	File        string
	Line        int
	Column      int
	Symbol      string
	Domain      string
	Unsupported []string
	Partial     []string
	Fallback    []string
}

func (f capabilityFinding) message() string {
	var parts []string
	if len(f.Unsupported) > 0 {
		parts = append(parts, "unsupported on "+strings.Join(f.Unsupported, ", "))
	}
	if len(f.Partial) > 0 {
		parts = append(parts, "partial on "+strings.Join(f.Partial, ", "))
	}
	if len(f.Fallback) > 0 {
		parts = append(parts, "fallback on "+strings.Join(f.Fallback, ", "))
	}
	return fmt.Sprintf("%s (%s): %s", f.Symbol, f.Domain, strings.Join(parts, "; "))
}

// checkPlatformCapabilities statically scans non-test Go files in dirs against
// the target platforms configured in nsgo.yaml (or targetFlag when given) and
// reports warnings for public NSGo APIs marked unsupported, partial, or fallback
// in platform-capabilities.yaml.
func checkPlatformCapabilities(ctx context.Context, p *project, targetFlag string, dirs ...string) {
	if p == nil || p.Dir == "" {
		return
	}
	// Skip NSGo's own repository packages (core, base, ui, desktop, mobile,
	// internal/*, etc.), which implement and test every platform API.
	if p.bare {
		if targetFlag == "" {
			return
		}
		if repo, _ := nsgoRepositoryOf(p); repo != nil {
			return
		}
	} else if mod, err := importPathOf(p.Dir); err == nil && mod == nsgoModule {
		return
	}

	targetEnvs := capabilityTargetsForProject(p, targetFlag)
	if len(targetEnvs) == 0 {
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
		findings := findPlatformCapabilityIssues(dir, targetEnvs)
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
			msg := f.message()
			text := fmt.Sprintf("%s:%d:%d: %s", file, f.Line, f.Column, msg)
			checkWarn(ctx, checkDiagnostic{
				Code:     "nsgo-platform-capability",
				Severity: severityWarning,
				Source:   "nsgo",
				File:     file,
				Line:     f.Line,
				Column:   f.Column,
				Message:  msg,
			}, text)
		}
	}
}

func capabilityTargetsForProject(p *project, targetFlag string) []capTargetEnv {
	var raw []string
	switch {
	case targetFlag != "":
		expanded, err := expandTargets(strings.Split(targetFlag, ","))
		if err != nil {
			// Invalid -target is reported by checkTargets.
			return nil
		}
		raw = expanded
	case p != nil && !p.bare:
		if declared := p.DeclaredTargets(); len(declared) > 0 {
			raw = declared
		} else if p.Dev.Target != "" && p.Dev.Target != "native" {
			expanded, err := expandTargets([]string{p.Dev.Target})
			if err == nil {
				raw = expanded
			}
		} else if host := hostTargetName(); host != "" {
			raw = []string{host}
		}
	default:
		return nil
	}
	if len(raw) == 0 {
		return nil
	}
	var userTags []string
	if p != nil {
		userTags = p.Build.Tags
	}
	var out []capTargetEnv
	seen := map[string]bool{}
	for _, bt := range raw {
		te, ok := buildTargetToCapEnv(bt, userTags)
		if !ok {
			continue
		}
		key := te.canonical + "\x00" + te.goos + "\x00" + te.goarch + "\x00" + strings.Join(te.tags, ",")
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, te)
	}
	return out
}

func buildTargetToCapEnv(target string, userTags []string) (capTargetEnv, bool) {
	tags := slices.Clone(userTags)
	tags = append(tags, targetTags(target)...)
	head, rest, _ := strings.Cut(target, "_")
	switch head {
	case "macos":
		arch := "arm64"
		if rest == "x64" {
			arch = "amd64"
		}
		return capTargetEnv{canonical: "macos", goos: "darwin", goarch: arch, tags: tags}, true
	case "ios":
		return capTargetEnv{canonical: "ios", goos: "ios", goarch: "arm64", tags: tags}, true
	case "tvos":
		return capTargetEnv{canonical: "tvos", goos: "ios", goarch: "arm64", tags: tags}, true
	case "watchos":
		return capTargetEnv{canonical: "watchos", goos: "ios", goarch: "arm64", tags: tags}, true
	case "android":
		arch := "arm64"
		if rest == "x64" {
			arch = "amd64"
		}
		return capTargetEnv{canonical: "android", goos: "android", goarch: arch, tags: tags}, true
	case "windows":
		arch := "amd64"
		if rest == "arm64" {
			arch = "arm64"
		}
		return capTargetEnv{canonical: "windows", goos: "windows", goarch: arch, tags: tags}, true
	case "linux":
		arch := "amd64"
		if rest == "arm64" {
			arch = "arm64"
		}
		return capTargetEnv{canonical: "linux", goos: "linux", goarch: arch, tags: tags}, true
	case "web":
		return capTargetEnv{canonical: "web", goos: "js", goarch: "wasm", tags: tags}, true
	case "harmonyos":
		return capTargetEnv{canonical: "harmonyos", goos: "js", goarch: "wasm", tags: tags}, true
	case "miniprogram":
		return capTargetEnv{canonical: "miniprogram", goos: "js", goarch: "wasm", tags: tags}, true
	case "minigame":
		return capTargetEnv{canonical: "minigame", goos: "js", goarch: "wasm", tags: tags}, true
	case "tui":
		osPart, archPart, _ := strings.Cut(rest, "_")
		goos := runtime.GOOS
		switch osPart {
		case "macos":
			goos = "darwin"
		case "windows":
			goos = "windows"
		case "linux":
			goos = "linux"
		}
		goarch := runtime.GOARCH
		switch archPart {
		case "arm64":
			goarch = "arm64"
		case "x64":
			goarch = "amd64"
		}
		return capTargetEnv{canonical: "tui", goos: goos, goarch: goarch, tags: tags}, true
	default:
		return capTargetEnv{}, false
	}
}

func findPlatformCapabilityIssues(dir string, targetEnvs []capTargetEnv) []capabilityFinding {
	idx, err := loadCapabilityIndex()
	if err != nil || idx == nil || len(targetEnvs) == 0 {
		return nil
	}
	absDir, err := filepath.Abs(dir)
	if err != nil {
		absDir = dir
	}
	filesByDir := map[string][]string{}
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
			if fileExists(filepath.Join(path, manifestFileName)) || fileExists(filepath.Join(path, "go.mod")) {
				return filepath.SkipDir
			}
			return nil
		}
		name := d.Name()
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			return nil
		}
		pkgDir := filepath.Dir(path)
		filesByDir[pkgDir] = append(filesByDir[pkgDir], path)
		return nil
	})
	if len(filesByDir) == 0 {
		return nil
	}

	// Precompute build tag sets for each configured target env.
	type compiledEnv struct {
		canonical string
		goos      string
		tagSet    map[string]bool
	}
	envs := make([]compiledEnv, len(targetEnvs))
	goosToCanonical := map[string]map[string]bool{}
	for i, te := range targetEnvs {
		_, tagSet, _ := checkBuildContext([]string{"GOOS=" + te.goos, "GOARCH=" + te.goarch, "CGO_ENABLED=0"}, te.tags)
		envs[i] = compiledEnv{canonical: te.canonical, goos: te.goos, tagSet: tagSet}
		if goosToCanonical[te.goos] == nil {
			goosToCanonical[te.goos] = map[string]bool{}
		}
		goosToCanonical[te.goos][te.canonical] = true
	}

	var pkgDirs []string
	for d := range filesByDir {
		pkgDirs = append(pkgDirs, d)
	}
	slices.Sort(pkgDirs)

	type parsedCapFile struct {
		rel           string
		fset          *token.FileSet
		file          *ast.File
		activeTargets map[string]bool
		pkgAliases    map[string]string // local ident -> rel NSGo package (e.g. "core", "desktop")
		dotPkgs       []string          // dot-imported rel NSGo packages
		runtimeAlias  string            // local ident for "runtime", or ""
		allowLines    map[int][]string  // line -> allowed symbol labels (nil/empty slice means any)
	}

	var findings []capabilityFinding
	seenFinding := map[string]bool{}

	for _, pkgDir := range pkgDirs {
		goFiles := filesByDir[pkgDir]
		slices.Sort(goFiles)

		var parsed []parsedCapFile
		pkgStructFields := map[string]map[string]string{} // local struct name -> field -> canonical type
		pkgVars := map[string]string{}                    // package-level var name -> canonical type

		for _, fullPath := range goFiles {
			src, err := os.ReadFile(fullPath)
			if err != nil {
				continue
			}
			fset := token.NewFileSet()
			f, err := parser.ParseFile(fset, fullPath, src, parser.ParseComments)
			if err != nil {
				continue
			}
			headerEnd := len(src)
			if tf := fset.File(f.Package); tf != nil {
				if off := tf.Offset(f.Package); off >= 0 && off <= len(src) {
					headerEnd = off
				}
			}
			expr, bErr := parseBuildConstraint(src[:headerEnd])
			ftags := filenameBuildTags(filepath.Base(fullPath))

			activeTargets := map[string]bool{}
			for _, env := range envs {
				match := true
				for _, ft := range ftags {
					if !env.tagSet[ft] {
						match = false
						break
					}
				}
				if match && bErr == nil && expr != nil {
					match = expr.Eval(func(tag string) bool { return env.tagSet[tag] })
				}
				if match {
					activeTargets[env.canonical] = true
				}
			}
			if len(activeTargets) == 0 {
				continue
			}

			pkgAliases, dotPkgs, runtimeAlias := collectCapImports(f, idx)
			relPath, err := filepath.Rel(absDir, fullPath)
			if err != nil {
				relPath = fullPath
			}
			relPath = filepath.ToSlash(relPath)

			pf := parsedCapFile{
				rel:           relPath,
				fset:          fset,
				file:          f,
				activeTargets: activeTargets,
				pkgAliases:    pkgAliases,
				dotPkgs:       dotPkgs,
				runtimeAlias:  runtimeAlias,
				allowLines:    collectCapabilitySuppressions(fset, f),
			}
			collectPackageTypes(f, pkgAliases, dotPkgs, pkgStructFields, pkgVars)
			parsed = append(parsed, pf)
		}

		for _, pf := range parsed {
			if len(pf.pkgAliases) == 0 && len(pf.dotPkgs) == 0 && len(pkgStructFields) == 0 && len(pkgVars) == 0 {
				continue
			}
			w := &capWalker{
				idx:             idx,
				fset:            pf.fset,
				rel:             pf.rel,
				pkgAliases:      pf.pkgAliases,
				dotPkgs:         pf.dotPkgs,
				runtimeAlias:    pf.runtimeAlias,
				allowLines:      pf.allowLines,
				pkgStructFields: pkgStructFields,
				pkgVars:         pkgVars,
				goosToCanonical: goosToCanonical,
				seen:            seenFinding,
				out:             &findings,
			}
			baseScope := newCapScope(pf.activeTargets)
			maps.Copy(baseScope.varTypes, pkgVars)
			w.walkFile(pf.file, baseScope)
		}
	}

	slices.SortFunc(findings, func(a, b capabilityFinding) int {
		if a.File != b.File {
			return strings.Compare(a.File, b.File)
		}
		if a.Line != b.Line {
			return a.Line - b.Line
		}
		if a.Column != b.Column {
			return a.Column - b.Column
		}
		return strings.Compare(a.Symbol, b.Symbol)
	})
	return findings
}

func collectCapImports(f *ast.File, idx *capabilityIndex) (aliases map[string]string, dotPkgs []string, runtimeAlias string) {
	aliases = map[string]string{}
	for _, imp := range f.Imports {
		p, err := strconv.Unquote(imp.Path.Value)
		if err != nil {
			continue
		}
		if p == "runtime" {
			if imp.Name == nil {
				runtimeAlias = "runtime"
			} else if imp.Name.Name != "_" && imp.Name.Name != "." {
				runtimeAlias = imp.Name.Name
			}
			continue
		}
		rel, ok := strings.CutPrefix(p, nsgoModule+"/")
		if !ok || !idx.mappedPkgs[rel] {
			continue
		}
		if imp.Name != nil {
			switch imp.Name.Name {
			case "_":
				continue
			case ".":
				dotPkgs = append(dotPkgs, rel)
				continue
			default:
				aliases[imp.Name.Name] = rel
				continue
			}
		}
		local := rel
		if i := strings.LastIndexByte(rel, '/'); i >= 0 {
			local = rel[i+1:]
		}
		aliases[local] = rel
	}
	return aliases, dotPkgs, runtimeAlias
}

func collectCapabilitySuppressions(fset *token.FileSet, f *ast.File) map[int][]string {
	var out map[int][]string
	for _, cg := range f.Comments {
		for _, c := range cg.List {
			text := strings.TrimSpace(strings.TrimPrefix(c.Text, "//"))
			text = strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(text, "/*"), "*/"))
			rest, ok := strings.CutPrefix(text, "nsgo:allow-capability")
			if !ok {
				continue
			}
			if rest != "" && rest[0] != ' ' && rest[0] != '\t' && rest[0] != ':' {
				continue
			}
			rest = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(rest), ":"))
			line := fset.Position(c.Pos()).Line
			if out == nil {
				out = map[int][]string{}
			}
			if rest == "" {
				out[line] = nil
				continue
			}
			// Optional comma- or space-separated symbol names before any reason text;
			// symbols contain a dot (e.g. core.WebView).
			var syms []string
			for tok := range strings.FieldsSeq(strings.ReplaceAll(rest, ",", " ")) {
				if strings.Contains(tok, ".") {
					syms = append(syms, tok)
				} else {
					break
				}
			}
			out[line] = syms
		}
	}
	return out
}

func collectPackageTypes(f *ast.File, aliases map[string]string, dotPkgs []string, structFields map[string]map[string]string, pkgVars map[string]string) {
	for _, decl := range f.Decls {
		gd, ok := decl.(*ast.GenDecl)
		if !ok {
			continue
		}
		switch gd.Tok {
		case token.TYPE:
			for _, spec := range gd.Specs {
				ts, ok := spec.(*ast.TypeSpec)
				if !ok {
					continue
				}
				st, ok := ts.Type.(*ast.StructType)
				if !ok || st.Fields == nil {
					continue
				}
				for _, field := range st.Fields.List {
					ct := resolveTypeExpr(field.Type, aliases, dotPkgs)
					if ct == "" {
						continue
					}
					if structFields[ts.Name.Name] == nil {
						structFields[ts.Name.Name] = map[string]string{}
					}
					if len(field.Names) == 0 {
						// Embedded field: use its base type name.
						if _, base, ok := strings.Cut(ct, "."); ok {
							structFields[ts.Name.Name][base] = ct
						}
					} else {
						for _, name := range field.Names {
							structFields[ts.Name.Name][name.Name] = ct
						}
					}
				}
			}
		case token.VAR:
			for _, spec := range gd.Specs {
				vs, ok := spec.(*ast.ValueSpec)
				if !ok {
					continue
				}
				if vs.Type != nil {
					if ct := resolveTypeExpr(vs.Type, aliases, dotPkgs); ct != "" {
						for _, name := range vs.Names {
							pkgVars[name.Name] = ct
						}
					}
				}
			}
		}
	}
}

func resolveTypeExpr(expr ast.Expr, aliases map[string]string, dotPkgs []string) string {
	switch t := expr.(type) {
	case *ast.StarExpr:
		return resolveTypeExpr(t.X, aliases, dotPkgs)
	case *ast.ParenExpr:
		return resolveTypeExpr(t.X, aliases, dotPkgs)
	case *ast.IndexExpr:
		return resolveTypeExpr(t.X, aliases, dotPkgs)
	case *ast.IndexListExpr:
		return resolveTypeExpr(t.X, aliases, dotPkgs)
	case *ast.SelectorExpr:
		if pkgIdent, ok := t.X.(*ast.Ident); ok {
			if rel, found := aliases[pkgIdent.Name]; found {
				return rel + "." + t.Sel.Name
			}
		}
	case *ast.Ident:
		for _, rel := range dotPkgs {
			if rel == "core" {
				switch t.Name {
				case "Scope", "Ref", "Env", "AlertConfig", "View", "Notification", "WebView", "Video", "Shader", "ShaderEffect", "ShaderTransition", "GPUView", "GPUSurface", "Canvas", "Native", "PictureInPicture", "Show":
					return "core." + t.Name
				}
			}
		}
		// Keep local type name for struct field lookup (no dot).
		return t.Name
	}
	return ""
}

type capScope struct {
	targets   map[string]bool
	guards    map[string]bool
	varTypes  map[string]string
	guardVars map[string]guardCond
	osVars    map[string]string // var -> "goos" | "env_os"
	idiomVars map[string]bool
}

func newCapScope(targets map[string]bool) *capScope {
	t := make(map[string]bool, len(targets))
	for k, v := range targets {
		if v {
			t[k] = true
		}
	}
	return &capScope{
		targets:   t,
		guards:    map[string]bool{},
		varTypes:  map[string]string{},
		guardVars: map[string]guardCond{},
		osVars:    map[string]string{},
		idiomVars: map[string]bool{},
	}
}

func (s *capScope) clone() *capScope {
	c := &capScope{
		targets:   make(map[string]bool, len(s.targets)),
		guards:    make(map[string]bool, len(s.guards)),
		varTypes:  make(map[string]string, len(s.varTypes)),
		guardVars: make(map[string]guardCond, len(s.guardVars)),
		osVars:    make(map[string]string, len(s.osVars)),
		idiomVars: make(map[string]bool, len(s.idiomVars)),
	}
	maps.Copy(c.targets, s.targets)
	maps.Copy(c.guards, s.guards)
	maps.Copy(c.varTypes, s.varTypes)
	maps.Copy(c.guardVars, s.guardVars)
	maps.Copy(c.osVars, s.osVars)
	maps.Copy(c.idiomVars, s.idiomVars)
	return c
}

type guardCond struct {
	allowedTargets  map[string]bool
	excludedTargets map[string]bool
	guards          []string
}

func (c guardCond) empty() bool {
	return c.allowedTargets == nil && len(c.excludedTargets) == 0 && len(c.guards) == 0
}

func (s *capScope) apply(c guardCond) *capScope {
	if c.empty() {
		return s
	}
	out := s.clone()
	out.applyInPlace(c)
	return out
}

func (s *capScope) applyInPlace(c guardCond) {
	if c.allowedTargets != nil {
		for t := range s.targets {
			if !c.allowedTargets[t] {
				delete(s.targets, t)
			}
		}
	}
	for t := range c.excludedTargets {
		delete(s.targets, t)
	}
	for _, g := range c.guards {
		s.guards[g] = true
	}
}

func combineAnd(a, b guardCond) guardCond {
	out := guardCond{
		guards: slices.Concat(a.guards, b.guards),
	}
	switch {
	case a.allowedTargets != nil && b.allowedTargets != nil:
		out.allowedTargets = map[string]bool{}
		for t := range a.allowedTargets {
			if b.allowedTargets[t] {
				out.allowedTargets[t] = true
			}
		}
	case a.allowedTargets != nil:
		out.allowedTargets = copySet(a.allowedTargets)
	case b.allowedTargets != nil:
		out.allowedTargets = copySet(b.allowedTargets)
	}
	if len(a.excludedTargets) > 0 || len(b.excludedTargets) > 0 {
		out.excludedTargets = map[string]bool{}
		for t := range a.excludedTargets {
			out.excludedTargets[t] = true
		}
		for t := range b.excludedTargets {
			out.excludedTargets[t] = true
		}
	}
	return out
}

func combineOr(a, b guardCond) guardCond {
	var out guardCond
	// Union of allowedTargets when both branches constrain the allowed set.
	if a.allowedTargets != nil && b.allowedTargets != nil {
		out.allowedTargets = copySet(a.allowedTargets)
		for t := range b.allowedTargets {
			out.allowedTargets[t] = true
		}
	}
	// Intersection of excludedTargets when both exclude targets.
	if len(a.excludedTargets) > 0 && len(b.excludedTargets) > 0 {
		for t := range a.excludedTargets {
			if b.excludedTargets[t] {
				if out.excludedTargets == nil {
					out.excludedTargets = map[string]bool{}
				}
				out.excludedTargets[t] = true
			}
		}
	}
	// Intersection of guards when both require the same guard.
	if len(a.guards) > 0 && len(b.guards) > 0 {
		for _, g := range a.guards {
			if slices.Contains(b.guards, g) {
				out.guards = append(out.guards, g)
			}
		}
	}
	return out
}

func copySet(m map[string]bool) map[string]bool {
	out := make(map[string]bool, len(m))
	for k, v := range m {
		if v {
			out[k] = true
		}
	}
	return out
}

func makeSet(items ...string) map[string]bool {
	out := make(map[string]bool, len(items))
	for _, it := range items {
		out[it] = true
	}
	return out
}

type capWalker struct {
	idx             *capabilityIndex
	fset            *token.FileSet
	rel             string
	pkgAliases      map[string]string
	dotPkgs         []string
	runtimeAlias    string
	allowLines      map[int][]string
	pkgStructFields map[string]map[string]string
	pkgVars         map[string]string
	goosToCanonical map[string]map[string]bool
	seen            map[string]bool
	out             *[]capabilityFinding
}

func (w *capWalker) walkFile(f *ast.File, base *capScope) {
	for _, decl := range f.Decls {
		switch d := decl.(type) {
		case *ast.FuncDecl:
			if d.Body == nil {
				continue
			}
			sc := base.clone()
			w.bindFieldList(sc, d.Recv)
			if d.Type != nil {
				w.bindFieldList(sc, d.Type.Params)
				w.bindFieldList(sc, d.Type.Results)
			}
			w.walkBlock(d.Body, sc)
		case *ast.GenDecl:
			if d.Tok != token.VAR {
				continue
			}
			for _, spec := range d.Specs {
				vs, ok := spec.(*ast.ValueSpec)
				if !ok {
					continue
				}
				ctxType := ""
				if vs.Type != nil {
					ctxType = resolveTypeExpr(vs.Type, w.pkgAliases, w.dotPkgs)
				}
				for _, val := range vs.Values {
					w.walkExpr(val, base, ctxType)
				}
			}
		}
	}
}

func (w *capWalker) bindFieldList(sc *capScope, fl *ast.FieldList) {
	if fl == nil {
		return
	}
	for _, field := range fl.List {
		ct := resolveTypeExpr(field.Type, w.pkgAliases, w.dotPkgs)
		if ct == "" {
			continue
		}
		for _, name := range field.Names {
			sc.varTypes[name.Name] = ct
		}
	}
}

func (w *capWalker) walkBlock(block *ast.BlockStmt, sc *capScope) {
	if block == nil {
		return
	}
	cur := sc.clone()
	for _, stmt := range block.List {
		w.walkStmt(stmt, cur)
	}
}

func (w *capWalker) walkStmt(stmt ast.Stmt, sc *capScope) {
	if stmt == nil {
		return
	}
	switch s := stmt.(type) {
	case *ast.BlockStmt:
		w.walkBlock(s, sc)
	case *ast.ExprStmt:
		w.walkExpr(s.X, sc, "")
	case *ast.ReturnStmt:
		for _, r := range s.Results {
			w.walkExpr(r, sc, "")
		}
	case *ast.DeferStmt:
		w.walkExpr(s.Call, sc, "")
	case *ast.GoStmt:
		w.walkExpr(s.Call, sc, "")
	case *ast.SendStmt:
		w.walkExpr(s.Chan, sc, "")
		w.walkExpr(s.Value, sc, "")
	case *ast.IncDecStmt:
		w.walkExpr(s.X, sc, "")
	case *ast.LabeledStmt:
		w.walkStmt(s.Stmt, sc)
	case *ast.DeclStmt:
		gd, ok := s.Decl.(*ast.GenDecl)
		if !ok || gd.Tok != token.VAR {
			return
		}
		for _, spec := range gd.Specs {
			vs, ok := spec.(*ast.ValueSpec)
			if !ok {
				continue
			}
			declType := ""
			if vs.Type != nil {
				declType = resolveTypeExpr(vs.Type, w.pkgAliases, w.dotPkgs)
			}
			for i, name := range vs.Names {
				if declType != "" {
					sc.varTypes[name.Name] = declType
				}
				if i < len(vs.Values) {
					w.recordBinding(sc, name.Name, vs.Values[i])
					w.walkExpr(vs.Values[i], sc, declType)
				}
			}
		}
	case *ast.AssignStmt:
		for i, lhs := range s.Lhs {
			var rhs ast.Expr
			if i < len(s.Rhs) {
				rhs = s.Rhs[i]
			}
			if sel, ok := lhs.(*ast.SelectorExpr); ok && rhs != nil {
				if owner := w.exprType(sel.X, sc); owner != "" {
					if fields := w.idx.fieldsByType[owner]; fields != nil {
						if rule := fields[sel.Sel.Name]; rule != nil && !isZeroExpr(rhs) {
							w.report(rule, sel.Sel.Pos(), sc)
						}
					}
				}
			}
			w.walkExpr(lhs, sc, "")
			if rhs != nil {
				w.walkExpr(rhs, sc, "")
				if id, ok := lhs.(*ast.Ident); ok && id.Name != "_" {
					w.recordBinding(sc, id.Name, rhs)
				}
			}
		}
		for i := len(s.Lhs); i < len(s.Rhs); i++ {
			w.walkExpr(s.Rhs[i], sc, "")
		}
	case *ast.IfStmt:
		ifScope := sc.clone()
		if s.Init != nil {
			w.walkStmt(s.Init, ifScope)
		}
		w.walkExpr(s.Cond, ifScope, "")
		trueCond := w.evalGuard(s.Cond, true, ifScope)
		falseCond := w.evalGuard(s.Cond, false, ifScope)
		w.walkBlock(s.Body, ifScope.apply(trueCond))
		if s.Else != nil {
			w.walkStmt(s.Else, ifScope.apply(falseCond))
		}
		if s.Else == nil && blockAlwaysExits(s.Body) {
			sc.applyInPlace(falseCond)
		} else if s.Else != nil && stmtAlwaysExits(s.Else) && !blockAlwaysExits(s.Body) {
			sc.applyInPlace(trueCond)
		}
	case *ast.SwitchStmt:
		swScope := sc.clone()
		if s.Init != nil {
			w.walkStmt(s.Init, swScope)
		}
		if s.Tag != nil {
			w.walkExpr(s.Tag, swScope, "")
		}
		w.walkSwitchBody(s.Tag, s.Body, swScope)
	case *ast.TypeSwitchStmt:
		tsScope := sc.clone()
		if s.Init != nil {
			w.walkStmt(s.Init, tsScope)
		}
		if s.Assign != nil {
			w.walkStmt(s.Assign, tsScope)
		}
		if s.Body != nil {
			for _, st := range s.Body.List {
				if cc, ok := st.(*ast.CaseClause); ok {
					caseScope := tsScope.clone()
					for _, bodyStmt := range cc.Body {
						w.walkStmt(bodyStmt, caseScope)
					}
				}
			}
		}
	case *ast.ForStmt:
		forScope := sc.clone()
		if s.Init != nil {
			w.walkStmt(s.Init, forScope)
		}
		if s.Cond != nil {
			w.walkExpr(s.Cond, forScope, "")
		}
		if s.Post != nil {
			w.walkStmt(s.Post, forScope)
		}
		w.walkBlock(s.Body, forScope)
	case *ast.RangeStmt:
		rScope := sc.clone()
		w.walkExpr(s.X, rScope, "")
		w.walkBlock(s.Body, rScope)
	case *ast.SelectStmt:
		if s.Body != nil {
			for _, st := range s.Body.List {
				if cc, ok := st.(*ast.CommClause); ok {
					cScope := sc.clone()
					if cc.Comm != nil {
						w.walkStmt(cc.Comm, cScope)
					}
					for _, bodyStmt := range cc.Body {
						w.walkStmt(bodyStmt, cScope)
					}
				}
			}
		}
	}
}

func (w *capWalker) walkSwitchBody(tag ast.Expr, body *ast.BlockStmt, swScope *capScope) {
	if body == nil {
		return
	}
	if tag != nil {
		tagKind := w.classifySwitchTag(tag, swScope)
		covered := map[string]bool{}
		if tagKind != "" {
			for _, st := range body.List {
				cc, ok := st.(*ast.CaseClause)
				if !ok || len(cc.List) == 0 {
					continue
				}
				for _, e := range cc.List {
					for t := range w.targetsForCaseValue(tagKind, e) {
						covered[t] = true
					}
				}
			}
		}
		for _, st := range body.List {
			cc, ok := st.(*ast.CaseClause)
			if !ok {
				continue
			}
			for _, e := range cc.List {
				w.walkExpr(e, swScope, "")
			}
			cScope := swScope.clone()
			if tagKind != "" {
				if len(cc.List) == 0 {
					// default clause: exclude targets covered by explicit cases.
					cScope.applyInPlace(guardCond{excludedTargets: covered})
				} else {
					allowed := map[string]bool{}
					known := true
					for _, e := range cc.List {
						ts := w.targetsForCaseValue(tagKind, e)
						if ts == nil {
							known = false
							break
						}
						for t := range ts {
							allowed[t] = true
						}
					}
					if known {
						cScope.applyInPlace(guardCond{allowedTargets: allowed})
					}
				}
			}
			for _, bodyStmt := range cc.Body {
				w.walkStmt(bodyStmt, cScope)
			}
		}
		return
	}

	// Tagless switch: each case holds boolean guard expressions.
	fallthroughScope := swScope.clone()
	for _, st := range body.List {
		cc, ok := st.(*ast.CaseClause)
		if !ok {
			continue
		}
		for _, e := range cc.List {
			w.walkExpr(e, fallthroughScope, "")
		}
		cScope := fallthroughScope.clone()
		if len(cc.List) == 1 {
			cScope.applyInPlace(w.evalGuard(cc.List[0], true, fallthroughScope))
			fallthroughScope.applyInPlace(w.evalGuard(cc.List[0], false, fallthroughScope))
		} else if len(cc.List) > 1 {
			var union guardCond
			for i, e := range cc.List {
				g := w.evalGuard(e, true, fallthroughScope)
				if i == 0 {
					union = g
				} else {
					union = combineOr(union, g)
				}
			}
			cScope.applyInPlace(union)
			for _, e := range cc.List {
				fallthroughScope.applyInPlace(w.evalGuard(e, false, fallthroughScope))
			}
		}
		for _, bodyStmt := range cc.Body {
			w.walkStmt(bodyStmt, cScope)
		}
	}
}

func (w *capWalker) walkExpr(expr ast.Expr, sc *capScope, ctxType string) {
	if expr == nil {
		return
	}
	switch e := expr.(type) {
	case *ast.CompositeLit:
		litType := ctxType
		if e.Type != nil {
			litType = resolveTypeExpr(e.Type, w.pkgAliases, w.dotPkgs)
		}
		if pkg, sym, ok := strings.Cut(litType, "."); ok {
			if rules := w.idx.typesByPkg[pkg]; rules != nil {
				if rule := rules[sym]; rule != nil {
					w.report(rule, e.Pos(), sc)
				}
			}
		}
		// Special handling for core.Show{When: ..., Then: ..., Else: ...}.
		if litType == "core.Show" {
			w.walkCoreShowLit(e, sc)
			return
		}
		fieldRules := w.idx.fieldsByType[litType]
		for _, elt := range e.Elts {
			if kv, ok := elt.(*ast.KeyValueExpr); ok {
				if key, ok := kv.Key.(*ast.Ident); ok && fieldRules != nil {
					if rule := fieldRules[key.Name]; rule != nil && !isZeroExpr(kv.Value) {
						w.report(rule, key.Pos(), sc)
					}
				}
				w.walkExpr(kv.Value, sc, "")
				continue
			}
			w.walkExpr(elt, sc, "")
		}
	case *ast.CallExpr:
		// Check new(pkg.Type) construction.
		if id, ok := e.Fun.(*ast.Ident); ok && id.Name == "new" && len(e.Args) == 1 {
			if ct := resolveTypeExpr(e.Args[0], w.pkgAliases, w.dotPkgs); ct != "" {
				if pkg, sym, ok := strings.Cut(ct, "."); ok {
					if rules := w.idx.typesByPkg[pkg]; rules != nil {
						if rule := rules[sym]; rule != nil {
							w.report(rule, e.Pos(), sc)
						}
					}
				}
			}
		}
		w.checkCallRule(e, sc)
		w.walkExpr(e.Fun, sc, "")
		for _, arg := range e.Args {
			w.walkExpr(arg, sc, "")
		}
	case *ast.FuncLit:
		fnScope := sc.clone()
		if e.Type != nil {
			w.bindFieldList(fnScope, e.Type.Params)
			w.bindFieldList(fnScope, e.Type.Results)
		}
		w.walkBlock(e.Body, fnScope)
	case *ast.UnaryExpr:
		w.walkExpr(e.X, sc, ctxType)
	case *ast.BinaryExpr:
		w.walkExpr(e.X, sc, "")
		w.walkExpr(e.Y, sc, "")
	case *ast.ParenExpr:
		w.walkExpr(e.X, sc, ctxType)
	case *ast.SelectorExpr:
		w.walkExpr(e.X, sc, "")
	case *ast.IndexExpr:
		w.walkExpr(e.X, sc, "")
		w.walkExpr(e.Index, sc, "")
	case *ast.IndexListExpr:
		w.walkExpr(e.X, sc, "")
		for _, idx := range e.Indices {
			w.walkExpr(idx, sc, "")
		}
	case *ast.SliceExpr:
		w.walkExpr(e.X, sc, "")
		w.walkExpr(e.Low, sc, "")
		w.walkExpr(e.High, sc, "")
		w.walkExpr(e.Max, sc, "")
	case *ast.TypeAssertExpr:
		w.walkExpr(e.X, sc, "")
	case *ast.StarExpr:
		w.walkExpr(e.X, sc, "")
	case *ast.KeyValueExpr:
		w.walkExpr(e.Key, sc, "")
		w.walkExpr(e.Value, sc, "")
	}
}

func (w *capWalker) walkCoreShowLit(lit *ast.CompositeLit, sc *capScope) {
	var whenExpr ast.Expr
	for _, elt := range lit.Elts {
		if kv, ok := elt.(*ast.KeyValueExpr); ok {
			if key, ok := kv.Key.(*ast.Ident); ok && key.Name == "When" {
				whenExpr = kv.Value
				break
			}
		}
	}
	var trueCond, falseCond guardCond
	if whenExpr != nil {
		trueCond, falseCond = w.evalShowWhen(whenExpr, sc)
	}
	for _, elt := range lit.Elts {
		kv, ok := elt.(*ast.KeyValueExpr)
		if !ok {
			w.walkExpr(elt, sc, "")
			continue
		}
		key, ok := kv.Key.(*ast.Ident)
		if !ok {
			w.walkExpr(kv.Value, sc, "")
			continue
		}
		switch key.Name {
		case "Then":
			w.walkExpr(kv.Value, sc.apply(trueCond), "")
		case "Else":
			w.walkExpr(kv.Value, sc.apply(falseCond), "")
		default:
			w.walkExpr(kv.Value, sc, "")
		}
	}
}

func (w *capWalker) evalShowWhen(expr ast.Expr, sc *capScope) (guardCond, guardCond) {
	switch e := expr.(type) {
	case *ast.FuncLit:
		if e.Body == nil || len(e.Body.List) != 1 {
			return guardCond{}, guardCond{}
		}
		ret, ok := e.Body.List[0].(*ast.ReturnStmt)
		if !ok || len(ret.Results) != 1 {
			return guardCond{}, guardCond{}
		}
		return w.evalGuard(ret.Results[0], true, sc), w.evalGuard(ret.Results[0], false, sc)
	case *ast.SelectorExpr:
		// Method value like When: cx.Env().HasWebView or When: cx.CanWatchPointer.
		switch w.exprType(e.X, sc) {
		case "core.Env":
			return w.envBoolGuard(e.Sel.Name, true), w.envBoolGuard(e.Sel.Name, false)
		case "core.Scope":
			return guardCond{guards: []string{"Scope." + e.Sel.Name, "desktop." + e.Sel.Name, "Env." + e.Sel.Name}}, guardCond{}
		}
	}
	return guardCond{}, guardCond{}
}

func (w *capWalker) checkCallRule(call *ast.CallExpr, sc *capScope) {
	switch fn := call.Fun.(type) {
	case *ast.SelectorExpr:
		// Package-level function call: pkg.Func(...)
		if pkgIdent, ok := fn.X.(*ast.Ident); ok {
			if rel, found := w.pkgAliases[pkgIdent.Name]; found {
				if rules := w.idx.funcsByPkg[rel]; rules != nil {
					if rule := rules[fn.Sel.Name]; rule != nil {
						w.report(rule, call.Pos(), sc)
						return
					}
				}
			}
		}
		// Method call on a known receiver type: cx.SignInWithApple(...), ref.LockPointer(...)
		if owner := w.exprType(fn.X, sc); owner != "" {
			if rules := w.idx.methodsByType[owner]; rules != nil {
				if rule := rules[fn.Sel.Name]; rule != nil {
					w.report(rule, fn.Sel.Pos(), sc)
				}
			}
		}
	case *ast.Ident:
		for _, rel := range w.dotPkgs {
			if rules := w.idx.funcsByPkg[rel]; rules != nil {
				if rule := rules[fn.Name]; rule != nil {
					w.report(rule, call.Pos(), sc)
					return
				}
			}
		}
	}
}

func (w *capWalker) recordBinding(sc *capScope, name string, rhs ast.Expr) {
	delete(sc.guardVars, name)
	delete(sc.osVars, name)
	delete(sc.idiomVars, name)
	if ct := w.exprType(rhs, sc); ct != "" {
		sc.varTypes[name] = ct
	}
	switch {
	case w.isRuntimeGOOSExpr(rhs):
		sc.osVars[name] = "goos"
	case w.isEnvOSExpr(rhs, sc):
		sc.osVars[name] = "env_os"
	case w.isEnvIdiomExpr(rhs, sc):
		sc.idiomVars[name] = true
	default:
		if gc := w.evalGuard(rhs, true, sc); !gc.empty() {
			sc.guardVars[name] = gc
		}
	}
}

func (w *capWalker) exprType(expr ast.Expr, sc *capScope) string {
	switch e := expr.(type) {
	case *ast.ParenExpr:
		return w.exprType(e.X, sc)
	case *ast.UnaryExpr:
		if e.Op == token.AND {
			return w.exprType(e.X, sc)
		}
	case *ast.Ident:
		if t, ok := sc.varTypes[e.Name]; ok {
			return t
		}
	case *ast.CompositeLit:
		if e.Type != nil {
			return resolveTypeExpr(e.Type, w.pkgAliases, w.dotPkgs)
		}
	case *ast.SelectorExpr:
		if owner := w.exprType(e.X, sc); owner != "" {
			if fields := w.pkgStructFields[owner]; fields != nil {
				if ft, ok := fields[e.Sel.Name]; ok {
					return ft
				}
			}
		}
	case *ast.CallExpr:
		switch fn := e.Fun.(type) {
		case *ast.Ident:
			if fn.Name == "new" && len(e.Args) == 1 {
				return resolveTypeExpr(e.Args[0], w.pkgAliases, w.dotPkgs)
			}
		case *ast.SelectorExpr:
			if pkgIdent, ok := fn.X.(*ast.Ident); ok {
				if rel, found := w.pkgAliases[pkgIdent.Name]; found && rel == "core" {
					switch fn.Sel.Name {
					case "NewRoot":
						return "core.Scope"
					case "FocusedRef":
						return "core.Ref"
					}
				}
			}
			if owner := w.exprType(fn.X, sc); owner == "core.Scope" {
				switch fn.Sel.Name {
				case "Env":
					return "core.Env"
				case "Child":
					return "core.Scope"
				}
			}
		}
	}
	return ""
}

func (w *capWalker) evalGuard(expr ast.Expr, wantTrue bool, sc *capScope) guardCond {
	switch e := expr.(type) {
	case *ast.ParenExpr:
		return w.evalGuard(e.X, wantTrue, sc)
	case *ast.UnaryExpr:
		if e.Op == token.NOT {
			return w.evalGuard(e.X, !wantTrue, sc)
		}
	case *ast.BinaryExpr:
		switch e.Op {
		case token.LAND:
			if wantTrue {
				return combineAnd(w.evalGuard(e.X, true, sc), w.evalGuard(e.Y, true, sc))
			}
			return combineOr(w.evalGuard(e.X, false, sc), w.evalGuard(e.Y, false, sc))
		case token.LOR:
			if wantTrue {
				return combineOr(w.evalGuard(e.X, true, sc), w.evalGuard(e.Y, true, sc))
			}
			return combineAnd(w.evalGuard(e.X, false, sc), w.evalGuard(e.Y, false, sc))
		case token.EQL, token.NEQ:
			eq := (e.Op == token.EQL) == wantTrue
			return w.evalComparison(e.X, e.Y, eq, sc)
		}
	case *ast.Ident:
		if wantTrue {
			if gc, ok := sc.guardVars[e.Name]; ok {
				return gc
			}
		}
	case *ast.CallExpr:
		return w.evalCallGuard(e, wantTrue, sc)
	}
	return guardCond{}
}

func (w *capWalker) evalCallGuard(call *ast.CallExpr, wantTrue bool, sc *capScope) guardCond {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return guardCond{}
	}
	// desktop.IsAvailable(cx), desktop.CanLookUp(cx), mobile.IsAvailable(cx), mobile.IsAppClip(cx)
	if pkgIdent, ok := sel.X.(*ast.Ident); ok {
		if rel, found := w.pkgAliases[pkgIdent.Name]; found {
			switch rel {
			case "desktop":
				return w.desktopBoolGuard(sel.Sel.Name, wantTrue)
			case "mobile":
				return w.mobileBoolGuard(sel.Sel.Name, wantTrue)
			}
		}
	}
	// cx.Env().HasWebView(), env.CanPickScreenColor(), env.Desktop(), etc.
	switch w.exprType(sel.X, sc) {
	case "core.Env":
		return w.envBoolGuard(sel.Sel.Name, wantTrue)
	case "core.Scope":
		if wantTrue {
			return guardCond{guards: []string{"Scope." + sel.Sel.Name, "desktop." + sel.Sel.Name, "Env." + sel.Sel.Name}}
		}
	}
	return guardCond{}
}

func (w *capWalker) envBoolGuard(method string, wantTrue bool) guardCond {
	switch method {
	case "Desktop":
		desktopSet := makeSet("macos", "windows", "linux")
		if wantTrue {
			return guardCond{allowedTargets: desktopSet, guards: []string{"Env.Desktop", "desktop.IsAvailable"}}
		}
		return guardCond{excludedTargets: desktopSet}
	case "AppClip":
		if wantTrue {
			return guardCond{allowedTargets: makeSet("ios"), guards: []string{"Env.AppClip", "mobile.IsAppClip"}}
		}
		return guardCond{}
	}
	if !wantTrue {
		return guardCond{}
	}
	// Mirror paired desktop.<Method> guards so either form suppresses the rule.
	guards := []string{"Env." + method}
	switch method {
	case "CanDockPanels", "CanExcludeWindowsFromCapture", "CanFullScreen",
		"CanLookUp", "CanMakeWindowsTransparent", "CanPlaceWindows", "CanQuickLook",
		"CanReadIdleTime", "CanSetAppIcon", "CanSetWindowLevel", "CanSetWindowWorkspaces",
		"CanSkipTaskbar", "CanStartDrag", "CanWatchIdle", "CanWatchPointer":
		guards = append(guards, "desktop."+method)
	}
	return guardCond{guards: guards}
}

func (w *capWalker) desktopBoolGuard(fn string, wantTrue bool) guardCond {
	switch fn {
	case "IsAvailable":
		desktopSet := makeSet("macos", "windows", "linux")
		if wantTrue {
			return guardCond{allowedTargets: desktopSet, guards: []string{"desktop.IsAvailable", "Env.Desktop"}}
		}
		return guardCond{excludedTargets: desktopSet}
	}
	if !wantTrue {
		return guardCond{}
	}
	return guardCond{guards: []string{"desktop." + fn, "Env." + fn, "Scope." + fn}}
}

func (w *capWalker) mobileBoolGuard(fn string, wantTrue bool) guardCond {
	switch fn {
	case "IsAvailable":
		mobileSet := makeSet("ios", "android", "harmonyos")
		if wantTrue {
			return guardCond{allowedTargets: mobileSet, guards: []string{"mobile.IsAvailable"}}
		}
		return guardCond{excludedTargets: mobileSet}
	case "IsAppClip":
		if wantTrue {
			return guardCond{allowedTargets: makeSet("ios"), guards: []string{"mobile.IsAppClip", "Env.AppClip"}}
		}
		return guardCond{}
	}
	if !wantTrue {
		return guardCond{}
	}
	return guardCond{guards: []string{"mobile." + fn}}
}

func (w *capWalker) evalComparison(lhs, rhs ast.Expr, eq bool, sc *capScope) guardCond {
	if gc := w.evalComparisonOrdered(lhs, rhs, eq, sc); !gc.empty() {
		return gc
	}
	return w.evalComparisonOrdered(rhs, lhs, eq, sc)
}

func (w *capWalker) evalComparisonOrdered(subject, value ast.Expr, eq bool, sc *capScope) guardCond {
	tagKind := w.classifySwitchTag(subject, sc)
	if tagKind == "" {
		return guardCond{}
	}
	ts, exact := w.targetsForCaseValueWithExact(tagKind, value)
	if ts == nil {
		return guardCond{}
	}
	if eq {
		return guardCond{allowedTargets: ts}
	}
	if exact {
		return guardCond{excludedTargets: ts}
	}
	return guardCond{}
}

func (w *capWalker) classifySwitchTag(expr ast.Expr, sc *capScope) string {
	switch {
	case w.isRuntimeGOOSExpr(expr):
		return "goos"
	case w.isEnvOSExpr(expr, sc):
		return "env_os"
	case w.isEnvIdiomExpr(expr, sc):
		return "idiom"
	}
	if id, ok := expr.(*ast.Ident); ok {
		if kind, found := sc.osVars[id.Name]; found {
			return kind
		}
		if sc.idiomVars[id.Name] {
			return "idiom"
		}
	}
	return ""
}

func (w *capWalker) isRuntimeGOOSExpr(expr ast.Expr) bool {
	if w.runtimeAlias == "" {
		return false
	}
	sel, ok := expr.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "GOOS" {
		return false
	}
	id, ok := sel.X.(*ast.Ident)
	return ok && id.Name == w.runtimeAlias
}

func (w *capWalker) isEnvOSExpr(expr ast.Expr, sc *capScope) bool {
	call, ok := expr.(*ast.CallExpr)
	if !ok || len(call.Args) != 0 {
		return false
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	return ok && sel.Sel.Name == "OS" && w.exprType(sel.X, sc) == "core.Env"
}

func (w *capWalker) isEnvIdiomExpr(expr ast.Expr, sc *capScope) bool {
	call, ok := expr.(*ast.CallExpr)
	if !ok || len(call.Args) != 0 {
		return false
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	return ok && sel.Sel.Name == "Idiom" && w.exprType(sel.X, sc) == "core.Env"
}

func (w *capWalker) targetsForCaseValue(tagKind string, expr ast.Expr) map[string]bool {
	ts, _ := w.targetsForCaseValueWithExact(tagKind, expr)
	return ts
}

func (w *capWalker) targetsForCaseValueWithExact(tagKind string, expr ast.Expr) (map[string]bool, bool) {
	switch tagKind {
	case "goos":
		lit, ok := expr.(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING {
			return nil, false
		}
		val, err := strconv.Unquote(lit.Value)
		if err != nil {
			return nil, false
		}
		if ts := w.goosToCanonical[val]; len(ts) > 0 {
			return copySet(ts), true
		}
		switch val {
		case "darwin":
			return makeSet("macos"), true
		case "ios":
			return makeSet("ios", "tvos", "watchos"), true
		case "android":
			return makeSet("android"), true
		case "windows":
			return makeSet("windows"), true
		case "linux":
			return makeSet("linux"), true
		case "js":
			return makeSet("web", "miniprogram", "minigame", "harmonyos"), true
		}
		return makeSet(), true
	case "env_os":
		name := w.coreConstName(expr)
		switch name {
		case "OSMacOS":
			return makeSet("macos"), true
		case "OSIOS":
			return makeSet("ios", "tvos", "watchos"), true
		case "OSAndroid":
			return makeSet("android", "harmonyos"), true
		case "OSWindows":
			return makeSet("windows"), true
		case "OSLinux":
			return makeSet("linux"), true
		case "OSWeb":
			return makeSet("web", "miniprogram", "minigame"), true
		}
	case "idiom":
		name := w.coreConstName(expr)
		switch name {
		case "IdiomTV":
			return makeSet("tvos"), true
		case "IdiomWatch":
			return makeSet("watchos"), true
		case "IdiomDesktop":
			return makeSet("macos", "windows", "linux", "web"), false
		case "IdiomMac":
			return makeSet("ios"), false
		case "IdiomPhone", "IdiomTablet":
			return makeSet("ios", "android", "harmonyos", "web", "miniprogram", "minigame"), false
		}
	}
	return nil, false
}

func (w *capWalker) coreConstName(expr ast.Expr) string {
	switch e := expr.(type) {
	case *ast.SelectorExpr:
		if pkgIdent, ok := e.X.(*ast.Ident); ok {
			if rel, found := w.pkgAliases[pkgIdent.Name]; found && rel == "core" {
				return e.Sel.Name
			}
		}
	case *ast.Ident:
		if slices.Contains(w.dotPkgs, "core") {
			return e.Name
		}
	}
	return ""
}

func (w *capWalker) isSuppressed(line int, label string) bool {
	if len(w.allowLines) == 0 {
		return false
	}
	for _, checkLine := range []int{line, line - 1} {
		syms, ok := w.allowLines[checkLine]
		if !ok {
			continue
		}
		if len(syms) == 0 || slices.Contains(syms, label) {
			return true
		}
	}
	return false
}

func (w *capWalker) report(rule *capabilityRule, pos token.Pos, sc *capScope) {
	if len(sc.targets) == 0 {
		return
	}
	for _, g := range rule.Guards {
		if sc.guards[g] {
			return
		}
	}
	position := w.fset.Position(pos)
	if w.isSuppressed(position.Line, rule.label) {
		return
	}
	var unsupported, partial, fallback []string
	for _, t := range canonicalCapabilityTargets {
		if !sc.targets[t] {
			continue
		}
		switch rule.effectiveStatus[t] {
		case "unsupported":
			unsupported = append(unsupported, t)
		case "partial":
			partial = append(partial, t)
		case "fallback":
			fallback = append(fallback, t)
		}
	}
	if len(unsupported) == 0 && len(partial) == 0 && len(fallback) == 0 {
		return
	}
	key := fmt.Sprintf("%s:%d:%d:%s", w.rel, position.Line, position.Column, rule.label)
	if w.seen[key] {
		return
	}
	w.seen[key] = true
	*w.out = append(*w.out, capabilityFinding{
		File:        w.rel,
		Line:        position.Line,
		Column:      position.Column,
		Symbol:      rule.label,
		Domain:      rule.Domain,
		Unsupported: unsupported,
		Partial:     partial,
		Fallback:    fallback,
	})
}

func isZeroExpr(expr ast.Expr) bool {
	switch e := expr.(type) {
	case *ast.Ident:
		return e.Name == "nil" || e.Name == "false"
	case *ast.BasicLit:
		return e.Value == "0" || e.Value == `""` || e.Value == "``"
	}
	return false
}

func blockAlwaysExits(b *ast.BlockStmt) bool {
	if b == nil || len(b.List) == 0 {
		return false
	}
	return stmtAlwaysExits(b.List[len(b.List)-1])
}

func stmtAlwaysExits(stmt ast.Stmt) bool {
	switch s := stmt.(type) {
	case *ast.ReturnStmt:
		return true
	case *ast.BranchStmt:
		return s.Tok == token.RETURN || s.Tok == token.BREAK || s.Tok == token.CONTINUE || s.Tok == token.GOTO
	case *ast.BlockStmt:
		return blockAlwaysExits(s)
	case *ast.ExprStmt:
		if call, ok := s.X.(*ast.CallExpr); ok {
			if id, ok := call.Fun.(*ast.Ident); ok && id.Name == "panic" {
				return true
			}
		}
	}
	return false
}
