package layout

import (
	"fmt"
	"math"
)

// This file parses CSS grid values (track lists and placements) the way
// Taffy's FromStr implementations do through cssparser, for callers that
// keep grid styles as strings and for the fixture tests.

type cssTokenKind uint8

const (
	cssIdent cssTokenKind = iota
	cssNumber
	cssPercentage
	cssDimension
	cssFunction
	cssSquareBlock
	cssComma
	cssDelim
)

// cssToken is a CSS token, as cssparser makes them.
type cssToken struct {
	kind cssTokenKind
	// ident is an ident's name, a dimension's unit or a function's name.
	ident string
	// value is a number's or dimension's value, or a percentage's unit
	// value (the percentage divided by 100).
	value float32
	// isInt says whether a numeric token was written as an integer, intValue
	// being its value saturated to int32.
	isInt    bool
	intValue int32
	// blockStart..blockEnd indexes the tokens inside a function or a [] block
	// within the flat token arena.
	blockStart int
	blockEnd   int
	delim      byte
}

// tokenizeCSS splits a value into tokens, dropping whitespace.
func tokenizeCSS(s string) ([]cssToken, error) {
	arena, start, end, err := tokenizeCSSInto(s, nil)
	if err != nil {
		return nil, err
	}
	return arena[start:end], nil
}

// tokenizeCSSInto splits a value into tokens using arena (which may be
// stack-backed) and returns the updated arena and top-level token range [start:end].
func tokenizeCSSInto(s string, arena []cssToken) ([]cssToken, int, int, error) {
	arena, start, end, rest, err := tokenizeRange(s, 0, arena)
	if err != nil {
		return nil, 0, 0, err
	}
	if rest != "" {
		return nil, 0, 0, fmt.Errorf("unbalanced %q", s)
	}
	return arena, start, end, nil
}

func isNameStart(c byte) bool {
	return c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c >= 0x80
}

func isNameChar(c byte) bool { return isNameStart(c) || c == '-' || (c >= '0' && c <= '9') }

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

func startsIdent(s string) bool {
	if s == "" {
		return false
	}
	if isNameStart(s[0]) {
		return true
	}
	return s[0] == '-' && len(s) > 1 && (isNameStart(s[1]) || s[1] == '-')
}

func startsNumber(s string) bool {
	if s == "" {
		return false
	}
	c := s[0]
	if c == '+' || c == '-' {
		s = s[1:]
		if s == "" {
			return false
		}
		c = s[0]
	}
	return isDigit(c) || (c == '.' && len(s) > 1 && isDigit(s[1]))
}

func trimCSSSpaceLeft(s string) string {
	i := 0
	for i < len(s) {
		switch s[i] {
		case ' ', '\t', '\n', '\r', '\f':
			i++
		default:
			return s[i:]
		}
	}
	return ""
}

func tokenizeRange(s string, closer byte, arena []cssToken) ([]cssToken, int, int, string, error) {
	var localBuf [8]cssToken
	local := localBuf[:0]
	for {
		s = trimCSSSpaceLeft(s)
		if s == "" {
			if closer != 0 {
				return nil, 0, 0, "", fmt.Errorf("missing %q", closer)
			}
			start := len(arena)
			arena = append(arena, local...)
			return arena, start, len(arena), "", nil
		}
		c := s[0]
		switch {
		case c == closer:
			start := len(arena)
			arena = append(arena, local...)
			return arena, start, len(arena), s[1:], nil
		case c == ',':
			local = append(local, cssToken{kind: cssComma})
			s = s[1:]
		case c == '[':
			var bs, be int
			var rest string
			var err error
			arena, bs, be, rest, err = tokenizeRange(s[1:], ']', arena)
			if err != nil {
				return nil, 0, 0, "", err
			}
			local = append(local, cssToken{kind: cssSquareBlock, blockStart: bs, blockEnd: be})
			s = rest
		case startsNumber(s):
			tok, rest := consumeNumeric(s)
			local = append(local, tok)
			s = rest
		case startsIdent(s):
			i := 1
			for i < len(s) && isNameChar(s[i]) {
				i++
			}
			name := s[:i]
			s = s[i:]
			if s != "" && s[0] == '(' {
				var bs, be int
				var rest string
				var err error
				arena, bs, be, rest, err = tokenizeRange(s[1:], ')', arena)
				if err != nil {
					return nil, 0, 0, "", err
				}
				local = append(local, cssToken{kind: cssFunction, ident: name, blockStart: bs, blockEnd: be})
				s = rest
			} else {
				local = append(local, cssToken{kind: cssIdent, ident: name})
			}
		default:
			local = append(local, cssToken{kind: cssDelim, delim: c})
			s = s[1:]
		}
	}
}

