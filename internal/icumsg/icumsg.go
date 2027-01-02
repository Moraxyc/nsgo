// Package icumsg parses ICU MessageFormat messages and inspects their
// placeholder uses. It imports only the standard library so the nsgo tool
// and package i18n share one grammar and validation contract without
// linking core or CLDR data.
package icumsg

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Part is one part of a parsed ICU message: Text, Arg, Pound or Choice.
type Part any

// Text is a literal text run in a message.
type Text string

// Arg is {name}, {name, number[, style]}, {name, date[, style]} or {name, time[, style]}.
type Arg struct {
	Name, Kind, Style string
}

// Pound is # in a plural or selectordinal case: the number counted.
type Pound struct{}

// Choice is {name, plural|selectordinal|select, ...}.
type Choice struct {
	Name, Kind string
	Offset     float64
	Cases      []Case
}

// Case is a choice's case: "=0", "one", "female" or "other".
type Case struct {
	Key   string
	Parts []Part
}

type parser struct {
	src       string
	pos       int
	partArena []Part
	caseArena []Case
}

func (p *parser) commitParts(local []Part) []Part {
	if len(local) == 0 {
		return nil
	}
	if p.partArena == nil {
		if p.pos >= len(p.src) {
			out := make([]Part, len(local))
			copy(out, local)
			return out
		}
		p.partArena = make([]Part, 0, max(len(local), 24))
	}
	start := len(p.partArena)
	p.partArena = append(p.partArena, local...)
	end := len(p.partArena)
	return p.partArena[start:end:end]
}

func (p *parser) commitCases(local []Case) []Case {
	if len(local) == 0 {
		return nil
	}
	if p.caseArena == nil {
		p.caseArena = make([]Case, 0, max(len(local), 12))
	}
	start := len(p.caseArena)
	p.caseArena = append(p.caseArena, local...)
	end := len(p.caseArena)
	return p.caseArena[start:end:end]
}

var wordStop = [256]bool{
	'{':  true,
	'}':  true,
	',':  true,
	' ':  true,
	'\t': true,
	'\n': true,
	'\r': true,
	'\'': true,
	'#':  true,
}

var dateSkelByte = [256]bool{
	'y': true, 'M': true, 'L': true, 'd': true, 'E': true,
	'j': true, 'h': true, 'H': true, 'K': true, 'k': true,
	'a': true, 'm': true, 's': true, 'z': true,
}

// Parse parses an ICU MessageFormat string.
func Parse(src string) ([]Part, error) {
	if src == "" {
		return nil, nil
	}
	// Fast path for plain literal messages with no braces or apostrophes.
	plain := true
	for i := range len(src) {
		c := src[i]
		if c == '{' || c == '}' || c == '\'' {
			plain = false
			break
		}
	}
	if plain {
		return []Part{Text(src)}, nil
	}
	p := parser{src: src}
	parts, err := p.parts(false)
	if err != nil {
		return nil, err
	}
	if p.pos < len(src) {
		return nil, p.errorf("unexpected }")
	}
	return parts, nil
}

func (p *parser) errorf(format string, args ...any) error {
	return fmt.Errorf("at %d: %s", p.pos+1, fmt.Sprintf(format, args...))
}

