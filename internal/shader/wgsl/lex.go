package wgsl

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// tokKind is what a token is.
type tokKind uint8

const (
	tEOF tokKind = iota
	tIdent
	tInt   // an integer literal: text holds it, without its suffix
	tFloat // a floating-point literal
	tPunct // an operator or a separator
)

// lexeme is one of the source's tokens, at a byte offset.
type lexeme struct {
	text string
	pos  int32
	kind tokKind
	// suffix is a number's: 0, 'i', 'u', 'f' or 'h'.
	suffix byte
}

// lex splits src into tokens, skipping blanks and comments; block comments
// nest, as WGSL's do.
func lex(src string) ([]lexeme, error) {
	out := make([]lexeme, 0, len(src)/3+4)
	i := 0
	n := len(src)
	for i < n {
		c := src[i]
		switch {
		case c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\v' || c == '\f':
			i++
			continue
		case c == '/' && i+1 < n && src[i+1] == '/':
			if off := strings.IndexByte(src[i+2:], '\n'); off >= 0 {
				i += 2 + off
			} else {
				i = n
			}
			continue
		case c == '/' && i+1 < n && src[i+1] == '*':
			start, depth := i, 1
			i += 2
			for i < n && depth > 0 {
				if src[i] == '/' && i+1 < n && src[i+1] == '*' {
					depth++
					i += 2
				} else if src[i] == '*' && i+1 < n && src[i+1] == '/' {
					depth--
					i += 2
				} else {
					i++
				}
			}
			if depth != 0 {
				return nil, errorAt(start, "the block comment is not closed")
			}
			continue
		case c >= '0' && c <= '9' || c == '.' && i+1 < n && src[i+1] >= '0' && src[i+1] <= '9':
			t, adv, err := lexNumber(src[i:])
			if err != nil {
				return nil, errorAt(i, "%s", err)
			}
			t.pos = int32(i)
			out = append(out, t)
			i += adv
			continue
		case c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z':
			start := i
			i++
			for i < n {
				b := src[i]
				if b == '_' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9' {
					i++
					continue
				}
				if b >= utf8.RuneSelf {
					r, sz := utf8.DecodeRuneInString(src[i:])
					if unicode.IsLetter(r) || unicode.IsDigit(r) {
						i += sz
						continue
					}
				}
				break
			}
			out = append(out, lexeme{kind: tIdent, text: src[start:i], pos: int32(start)})
			continue
		case c >= utf8.RuneSelf:
			start := i
			for i < n {
				if src[i] < utf8.RuneSelf {
					b := src[i]
					if b == '_' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9' {
						i++
						continue
					}
					break
				}
				r, sz := utf8.DecodeRuneInString(src[i:])
				if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
					break
				}
				i += sz
			}
			if i == start {
				return nil, errorAt(i, "unexpected character %q", src[i])
			}
			out = append(out, lexeme{kind: tIdent, text: src[start:i], pos: int32(start)})
			continue
		}
		if p := punct(src[i:]); p != "" {
			out = append(out, lexeme{kind: tPunct, text: p, pos: int32(i)})
			i += len(p)
			continue
		}
		r, _ := utf8.DecodeRuneInString(src[i:])
		return nil, errorAt(i, "unexpected character %q", r)
	}
	return append(out, lexeme{kind: tEOF, pos: int32(n)}), nil
}