// consumeNumeric follows cssparser's consume_numeric, which accumulates the
// digits in float64.
func consumeNumeric(s string) (cssToken, string) {
	sign := 1.0
	if s[0] == '+' || s[0] == '-' {
		if s[0] == '-' {
			sign = -1
		}
		s = s[1:]
	}
	integral := 0.0
	for s != "" && isDigit(s[0]) {
		integral = integral*10 + float64(s[0]-'0')
		s = s[1:]
	}
	isInt := true
	fractional := 0.0
	if len(s) > 1 && s[0] == '.' && isDigit(s[1]) {
		isInt = false
		s = s[1:]
		factor := 0.1
		for s != "" && isDigit(s[0]) {
			fractional += float64(s[0]-'0') * factor
			factor *= 0.1
			s = s[1:]
		}
	}
	value := sign * (integral + fractional)
	if len(s) > 1 && (s[0] == 'e' || s[0] == 'E') &&
		(isDigit(s[1]) || ((s[1] == '+' || s[1] == '-') && len(s) > 2 && isDigit(s[2]))) {
		isInt = false
		s = s[1:]
		expSign := 1.0
		if s[0] == '+' || s[0] == '-' {
			if s[0] == '-' {
				expSign = -1
			}
			s = s[1:]
		}
		exp := 0.0
		for s != "" && isDigit(s[0]) {
			exp = exp*10 + float64(s[0]-'0')
			s = s[1:]
		}
		value *= math.Pow(10, expSign*exp)
	}
	tok := cssToken{isInt: isInt}
	if isInt {
		switch {
		case value >= math.MaxInt32:
			tok.intValue = math.MaxInt32
		case value <= math.MinInt32:
			tok.intValue = math.MinInt32
		default:
			tok.intValue = int32(value)
		}
	}
	if s != "" && s[0] == '%' {
		tok.kind = cssPercentage
		tok.value = float32(value / 100)
		return tok, s[1:]
	}
	tok.value = float32(value)
	if startsIdent(s) {
		i := 1
		for i < len(s) && isNameChar(s[i]) {
			i++
		}
		tok.kind = cssDimension
		tok.ident = s[:i]
		return tok, s[i:]
	}
	tok.kind = cssNumber
	return tok, s
}

// cssSingle tokenizes s and requires it to be a single token.
func cssSingle(s string) (cssToken, error) {
	tok, _, err := cssSingleArena(s)
	return tok, err
}

// cssSingleArena tokenizes s into a single token and returns the backing token arena.
func cssSingleArena(s string) (cssToken, []cssToken, error) {
	var arenaBuf [16]cssToken
	arena, start, end, err := tokenizeCSSInto(s, arenaBuf[:0])
	if err != nil {
		return cssToken{}, nil, err
	}
	if end-start != 1 {
		return cssToken{}, nil, fmt.Errorf("want one token in %q", s)
	}
	return arena[start], arena, nil
}

// lengthFrom parses a px dimension or a percentage token. A unitless 0 is
// 0px, as CSS allows.
func lengthFrom(tok cssToken) (Length, bool) {
	switch {
	case tok.kind == cssPercentage:
		return Percent(tok.value), true
	case tok.kind == cssDimension && tok.ident == "px":
		return Px(tok.value), true
	case tok.kind == cssNumber && tok.value == 0:
		return Px(0), true
	}
	return Length{}, false
}

