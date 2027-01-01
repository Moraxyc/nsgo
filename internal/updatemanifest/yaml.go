package updatemanifest

import (
	"bytes"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"
)

// The manifest is written in a strict subset of YAML, which this file reads and writes without a YAML library, so the apps that verify a manifest link none:
//
//   - block mappings, whose keys are words of letters, digits, '_' and '-' starting with a letter (as validKey says), and block sequences, each level indented two spaces past its parent, a sequence's items by a "- " at the parent key's column plus two; a sequence's mapping item starts on its "- " line;
//   - scalars on their key's line: plain decimal integers, plain strings that YAML reads as strings alone (a letter, then letters, digits and ._/+=-, never a word YAML reads as a boolean or null), double-quoted strings with the escapes \\, \", \n, \t and \uXXXX, and |- literal blocks indented two spaces past their key;
//   - no comments, anchors, tags, flow collections, documents markers, tabs outside literal text, blank lines outside literal blocks, or carriage returns; every line ends with a line feed.
//
// Whatever this reads, YAML reads the same, which the tool's tests check against go.yaml.in/yaml/v3.

// maxDepth bounds nesting, which a manifest of several releases needs six levels of.
const maxDepth = 8

type nodeKind int

const (
	scalarNode nodeKind = iota
	mappingNode
	sequenceNode
)

type node struct {
	kind nodeKind
	line int
	// text is a scalar's value; plain whether it was unquoted, which an integer must be.
	text  string
	plain bool
	// keys and values are a mapping's entries, values a sequence's items, and starts the offset of each entry's line.
	keys   []string
	values []*node
	starts []int
}

// get returns the mapping's value for key, nil if none.
func (n *node) get(key string) *node {
	for i, k := range n.keys {
		if k == key {
			return n.values[i]
		}
	}
	return nil
}

type syntaxError struct {
	line int
	msg  string
}

func (e *syntaxError) Error() string { return fmt.Sprintf("line %d: %s", e.line, e.msg) }

type parser struct {
	data  []byte
	lines []string
	// offsets are where each line starts in data.
	offsets []int
	i       int
}

// parseYAML reads a document of the subset, whose root is a mapping.
func parseYAML(data []byte) (*node, error) {
	if !utf8.Valid(data) {
		return nil, errors.New("not UTF-8")
	}
	if len(data) == 0 || data[len(data)-1] != '\n' {
		return nil, errors.New("does not end with a line feed")
	}
	body := data[:len(data)-1]
	lineCount := bytes.Count(body, []byte{'\n'}) + 1
	p := &parser{
		data:    data,
		lines:   make([]string, 0, lineCount),
		offsets: make([]int, 0, lineCount),
	}
	s := string(body)
	off := 0
	for {
		nl := strings.IndexByte(s[off:], '\n')
		var line string
		if nl < 0 {
			line = s[off:]
		} else {
			line = s[off : off+nl]
		}
		if err := checkPrintableLine(line, len(p.lines)+1); err != nil {
			return nil, err
		}
		p.lines = append(p.lines, line)
		p.offsets = append(p.offsets, off)
		if nl < 0 {
			break
		}
		off += nl + 1
	}
	root, err := p.mapping(0, 0, 1)
	if err != nil {
		return nil, err
	}
	if p.i != len(p.lines) {
		return nil, p.errorf("unexpected indentation")
	}
	return root, nil
}

func checkPrintableLine(line string, lineNum int) error {
	for i := 0; i < len(line); {
		c := line[i]
		if c < utf8.RuneSelf {
			if (c < 0x20 && c != '\t') || c == 0x7f {
				return &syntaxError{lineNum, fmt.Sprintf("character %U", rune(c))}
			}
			i++
			continue
		}
		r, sz := utf8.DecodeRuneInString(line[i:])
		if !printable(r) {
			return &syntaxError{lineNum, fmt.Sprintf("character %U", r)}
		}
		i += sz
	}
	return nil
}

func (p *parser) errorf(format string, args ...any) error {
	return &syntaxError{p.i + 1, fmt.Sprintf(format, args...)}
}

// indent counts line's leading spaces.
func indent(line string) int {
	i := 0
	for i < len(line) && line[i] == ' ' {
		i++
	}
	return i
}

