package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/scanner"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/andybalholm/brotli"
	"github.com/nsgo-dev/nsgo/cmd/nsgo/internal/wasmsplit"
	projectcfg "github.com/nsgo-dev/nsgo/project"
)

// miniProgramChunkBudget leaves headroom inside the 2 MiB subpackage limit for
// the subpackage's stub page files (index.js, index.json, markup, style) and
// archive metadata.
const miniProgramChunkBudget = packageLimit - 64<<10

// miniWasmChunks is written to nsgo/config.js when a mini program or mini game
// build splits its WebAssembly binary across multiple subpackages.
type miniWasmChunks struct {
	Mode  string                   `json:"mode,omitempty"`
	Boot  []miniWasmChunk          `json:"boot,omitempty"`
	Lazy  map[string]miniWasmChunk `json:"lazy,omitempty"`
	Data  []miniDataChunk          `json:"data,omitempty"`
	Traps map[string]string        `json:"traps,omitempty"`
}

// miniWasmChunk describes one secondary .wasm.br module inside a subpackage.
type miniWasmChunk struct {
	Subpackage string `json:"subpackage"`
	Wasm       string `json:"wasm"`
	Bytes      int64  `json:"bytes,omitempty"`
}

// miniDataChunk describes one externalized NSGD linear-memory data blob inside
// a subpackage.
type miniDataChunk struct {
	Subpackage string `json:"subpackage"`
	File       string `json:"file"`
	Bytes      int64  `json:"bytes,omitempty"`
}

// miniProgramBundle holds the single or split WebAssembly artifacts written to
// a mini program or mini game project directory.
type miniProgramBundle struct {
	Primary []byte // brotli-compressed primary app.wasm.br
	Split   *miniSplitBundle
}

// miniSplitBundle holds the secondary modules and data chunks emitted by
// wasmsplit for a mini program or mini game build.
type miniSplitBundle struct {
	Mode       wasmsplit.Mode
	Boot       []miniSplitWasm
	Lazy       []miniSplitLazyWasm
	Data       []miniSplitData
	Traps      []wasmsplit.UnloadedTrap
	Subpackage map[string]string // lazy chunk name -> optional co-located resource subpackage
}

type miniSplitWasm struct {
	Subpackage string // e.g. "nsgo-app-1"
	Filename   string // e.g. "boot-1.wasm.br"
	Compressed []byte
}

type miniSplitLazyWasm struct {
	Name       string // lazy chunk name passed to core.Deferred / core.LoadChunk
	Subpackage string // co-located resource subpackage or "nsgo-chunk-<name>"
	SharedSub  bool   // true when co-located in an existing resource subpackage
	Filename   string // e.g. "chunk-editor.wasm.br"
	Compressed []byte
}

type miniSplitData struct {
	Subpackage string // e.g. "nsgo-data-0"
	Filename   string // e.g. "data-0.nsgd"
	Raw        []byte // raw NSGD bytes read via FileSystemManager.readFile
}

// webWasmChunks is written to nsgo.json when a web build splits its WebAssembly
// module into boot/lazy chunks or externalized data chunks.
type webWasmChunks struct {
	Mode  string                      `json:"mode,omitempty"`
	Boot  []webWasmChunkFile          `json:"boot,omitempty"`
	Lazy  map[string]webWasmChunkFile `json:"lazy,omitempty"`
	Data  []webDataChunkFile          `json:"data,omitempty"`
	Traps map[string]string           `json:"traps,omitempty"`
}

func wasmTrapMap(traps []wasmsplit.UnloadedTrap) map[string]string {
	if len(traps) == 0 {
		return nil
	}
	m := make(map[string]string, len(traps))
	for _, t := range traps {
		m[strconv.Itoa(int(t.Slot))] = t.Chunk + ":" + t.Symbol
	}
	return m
}

