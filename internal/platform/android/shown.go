package android

import (
	"maps"
	"strconv"
	"strings"
	"sync"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// shownTexts are the texts the runtime's fields last told of. InputField.shown sends the text a field showed only where it differs, so that a long one crosses the pipe once.
type shownTexts struct {
	mu     sync.Mutex
	fields map[shownField]shownText
}

type shownField struct {
	surface uint32
	id      driver.NodeID
}

type shownText struct {
	serial uint64
	text   string
}

// read sets ev.Shown from a field's event, whose data is the serial number of the text the field showed and, where Go does not have it, a colon and the text. The text an edit leaves takes the next number. A runtime without featShownText sends no data, and a number Go does not have leaves Shown nil: the runtime outlived the process it told.
func (s *shownTexts) read(surface uint32, ev *driver.Event, data string) {
	if data == "" || ev.Kind != driver.EventChangeText && ev.Kind != driver.EventSelectionChange {
		return
	}
	number, text, told := strings.Cut(data, ":")
	serial, err := strconv.ParseUint(number, 10, 64)
	if err != nil {
		return
	}
	key := shownField{surface, ev.ID}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fields == nil {
		s.fields = map[shownField]shownText{}
	}
	if last, ok := s.fields[key]; !told && ok && last.serial == serial {
		text, told = last.text, true
	}
	if told {
		ev.Shown = &text
		s.fields[key] = shownText{serial, text}
	}
	if ev.Kind == driver.EventChangeText {
		s.fields[key] = shownText{serial + 1, ev.Text}
	}
}

// forget drops a deleted field's text.
func (s *shownTexts) forget(surface uint32, id driver.NodeID) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.fields, shownField{surface, id})
}

// forgetSurface drops the texts of a surface that ended.
func (s *shownTexts) forgetSurface(surface uint32) {
	s.mu.Lock()
	defer s.mu.Unlock()
	maps.DeleteFunc(s.fields, func(f shownField, _ shownText) bool { return f.surface == surface })
}
