package i18n

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/cldr"
	"github.com/nsgo-dev/nsgo/internal/icumsg"
)

// ParamKind is the Go type of a catalog message parameter.
type ParamKind uint8

const (
	// ParamString is a string parameter.
	ParamString ParamKind = iota
	// ParamInt is an int parameter.
	ParamInt
	// ParamFloat is a float64 parameter.
	ParamFloat
	// ParamTime is a time.Time (DateTime) parameter.
	ParamTime
	// ParamAny is an any (Object) parameter.
	ParamAny
)

func (k ParamKind) goType() string {
	switch k {
	case ParamString:
		return "string"
	case ParamInt:
		return "int"
	case ParamFloat:
		return "float64"
	case ParamTime:
		return "time.Time"
	case ParamAny:
		return "any"
	default:
		return "string"
	}
}

// Param describes one parameter of a catalog message: its placeholder name
// and Go type, by which Catalog.Merge validates runtime translations.
type Param struct {
	Name string
	Kind ParamKind
}

// MessageSpec describes a parameterized catalog message key and its
// declared parameters in positional order.
type MessageSpec struct {
	Key    string
	Params []Param
}

// Define registers c's message schema: zero-argument keys in texts and
// parameterized keys in formatted. The code nsgo writes calls it on Catalog
// so Merge validates runtime translations against existing keys and
// placeholder types. Define returns c for chaining.
func (c *Catalog) Define(texts []string, formatted ...MessageSpec) *Catalog {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.textKeys = texts
	c.formatted = formatted
	c.schema = nil
	return c
}