// parts reads text and arguments up to an unmatched } or the end; in a
// plural case # is the number.
func (p *parser) parts(inPlural bool) ([]Part, error) {
	var localBuf [4]Part
	parts := localBuf[:0]
	var text strings.Builder
	usingBuilder := false
	runStart := p.pos

	flush := func() {
		if usingBuilder {
			if text.Len() > 0 {
				parts = append(parts, Text(text.String()))
				text.Reset()
			}
			usingBuilder = false
		} else if p.pos > runStart {
			parts = append(parts, Text(p.src[runStart:p.pos]))
		}
		runStart = p.pos
	}

	src := p.src
	for p.pos < len(src) {
		c := src[p.pos]
		switch {
		case c == '\'':
			// An apostrophe only starts quoting or escapes itself before ', {, }
			// or a plural's #; otherwise it is a literal apostrophe that needs no
			// copy when not already building.
			if next := p.pos + 1; next >= len(src) ||
				!(src[next] == '\'' || src[next] == '{' || src[next] == '}' || (src[next] == '#' && inPlural)) {
				if usingBuilder {
					text.WriteByte('\'')
				}
				p.pos++
				continue
			}
			if !usingBuilder {
				text.Grow(len(src) - runStart)
				if p.pos > runStart {
					text.WriteString(src[runStart:p.pos])
				}
				usingBuilder = true
			}
			p.quoted(&text, inPlural)
			runStart = p.pos
		case c == '{':
			flush()
			part, err := p.argument(inPlural)
			if err != nil {
				return nil, err
			}
			parts = append(parts, part)
			runStart = p.pos
		case c == '}':
			flush()
			return p.commitParts(parts), nil
		case c == '#' && inPlural:
			flush()
			parts = append(parts, Pound{})
			p.pos++
			runStart = p.pos
		default:
			start := p.pos
			p.pos++
			for p.pos < len(src) {
				b := src[p.pos]
				if b == '\'' || b == '{' || b == '}' || (b == '#' && inPlural) {
					break
				}
				p.pos++
			}
			if usingBuilder {
				text.WriteString(src[start:p.pos])
			}
		}
	}
	flush()
	return p.commitParts(parts), nil
}

// quoted reads an apostrophe: two say one, and one before {, } or a
// plural's # quotes up to the next apostrophe; any other is itself.
func (p *parser) quoted(text *strings.Builder, inPlural bool) {
	src := p.src
	p.pos++
	if p.pos < len(src) && src[p.pos] == '\'' {
		text.WriteByte('\'')
		p.pos++
		return
	}
	if p.pos >= len(src) || !(src[p.pos] == '{' || src[p.pos] == '}' || src[p.pos] == '#' && inPlural) {
		text.WriteByte('\'')
		return
	}
	for p.pos < len(src) {
		if src[p.pos] == '\'' {
			if p.pos+1 < len(src) && src[p.pos+1] == '\'' {
				text.WriteByte('\'')
				p.pos += 2
				continue
			}
			p.pos++
			return
		}
		start := p.pos
		p.pos++
		for p.pos < len(src) && src[p.pos] != '\'' {
			p.pos++
		}
		text.WriteString(src[start:p.pos])
	}
}

func (p *parser) space() {
	src := p.src
	for p.pos < len(src) {
		c := src[p.pos]
		if c != ' ' && c != '\t' && c != '\n' && c != '\r' {
			break
		}
		p.pos++
	}
}

// word reads a name, a keyword or a case's selector.
func (p *parser) word() string {
	p.space()
	start := p.pos
	src := p.src
	for p.pos < len(src) && !wordStop[src[p.pos]] {
		p.pos++
	}
	return src[start:p.pos]
}

func (p *parser) expect(c byte) error {
	p.space()
	if p.pos >= len(p.src) || p.src[p.pos] != c {
		return p.errorf("want %q", c)
	}
	p.pos++
	return nil
}