// isNonNegativeFinite32 reports whether v is a finite non-negative float32.
func isNonNegativeFinite32(v float32) bool {
	return !math.IsNaN(float64(v)) && !math.IsInf(float64(v), 0) && v >= 0
}

func canonicalNonNeg32(v float32) float32 {
	if v == 0 {
		return 0
	}
	return v
}

// trackLengthFrom parses a non-negative finite px dimension, percentage, or
// unitless 0 for grid track sizes and fit-content().
func trackLengthFrom(tok cssToken) (Length, bool) {
	switch {
	case tok.kind == cssPercentage && isNonNegativeFinite32(tok.value):
		return Percent(canonicalNonNeg32(tok.value)), true
	case tok.kind == cssDimension && tok.ident == "px" && isNonNegativeFinite32(tok.value):
		return Px(canonicalNonNeg32(tok.value)), true
	case tok.kind == cssNumber && tok.value == 0:
		return Px(0), true
	}
	return Length{}, false
}

// fitContentFrom parses fit-content(<length-percentage>).
func fitContentFrom(tok cssToken, arena []cssToken) (Length, bool) {
	if tok.kind != cssFunction || tok.ident != "fit-content" || tok.blockEnd-tok.blockStart != 1 {
		return Length{}, false
	}
	arg := arena[tok.blockStart]
	switch {
	case arg.kind == cssPercentage && isNonNegativeFinite32(arg.value):
		return FitContentPercent(canonicalNonNeg32(arg.value)), true
	case arg.kind == cssDimension && arg.ident == "px" && isNonNegativeFinite32(arg.value):
		return FitContentPx(canonicalNonNeg32(arg.value)), true
	case arg.kind == cssNumber && arg.value == 0:
		return FitContentPx(0), true
	}
	return Length{}, false
}

// maxTrackFrom parses a max track sizing function.
func maxTrackFrom(tok cssToken, arena []cssToken) (Length, bool) {
	if l, ok := trackLengthFrom(tok); ok {
		return l, true
	}
	switch tok.kind {
	case cssDimension:
		if tok.ident == "fr" && isNonNegativeFinite32(tok.value) {
			return Fr(canonicalNonNeg32(tok.value)), true
		}
	case cssIdent:
		switch tok.ident {
		case "auto":
			return Auto, true
		case "min-content":
			return MinContent, true
		case "max-content":
			return MaxContent, true
		}
	case cssFunction:
		return fitContentFrom(tok, arena)
	}
	return Length{}, false
}

// minTrackFrom parses a min track sizing function.
func minTrackFrom(tok cssToken) (Length, bool) {
	if l, ok := trackLengthFrom(tok); ok {
		return l, true
	}
	if tok.kind == cssIdent {
		switch tok.ident {
		case "auto":
			return Auto, true
		case "min-content":
			return MinContent, true
		case "max-content":
			return MaxContent, true
		}
	}
	return Length{}, false
}

// trackFrom parses a track sizing function: minmax() or a single size.
func trackFrom(tok cssToken, arena []cssToken) (TrackSizing, bool) {
	if tok.kind == cssFunction && tok.ident == "minmax" {
		b := arena[tok.blockStart:tok.blockEnd]
		if len(b) != 3 || b[1].kind != cssComma {
			return TrackSizing{}, false
		}
		min, ok1 := minTrackFrom(b[0])
		max, ok2 := maxTrackFrom(b[2], arena)
		return MinMax(min, max), ok1 && ok2
	}
	max, ok := maxTrackFrom(tok, arena)
	if !ok {
		return TrackSizing{}, false
	}
	return Track(max), true
}