// ensureSchema lazily indexes c's message schema on first Merge.
func (c *Catalog) ensureSchema() map[string][]Param {
	c.mu.RLock()
	s := c.schema
	c.mu.RUnlock()
	if s != nil {
		return s
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.schema != nil {
		return c.schema
	}
	s = make(map[string][]Param, len(c.textKeys)+len(c.formatted))
	for _, k := range c.textKeys {
		s[k] = nil
	}
	for _, spec := range c.formatted {
		s[spec.Key] = spec.Params
	}
	c.schema = s
	return s
}

// Overlay holds the runtime translations merged into one surface for a
// catalog. It is immutable once published. The code nsgo writes reads it
// through Catalog.Overlay.
type Overlay struct {
	extraLangs []string
	entries    map[string]map[string]compiledMessage // lang -> key -> compiled
	matchMu    sync.Mutex
	matchSnap  atomic.Pointer[overlayMatchSnap]
}

type overlayMatchSnap struct {
	cat     *Catalog
	gen     uint64
	matched map[string]string
}

type compiledMessage struct {
	raw    string
	text   string
	nodes  []rtNode
	estLen int
	// eval is evalNodes, set only where Merge compiles a message: a call of it from Format would link the date formats and their tables of every locale into apps that merge no translations.
	eval func(b *strings.Builder, nodes []rtNode, lang, hc string, args []any, pound float64, hasPound bool)
}

// Text returns the runtime override for zero-argument key in lang, if one
// was merged into the overlay. The code nsgo writes calls it.
func (o *Overlay) Text(lang, key string) (string, bool) {
	if o == nil {
		return "", false
	}
	m, ok := o.entries[lang][key]
	if !ok {
		return "", false
	}
	return m.text, true
}

// Format evaluates the runtime override for key in lang with hour cycle hc
// and positional arguments args, if one was merged into the overlay. The
// code nsgo writes calls it.
func (o *Overlay) Format(lang, hc, key string, args ...any) (string, bool) {
	if o == nil {
		return "", false
	}
	m, ok := o.entries[lang][key]
	if !ok {
		return "", false
	}
	if m.eval != nil {
		var b strings.Builder
		if m.estLen > 0 {
			b.Grow(m.estLen)
		}
		m.eval(&b, m.nodes, lang, hc, args, 0, false)
		return b.String(), true
	}
	return m.text, true
}

type surfaceStore struct {
	owner    *core.Scope
	catalogs map[*Catalog]*surfaceCatalog
}

type surfaceCatalog struct {
	overlay       *core.Signal[*Overlay]
	langsVersion  *core.Signal[uint64]
	matchGen      uint64
	matchLangsVer uint64
	matchCache    map[string]string
}

func (c *Catalog) surface(cx *core.Scope) *surfaceCatalog {
	if c == nil || cx == nil {
		return nil
	}
	env := cx.Env()
	if env == nil {
		return nil
	}
	raw := env.I18nState(func(owner *core.Scope) any {
		return &surfaceStore{
			owner:    owner,
			catalogs: map[*Catalog]*surfaceCatalog{},
		}
	})
	if raw == nil {
		return nil
	}
	store := raw.(*surfaceStore)
	sc := store.catalogs[c]
	if sc == nil {
		sc = &surfaceCatalog{
			overlay:      core.NewSignalFunc[*Overlay](store.owner, nil, func(a, b *Overlay) bool { return a == b }),
			langsVersion: core.NewSignal(store.owner, uint64(0)),
		}
		store.catalogs[c] = sc
	}
	return sc
}

func (c *Catalog) languagesWith(o *Overlay) []string {
	c.mu.RLock()
	langs := slices.Clone(c.langs)
	c.mu.RUnlock()
	if o == nil || len(o.extraLangs) == 0 {
		return langs
	}
	for _, lang := range o.extraLangs {
		if !slices.Contains(langs, lang) {
			langs = append(langs, lang)
		}
	}
	return langs
}

// Overlay returns the runtime translation overlay for c on cx's surface,
// subscribing the running computation to runtime merges on that surface.
// It returns nil when no runtime translations have been merged into cx's
// surface (or when cx is nil). The code nsgo writes calls it.
func (c *Catalog) Overlay(cx *core.Scope) *Overlay {
	if c == nil {
		return nil
	}
	sc := c.surface(cx)
	if sc == nil {
		return nil
	}
	return sc.overlay.Get()
}

// LanguagesFor returns the catalog's available languages on cx's surface,
// the source language first: its own and supplied languages followed by
// any languages merged into cx's surface. Read in a binding, it updates
// reactively when Merge adds a language to that surface. When cx is nil it
// returns c.Languages().
func (c *Catalog) LanguagesFor(cx *core.Scope) []string {
	if c == nil {
		return nil
	}
	sc := c.surface(cx)
	if sc == nil {
		return c.Languages()
	}
	sc.langsVersion.Get()
	return c.languagesWith(sc.overlay.GetUntracked())
}

// MatchFor returns the catalog's language on cx's surface that suits locale
// best, including any languages merged into that surface, or the source
// language when none does. Read in a binding, it updates reactively when
// Merge adds a language to that surface. When cx is nil it returns c.Match.
func (c *Catalog) MatchFor(cx *core.Scope, locale string) string {
	if c == nil {
		return ""
	}
	if IsPseudo(locale) {
		return locale
	}
	sc := c.surface(cx)
	if sc == nil {
		return c.Match(locale)
	}
	lv := sc.langsVersion.Get()
	ov := sc.overlay.GetUntracked()
	if ov == nil || len(ov.extraLangs) == 0 {
		return c.Match(locale)
	}
	gen := c.langsGen.Load()
	if sc.matchGen != gen || sc.matchLangsVer != lv {
		sc.matchGen = gen
		sc.matchLangsVer = lv
		sc.matchCache = map[string]string{}
	}
	if lang, ok := sc.matchCache[locale]; ok {
		return lang
	}
	lang := cldr.MatchCatalog(c.languagesWith(ov), locale)
	sc.matchCache[locale] = lang
	return lang
}

// MatchOverlay returns the catalog's language that suits locale best,
// including any extra languages present in o. The code nsgo writes calls
// it from Messages.In.
func (c *Catalog) MatchOverlay(o *Overlay, locale string) string {
	if c == nil {
		return ""
	}
	if IsPseudo(locale) {
		return locale
	}
	if o == nil || len(o.extraLangs) == 0 {
		return c.Match(locale)
	}
	gen := c.langsGen.Load()
	if snap := o.matchSnap.Load(); snap != nil && snap.cat == c && snap.gen == gen {
		if lang, ok := snap.matched[locale]; ok {
			return lang
		}
	}
	lang := cldr.MatchCatalog(c.languagesWith(o), locale)
	o.matchMu.Lock()
	snap := o.matchSnap.Load()
	var next map[string]string
	if snap != nil && snap.cat == c && snap.gen == gen {
		if existing, ok := snap.matched[locale]; ok {
			o.matchMu.Unlock()
			return existing
		}
		if len(snap.matched) < 64 {
			next = make(map[string]string, len(snap.matched)+1)
			maps.Copy(next, snap.matched)
		}
	} else {
		next = make(map[string]string, 4)
	}
	if next != nil {
		next[locale] = lang
		o.matchSnap.Store(&overlayMatchSnap{cat: c, gen: gen, matched: next})
	}
	o.matchMu.Unlock()
	return lang
}

// Merge merges partial ICU MessageFormat translations for lang into c on
// cx's surface, without affecting other surfaces or windows.
//
// lang must be a valid BCP 47 tag (canonicalized before storing; pseudo
// locales and Unicode extensions are rejected). Every key in messages must
// exist in c's schema, parse as valid ICU MessageFormat, and use only
// placeholders compatible with that key's declared parameter names and
// types. Validation runs on the entire map before any state changes, so an
// error leaves the surface's translations and available languages untouched.
//
// Updating an active language refreshes only the affected text in place
// without remounting views or losing state. Merging a new language adds it
// to the surface's available languages immediately (LanguagesFor) and
// re-evaluates the surface's matched language (Env.Language). Merging
// identical translations again is idempotent.
func (c *Catalog) Merge(cx *core.Scope, lang string, messages map[string]string) error {
	if c == nil {
		return errors.New("i18n: nil catalog")
	}
	if cx == nil {
		return errors.New("i18n: nil scope")
	}
	if cx.Disposed() {
		return errors.New("i18n: disposed scope")
	}
	env := cx.Env()
	if env == nil {
		return errors.New("i18n: scope has no surface environment")
	}
	canon, err := canonicalCatalogLang(lang)
	if err != nil {
		return err
	}
	schema := c.ensureSchema()

	// Validate and compile every entry atomically before mutating any state.
	keys := make([]string, 0, len(messages))
	for k := range messages {
		keys = append(keys, k)
	}
	slices.Sort(keys)

	compiled := make(map[string]compiledMessage, len(keys))
	for _, key := range keys {
		params, ok := schema[key]
		if !ok {
			return fmt.Errorf("i18n: unknown message key %q", key)
		}
		cm, err := compileRuntimeMessage(key, messages[key], params)
		if err != nil {
			return err
		}
		compiled[key] = cm
	}

	sc := c.surface(cx)
	prev := sc.overlay.GetUntracked()

	c.mu.RLock()
	inStatic := slices.Contains(c.langs, canon)
	c.mu.RUnlock()

	addedLang := !inStatic && (prev == nil || !slices.Contains(prev.extraLangs, canon))

	changedMsg := false
	var prevLang map[string]compiledMessage
	if prev != nil {
		prevLang = prev.entries[canon]
	}
	for _, key := range keys {
		if existing, ok := prevLang[key]; !ok || existing.raw != compiled[key].raw {
			changedMsg = true
			break
		}
	}

	if !addedLang && !changedMsg {
		return nil
	}

	next := &Overlay{}
	if prev != nil {
		next.extraLangs = slices.Clone(prev.extraLangs)
		next.entries = make(map[string]map[string]compiledMessage, len(prev.entries)+1)
		maps.Copy(next.entries, prev.entries)
	} else {
		next.entries = make(map[string]map[string]compiledMessage, 1)
	}
	if addedLang {
		next.extraLangs = append(next.extraLangs, canon)
	}
	if len(compiled) > 0 {
		langMap := make(map[string]compiledMessage, len(prevLang)+len(compiled))
		maps.Copy(langMap, prevLang)
		maps.Copy(langMap, compiled)
		next.entries[canon] = langMap
	}

	cx.Batch(func() {
		sc.overlay.Set(next)
		if addedLang {
			sc.langsVersion.Set(sc.langsVersion.GetUntracked() + 1)
			env.NotifyLanguageChanged()
		}
	})
	return nil
}

func canonicalCatalogLang(lang string) (string, error) {
	t, ok := cldr.ParseTag(lang)
	if !ok || t.Lang == "und" || len(t.Ext) > 0 {
		return "", fmt.Errorf("i18n: invalid language tag %q", lang)
	}
	canon := t.String()
	if !strings.EqualFold(strings.ReplaceAll(lang, "_", "-"), canon) {
		return "", fmt.Errorf("i18n: invalid language tag %q", lang)
	}
	if IsPseudo(canon) {
		return "", fmt.Errorf("i18n: cannot merge translations for pseudo locale %q", canon)
	}
	return canon, nil
}

func compileRuntimeMessage(key, raw string, params []Param) (compiledMessage, error) {
	parts, err := icumsg.Parse(raw)
	if err != nil {
		return compiledMessage{}, fmt.Errorf("i18n: %s: %w", key, err)
	}
	order, uses := icumsg.Args(parts)
	paramIndex := make(map[string]int, len(params))
	for i, p := range params {
		paramIndex[p.Name] = i
	}
	for _, argName := range order {
		idx, ok := paramIndex[argName]
		if !ok {
			return compiledMessage{}, fmt.Errorf("i18n: %s: {%s} is not a parameter of this message", key, argName)
		}
		p := params[idx]
		if err := icumsg.CheckUse(p.Name, p.Kind.goType(), uses[argName]); err != nil {
			return compiledMessage{}, fmt.Errorf("i18n: %s: %w", key, err)
		}
	}
	if text, ok := icumsg.ConstantText(parts); ok {
		return compiledMessage{raw: raw, text: text}, nil
	}
	nodes := compileNodes(parts, paramIndex, params)
	return compiledMessage{
		raw:    raw,
		nodes:  nodes,
		estLen: estimateNodesLen(nodes),
		eval:   evalNodes,
	}, nil
}

type rtNode any

type rtText string

type rtPound struct{}

type rtArgMode uint8

const (
	rtArgString rtArgMode = iota
	rtArgAny
	rtArgNumber
	rtArgInteger
	rtArgPercent
	rtArgNumberSkeleton
	rtArgTime
)

type rtArg struct {
	index    int
	mode     rtArgMode
	numOpts  NumberOptions
	dateOpts DateOptions
}

type rtChoice struct {
	index       int
	kind        string
	offset      float64
	exact       []rtExactCase
	cases       []rtNamedCase
	pluralCases [6][]rtNode
	hasPlural   [6]bool
	other       []rtNode
}

type rtExactCase struct {
	val   float64
	nodes []rtNode
}

type rtNamedCase struct {
	key   string
	nodes []rtNode
}

func parsePluralCategory(key string) (Category, bool) {
	switch key {
	case "other":
		return Other, true
	case "zero":
		return Zero, true
	case "one":
		return One, true
	case "two":
		return Two, true
	case "few":
		return Few, true
	case "many":
		return Many, true
	default:
		return Other, false
	}
}

func estimateNodesLen(nodes []rtNode) int {
	total := 0
	for _, n := range nodes {
		switch n := n.(type) {
		case rtText:
			total += len(n)
		case rtPound:
			total += 4
		case rtArg:
			total += 8
		case rtChoice:
			best := estimateNodesLen(n.other)
			for _, c := range n.exact {
				best = max(best, estimateNodesLen(c.nodes))
			}
			for _, c := range n.cases {
				best = max(best, estimateNodesLen(c.nodes))
			}
			total += best
		}
	}
	return total
}

func compileNodes(parts []icumsg.Part, paramIndex map[string]int, params []Param) []rtNode {
	nodes := make([]rtNode, 0, len(parts))
	for _, part := range parts {
		switch part := part.(type) {
		case icumsg.Text:
			nodes = append(nodes, rtText(part))
		case icumsg.Pound:
			nodes = append(nodes, rtPound{})
		case icumsg.Arg:
			idx := paramIndex[part.Name]
			kind := params[idx].Kind
			n := rtArg{index: idx}
			switch {
			case kind == ParamTime:
				n.mode = rtArgTime
				n.dateOpts = runtimeDateOptions(part)
			case part.Style == "integer":
				n.mode = rtArgInteger
			case part.Style == "percent":
				n.mode = rtArgPercent
			case strings.HasPrefix(part.Style, "::"):
				n.mode = rtArgNumberSkeleton
				n.numOpts = parseNumberSkeleton(strings.TrimSpace(part.Style[2:]))
			case kind == ParamInt || kind == ParamFloat:
				n.mode = rtArgNumber
			case kind == ParamAny:
				n.mode = rtArgAny
			default:
				n.mode = rtArgString
			}
			nodes = append(nodes, n)
		case icumsg.Choice:
			idx := paramIndex[part.Name]
			ch := rtChoice{index: idx, kind: part.Kind, offset: part.Offset}
			for _, c := range part.Cases {
				cn := compileNodes(c.Parts, paramIndex, params)
				if c.Key == "other" {
					ch.other = cn
				} else if part.Kind != "select" && strings.HasPrefix(c.Key, "=") {
					val, _ := strconv.ParseFloat(c.Key[1:], 64)
					ch.exact = append(ch.exact, rtExactCase{val: val, nodes: cn})
				} else if part.Kind != "select" {
					if cat, ok := parsePluralCategory(c.Key); ok {
						ch.pluralCases[cat] = cn
						ch.hasPlural[cat] = true
					}
					ch.cases = append(ch.cases, rtNamedCase{key: c.Key, nodes: cn})
				} else {
					ch.cases = append(ch.cases, rtNamedCase{key: c.Key, nodes: cn})
				}
			}
			nodes = append(nodes, ch)
		}
	}
	return nodes
}

func runtimeDateOptions(a icumsg.Arg) DateOptions {
	if skel, ok := strings.CutPrefix(a.Style, "::"); ok {
		return DateOptions{Skeleton: strings.TrimSpace(skel)}
	}
	style := MediumStyle
	switch a.Style {
	case "short":
		style = ShortStyle
	case "medium", "":
		style = MediumStyle
	case "long":
		style = LongStyle
	case "full":
		style = FullStyle
	}
	switch a.Kind {
	case "date":
		return DateOptions{Date: style}
	case "time":
		return DateOptions{Time: style}
	default:
		return DateOptions{Date: ShortStyle, Time: ShortStyle}
	}
}

func evalNodes(b *strings.Builder, nodes []rtNode, lang, hc string, args []any, pound float64, hasPound bool) {
	for _, n := range nodes {
		switch n := n.(type) {
		case rtText:
			b.WriteString(string(n))
		case rtPound:
			if hasPound {
				b.WriteString(FormatNumber(lang, pound))
			}
		case rtArg:
			var v any
			if n.index < len(args) {
				v = args[n.index]
			}
			switch n.mode {
			case rtArgTime:
				dl := lang
				if hc != "" && !strings.Contains(lang, "-u-") {
					dl = lang + "-u-hc-" + hc
				}
				b.WriteString(FormatDate(dl, asTime(v), n.dateOpts))
			case rtArgInteger:
				b.WriteString(FormatInteger(lang, asFloat(v)))
			case rtArgPercent:
				b.WriteString(FormatPercent(lang, asFloat(v)))
			case rtArgNumberSkeleton:
				b.WriteString(FormatNumberWith(lang, asFloat(v), n.numOpts))
			case rtArgNumber:
				b.WriteString(FormatNumber(lang, asFloat(v)))
			case rtArgAny:
				b.WriteString(fmt.Sprint(v))
			default:
				b.WriteString(asString(v))
			}
		case rtChoice:
			var v any
			if n.index < len(args) {
				v = args[n.index]
			}
			if n.kind == "select" {
				sv := asString(v)
				chosen := n.other
				for _, c := range n.cases {
					if c.key == sv {
						chosen = c.nodes
						break
					}
				}
				evalNodes(b, chosen, lang, hc, args, pound, hasPound)
				continue
			}
			raw := asFloat(v)
			adj := raw - n.offset
			matched := false
			for _, c := range n.exact {
				if raw == c.val {
					evalNodes(b, c.nodes, lang, hc, args, adj, true)
					matched = true
					break
				}
			}
			if matched {
				continue
			}
			var cat Category
			if n.kind == "selectordinal" {
				cat = Ordinal(lang, adj)
			} else {
				cat = Cardinal(lang, adj)
			}
			chosen := n.other
			if n.hasPlural[cat] {
				chosen = n.pluralCases[cat]
			}
			evalNodes(b, chosen, lang, hc, args, adj, true)
		}
	}
}

func asString(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	if v == nil {
		return ""
	}
	return fmt.Sprint(v)
}

func asFloat(v any) float64 {
	switch x := v.(type) {
	case int:
		return float64(x)
	case float64:
		return x
	case int64:
		return float64(x)
	case int32:
		return float64(x)
	case float32:
		return float64(x)
	case uint:
		return float64(x)
	case uint64:
		return float64(x)
	case uint32:
		return float64(x)
	default:
		return 0
	}
}

func asTime(v any) time.Time {
	if t, ok := v.(time.Time); ok {
		return t
	}
	return time.Time{}
}