// mapping reads a block mapping whose keys are at column col. Its first key is at first on the current line, which a sequence item's "- " may precede.
func (p *parser) mapping(col, first, depth int) (*node, error) {
	if depth > maxDepth {
		return nil, p.errorf("nested too deeply")
	}
	n := &node{kind: mappingNode, line: p.i + 1}
	for p.i < len(p.lines) {
		line := p.lines[p.i]
		at := indent(line)
		if len(n.keys) == 0 {
			at = first
		} else if at < col {
			break
		}
		if at != col {
			return nil, p.errorf("expected a key at column %d", col+1)
		}
		key, rest, ok := strings.Cut(line[at:], ":")
		if !ok || !validKey(key) {
			return nil, p.errorf("expected a key of letters, digits, '_' and '-' starting with a letter")
		}
		if n.get(key) != nil {
			return nil, p.errorf("key %q repeats", key)
		}
		start := p.offsets[p.i]
		var value *node
		var err error
		switch {
		case rest == "":
			p.i++
			value, err = p.block(col+2, depth+1)
		case rest == " |-":
			p.i++
			value, err = p.literal(col + 2)
		case strings.HasPrefix(rest, " "):
			value, err = p.scalar(rest[1:])
			p.i++
		default:
			err = p.errorf("expected a space after %q", key+":")
		}
		if err != nil {
			return nil, err
		}
		n.keys = append(n.keys, key)
		n.values = append(n.values, value)
		n.starts = append(n.starts, start)
	}
	return n, nil
}

// block reads the mapping or sequence nested at column col.
func (p *parser) block(col, depth int) (*node, error) {
	if p.i == len(p.lines) || indent(p.lines[p.i]) != col {
		return nil, p.errorf("expected a value indented to column %d", col+1)
	}
	if strings.HasPrefix(p.lines[p.i][col:], "-") {
		return p.sequence(col, depth)
	}
	return p.mapping(col, col, depth)
}

// sequence reads a block sequence whose "- " is at column col.
func (p *parser) sequence(col, depth int) (*node, error) {
	if depth > maxDepth {
		return nil, p.errorf("nested too deeply")
	}
	n := &node{kind: sequenceNode, line: p.i + 1}
	for p.i < len(p.lines) {
		line := p.lines[p.i]
		if indent(line) < col {
			break
		}
		if indent(line) != col || !strings.HasPrefix(line[col:], "- ") {
			return nil, p.errorf("expected \"- \" at column %d", col+1)
		}
		item := line[col+2:]
		start := p.offsets[p.i]
		var value *node
		var err error
		if key, _, ok := strings.Cut(item, ":"); ok && validKey(key) {
			value, err = p.mapping(col+2, col+2, depth+1)
		} else {
			value, err = p.scalar(item)
			p.i++
		}
		if err != nil {
			return nil, err
		}
		n.values = append(n.values, value)
		n.starts = append(n.starts, start)
	}
	return n, nil
}

// literal reads a |- block's lines, indented to column col.
func (p *parser) literal(col int) (*node, error) {
	n := &node{kind: scalarNode, line: p.i + 1}
	var lines []string
	for ; p.i < len(p.lines); p.i++ {
		line := p.lines[p.i]
		if line == "" {
			if len(lines) == 0 {
				return nil, p.errorf("expected literal text indented to column %d", col+1)
			}
			lines = append(lines, "")
			continue
		}
		at := indent(line)
		if at < col && at == len(line) {
			return nil, p.errorf("a line of spaces in literal text")
		}
		if at < col {
			break
		}
		text := line[col:]
		if strings.TrimLeft(text, " \t") == "" {
			return nil, p.errorf("a line of spaces in literal text")
		}
		if (len(lines) == 0 && at > col) || text[0] == '\t' {
			return nil, p.errorf("literal text starts with a space or tab")
		}
		lines = append(lines, text)
	}
	if len(lines) == 0 {
		return nil, p.errorf("expected literal text indented to column %d", col+1)
	}
	for lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	n.text = strings.Join(lines, "\n")
	return n, nil
}

// scalar reads a plain or double-quoted scalar that fills the rest of a line.
func (p *parser) scalar(text string) (*node, error) {
	n := &node{kind: scalarNode, line: p.i + 1}
	if strings.HasPrefix(text, "\"") {
		s, err := unquote(text)
		if err != nil {
			return nil, p.errorf("%v", err)
		}
		n.text = s
		return n, nil
	}
	if !plainInt(text) && !plainString(text) {
		return nil, p.errorf("%q must be quoted", text)
	}
	n.text, n.plain = text, true
	return n, nil
}