// trackListFrom parses tracks with line name groups, as Taffy's
// GridTemplateTracks: one name group per line, empty when unnamed. With
// repeat, entries may be repeat() functions.
func trackListFrom(toks, arena []cssToken, repeat bool) ([]GridTemplateComponent, [][]string, error) {
	nTracks := 0
	totalLineNames := 0
	for i := range toks {
		if toks[i].kind == cssSquareBlock {
			totalLineNames += toks[i].blockEnd - toks[i].blockStart
		} else {
			nTracks++
		}
	}
	if nTracks == 0 {
		return nil, nil, fmt.Errorf("empty track list")
	}
	comps := make([]GridTemplateComponent, 0, nTracks)
	names := make([][]string, 0, nTracks+1)
	var namePool []string
	if totalLineNames > 0 {
		namePool = make([]string, 0, totalLineNames)
	}
	lineNames := func() []string {
		if len(toks) > 0 && toks[0].kind == cssSquareBlock {
			block := arena[toks[0].blockStart:toks[0].blockEnd]
			start := len(namePool)
			for i := range block {
				if block[i].kind != cssIdent {
					namePool = namePool[:start]
					return nil
				}
				namePool = append(namePool, block[i].ident)
			}
			toks = toks[1:]
			if len(namePool) == start {
				return nil
			}
			return namePool[start:len(namePool):len(namePool)]
		}
		return nil
	}
	names = append(names, lineNames())
	for len(toks) > 0 {
		tok := toks[0]
		toks = toks[1:]
		if repeat && tok.kind == cssFunction && tok.ident == "repeat" {
			r, err := repetitionFrom(arena[tok.blockStart:tok.blockEnd], arena)
			if err != nil {
				return nil, nil, err
			}
			comps = append(comps, GridTemplateComponent{Repeat: r})
		} else {
			t, ok := trackFrom(tok, arena)
			if !ok {
				return nil, nil, fmt.Errorf("bad track %+v", tok)
			}
			comps = append(comps, GridTemplateComponent{Track: t})
		}
		names = append(names, lineNames())
	}
	if len(comps) == 0 {
		return nil, nil, fmt.Errorf("empty track list")
	}
	return comps, names, nil
}

// repetitionFrom parses the arguments of repeat().
func repetitionFrom(toks, arena []cssToken) (*Repetition, error) {
	if len(toks) < 3 || toks[1].kind != cssComma {
		return nil, fmt.Errorf("bad repeat()")
	}
	var count RepetitionCount
	switch c := toks[0]; {
	case c.kind == cssNumber && c.isInt && c.intValue > 0:
		count = RepetitionCount(min(c.intValue, math.MaxUint16))
	case c.kind == cssIdent && c.ident == "auto-fit":
		count = AutoFit
	case c.kind == cssIdent && c.ident == "auto-fill":
		count = AutoFill
	default:
		return nil, fmt.Errorf("bad repeat() count")
	}
	body := toks[2:]
	nTracks := 0
	totalLineNames := 0
	for i := range body {
		if body[i].kind == cssSquareBlock {
			totalLineNames += body[i].blockEnd - body[i].blockStart
		} else {
			nTracks++
		}
	}
	if nTracks == 0 {
		return nil, fmt.Errorf("empty track list")
	}
	tracks := make([]TrackSizing, 0, nTracks)
	var names [][]string
	var namePool []string
	if totalLineNames > 0 {
		names = make([][]string, 0, nTracks+1)
		namePool = make([]string, 0, totalLineNames)
	}
	lineNames := func() []string {
		if len(body) > 0 && body[0].kind == cssSquareBlock {
			block := arena[body[0].blockStart:body[0].blockEnd]
			start := len(namePool)
			for i := range block {
				if block[i].kind != cssIdent {
					namePool = namePool[:start]
					return nil
				}
				namePool = append(namePool, block[i].ident)
			}
			body = body[1:]
			if len(namePool) == start {
				return nil
			}
			return namePool[start:len(namePool):len(namePool)]
		}
		return nil
	}
	if names != nil {
		names = append(names, lineNames())
	} else {
		_ = lineNames()
	}
	for len(body) > 0 {
		tok := body[0]
		body = body[1:]
		t, ok := trackFrom(tok, arena)
		if !ok {
			return nil, fmt.Errorf("bad track %+v", tok)
		}
		tracks = append(tracks, t)
		if names != nil {
			names = append(names, lineNames())
		} else {
			_ = lineNames()
		}
	}
	if len(tracks) == 0 {
		return nil, fmt.Errorf("empty track list")
	}
	return &Repetition{Count: count, Tracks: tracks, LineNames: names}, nil
}