type webWasmChunkFile struct {
	Wasm       string `json:"wasm"`
	WasmSize   int64  `json:"wasmSize"`
	WasmGzip   string `json:"wasmGzip,omitempty"`
	WasmBrotli string `json:"wasmBrotli,omitempty"`
	Dict       string `json:"dict,omitempty"`
	DictGzip   string `json:"dictGzip,omitempty"`
	DictBrotli string `json:"dictBrotli,omitempty"`
}

const woffChunkName = "woff"

// woffLazyChunkSpec describes the automatic on-demand WebAssembly chunk
// holding NSGo's WOFF/WOFF2 font decoder and Brotli decompressor when a web
// app ships no WOFF font at startup.
func woffLazyChunkSpec() wasmsplit.LazyChunkSpec {
	return wasmsplit.LazyChunkSpec{
		Name:     woffChunkName,
		Packages: []string{"github.com/nsgo-dev/nsgo/internal/brotli"},
		Symbols: []string{
			"github.com/nsgo-dev/nsgo/internal/driver.DecodeWOFF",
			"github.com/nsgo-dev/nsgo/internal/driver.decodeWOFF2",
			"github.com/nsgo-dev/nsgo/internal/driver.buildWOFF2Font",
			"github.com/nsgo-dev/nsgo/internal/driver.reconstructWOFF2Glyf",
			"github.com/nsgo-dev/nsgo/internal/driver.reconstructWOFF2Hmtx",
			"github.com/nsgo-dev/nsgo/internal/driver.woff2Trailer",
			"github.com/nsgo-dev/nsgo/internal/driver.woff2Read255UInt16",
			"github.com/nsgo-dev/nsgo/internal/driver.woff2ReadBase128",
		},
	}
}

func hasLazyChunkSpec(specs []wasmsplit.LazyChunkSpec, name string) bool {
	for _, s := range specs {
		if s.Name == name {
			return true
		}
	}
	return false
}

// webHasShippedWOFF reports whether p's resources directories contain a WOFF 1.0
// or WOFF2 font (detected by extension or "wOFF"/"wOF2" signature). Apps that
// ship a WOFF font keep the decoder in their primary module so startup needs
// no extra round trip.
func webHasShippedWOFF(p *project) bool {
	if p == nil || p.Dir == "" {
		return false
	}
	found := false
	for _, root := range p.resourceRoots() {
		_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			switch strings.ToLower(filepath.Ext(d.Name())) {
			case ".woff", ".woff2":
				found = true
				return fs.SkipAll
			}
			f, err := os.Open(path)
			if err != nil {
				return nil
			}
			var hdr [4]byte
			n, _ := f.Read(hdr[:])
			_ = f.Close()
			if n == 4 && (string(hdr[:]) == "wOFF" || string(hdr[:]) == "wOF2") {
				found = true
				return fs.SkipAll
			}
			return nil
		})
	}
	return found
}

// webNeedsNoWOFF reports whether a release of p for the web can leave the WOFF and WOFF2 decoder out: its resources hold no WOFF font, and none of the packages it links names RegisterFont, the one way to load another at run time. What the scan cannot see keeps the decoder: an app with plugins, whose files are not all in the packages go list gives, and a list or a file that cannot be read. A WOFF font that reaches a build without the decoder anyway fails with an error that says so (internal/driver/woff_off.go).
func (p *project) webNeedsNoWOFF(ctx context.Context, env []string) bool {
	if !p.Release || p.devClient || p.testBinary || len(p.Plugins) > 0 || webHasShippedWOFF(p) {
		return false
	}
	tags, err := goTags(ctx, p, env, "nsgo_release")
	if err != nil {
		return false
	}
	// A failure here is go build's to report.
	pkgs, err := listLicensePackages(ctx, "go", p.Dir, append(os.Environ(), env...), tags, nil, "", []string{"."})
	return err == nil && len(pkgs) > 0 && !listedPackagesRegisterFonts(pkgs)
}