// validKey reports whether key may be a mapping's key: a letter, then letters, digits, '_' and '-', such as phased_rollout or a BCP 47 language tag like zh-Hans, never a word YAML reads as a boolean or null.
func validKey(key string) bool {
	if key == "" || !(key[0] >= 'a' && key[0] <= 'z' || key[0] >= 'A' && key[0] <= 'Z') || specialWord(key) {
		return false
	}
	for i := 1; i < len(key); i++ {
		c := key[i]
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '-') {
			return false
		}
	}
	return true
}

// plainString reports whether s may be written unquoted as a string: YAML 1.1 and 1.2 both read it as that string.
func plainString(s string) bool {
	if s == "" || !(s[0] >= 'a' && s[0] <= 'z' || s[0] >= 'A' && s[0] <= 'Z') || specialWord(s) {
		return false
	}
	for i := 1; i < len(s); i++ {
		c := s[i]
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' ||
			c == '.' || c == '_' || c == '/' || c == '+' || c == '=' || c == '-') {
			return false
		}
	}
	return true
}

// plainInt reports whether s is a decimal integer written as YAML reads one, with no sign or leading zeros, that fits an int64.
func plainInt(s string) bool {
	if s == "" || len(s) > 18 || (s[0] == '0' && len(s) > 1) {
		return false
	}
	for i := range len(s) {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// specialWord reports whether YAML reads s as a boolean or null.
func specialWord(s string) bool {
	if len(s) == 0 || len(s) > 5 {
		return false
	}
	var low [5]byte
	for i := range len(s) {
		c := s[i]
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		low[i] = c
	}
	switch string(low[:len(s)]) {
	case "y", "n", "yes", "no", "on", "off", "true", "false", "null":
		return true
	}
	return false
}

// printable reports whether r may appear unescaped: YAML's printable characters, less the C1 controls, its line and paragraph separators and the byte order mark, which YAML 1.1 reads as line breaks or strips.
func printable(r rune) bool {
	switch {
	case r < 0x20 || r == 0x7f:
		return false
	case r >= 0x80 && r <= 0x9f:
		return false
	case r == 0x2028 || r == 0x2029 || r == 0xfeff || r == 0xfffe || r == 0xffff:
		return false
	}
	return true
}

// unquote reads a double-quoted scalar that is all of text.
func unquote(text string) (string, error) {
	// Fast path for double-quoted strings with no escapes or tabs.
	if len(text) >= 2 && text[len(text)-1] == '"' {
		inner := text[1 : len(text)-1]
		simple := true
		for i := range len(inner) {
			c := inner[i]
			if c == '"' || c == '\\' || c == '\t' {
				simple = false
				break
			}
		}
		if simple {
			return inner, nil
		}
	}
	var b strings.Builder
	b.Grow(len(text))
	for i := 1; i < len(text); {
		c := text[i]
		switch c {
		case '"':
			if i+1 != len(text) {
				return "", errors.New("text after a quoted string")
			}
			return b.String(), nil
		case '\\':
			if i+1 == len(text) {
				return "", errors.New("unterminated quoted string")
			}
			switch text[i+1] {
			case '\\', '"':
				b.WriteByte(text[i+1])
				i += 2
			case 'n':
				b.WriteByte('\n')
				i += 2
			case 't':
				b.WriteByte('\t')
				i += 2
			case 'u':
				if i+6 > len(text) {
					return "", errors.New("short \\u escape")
				}
				v, err := strconv.ParseUint(text[i+2:i+6], 16, 32)
				if err != nil || strings.ContainsAny(text[i+2:i+6], "+-_") {
					return "", errors.New("bad \\u escape")
				}
				if v >= 0xd800 && v <= 0xdfff {
					return "", errors.New("\\u escape of a surrogate")
				}
				if v > 0x10ffff {
					return "", errors.New("\\u escape out of range")
				}
				b.WriteRune(rune(v))
				i += 6
			default:
				return "", fmt.Errorf("escape \\%c", text[i+1])
			}
		case '\t':
			return "", errors.New("a tab in a quoted string")
		default:
			start := i
			i++
			for i < len(text) {
				d := text[i]
				if d == '"' || d == '\\' || d == '\t' {
					break
				}
				i++
			}
			b.WriteString(text[start:i])
		}
	}
	return "", errors.New("unterminated quoted string")
}

// appendQuoted appends s as a scalar (plain if it can be, else double-quoted) to dst.
func appendQuoted(dst []byte, s string) []byte {
	if plainString(s) {
		return append(dst, s...)
	}
	dst = append(dst, '"')
	start := 0
	for i := 0; i < len(s); {
		c := s[i]
		if c < utf8.RuneSelf {
			if c >= 0x20 && c < 0x7f && c != '"' && c != '\\' {
				i++
				continue
			}
			dst = append(dst, s[start:i]...)
			switch c {
			case '"', '\\':
				dst = append(dst, '\\', c)
			case '\n':
				dst = append(dst, '\\', 'n')
			case '\t':
				dst = append(dst, '\\', 't')
			default:
				dst = appendHexEscape(dst, rune(c))
			}
			i++
			start = i
			continue
		}
		r, sz := utf8.DecodeRuneInString(s[i:])
		if printable(r) {
			i += sz
			continue
		}
		dst = append(dst, s[start:i]...)
		dst = appendHexEscape(dst, r)
		i += sz
		start = i
	}
	dst = append(dst, s[start:]...)
	return append(dst, '"')
}

func appendHexEscape(dst []byte, r rune) []byte {
	const hex = "0123456789abcdef"
	if r <= 0xffff {
		return append(dst, '\\', 'u',
			hex[(r>>12)&0xf], hex[(r>>8)&0xf], hex[(r>>4)&0xf], hex[r&0xf])
	}
	return fmt.Appendf(dst, `\u%04x`, r)
}

// canWriteLiteral reports whether s can be written as a |- literal block: text of several lines whose first starts with neither a space nor a tab, none starting with a tab, of spaces alone or ending in one, and all printable.
func canWriteLiteral(s string) bool {
	if strings.IndexByte(s, '\n') < 0 || !utf8.ValidString(s) {
		return false
	}
	if s[0] == '\n' || s[len(s)-1] == '\n' || s[0] == ' ' {
		return false
	}
	for rest := s; ; {
		line, after, hasNL := strings.Cut(rest, "\n")
		if line != "" {
			if line[0] == '\t' || line[len(line)-1] == ' ' || line[len(line)-1] == '\t' {
				return false
			}
			allSpace := true
			for i := 0; i < len(line); {
				c := line[i]
				if c < utf8.RuneSelf {
					if c != ' ' && c != '\t' {
						allSpace = false
					}
					if (c < 0x20 && c != '\t') || c == 0x7f {
						return false
					}
					i++
					continue
				}
				allSpace = false
				r, sz := utf8.DecodeRuneInString(line[i:])
				if !printable(r) {
					return false
				}
				i += sz
			}
			if allSpace {
				return false
			}
		}
		if !hasNL {
			break
		}
		rest = after
	}
	return true
}

const spaces32 = "                                "

// writer writes a document of the subset.
type writer struct{ b []byte }

func (w *writer) writeSpaces(n int) {
	for n > len(spaces32) {
		w.b = append(w.b, spaces32...)
		n -= len(spaces32)
	}
	if n > 0 {
		w.b = append(w.b, spaces32[:n]...)
	}
}

// value writes key's scalar on a line at indent, after prefix ("- " for a sequence item's first key, else spaces).
func (w *writer) value(prefix, key, value string) {
	if canWriteLiteral(value) {
		w.b = append(w.b, prefix...)
		w.b = append(w.b, key...)
		w.b = append(w.b, ": |-\n"...)
		pad := len(prefix) + 2
		for rest := value; ; {
			line, after, hasNL := strings.Cut(rest, "\n")
			if line != "" {
				w.writeSpaces(pad)
				w.b = append(w.b, line...)
			}
			w.b = append(w.b, '\n')
			if !hasNL {
				break
			}
			rest = after
		}
		return
	}
	w.b = append(w.b, prefix...)
	w.b = append(w.b, key...)
	w.b = append(w.b, ": "...)
	w.b = appendQuoted(w.b, value)
	w.b = append(w.b, '\n')
}

func (w *writer) int(prefix, key string, v int64) {
	w.b = append(w.b, prefix...)
	w.b = append(w.b, key...)
	w.b = append(w.b, ": "...)
	w.b = strconv.AppendInt(w.b, v, 10)
	w.b = append(w.b, '\n')
}

func (w *writer) open(prefix, key string) {
	w.b = append(w.b, prefix...)
	w.b = append(w.b, key...)
	w.b = append(w.b, ":\n"...)
}
