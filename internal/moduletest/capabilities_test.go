package moduletest

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

type platformCapabilitiesManifest struct {
	Version int                             `yaml:"version"`
	Targets map[string]platformTargetSpec   `yaml:"targets"`
	Domains map[string]capabilityDomainSpec `yaml:"domains"`
	Symbols []capabilitySymbolSpec          `yaml:"symbols"`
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

// TestPlatformCapabilitiesMatrix verifies platform-capabilities.yaml against
// internal/driver/mount.go so every target, ViewKind, and ItemKind is classified
// with explicit rationales and deterministic fallback contracts.
func TestPlatformCapabilitiesMatrix(t *testing.T) {
	data, err := os.ReadFile(filepath.Join(moduleRoot, "platform-capabilities.yaml"))
	if err != nil {
		t.Fatalf("read platform-capabilities.yaml: %v", err)
	}
	manifest, err := parsePlatformCapabilities(data)
	if err != nil {
		t.Fatalf("parse platform-capabilities.yaml: %v", err)
	}

	viewKinds, itemKinds := parseDriverMountKinds(t, filepath.Join(moduleRoot, "internal", "driver", "mount.go"))
	if len(viewKinds) == 0 || len(itemKinds) == 0 {
		t.Fatalf("parsed %d ViewKinds and %d ItemKinds from internal/driver/mount.go", len(viewKinds), len(itemKinds))
	}

	errs := validatePlatformCapabilities(manifest, canonicalCapabilityTargets, viewKinds, itemKinds, func(relPkg string) bool {
		info, err := os.Stat(filepath.Join(moduleRoot, filepath.FromSlash(relPkg)))
		return err == nil && info.IsDir()
	})
	for _, msg := range errs {
		t.Error(msg)
	}

	embeddedPath := filepath.Join(moduleRoot, "cmd", "nsgo", "platform-capabilities.yaml")
	embeddedData, err := os.ReadFile(embeddedPath)
	if err != nil {
		t.Fatalf("read cmd/nsgo/platform-capabilities.yaml: %v", err)
	}
	if !bytes.Equal(data, embeddedData) {
		t.Errorf("cmd/nsgo/platform-capabilities.yaml is out of sync with platform-capabilities.yaml; run: cp platform-capabilities.yaml cmd/nsgo/platform-capabilities.yaml")
	}
}

// TestPlatformCapabilitySymbolsMatchPackages verifies that every symbol, member,
// and runtime guard mapped in platform-capabilities.yaml exists with the
// declared kind in the corresponding public Go package.
func TestPlatformCapabilitySymbolsMatchPackages(t *testing.T) {
	if testing.Short() {
		t.Skip("loads public package export data")
	}
	data, err := os.ReadFile(filepath.Join(moduleRoot, "platform-capabilities.yaml"))
	if err != nil {
		t.Fatalf("read platform-capabilities.yaml: %v", err)
	}
	manifest, err := parsePlatformCapabilities(data)
	if err != nil {
		t.Fatalf("parse platform-capabilities.yaml: %v", err)
	}
	_, imp := typesImporter(t)
	loaded := map[string]*types.Package{}
	loadPkg := func(rel string) *types.Package {
		if p, ok := loaded[rel]; ok {
			return p
		}
		path := modulePath
		if rel != "" {
			path += "/" + rel
		}
		p, err := imp.Import(path)
		if err != nil {
			t.Fatalf("import %s: %v", path, err)
		}
		loaded[rel] = p
		return p
	}

	coveredPkgs := map[string]bool{}
	for _, sym := range manifest.Symbols {
		coveredPkgs[sym.Package] = true
		pkg := loadPkg(sym.Package)
		obj := pkg.Scope().Lookup(sym.Symbol)
		if obj == nil || !obj.Exported() {
			t.Errorf("symbols: %s.%s does not exist or is not exported", sym.Package, sym.Symbol)
			continue
		}
		switch sym.Kind {
		case "type":
			if _, ok := obj.(*types.TypeName); !ok {
				t.Errorf("symbols: %s.%s is %T, want type", sym.Package, sym.Symbol, obj)
			}
		case "func":
			if _, ok := obj.(*types.Func); !ok {
				t.Errorf("symbols: %s.%s is %T, want func", sym.Package, sym.Symbol, obj)
			}
		case "method":
			tn, ok := obj.(*types.TypeName)
			if !ok {
				t.Errorf("symbols: %s.%s.%s receiver is %T, want type", sym.Package, sym.Symbol, sym.Member, obj)
				continue
			}
			mset := types.NewMethodSet(types.NewPointer(tn.Type()))
			sel := mset.Lookup(pkg, sym.Member)
			if sel == nil {
				sel = types.NewMethodSet(tn.Type()).Lookup(pkg, sym.Member)
			}
			if sel == nil || !sel.Obj().Exported() {
				t.Errorf("symbols: %s.%s has no exported method %s", sym.Package, sym.Symbol, sym.Member)
			}
		case "field":
			tn, ok := obj.(*types.TypeName)
			if !ok {
				t.Errorf("symbols: %s.%s.%s owner is %T, want type", sym.Package, sym.Symbol, sym.Member, obj)
				continue
			}
			st, ok := tn.Type().Underlying().(*types.Struct)
			if !ok {
				t.Errorf("symbols: %s.%s is not a struct type", sym.Package, sym.Symbol)
				continue
			}
			if !structHasExportedField(st, sym.Member) {
				t.Errorf("symbols: %s.%s has no exported field %s", sym.Package, sym.Symbol, sym.Member)
			}
		}

		for _, g := range sym.Guards {
			if err := verifyCapabilityGuard(g, loadPkg); err != nil {
				t.Errorf("symbols: %s guard %q: %v", formatCapabilitySymbol(sym), g, err)
			}
		}
	}

	for _, requiredPkg := range []string{"core", "base", "ui", "desktop", "mobile"} {
		if !coveredPkgs[requiredPkg] {
			t.Errorf("symbols: expected at least one mapped symbol for package %q", requiredPkg)
		}
	}
}

func structHasExportedField(st *types.Struct, name string) bool {
	for f := range st.Fields() {
		if f.Name() == name && f.Exported() {
			return true
		}
		if f.Embedded() {
			if emb, ok := f.Type().Underlying().(*types.Struct); ok && structHasExportedField(emb, name) {
				return true
			}
		}
	}
	return false
}

func verifyCapabilityGuard(guard string, loadPkg func(string) *types.Package) error {
	prefix, name, ok := strings.Cut(guard, ".")
	if !ok || prefix == "" || name == "" {
		return fmt.Errorf("invalid guard format (want Env.<Method>, desktop.<Func>, or mobile.<Func>)")
	}
	switch prefix {
	case "Env", "Scope":
		corePkg := loadPkg("core")
		ownerObj := corePkg.Scope().Lookup(prefix)
		if ownerObj == nil {
			return fmt.Errorf("core.%s not found", prefix)
		}
		sel := types.NewMethodSet(types.NewPointer(ownerObj.Type())).Lookup(corePkg, name)
		if sel == nil || !sel.Obj().Exported() {
			return fmt.Errorf("core.%s has no exported method %s", prefix, name)
		}
		sig, ok := sel.Type().(*types.Signature)
		if !ok || sig.Results().Len() != 1 || sig.Results().At(0).Type().String() != "bool" {
			return fmt.Errorf("core.%s.%s must return bool", prefix, name)
		}
		return nil
	case "desktop", "mobile":
		pkg := loadPkg(prefix)
		obj := pkg.Scope().Lookup(name)
		fn, ok := obj.(*types.Func)
		if !ok || !fn.Exported() {
			return fmt.Errorf("%s.%s is not an exported func", prefix, name)
		}
		sig, ok := fn.Type().(*types.Signature)
		if !ok || sig.Results().Len() != 1 || sig.Results().At(0).Type().String() != "bool" {
			return fmt.Errorf("%s.%s must return bool", prefix, name)
		}
		return nil
	default:
		return fmt.Errorf("unknown guard prefix %q", prefix)
	}
}

func formatCapabilitySymbol(s capabilitySymbolSpec) string {
	if s.Member != "" {
		return s.Package + "." + s.Symbol + "." + s.Member
	}
	return s.Package + "." + s.Symbol
}

func TestValidatePlatformCapabilitiesRejectsGaps(t *testing.T) {
	baseManifest := func() platformCapabilitiesManifest {
		targets := map[string]platformTargetSpec{}
		domainTargets := map[string]capabilityTargetStatus{}
		for _, target := range canonicalCapabilityTargets {
			targets[target] = platformTargetSpec{
				Package:   "internal/platform/" + target,
				Maturity:  "production",
				Mechanism: "native",
			}
			domainTargets[target] = capabilityTargetStatus{Status: "supported"}
		}
		return platformCapabilitiesManifest{
			Version: 1,
			Targets: targets,
			Domains: map[string]capabilityDomainSpec{
				"core": {
					Summary:   "Core views",
					Contract:  "Apply batches in order.",
					ViewKinds: []string{"KindView"},
					Items:     []string{"ItemCreate", "ItemDelete"},
					Targets:   domainTargets,
				},
			},
			Symbols: []capabilitySymbolSpec{
				{
					Package:  "core",
					Symbol:   "View",
					Kind:     "type",
					Domain:   "core",
					ViewKind: "KindView",
					Targets:  map[string]string{"tui": "partial"},
				},
			},
		}
	}

	viewKinds := map[string]bool{"KindView": true}
	itemKinds := map[string]bool{"ItemCreate": true, "ItemDelete": true}
	alwaysDir := func(string) bool { return true }

	if errs := validatePlatformCapabilities(baseManifest(), canonicalCapabilityTargets, viewKinds, itemKinds, alwaysDir); len(errs) != 0 {
		t.Fatalf("valid fixture failed validation: %v", errs)
	}

	t.Run("missing_item_kind", func(t *testing.T) {
		m := baseManifest()
		d := m.Domains["core"]
		d.Items = []string{"ItemCreate"}
		m.Domains["core"] = d
		errs := validatePlatformCapabilities(m, canonicalCapabilityTargets, viewKinds, itemKinds, alwaysDir)
		assertContainsError(t, errs, "ItemDelete")
	})

	t.Run("duplicate_item_kind", func(t *testing.T) {
		m := baseManifest()
		d := m.Domains["core"]
		d.Items = []string{"ItemCreate", "ItemCreate", "ItemDelete"}
		m.Domains["core"] = d
		errs := validatePlatformCapabilities(m, canonicalCapabilityTargets, viewKinds, itemKinds, alwaysDir)
		assertContainsError(t, errs, "duplicate ItemKind")
	})

	t.Run("missing_view_kind", func(t *testing.T) {
		m := baseManifest()
		d := m.Domains["core"]
		d.ViewKinds = nil
		m.Domains["core"] = d
		errs := validatePlatformCapabilities(m, canonicalCapabilityTargets, viewKinds, itemKinds, alwaysDir)
		assertContainsError(t, errs, "KindView")
	})

	t.Run("partial_requires_notes", func(t *testing.T) {
		m := baseManifest()
		m.Domains["core"].Targets["tui"] = capabilityTargetStatus{Status: "partial"}
		errs := validatePlatformCapabilities(m, canonicalCapabilityTargets, viewKinds, itemKinds, alwaysDir)
		assertContainsError(t, errs, "must declare non-empty notes")
	})

	t.Run("unsupported_requires_fallback_and_notes", func(t *testing.T) {
		m := baseManifest()
		m.Domains["core"].Targets["watchos"] = capabilityTargetStatus{Status: "unsupported", Notes: "Not available."}
		errs := validatePlatformCapabilities(m, canonicalCapabilityTargets, viewKinds, itemKinds, alwaysDir)
		assertContainsError(t, errs, "must declare non-empty fallback")
	})

	t.Run("fallback_requires_fallback_and_notes", func(t *testing.T) {
		m := baseManifest()
		m.Domains["core"].Targets["tui"] = capabilityTargetStatus{Status: "fallback", Fallback: "Memory fallback."}
		errs := validatePlatformCapabilities(m, canonicalCapabilityTargets, viewKinds, itemKinds, alwaysDir)
		assertContainsError(t, errs, "must declare non-empty notes")
	})

	t.Run("unknown_status", func(t *testing.T) {
		m := baseManifest()
		m.Domains["core"].Targets["web"] = capabilityTargetStatus{Status: "planned"}
		errs := validatePlatformCapabilities(m, canonicalCapabilityTargets, viewKinds, itemKinds, alwaysDir)
		assertContainsError(t, errs, "unknown status")
	})

	t.Run("missing_target_in_domain", func(t *testing.T) {
		m := baseManifest()
		delete(m.Domains["core"].Targets, "harmonyos")
		errs := validatePlatformCapabilities(m, canonicalCapabilityTargets, viewKinds, itemKinds, alwaysDir)
		assertContainsError(t, errs, `missing target "harmonyos"`)
	})

	t.Run("symbol_unknown_domain", func(t *testing.T) {
		m := baseManifest()
		m.Symbols[0].Domain = "no_such_domain"
		errs := validatePlatformCapabilities(m, canonicalCapabilityTargets, viewKinds, itemKinds, alwaysDir)
		assertContainsError(t, errs, `unknown domain "no_such_domain"`)
	})

	t.Run("symbol_duplicate", func(t *testing.T) {
		m := baseManifest()
		m.Symbols = append(m.Symbols, m.Symbols[0])
		errs := validatePlatformCapabilities(m, canonicalCapabilityTargets, viewKinds, itemKinds, alwaysDir)
		assertContainsError(t, errs, "duplicate symbol")
	})

	t.Run("symbol_cannot_override_unsupported_domain_to_supported", func(t *testing.T) {
		m := baseManifest()
		m.Domains["core"].Targets["tui"] = capabilityTargetStatus{Status: "unsupported", Notes: "No views.", Fallback: "No-op."}
		m.Symbols[0].Targets = map[string]string{"tui": "supported"}
		errs := validatePlatformCapabilities(m, canonicalCapabilityTargets, viewKinds, itemKinds, alwaysDir)
		assertContainsError(t, errs, "cannot override unsupported domain")
	})

	t.Run("symbol_all_supported_is_stale", func(t *testing.T) {
		m := baseManifest()
		m.Symbols[0].Targets = nil
		errs := validatePlatformCapabilities(m, canonicalCapabilityTargets, viewKinds, itemKinds, alwaysDir)
		assertContainsError(t, errs, "supported on every target")
	})
}

func assertContainsError(t *testing.T, errs []string, want string) {
	t.Helper()
	for _, msg := range errs {
		if strings.Contains(msg, want) {
			return
		}
	}
	t.Fatalf("validation errors = %v, want one containing %q", errs, want)
}

func parsePlatformCapabilities(data []byte) (platformCapabilitiesManifest, error) {
	var manifest platformCapabilitiesManifest
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&manifest); err != nil {
		return manifest, err
	}
	return manifest, nil
}