// listedPackagesRegisterFonts reports whether a package in pkgs may register a font at run time: whether a Go file outside the standard library and NSGo's own implementation of core.Scope.RegisterFont names RegisterFont outside its comments, in any way, even in a package that does not import NSGo and calls it through an interface. A file that cannot be read counts.
func listedPackagesRegisterFonts(pkgs []licensePackage) bool {
	for _, pkg := range pkgs {
		if pkg.Standard || pkg.DepOnly && (pkg.ImportPath == corePath || pkg.ImportPath == nsgoModule || strings.HasPrefix(pkg.ImportPath, nsgoModule+"/internal/")) {
			continue
		}
		for _, name := range slices.Concat(pkg.GoFiles, pkg.CgoFiles) {
			data, err := os.ReadFile(filepath.Join(pkg.Dir, name))
			if err != nil || codeNames(data, "RegisterFont") {
				return true
			}
		}
	}
	return false
}

// codeNames reports whether the Go source src has name in an identifier or a literal. A comment does not count: a package may document an API it does not use.
func codeNames(src []byte, name string) bool {
	if !bytes.Contains(src, []byte(name)) {
		return false
	}
	var s scanner.Scanner
	s.Init(token.NewFileSet().AddFile("", -1, len(src)), src, nil, 0)
	for {
		_, tok, lit := s.Scan()
		if tok == token.EOF {
			return false
		}
		if strings.Contains(lit, name) {
			return true
		}
	}
}

type webDataChunkFile struct {
	File   string `json:"file"`
	Size   int64  `json:"size"`
	Gzip   string `json:"gzip,omitempty"`
	Brotli string `json:"brotli,omitempty"`
}

func wasmSplitMode(cfg projectcfg.WasmConfig) wasmsplit.Mode {
	switch cfg.Mode {
	case "memregs":
		return wasmsplit.ModeMemRegs
	case "data":
		return wasmsplit.ModeDataOnly
	default:
		return wasmsplit.ModeShared
	}
}

// wasmLazySpecs merges explicit nsgo.yaml wasm.chunks with core.Deferred split
// points discovered by scanning the app's Go packages.
func wasmLazySpecs(ctx context.Context, p *project, env, tags []string) ([]wasmsplit.LazyChunkSpec, map[string]string) {
	byName := map[string]*wasmsplit.LazyChunkSpec{}
	subByName := map[string]string{}
	var order []string
	ensure := func(name string) *wasmsplit.LazyChunkSpec {
		if s, ok := byName[name]; ok {
			return s
		}
		s := &wasmsplit.LazyChunkSpec{Name: name}
		byName[name] = s
		order = append(order, name)
		return s
	}
	for _, ch := range p.Wasm.Chunks {
		s := ensure(ch.Name)
		s.Packages = append(s.Packages, ch.Packages...)
		s.Symbols = append(s.Symbols, ch.Symbols...)
		if ch.Subpackage != "" {
			subByName[ch.Name] = ch.Subpackage
		}
	}
	for _, d := range discoverDeferredChunks(ctx, p, env, tags) {
		s := ensure(d.Name)
		for _, sym := range d.Symbols {
			if !slices.Contains(s.Symbols, sym) {
				s.Symbols = append(s.Symbols, sym)
			}
		}
		for _, pkg := range d.Packages {
			if !slices.Contains(s.Packages, pkg) {
				s.Packages = append(s.Packages, pkg)
			}
		}
	}
	specs := make([]wasmsplit.LazyChunkSpec, 0, len(order))
	for _, name := range order {
		s := byName[name]
		if len(s.Packages) > 0 || len(s.Symbols) > 0 {
			specs = append(specs, *s)
		}
	}
	return specs, subByName
}