func (p *parser) argument(inPlural bool) (Part, error) {
	p.pos++ // {
	name := p.word()
	if !ValidArgName(name) {
		return nil, p.errorf("bad argument name %q", name)
	}
	p.space()
	if p.pos < len(p.src) && p.src[p.pos] == '}' {
		p.pos++
		return Arg{Name: name}, nil
	}
	if err := p.expect(','); err != nil {
		return nil, err
	}
	kind := p.word()
	switch kind {
	case "number":
		style := ""
		p.space()
		if p.pos < len(p.src) && p.src[p.pos] == ',' {
			p.pos++
			p.space()
			start := p.pos
			for p.pos < len(p.src) && p.src[p.pos] != '}' {
				p.pos++
			}
			style = strings.TrimSpace(p.src[start:p.pos])
			if err := checkNumberStyle(style); err != nil {
				return nil, p.errorf("%v", err)
			}
		}
		return Arg{Name: name, Kind: kind, Style: style}, p.expect('}')
	case "date", "time":
		style := ""
		p.space()
		if p.pos < len(p.src) && p.src[p.pos] == ',' {
			p.pos++
			p.space()
			start := p.pos
			for p.pos < len(p.src) && p.src[p.pos] != '}' {
				p.pos++
			}
			style = strings.TrimSpace(p.src[start:p.pos])
			if err := checkDateStyle(style); err != nil {
				return nil, p.errorf("%v", err)
			}
		}
		return Arg{Name: name, Kind: kind, Style: style}, p.expect('}')
	case "plural", "selectordinal", "select":
		return p.choice(name, kind, inPlural)
	}
	return nil, p.errorf("unknown argument type %q", kind)
}

// checkNumberStyle checks a number argument's style: integer, percent,
// or an ICU skeleton of the stems i18n writes.
func checkNumberStyle(style string) error {
	skel, ok := strings.CutPrefix(style, "::")
	if !ok {
		if style != "integer" && style != "percent" {
			return fmt.Errorf("number style %q is not supported: use integer, percent or a skeleton (::.00)", style)
		}
		return nil
	}
	checkStem := func(stem string) error {
		switch {
		case stem == "integer", stem == "precision-integer", stem == "percent", stem == "group-off",
			stem == "sign-auto", stem == "sign-always", stem == "sign-except-zero", stem == "sign-never":
			return nil
		case isFractionStem(stem):
			return nil
		case isSignificantStem(stem):
			return nil
		default:
			return fmt.Errorf("number skeleton stem %q is not supported: use percent, integer, .00, .0#, @@@, sign-always or group-off", stem)
		}
	}
	i, n := 0, len(skel)
	for i < n {
		c := skel[i]
		if c >= 0x80 {
			for stem := range strings.FieldsSeq(skel[i:]) {
				if err := checkStem(stem); err != nil {
					return err
				}
			}
			return nil
		}
		if c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' || c == '\v' {
			i++
			continue
		}
		start := i
		i++
		for i < n {
			b := skel[i]
			if b >= 0x80 {
				for stem := range strings.FieldsSeq(skel[start:]) {
					if err := checkStem(stem); err != nil {
						return err
					}
				}
				return nil
			}
			if b == ' ' || b == '\t' || b == '\n' || b == '\r' || b == '\f' || b == '\v' {
				break
			}
			i++
		}
		if err := checkStem(skel[start:i]); err != nil {
			return err
		}
	}
	return nil
}

func isFractionStem(stem string) bool {
	if len(stem) <= 1 || stem[0] != '.' {
		return false
	}
	for i := 1; i < len(stem); i++ {
		if stem[i] != '0' && stem[i] != '#' {
			return false
		}
	}
	return true
}

func isSignificantStem(stem string) bool {
	if len(stem) == 0 || stem[0] != '@' {
		return false
	}
	i := 0
	for i < len(stem) && stem[i] == '@' {
		i++
	}
	if i == len(stem)-1 && stem[i] == '+' {
		return i <= 21
	}
	if len(stem) > 21 {
		return false
	}
	for ; i < len(stem); i++ {
		if stem[i] != '#' {
			return false
		}
	}
	return true
}

// checkDateStyle checks a date or time argument's style: short, medium,
// long, full, or a skeleton of CLDR's date letters (::yMMMd).
func checkDateStyle(style string) error {
	skel, ok := strings.CutPrefix(style, "::")
	if !ok {
		switch style {
		case "short", "medium", "long", "full":
			return nil
		}
		return fmt.Errorf("date style %q is not supported: use short, medium, long, full or a skeleton (::yMMMd)", style)
	}
	skel = strings.TrimSpace(skel)
	if skel == "" {
		return fmt.Errorf("date skeleton %q: use the letters y, M, L, d, E, j, h, H, K, k, a, m, s and z", skel)
	}
	for i := range len(skel) {
		if !dateSkelByte[skel[i]] {
			return fmt.Errorf("date skeleton %q: use the letters y, M, L, d, E, j, h, H, K, k, a, m, s and z", skel)
		}
	}
	return nil
}