func parseDriverMountKinds(t *testing.T, path string) (viewKinds, itemKinds map[string]bool) {
	t.Helper()
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, path, nil, 0)
	if err != nil {
		t.Fatalf("parse %s: %v", path, err)
	}
	viewKinds = map[string]bool{}
	itemKinds = map[string]bool{}
	for _, decl := range file.Decls {
		gd, ok := decl.(*ast.GenDecl)
		if !ok || gd.Tok != token.CONST {
			continue
		}
		currentType := ""
		for _, spec := range gd.Specs {
			vs, ok := spec.(*ast.ValueSpec)
			if !ok {
				continue
			}
			if vs.Type != nil {
				if id, ok := vs.Type.(*ast.Ident); ok {
					currentType = id.Name
				} else {
					currentType = ""
				}
			} else if len(vs.Values) > 0 {
				currentType = ""
			}
			switch currentType {
			case "ViewKind":
				for _, name := range vs.Names {
					if name.Name != "_" {
						viewKinds[name.Name] = true
					}
				}
			case "ItemKind":
				for _, name := range vs.Names {
					if name.Name != "_" {
						itemKinds[name.Name] = true
					}
				}
			}
		}
	}
	return viewKinds, itemKinds
}

func validatePlatformCapabilities(
	manifest platformCapabilitiesManifest,
	expectedTargets []string,
	driverViewKinds, driverItemKinds map[string]bool,
	dirExists func(string) bool,
) []string {
	var errs []string
	if manifest.Version != 1 {
		errs = append(errs, fmt.Sprintf("platform-capabilities.yaml version = %d, want 1", manifest.Version))
	}

	expectedTargetSet := map[string]bool{}
	for _, target := range expectedTargets {
		expectedTargetSet[target] = true
		spec, ok := manifest.Targets[target]
		if !ok {
			errs = append(errs, fmt.Sprintf("targets: missing canonical target %q", target))
			continue
		}
		if strings.TrimSpace(spec.Package) == "" {
			errs = append(errs, fmt.Sprintf("targets.%s: package must be non-empty", target))
		} else if !dirExists(spec.Package) {
			errs = append(errs, fmt.Sprintf("targets.%s: package directory %q does not exist", target, spec.Package))
		}
		if spec.Maturity != "production" && spec.Maturity != "experimental" {
			errs = append(errs, fmt.Sprintf("targets.%s: maturity %q must be production or experimental", target, spec.Maturity))
		}
		if strings.TrimSpace(spec.Mechanism) == "" {
			errs = append(errs, fmt.Sprintf("targets.%s: mechanism must be non-empty", target))
		}
	}
	for target := range manifest.Targets {
		if !expectedTargetSet[target] {
			errs = append(errs, fmt.Sprintf("targets: unknown target %q", target))
		}
	}

	if len(manifest.Domains) == 0 {
		errs = append(errs, "domains: must declare at least one capability domain")
	}

	var domainNames []string
	for name := range manifest.Domains {
		domainNames = append(domainNames, name)
	}
	slices.Sort(domainNames)

	seenItems := map[string]string{}
	seenViews := map[string]string{}

	for _, domainName := range domainNames {
		domain := manifest.Domains[domainName]
		if strings.TrimSpace(domain.Summary) == "" {
			errs = append(errs, fmt.Sprintf("domains.%s: summary must be non-empty", domainName))
		}
		if strings.TrimSpace(domain.Contract) == "" {
			errs = append(errs, fmt.Sprintf("domains.%s: contract must be non-empty", domainName))
		}
		if len(domain.Items) == 0 {
			errs = append(errs, fmt.Sprintf("domains.%s: must own at least one driver.ItemKind", domainName))
		}

		for _, vk := range domain.ViewKinds {
			if !driverViewKinds[vk] {
				errs = append(errs, fmt.Sprintf("domains.%s: unknown ViewKind %q", domainName, vk))
				continue
			}
			if prev, dup := seenViews[vk]; dup {
				errs = append(errs, fmt.Sprintf("domains.%s: duplicate ViewKind %q (already in %q)", domainName, vk, prev))
				continue
			}
			seenViews[vk] = domainName
		}

		for _, ik := range domain.Items {
			if !driverItemKinds[ik] {
				errs = append(errs, fmt.Sprintf("domains.%s: unknown ItemKind %q", domainName, ik))
				continue
			}
			if prev, dup := seenItems[ik]; dup {
				errs = append(errs, fmt.Sprintf("domains.%s: duplicate ItemKind %q (already in %q)", domainName, ik, prev))
				continue
			}
			seenItems[ik] = domainName
		}

		for _, target := range expectedTargets {
			entry, ok := domain.Targets[target]
			if !ok {
				errs = append(errs, fmt.Sprintf("domains.%s: missing target %q", domainName, target))
				continue
			}
			switch entry.Status {
			case "supported":
			case "partial":
				if strings.TrimSpace(entry.Notes) == "" {
					errs = append(errs, fmt.Sprintf("domains.%s.targets.%s: partial entry must declare non-empty notes", domainName, target))
				}
			case "fallback", "unsupported":
				if strings.TrimSpace(entry.Notes) == "" {
					errs = append(errs, fmt.Sprintf("domains.%s.targets.%s: %s entry must declare non-empty notes", domainName, target, entry.Status))
				}
				if strings.TrimSpace(entry.Fallback) == "" {
					errs = append(errs, fmt.Sprintf("domains.%s.targets.%s: %s entry must declare non-empty fallback", domainName, target, entry.Status))
				}
			default:
				errs = append(errs, fmt.Sprintf("domains.%s.targets.%s: unknown status %q (want supported, partial, fallback, or unsupported)", domainName, target, entry.Status))
			}
		}
		for target := range domain.Targets {
			if !expectedTargetSet[target] {
				errs = append(errs, fmt.Sprintf("domains.%s: unknown target %q", domainName, target))
			}
		}
	}

	var missingViews []string
	for vk := range driverViewKinds {
		if _, ok := seenViews[vk]; !ok {
			missingViews = append(missingViews, vk)
		}
	}
	slices.Sort(missingViews)
	for _, vk := range missingViews {
		errs = append(errs, fmt.Sprintf("driver.ViewKind %q is missing from platform-capabilities.yaml", vk))
	}

	var missingItems []string
	for ik := range driverItemKinds {
		if _, ok := seenItems[ik]; !ok {
			missingItems = append(missingItems, ik)
		}
	}
	slices.Sort(missingItems)
	for _, ik := range missingItems {
		errs = append(errs, fmt.Sprintf("driver.ItemKind %q is missing from platform-capabilities.yaml", ik))
	}

	if len(manifest.Symbols) == 0 {
		errs = append(errs, "symbols: must declare at least one public symbol mapping")
	}
	seenSymbols := map[string]bool{}
	for i, sym := range manifest.Symbols {
		label := formatCapabilitySymbol(sym)
		if strings.TrimSpace(sym.Package) == "" || strings.TrimSpace(sym.Symbol) == "" {
			errs = append(errs, fmt.Sprintf("symbols[%d]: package and symbol must be non-empty", i))
			continue
		}
		switch sym.Kind {
		case "type", "func":
			if sym.Member != "" {
				errs = append(errs, fmt.Sprintf("symbols.%s: kind %q must not declare member %q", label, sym.Kind, sym.Member))
			}
		case "method", "field":
			if strings.TrimSpace(sym.Member) == "" {
				errs = append(errs, fmt.Sprintf("symbols.%s: kind %q must declare member", label, sym.Kind))
			}
		default:
			errs = append(errs, fmt.Sprintf("symbols.%s: unknown kind %q (want type, func, method, or field)", label, sym.Kind))
		}
		if seenSymbols[label] {
			errs = append(errs, fmt.Sprintf("symbols.%s: duplicate symbol mapping", label))
		}
		seenSymbols[label] = true

		domain, ok := manifest.Domains[sym.Domain]
		if !ok {
			errs = append(errs, fmt.Sprintf("symbols.%s: unknown domain %q", label, sym.Domain))
			continue
		}
		if sym.Item != "" && !slices.Contains(domain.Items, sym.Item) {
			errs = append(errs, fmt.Sprintf("symbols.%s: item %q is not in domain %q", label, sym.Item, sym.Domain))
		}
		if sym.ViewKind != "" && !slices.Contains(domain.ViewKinds, sym.ViewKind) {
			errs = append(errs, fmt.Sprintf("symbols.%s: view_kind %q is not in domain %q", label, sym.ViewKind, sym.Domain))
		}
		for target, status := range sym.Targets {
			if !expectedTargetSet[target] {
				errs = append(errs, fmt.Sprintf("symbols.%s: unknown target %q", label, target))
				continue
			}
			switch status {
			case "supported", "partial", "fallback", "unsupported":
			default:
				errs = append(errs, fmt.Sprintf("symbols.%s.targets.%s: unknown status %q", label, target, status))
				continue
			}
			if status == "supported" && domain.Targets[target].Status == "unsupported" {
				errs = append(errs, fmt.Sprintf("symbols.%s.targets.%s: cannot override unsupported domain %q to supported", label, target, sym.Domain))
			}
		}
		hasGap := false
		for _, target := range expectedTargets {
			status := domain.Targets[target].Status
			if override, ok := sym.Targets[target]; ok {
				status = override
			}
			if status != "" && status != "supported" {
				hasGap = true
				break
			}
		}
		if !hasGap {
			errs = append(errs, fmt.Sprintf("symbols.%s: effective status is supported on every target", label))
		}
	}

	return errs
}