// discoverDeferredChunks parses the app's own Go source files under p.Dir for
// core.Deferred composite literals whose Chunk is a string literal and whose
// Content names a function or package selector, returning candidate lazy chunk roots.
func discoverDeferredChunks(_ context.Context, p *project, _, _ []string) []wasmsplit.LazyChunkSpec {
	if p == nil || p.Dir == "" {
		return nil
	}
	modPath := readModulePath(p.Dir)
	byName := map[string]*wasmsplit.LazyChunkSpec{}
	var order []string
	addSym := func(chunk, sym string) {
		if chunk == "" || sym == "" {
			return
		}
		s, ok := byName[chunk]
		if !ok {
			s = &wasmsplit.LazyChunkSpec{Name: chunk}
			byName[chunk] = s
			order = append(order, chunk)
		}
		if !slices.Contains(s.Symbols, sym) {
			s.Symbols = append(s.Symbols, sym)
		}
	}

	fset := token.NewFileSet()
	_ = filepath.WalkDir(p.Dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			base := d.Name()
			if path != p.Dir && (strings.HasPrefix(base, ".") || base == "vendor" || base == "testdata" || base == "dist" || base == "node_modules") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(d.Name(), ".go") || strings.HasSuffix(d.Name(), "_test.go") {
			return nil
		}
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return nil
		}
		relDir, err := filepath.Rel(p.Dir, filepath.Dir(path))
		if err != nil {
			return nil
		}
		pkgImport := modPath
		if relDir != "." {
			if pkgImport != "" {
				pkgImport = pkgImport + "/" + filepath.ToSlash(relDir)
			} else {
				pkgImport = filepath.ToSlash(relDir)
			}
		}
		// Go's wasm linker names functions in package main with prefix "main.".
		symPkg := pkgImport
		if file.Name != nil && file.Name.Name == "main" {
			symPkg = "main"
		}

		imports := map[string]string{} // local alias -> import path
		coreAlias := ""
		for _, imp := range file.Imports {
			pathVal, err := strconv.Unquote(imp.Path.Value)
			if err != nil {
				continue
			}
			alias := filepath.Base(pathVal)
			if imp.Name != nil {
				alias = imp.Name.Name
			}
			imports[alias] = pathVal
			if pathVal == corePath {
				coreAlias = alias
			}
		}
		if coreAlias == "" && pkgImport != corePath {
			return nil
		}
		ast.Inspect(file, func(n ast.Node) bool {
			lit, ok := n.(*ast.CompositeLit)
			if !ok {
				return true
			}
			if !isCoreDeferredType(lit.Type, coreAlias, pkgImport == corePath) {
				return true
			}
			var chunkName string
			var contentExpr ast.Expr
			for _, elt := range lit.Elts {
				kv, ok := elt.(*ast.KeyValueExpr)
				if !ok {
					continue
				}
				key, ok := kv.Key.(*ast.Ident)
				if !ok {
					continue
				}
				switch key.Name {
				case "Chunk":
					if bl, ok := kv.Value.(*ast.BasicLit); ok && bl.Kind == token.STRING {
						if v, err := strconv.Unquote(bl.Value); err == nil {
							chunkName = v
						}
					}
				case "Content":
					contentExpr = kv.Value
				}
			}
			if chunkName == "" || contentExpr == nil {
				return true
			}
			switch expr := contentExpr.(type) {
			case *ast.Ident:
				if symPkg != "" {
					addSym(chunkName, symPkg+"."+expr.Name)
				}
			case *ast.SelectorExpr:
				if id, ok := expr.X.(*ast.Ident); ok {
					if impPath, ok := imports[id.Name]; ok && impPath != corePath {
						addSym(chunkName, impPath+"."+expr.Sel.Name)
					}
				}
			}
			return true
		})
		return nil
	})

	out := make([]wasmsplit.LazyChunkSpec, 0, len(order))
	for _, name := range order {
		out = append(out, *byName[name])
	}
	return out
}

func readModulePath(dir string) string {
	cur := dir
	for {
		if data, err := os.ReadFile(filepath.Join(cur, "go.mod")); err == nil {
			for line := range strings.SplitSeq(string(data), "\n") {
				line = strings.TrimSpace(line)
				if rest, ok := strings.CutPrefix(line, "module "); ok {
					fields := strings.Fields(rest)
					if len(fields) > 0 {
						return strings.Trim(fields[0], `"`)
					}
				}
			}
			return ""
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return ""
		}
		cur = parent
	}
}