func (p *parser) choice(name, kind string, inPlural bool) (Part, error) {
	if err := p.expect(','); err != nil {
		return nil, err
	}
	var localBuf [4]Case
	cases := localBuf[:0]
	ch := Choice{Name: name, Kind: kind}
	var seen map[string]bool
	hasOther := false
	for {
		p.space()
		if p.pos < len(p.src) && p.src[p.pos] == '}' {
			p.pos++
			break
		}
		key := p.word()
		if key == "" {
			return nil, p.errorf("want a case")
		}
		if off, ok := strings.CutPrefix(key, "offset:"); ok && kind == "plural" && len(cases) == 0 {
			if off == "" {
				off = p.word()
			}
			n, err := strconv.ParseFloat(off, 64)
			if err != nil {
				return nil, p.errorf("bad offset %q", off)
			}
			ch.Offset = n
			continue
		}
		if err := checkCase(kind, key); err != nil {
			return nil, p.errorf("%v", err)
		}
		if seen != nil {
			if seen[key] {
				return nil, p.errorf("case %s twice", key)
			}
			seen[key] = true
		} else {
			for i := range cases {
				if cases[i].Key == key {
					return nil, p.errorf("case %s twice", key)
				}
			}
			if len(cases) >= 16 {
				seen = make(map[string]bool, len(cases)+2)
				for i := range cases {
					seen[cases[i].Key] = true
				}
				seen[key] = true
			}
		}
		if key == "other" {
			hasOther = true
		}
		if err := p.expect('{'); err != nil {
			return nil, err
		}
		// NSGo binds # to the nearest enclosing plural or selectordinal,
		// through any selects in between; only those cases (or an enclosing
		// one) make it the number.
		parts, err := p.parts(kind != "select" || inPlural)
		if err != nil {
			return nil, err
		}
		if err := p.expect('}'); err != nil {
			return nil, err
		}
		cases = append(cases, Case{Key: key, Parts: parts})
	}
	if !hasOther {
		return nil, p.errorf("{%s, %s} has no other case", name, kind)
	}
	ch.Cases = p.commitCases(cases)
	return ch, nil
}

// PluralKeys are CLDR's plural categories.
var PluralKeys = []string{"zero", "one", "two", "few", "many", "other"}

func checkCase(kind, key string) error {
	if kind == "select" {
		if !ValidArgName(key) {
			return fmt.Errorf("bad case %q", key)
		}
		return nil
	}
	if n, ok := strings.CutPrefix(key, "="); ok {
		if _, ok := parseFastUint(n); ok {
			return nil
		}
		if _, err := strconv.ParseFloat(n, 64); err != nil {
			return fmt.Errorf("bad case %q", key)
		}
		return nil
	}
	switch key {
	case "zero", "one", "two", "few", "many", "other":
		return nil
	}
	return fmt.Errorf("case %q is not a plural category (%s) or =N", key, strings.Join(PluralKeys, ", "))
}

// ValidArgName reports whether s names an argument: an identifier, or a
// position ("0").
func ValidArgName(s string) bool {
	if s == "" {
		return false
	}
	if c := s[0]; '0' <= c && c <= '9' {
		var v uint64
		for i := range len(s) {
			d := s[i]
			if d < '0' || d > '9' {
				return false
			}
			v = v*10 + uint64(d-'0')
			if v > math.MaxUint32 {
				return false
			}
		}
		return true
	}
	return ValidIdent(s)
}