// ParseGridTemplate parses grid-template-rows or grid-template-columns into
// tracks and line names.
func ParseGridTemplate(s string) ([]GridTemplateComponent, [][]string, error) {
	var arenaBuf [32]cssToken
	arena, start, end, err := tokenizeCSSInto(s, arenaBuf[:0])
	if err != nil {
		return nil, nil, err
	}
	return trackListFrom(arena[start:end], arena, true)
}

// ParseGridAutoTracks parses grid-auto-rows or grid-auto-columns.
func ParseGridAutoTracks(s string) ([]TrackSizing, error) {
	var arenaBuf [16]cssToken
	arena, start, end, err := tokenizeCSSInto(s, arenaBuf[:0])
	if err != nil {
		return nil, err
	}
	toks := arena[start:end]
	if len(toks) == 0 {
		return nil, fmt.Errorf("empty track list")
	}
	tracks := make([]TrackSizing, 0, len(toks))
	for _, tok := range toks {
		t, ok := trackFrom(tok, arena)
		if !ok {
			return nil, fmt.Errorf("bad track %q", s)
		}
		tracks = append(tracks, t)
	}
	return tracks, nil
}

// ParseGridPlacement parses grid-row-start or one of its siblings.
func ParseGridPlacement(s string) (GridPlacement, error) {
	var arenaBuf [8]cssToken
	arena, start, end, err := tokenizeCSSInto(s, arenaBuf[:0])
	if err != nil {
		return GridPlacement{}, err
	}
	toks := arena[start:end]
	span := false
	var number *int32
	var ident *string
	for i, tok := range toks {
		switch {
		case tok.kind == cssIdent && tok.ident == "auto":
			if span || number != nil || ident != nil || i != len(toks)-1 {
				return GridPlacement{}, fmt.Errorf("bad placement %q", s)
			}
			return GridPlacement{}, nil
		case tok.kind == cssIdent && tok.ident == "span":
			if span {
				return GridPlacement{}, fmt.Errorf("bad placement %q", s)
			}
			span = true
		case tok.kind == cssIdent:
			if ident != nil {
				return GridPlacement{}, fmt.Errorf("bad placement %q", s)
			}
			name := tok.ident
			ident = &name
		case tok.kind == cssNumber && tok.isInt && tok.intValue != 0:
			if number != nil {
				return GridPlacement{}, fmt.Errorf("bad placement %q", s)
			}
			v := tok.intValue
			number = &v
		default:
			return GridPlacement{}, fmt.Errorf("bad placement %q", s)
		}
	}
	satU16 := func(v int32) uint16 { return uint16(max(0, min(v, math.MaxUint16))) }
	satI16 := func(v int32) int16 { return int16(max(math.MinInt16, min(v, math.MaxInt16))) }
	switch {
	case span && number == nil && ident == nil:
		return GridPlacement{Kind: PlacementSpan}, nil
	case span && ident == nil:
		return GridPlacement{Kind: PlacementSpan, Span: satU16(*number)}, nil
	case span && number == nil:
		return GridPlacement{Kind: PlacementSpan, Name: *ident}, nil
	case span:
		return GridPlacement{Kind: PlacementSpan, Span: satU16(*number), Name: *ident}, nil
	case number != nil && ident == nil:
		return GridPlacement{Kind: PlacementLine, Line: satI16(*number)}, nil
	case number != nil:
		return GridPlacement{Kind: PlacementLine, Line: satI16(*number), Name: *ident}, nil
	case ident != nil:
		return GridPlacement{Kind: PlacementLine, Name: *ident}, nil
	}
	return GridPlacement{}, fmt.Errorf("empty placement")
}

// FromStr implementations do (through cssparser), so that styles built from
// a fixture match the ones Taffy's harness builds.