// punct matches WGSL's operators and separators, longest first. `>>` and
// `>=` are split where a template list closes (parser.closeTemplate).
func punct(s string) string {
	switch s[0] {
	case '(':
		return "("
	case ')':
		return ")"
	case '{':
		return "{"
	case '}':
		return "}"
	case '[':
		return "["
	case ']':
		return "]"
	case ',':
		return ","
	case ';':
		return ";"
	case ':':
		return ":"
	case '.':
		return "."
	case '@':
		return "@"
	case '~':
		return "~"
	case '<':
		if len(s) >= 2 {
			switch s[1] {
			case '<':
				if len(s) >= 3 && s[2] == '=' {
					return "<<="
				}
				return "<<"
			case '=':
				return "<="
			}
		}
		return "<"
	case '>':
		if len(s) >= 2 {
			switch s[1] {
			case '>':
				if len(s) >= 3 && s[2] == '=' {
					return ">>="
				}
				return ">>"
			case '=':
				return ">="
			}
		}
		return ">"
	case '-':
		if len(s) >= 2 {
			switch s[1] {
			case '>':
				return "->"
			case '=':
				return "-="
			case '-':
				return "--"
			}
		}
		return "-"
	case '+':
		if len(s) >= 2 {
			switch s[1] {
			case '=':
				return "+="
			case '+':
				return "++"
			}
		}
		return "+"
	case '=':
		if len(s) >= 2 && s[1] == '=' {
			return "=="
		}
		return "="
	case '!':
		if len(s) >= 2 && s[1] == '=' {
			return "!="
		}
		return "!"
	case '*':
		if len(s) >= 2 && s[1] == '=' {
			return "*="
		}
		return "*"
	case '/':
		if len(s) >= 2 && s[1] == '=' {
			return "/="
		}
		return "/"
	case '%':
		if len(s) >= 2 && s[1] == '=' {
			return "%="
		}
		return "%"
	case '&':
		if len(s) >= 2 {
			switch s[1] {
			case '&':
				return "&&"
			case '=':
				return "&="
			}
		}
		return "&"
	case '|':
		if len(s) >= 2 {
			switch s[1] {
			case '|':
				return "||"
			case '=':
				return "|="
			}
		}
		return "|"
	case '^':
		if len(s) >= 2 && s[1] == '=' {
			return "^="
		}
		return "^"
	}
	return ""
}

func isHexDigit(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
}

// lexNumber reads the number s starts with: decimal or hexadecimal, an
// integer or a float, with WGSL's suffixes.
func lexNumber(s string) (lexeme, int, error) {
	i := 0
	isHex := len(s) >= 2 && s[0] == '0' && (s[1] == 'x' || s[1] == 'X')
	float := false
	if isHex {
		i = 2
		for i < len(s) && isHexDigit(s[i]) {
			i++
		}
		if i < len(s) && s[i] == '.' {
			float = true
			i++
			for i < len(s) && isHexDigit(s[i]) {
				i++
			}
		}
	} else {
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
		}
		if i < len(s) && s[i] == '.' {
			float = true
			i++
			for i < len(s) && s[i] >= '0' && s[i] <= '9' {
				i++
			}
		}
	}
	exp := byte('e')
	if isHex {
		exp = 'p'
	}
	if i < len(s) && (s[i] == exp || s[i] == exp-'a'+'A') {
		j := i + 1
		if j < len(s) && (s[j] == '+' || s[j] == '-') {
			j++
		}
		if j < len(s) && s[j] >= '0' && s[j] <= '9' {
			float = true
			i = j
			for i < len(s) && s[i] >= '0' && s[i] <= '9' {
				i++
			}
		}
	}
	text := s[:i]
	var suffix byte
	if i < len(s) {
		switch s[i] {
		case 'i':
			if !float {
				suffix = 'i'
				i++
			}
		case 'u':
			if !float {
				suffix = 'u'
				i++
			}
		case 'f':
			suffix = 'f'
			i++
			float = true
		case 'h':
			suffix = 'h'
			i++
			float = true
		}
	}
	if i < len(s) && (s[i] == '_' || s[i] >= 'a' && s[i] <= 'z' || s[i] >= 'A' && s[i] <= 'Z' || s[i] >= '0' && s[i] <= '9') {
		return lexeme{}, 0, fmt.Errorf("the number %s is not valid", s[:i+1])
	}
	if len(text) > 1 && text[0] == '0' && !isHex && !float && text[1] >= '0' && text[1] <= '9' {
		return lexeme{}, 0, fmt.Errorf("the integer %s has a leading zero", text)
	}
	kind := tInt
	if float {
		kind = tFloat
	}
	return lexeme{kind: kind, text: text, suffix: suffix}, i, nil
}