// ValidIdent reports whether s is a letter or _, then letters, digits
// and _.
func ValidIdent(s string) bool {
	if s == "" {
		return false
	}
	c0 := s[0]
	if !(c0 == '_' || 'a' <= c0 && c0 <= 'z' || 'A' <= c0 && c0 <= 'Z') {
		return false
	}
	for i := 1; i < len(s); i++ {
		c := s[i]
		if !(c == '_' || 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || '0' <= c && c <= '9') {
			return false
		}
	}
	return true
}

// ArgUse is how a message uses an argument.
type ArgUse uint8

const (
	UseText    ArgUse = 1 << iota // {name}
	UseNumber                     // {name, number} or counted by plural or selectordinal
	UseSelect                     // {name, select}
	UsePercent                    // {name, number, percent}, a fraction
	UseDate                       // {name, date} or {name, time}
)

func parseFastUint(s string) (float64, bool) {
	if len(s) == 0 || len(s) > 9 {
		return 0, false
	}
	var v int
	for i := range len(s) {
		c := s[i]
		if c < '0' || c > '9' {
			return 0, false
		}
		v = v*10 + int(c-'0')
	}
	return float64(v), true
}

func isPercentStyle(style string) bool {
	if style == "percent" {
		return true
	}
	skel, ok := strings.CutPrefix(style, "::")
	if !ok {
		return false
	}
	i, n := 0, len(skel)
	for i < n {
		c := skel[i]
		if c >= 0x80 {
			for stem := range strings.FieldsSeq(skel[i:]) {
				if stem == "percent" {
					return true
				}
			}
			return false
		}
		if c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' || c == '\v' {
			i++
			continue
		}
		start := i
		i++
		for i < n {
			b := skel[i]
			if b >= 0x80 {
				for stem := range strings.FieldsSeq(skel[start:]) {
					if stem == "percent" {
						return true
					}
				}
				return false
			}
			if b == ' ' || b == '\t' || b == '\n' || b == '\r' || b == '\f' || b == '\v' {
				break
			}
			i++
		}
		if skel[start:i] == "percent" {
			return true
		}
	}
	return false
}

// Args returns the message's arguments in the order they first appear,
// with how it uses each.
func Args(parts []Part) ([]string, map[string]ArgUse) {
	var order []string
	var uses map[string]ArgUse
	walkArgs(parts, &order, &uses)
	return order, uses
}

func walkArgs(parts []Part, order *[]string, uses *map[string]ArgUse) {
	for _, part := range parts {
		switch part := part.(type) {
		case Arg:
			var u ArgUse
			if part.Kind == "date" || part.Kind == "time" {
				u = UseDate
			} else if part.Kind == "number" && isPercentStyle(part.Style) {
				u = UseNumber | UsePercent
			} else if part.Kind == "number" {
				u = UseNumber
			} else {
				u = UseText
			}
			if *uses == nil {
				*uses = make(map[string]ArgUse, 4)
				*order = make([]string, 0, 4)
			}
			if _, ok := (*uses)[part.Name]; !ok {
				*order = append(*order, part.Name)
			}
			(*uses)[part.Name] |= u
		case Choice:
			u := UseNumber
			if part.Kind == "select" {
				u = UseSelect
			}
			if *uses == nil {
				*uses = make(map[string]ArgUse, 4)
				*order = make([]string, 0, 4)
			}
			if _, ok := (*uses)[part.Name]; !ok {
				*order = append(*order, part.Name)
			}
			(*uses)[part.Name] |= u
			for i := range part.Cases {
				walkArgs(part.Cases[i].Parts, order, uses)
			}
		}
	}
}