func isCoreDeferredType(expr ast.Expr, coreAlias string, inCore bool) bool {
	switch t := expr.(type) {
	case *ast.SelectorExpr:
		id, ok := t.X.(*ast.Ident)
		return ok && id.Name == coreAlias && t.Sel.Name == "Deferred"
	case *ast.Ident:
		return inCore && t.Name == "Deferred"
	}
	return false
}

func compressBrotliBest(data []byte) ([]byte, error) {
	var out bytes.Buffer
	w := brotli.NewWriterLevel(&out, brotli.BestCompression)
	if _, err := w.Write(data); err != nil {
		return nil, err
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// shouldSplitWeb reports whether a web build should invoke wasmsplit.
func shouldSplitWeb(p *project, lazySpecs []wasmsplit.LazyChunkSpec) bool {
	if p.Wasm.Split == "off" {
		return false
	}
	if p.Wasm.Split == "always" {
		return true
	}
	return len(lazySpecs) > 0 || p.Wasm.MaxChunkBytes > 0 || p.Wasm.ExternalizeData
}

// wasmExecWithSplitFallback extends Go's wasm_exec.js so hosts that instantiate
// a split primary module directly with go.importObject (without nsgo.js, such
// as loaderless hosts and dedicated web workers) supply the __nsgo.unloadedTrap
// import required by the split primary module. nsgo.js still overrides __nsgo
// with the full trap-table diagnostic handler when it mounts the app.
func wasmExecWithSplitFallback(js []byte) []byte {
	const suffix = `
;(() => {
	const BaseGo = globalThis.Go;
	if (typeof BaseGo !== "function") return;
	globalThis.Go = class extends BaseGo {
		constructor(...args) {
			super(...args);
			if (this.importObject && !this.importObject.__nsgo) {
				this.importObject.__nsgo = {
					unloadedTrap(slot) {
						console.error("nsgo: called function in unloaded wasm chunk (slot " + slot + ")");
					},
				};
			}
		}
	};
})();
`
	out := make([]byte, 0, len(js)+len(suffix))
	out = append(out, js...)
	out = append(out, suffix...)
	return out
}

// shouldSplitMiniProgram reports whether a mini program build should split
// proactively before checking the 2 MiB single-package ceiling.
func shouldSplitMiniProgram(p *project, lazySpecs []wasmsplit.LazyChunkSpec) bool {
	if p.Wasm.Split == "off" {
		return false
	}
	if p.Wasm.Split == "always" {
		return true
	}
	return len(lazySpecs) > 0 || p.Wasm.MaxChunkBytes > 0 || p.Wasm.ExternalizeData
}

// splitMiniProgramWasm splits rawWasm so every compressed .wasm.br chunk and
// raw .nsgd data chunk fits within compressedLimit (e.g. miniProgramChunkBudget).
func splitMiniProgramWasm(
	rawWasm []byte,
	cfg projectcfg.WasmConfig,
	lazySpecs []wasmsplit.LazyChunkSpec,
	lazySubpackages map[string]string,
	resourceSubs []projectcfg.Subpackage,
	compressedLimit int,
) (miniProgramBundle, error) {
	mode := wasmSplitMode(cfg)
	fullBr, err := compressBrotliBest(rawWasm)
	if err != nil {
		return miniProgramBundle{}, err
	}
	// Estimate raw-to-compressed ratio from the whole module so the first split
	// lands close to the target compressed budget.
	ratio := float64(len(rawWasm)) / float64(max(1, len(fullBr)))
	if ratio < 1.5 {
		ratio = 1.5
	}
	rawWasmBudget := cfg.MaxChunkBytes
	if rawWasmBudget <= 0 && compressedLimit > 0 {
		rawWasmBudget = int(float64(compressedLimit) * ratio * 0.88)
	}
	// Raw .nsgd data blobs are read via FileSystemManager.readFile (uncompressed),
	// so bound each .nsgd directly below compressedLimit.
	rawDataBudget := compressedLimit
	if rawDataBudget <= 0 {
		rawDataBudget = miniProgramChunkBudget
	}

	resSubExists := map[string]bool{}
	for _, s := range resourceSubs {
		resSubExists[s.Name] = true
	}

	var lastBundle miniProgramBundle
	var lastOversize string
	for attempt := range 5 {
		res, err := wasmsplit.Split(rawWasm, wasmsplit.Options{
			Mode:            mode,
			MaxWasmBytes:    rawWasmBudget,
			MaxDataBytes:    rawDataBudget,
			ExternalizeData: cfg.ExternalizeData || mode == wasmsplit.ModeDataOnly,
			KeepNames:       false,
			LazyChunks:      lazySpecs,
		})
		if err != nil {
			return miniProgramBundle{}, err
		}

		primaryBr, err := compressBrotliBest(res.Primary)
		if err != nil {
			return miniProgramBundle{}, err
		}
		split := &miniSplitBundle{
			Mode:       res.Mode,
			Traps:      res.UnloadedTraps,
			Subpackage: lazySubpackages,
		}
		maxWasmBr := len(primaryBr)
		oversizeName := ""
		if compressedLimit > 0 && len(primaryBr) > compressedLimit {
			oversizeName = fmt.Sprintf("primary (%s)", formatSize(int64(len(primaryBr))))
		}

		for i, bc := range res.BootChunks {
			br, err := compressBrotliBest(bc.Bytes)
			if err != nil {
				return miniProgramBundle{}, err
			}
			if len(br) > maxWasmBr {
				maxWasmBr = len(br)
				if compressedLimit > 0 && len(br) > compressedLimit {
					oversizeName = fmt.Sprintf("%s (%s)", bc.Name, formatSize(int64(len(br))))
				}
			}
			split.Boot = append(split.Boot, miniSplitWasm{
				Subpackage: fmt.Sprintf("%s-%d", miniprogramSubpackage, i+1),
				Filename:   bc.Name + ".wasm.br",
				Compressed: br,
			})
		}

		for _, lc := range res.LazyChunks {
			br, err := compressBrotliBest(lc.Bytes)
			if err != nil {
				return miniProgramBundle{}, err
			}
			if compressedLimit > 0 && len(br) > compressedLimit && oversizeName == "" {
				oversizeName = fmt.Sprintf("lazy chunk %s (%s)", lc.Name, formatSize(int64(len(br))))
			}
			subName := "nsgo-chunk-" + lc.Name
			shared := false
			if target, ok := lazySubpackages[lc.Name]; ok && resSubExists[target] {
				subName = target
				shared = true
			}
			split.Lazy = append(split.Lazy, miniSplitLazyWasm{
				Name:       lc.Name,
				Subpackage: subName,
				SharedSub:  shared,
				Filename:   "chunk-" + lc.Name + ".wasm.br",
				Compressed: br,
			})
		}

		for i, dc := range res.DataChunks {
			split.Data = append(split.Data, miniSplitData{
				Subpackage: fmt.Sprintf("nsgo-data-%d", i),
				Filename:   dc.Name + ".nsgd",
				Raw:        dc.Bytes,
			})
		}

		bundle := miniProgramBundle{Primary: primaryBr}
		if len(split.Boot) > 0 || len(split.Lazy) > 0 || len(split.Data) > 0 {
			bundle.Split = split
		}
		lastBundle = bundle
		lastOversize = oversizeName
		if oversizeName == "" || compressedLimit <= 0 || mode == wasmsplit.ModeDataOnly {
			return bundle, nil
		}

		// Tighten raw budget proportionally and retry (attempt 0..3).
		if attempt < 4 {
			nextBudget := int(float64(rawWasmBudget) * float64(compressedLimit) / float64(maxWasmBr) * 0.90)
			if nextBudget >= rawWasmBudget {
				nextBudget = rawWasmBudget * 8 / 10
			}
			if nextBudget < 128<<10 {
				nextBudget = 128 << 10
			}
			rawWasmBudget = nextBudget
			// If primary itself is still oversized, externalize data on retry.
			if len(primaryBr) > compressedLimit {
				cfg.ExternalizeData = true
			}
		}
	}

	if lastOversize != "" {
		return lastBundle, errors.New("wasmsplit: " + lastOversize + " still exceeds the " + formatSize(int64(compressedLimit)) + " package budget")
	}
	return lastBundle, nil
}

// layoutSplitSubpackages lays out split boot/lazy WebAssembly chunks and
// externalized NSGD data chunks under subpackages/, registers each dedicated
// subpackage in layout.subpackages so app.json / game.json declares it, and
// returns the runtime config block for nsgo/config.js.
func layoutSplitSubpackages(
	dir string,
	split *miniSplitBundle,
	pathPrefix string,
	entry func(root string) error,
	layout *resourceLayout,
) (*miniWasmChunks, error) {
	if split == nil {
		return nil, nil
	}
	chunks := &miniWasmChunks{Mode: string(split.Mode), Traps: wasmTrapMap(split.Traps)}
	for _, bc := range split.Boot {
		root := subpackagesDir + "/" + bc.Subpackage + "/"
		rootDir := filepath.Join(dir, filepath.FromSlash(root))
		if err := writeFile(filepath.Join(rootDir, bc.Filename), bc.Compressed); err != nil {
			return nil, err
		}
		if err := entry(rootDir); err != nil {
			return nil, err
		}
		layout.subpackages = append(layout.subpackages, resourceSubpackage{
			Name:    bc.Subpackage,
			Root:    root,
			Preload: true,
			Bytes:   dirSize(rootDir),
		})
		chunks.Boot = append(chunks.Boot, miniWasmChunk{
			Subpackage: bc.Subpackage,
			Wasm:       pathPrefix + root + bc.Filename,
			Bytes:      int64(len(bc.Compressed)),
		})
	}
	for _, dc := range split.Data {
		root := subpackagesDir + "/" + dc.Subpackage + "/"
		rootDir := filepath.Join(dir, filepath.FromSlash(root))
		if err := writeFile(filepath.Join(rootDir, dc.Filename), dc.Raw); err != nil {
			return nil, err
		}
		if err := entry(rootDir); err != nil {
			return nil, err
		}
		layout.subpackages = append(layout.subpackages, resourceSubpackage{
			Name:    dc.Subpackage,
			Root:    root,
			Preload: true,
			Bytes:   dirSize(rootDir),
		})
		chunks.Data = append(chunks.Data, miniDataChunk{
			Subpackage: dc.Subpackage,
			File:       pathPrefix + root + dc.Filename,
			Bytes:      int64(len(dc.Raw)),
		})
	}
	if len(split.Lazy) > 0 {
		chunks.Lazy = make(map[string]miniWasmChunk, len(split.Lazy))
	}
	for _, lc := range split.Lazy {
		root := subpackagesDir + "/" + lc.Subpackage + "/"
		rootDir := filepath.Join(dir, filepath.FromSlash(root))
		if err := writeFile(filepath.Join(rootDir, lc.Filename), lc.Compressed); err != nil {
			return nil, err
		}
		if !lc.SharedSub {
			if err := entry(rootDir); err != nil {
				return nil, err
			}
			layout.subpackages = append(layout.subpackages, resourceSubpackage{
				Name:    lc.Subpackage,
				Root:    root,
				Preload: false,
				Bytes:   dirSize(rootDir),
			})
		} else {
			for i := range layout.subpackages {
				if layout.subpackages[i].Name == lc.Subpackage {
					layout.subpackages[i].Bytes = dirSize(rootDir)
					break
				}
			}
		}
		chunks.Lazy[lc.Name] = miniWasmChunk{
			Subpackage: lc.Subpackage,
			Wasm:       pathPrefix + root + lc.Filename,
			Bytes:      int64(len(lc.Compressed)),
		}
	}
	return chunks, nil
}
