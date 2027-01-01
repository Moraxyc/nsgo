// Package mdlist continues Markdown lists as a text field's user breaks lines, for core's native fields and base's token editor alike.
package mdlist

import (
	"strconv"
	"strings"
)

// maxDigits is how long a list number may be, as CommonMark has it.
const maxDigits = 9

// Break is what a line break typed over text[start:end], a caret when both are equal, does where text's line is an item of a Markdown list: insert replaces text[from:to], and the caret goes after it. In an item with words it breaks the line and starts the next item, a task as an open one, and in an item without any it takes the item's marker away, which ends the list. ok is false in a line that is no item, where the break is a plain one.
func Break(text string, start, end int) (from, to int, insert string, ok bool) {
	lineStart := strings.LastIndexByte(text[:start], '\n') + 1
	line := text[lineStart:start]

	i := spaces(line, 0)
	indent := line[:i]
	var (
		isNumbered bool
		num        int
		delim      byte
		bullet     byte
	)
	switch digits := digitsAt(line, i); {
	case digits > 0 && digits <= maxDigits && i+digits < len(line) && (line[i+digits] == '.' || line[i+digits] == ')'):
		isNumbered = true
		for k := i; k < i+digits; k++ {
			num = num*10 + int(line[k]-'0')
		}
		delim = line[i+digits]
		i += digits + 1
	case i < len(line) && (line[i] == '-' || line[i] == '*' || line[i] == '+'):
		bullet = line[i]
		i++
	default:
		return 0, 0, "", false
	}

	after := spaces(line, i)
	if after == i {
		return 0, 0, "", false
	}
	ws1 := line[i:after]

	hasTask := false
	var ws2 string
	words := line[after:]
	if len(words) > 3 && words[0] == '[' && words[2] == ']' && (words[1] == ' ' || words[1] == 'x' || words[1] == 'X') {
		if boxEnd := spaces(words, 3); boxEnd > 3 {
			hasTask = true
			ws2 = words[3:boxEnd]
			words = words[boxEnd:]
		}
	}

	rest := len(text)
	if nl := strings.IndexByte(text[end:], '\n'); nl >= 0 {
		rest = end + nl
	}
	if start == end && blank(words) && blank(text[end:rest]) {
		return lineStart, rest, "", true
	}

	if !isNumbered && indent == "" && ws1 == " " {
		if !hasTask {
			switch bullet {
			case '-':
				return start, end, "\n- ", true
			case '*':
				return start, end, "\n* ", true
			case '+':
				return start, end, "\n+ ", true
			}
		} else if ws2 == " " {
			switch bullet {
			case '-':
				return start, end, "\n- [ ] ", true
			case '*':
				return start, end, "\n* [ ] ", true
			case '+':
				return start, end, "\n+ [ ] ", true
			}
		}
	}

	var numBuf [16]byte
	var numBytes []byte
	signLen := 1
	if isNumbered {
		numBytes = strconv.AppendInt(numBuf[:0], int64(num+1), 10)
		signLen = len(numBytes) + 1
	}
	total := 1 + len(indent) + signLen + len(ws1)
	if hasTask {
		total += 3 + len(ws2)
	}
	var stackBuf [64]byte
	var buf []byte
	if total <= len(stackBuf) {
		buf = stackBuf[:0]
	} else {
		buf = make([]byte, 0, total)
	}
	buf = append(buf, '\n')
	buf = append(buf, indent...)
	if isNumbered {
		buf = append(buf, numBytes...)
		buf = append(buf, delim)
	} else {
		buf = append(buf, bullet)
	}
	buf = append(buf, ws1...)
	if hasTask {
		buf = append(buf, "[ ]"...)
		buf = append(buf, ws2...)
	}
	return start, end, string(buf), true
}

// spaces is where the spaces and tabs of s from i on end.
func spaces(s string, i int) int {
	for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
		i++
	}
	return i
}

func digitsAt(s string, i int) int {
	n := 0
	for i+n < len(s) && s[i+n] >= '0' && s[i+n] <= '9' {
		n++
	}
	return n
}

func blank(s string) bool { return spaces(s, 0) == len(s) }