// CheckUse reports an error if a message uses parameter name (of Go type
// typ: "string", "int", "float64", "time.Time", or "any") in a way typ
// does not support.
func CheckUse(name, typ string, use ArgUse) error {
	switch {
	case use&UseNumber != 0 && use&UseSelect != 0:
		return fmt.Errorf("%s is both counted and selected on", name)
	case use&UseDate != 0 && use&(UseNumber|UseSelect) != 0:
		return fmt.Errorf("%s is both a date and a number or a choice", name)
	case use&UseDate != 0 && typ != "time.Time":
		return fmt.Errorf("%s is a %s, which a date or time cannot write", name, typ)
	case use&(UseNumber|UseSelect) != 0 && typ == "time.Time":
		return fmt.Errorf("%s is a DateTime, which a number or a choice cannot use", name)
	case use&UseNumber != 0 && (typ == "string" || typ == "any"):
		return fmt.Errorf("%s is a %s, which a number or plural cannot count", name, typ)
	case use&UseSelect != 0 && typ != "string":
		return fmt.Errorf("%s is a %s, which select cannot choose by", name, typ)
	}
	return nil
}

// ConstantText returns the joined literal text of parts and reports
// whether every part is literal text (no arguments, choices or #).
func ConstantText(parts []Part) (string, bool) {
	switch len(parts) {
	case 0:
		return "", true
	case 1:
		t, ok := parts[0].(Text)
		return string(t), ok
	}
	total := 0
	for _, p := range parts {
		t, ok := p.(Text)
		if !ok {
			return "", false
		}
		total += len(t)
	}
	var b strings.Builder
	b.Grow(total)
	for _, p := range parts {
		b.WriteString(string(p.(Text)))
	}
	return b.String(), true
}

// PluralChoice holds the category keys, exact numeric selectors and offset
// of one plural or selectordinal choice in a message.
type PluralChoice struct {
	Categories []string
	Exact      []float64
	Offset     float64
}

// PluralCases returns the choices of kind (plural or selectordinal) in parts.
func PluralCases(parts []Part, kind string) []PluralChoice {
	nChoices, nCats, nExacts := countPluralCases(parts, kind)
	if nChoices == 0 {
		return nil
	}
	out := make([]PluralChoice, 0, nChoices)
	var catArena []string
	if nCats > 0 {
		catArena = make([]string, 0, nCats)
	}
	var exactArena []float64
	if nExacts > 0 {
		exactArena = make([]float64, 0, nExacts)
	}
	walkPluralCases(parts, kind, &out, &catArena, &exactArena)
	return out
}

func countPluralCases(parts []Part, kind string) (choices, cats, exacts int) {
	for _, part := range parts {
		if ch, ok := part.(Choice); ok {
			if ch.Kind == kind {
				choices++
				for i := range ch.Cases {
					if len(ch.Cases[i].Key) > 0 && ch.Cases[i].Key[0] == '=' {
						exacts++
					} else {
						cats++
					}
				}
			}
			for i := range ch.Cases {
				c, ct, ex := countPluralCases(ch.Cases[i].Parts, kind)
				choices += c
				cats += ct
				exacts += ex
			}
		}
	}
	return choices, cats, exacts
}

func walkPluralCases(parts []Part, kind string, out *[]PluralChoice, catArena *[]string, exactArena *[]float64) {
	for _, part := range parts {
		if ch, ok := part.(Choice); ok {
			if ch.Kind == kind {
				catStart := len(*catArena)
				exactStart := len(*exactArena)
				for i := range ch.Cases {
					key := ch.Cases[i].Key
					if raw, ok := strings.CutPrefix(key, "="); ok {
						if n, ok := parseFastUint(raw); ok {
							*exactArena = append(*exactArena, n)
						} else if n, err := strconv.ParseFloat(raw, 64); err == nil {
							*exactArena = append(*exactArena, n)
						}
					} else {
						*catArena = append(*catArena, key)
					}
				}
				choice := PluralChoice{Offset: ch.Offset}
				if catEnd := len(*catArena); catEnd > catStart {
					choice.Categories = (*catArena)[catStart:catEnd:catEnd]
				}
				if exactEnd := len(*exactArena); exactEnd > exactStart {
					choice.Exact = (*exactArena)[exactStart:exactEnd:exactEnd]
				}
				*out = append(*out, choice)
			}
			for i := range ch.Cases {
				walkPluralCases(ch.Cases[i].Parts, kind, out, catArena, exactArena)
			}
		}
	}
}
