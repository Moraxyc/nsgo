package widget

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/sysdigest"
)

// The widget extension (cmd/nsgo/widgets/Widgets.swift) reads a kind's
// timeline from <dir>/timeline.json and its images from the files beside
// it, named by their contents.
const (
	timelineFile = "timeline.json"
	imagePrefix  = "img-"
	// timelineVersion changes with what the extension cannot read of
	// earlier timelines.
	timelineVersion = 1
)

type timeline struct {
	V       int     `json:"v"`
	Entries []entry `json:"entries"`
}

type entry struct {
	Date      float64          `json:"date"`
	View      *node            `json:"view,omitempty"`
	Families  map[Family]*node `json:"families,omitempty"`
	BG        *node            `json:"bg,omitempty"`
	FamilyBGs map[Family]*node `json:"familyBgs,omitempty"`
	URL       string           `json:"url,omitempty"`
}

// node is a view as the extension reads it. Fonts are resolved here, each
// text taking its containers', so that the extension sets whole fonts.
type node struct {
	T                 string      `json:"t"`
	Text              string      `json:"text,omitempty"`
	Symbol            string      `json:"symbol,omitempty"`
	Image             string      `json:"image,omitempty"`
	DarkImage         string      `json:"darkImage,omitempty"`
	Drawing           string      `json:"drawing,omitempty"` // a symbol's SVG, in a file as an image is
	Cover             bool        `json:"cover,omitempty"`
	AccentedRendering string      `json:"accentedRendering,omitempty"`
	Date              *float64    `json:"date,omitempty"`
	DateStyle         string      `json:"dateStyle,omitempty"`
	Value             *float64    `json:"value,omitempty"`
	Children          []*node     `json:"children,omitempty"`
	Gap               *float64    `json:"gap,omitempty"`
	Items             string      `json:"items,omitempty"`
	Justify           string      `json:"justify,omitempty"`
	Font              *font       `json:"font,omitempty"`
	Color             *color      `json:"color,omitempty"`
	BG                *color      `json:"bg,omitempty"`
	Padding           *[4]float64 `json:"padding,omitempty"` // top, end, bottom, start
	Width             *float64    `json:"width,omitempty"`
	Height            *float64    `json:"height,omitempty"`
	FillW             bool        `json:"fillW,omitempty"`
	FillH             bool        `json:"fillH,omitempty"`
	Radius            *float64    `json:"radius,omitempty"`
	Link              string      `json:"link,omitempty"`
	MaxLines          *int        `json:"maxLines,omitempty"`
	MinScale          *float64    `json:"minScale,omitempty"`
	TextAlign         string      `json:"textAlign,omitempty"`
	Accent            bool        `json:"accent,omitempty"`
	Action            string      `json:"action,omitempty"`

	Effect     string   `json:"effect,omitempty"`
	Transition string   `json:"transition,omitempty"`
	Start      *float64 `json:"start,omitempty"`
	End        *float64 `json:"end,omitempty"`
}

// font is a text's font: a size or a text style, with a weight, a design
// and variants.
type font struct {
	Size      *float64 `json:"size,omitempty"`
	Style     string   `json:"style,omitempty"`
	Weight    int      `json:"weight,omitempty"`
	Design    string   `json:"design,omitempty"`
	Italic    bool     `json:"italic,omitempty"`
	Digits    bool     `json:"digits,omitempty"`
	SmallCaps bool     `json:"smallCaps,omitempty"`
}

// color is a Color as the extension reads it: sRGB components from 0 to
// 1, or a system color's name, with another for dark mode.
type color struct {
	R    float64 `json:"r"`
	G    float64 `json:"g"`
	B    float64 `json:"b"`
	A    float64 `json:"a"`
	Name string  `json:"name,omitempty"`
	Dark *color  `json:"dark,omitempty"`
}

func encodeColor(c Color) *color {
	if c.light == 0 && c.system == "" {
		return nil
	}
	rgba := func(v core.Color) *color {
		r, g, b, a := v.Components()
		unit := func(f float64) float64 { return math.Round(f*1e4) / 1e4 }
		return &color{R: unit(r), G: unit(g), B: unit(b), A: unit(a)}
	}
	out := &color{Name: c.system, A: 1}
	if c.system == "" {
		out = rgba(c.light)
	}
	if c.dark != 0 {
		out.Dark = rgba(c.dark)
	}
	return out
}

var (
	textStyles  = [...]string{"", "largeTitle", "title", "title2", "title3", "headline", "subheadline", "body", "callout", "footnote", "caption", "caption2"}
	fontDesigns = [...]string{"", "rounded", "serif", "monospaced"}
	dateStyles  = [...]string{"time", "date", "relative", "offset", "timer"}
	aligns      = [...]string{"", "start", "end"}

	symbolEffects          = [...]string{"", "pulse", "variableColor", "bounce", "replace"}
	contentTransitions     = [...]string{"", "numericText", "interpolate"}
	accentedRenderingModes = [...]string{"", "accented", "desaturated", "accentedDesaturated", "fullColor"}
)

func pick[T ~uint8](names []string, v T) string {
	if int(v) < len(names) {
		return names[v]
	}
	return ""
}

//go:fix inline
func ptr[T any](v T) *T { return new(v) }

// encoder turns the app's views into the nodes the extension reads,
// collecting their images.
type encoder struct {
	images     map[string][]byte // by file name
	skipImages bool
	// drawings are the files of the SVGs encoded so far, as entries repeat them.
	drawings map[*core.SVG]string
}

// isNilView reports whether v is nil or a typed nil pointer implementing View.
func isNilView(v View) bool {
	if v == nil {
		return true
	}
	switch v.(type) {
	case Text, Symbol, Image, Date, Column, Row, Stack, Spacer, Divider, Rectangle, Progress, Gauge, Button:
		return false
	}
	rv := reflect.ValueOf(v)
	return rv.Kind() == reflect.Pointer && rv.IsNil()
}

// node returns the node of v inside a view of the font parent.
func (e *encoder) node(v View, parent *font) (*node, error) {
	if isNilView(v) {
		return nil, nil
	}
	return v.encode(e, parent)
}

func (e *encoder) finish(n *node, s Style, children []View, parent *font) (*node, error) {
	f := mergeFont(parent, s)
	if n.T == "text" || n.T == "symbol" || n.T == "date" {
		n.Font = f
	}
	applyStyle(n, s)
	if len(children) > 0 {
		n.Children = make([]*node, 0, len(children))
		for _, c := range children {
			cn, err := e.node(c, f)
			if err != nil {
				return nil, err
			}
			if cn != nil {
				n.Children = append(n.Children, cn)
			}
		}
	}
	return n, nil
}

func (v Text) encode(e *encoder, parent *font) (*node, error) {
	return e.finish(&node{T: "text", Text: v.Content, Transition: pick(contentTransitions[:], v.Transition)}, v.Style, nil, parent)
}

func (v Symbol) encode(e *encoder, parent *font) (*node, error) {
	n := &node{T: "symbol", Symbol: v.Name, Effect: pick(symbolEffects[:], v.Effect)}
	if encodeSVG != nil && !e.skipImages {
		var err error
		if n.Drawing, err = e.drawing(v); err != nil {
			return nil, err
		}
	}
	return e.finish(n, v.Style, nil, parent)
}

func (e *encoder) image(data []byte, file string) (string, error) {
	if file != "" {
		var err error
		if data, err = os.ReadFile(file); err != nil {
			return "", err
		}
	}
	sum := sysdigest.Sum256(data)
	name := imagePrefix + hex.EncodeToString(sum[:16])
	if e.images == nil {
		e.images = map[string][]byte{}
	}
	e.images[name] = data
	return name, nil
}

func (v Image) encode(e *encoder, parent *font) (*node, error) {
	n := &node{T: "image", Cover: v.Cover, AccentedRendering: pick(accentedRenderingModes[:], v.AccentedRendering)}
	if !e.skipImages {
		if v.File != "" || len(v.Data) > 0 {
			var err error
			if n.Image, err = e.image(v.Data, v.File); err != nil {
				return nil, err
			}
		}
		if v.DarkFile != "" || len(v.DarkData) > 0 {
			var err error
			if n.DarkImage, err = e.image(v.DarkData, v.DarkFile); err != nil {
				return nil, err
			}
		}
	}
	return e.finish(n, v.Style, nil, parent)
}

func (v Date) encode(e *encoder, parent *font) (*node, error) {
	return e.finish(&node{T: "date", Date: new(float64(v.Time.UnixNano()) / 1e9), DateStyle: pick(dateStyles[:], v.Format),
		Transition: pick(contentTransitions[:], v.Transition)}, v.Style, nil, parent)
}

func (v Column) encode(e *encoder, parent *font) (*node, error) {
	return e.finish(&node{T: "column"}, v.Style, v.Children, parent)
}

func (v Row) encode(e *encoder, parent *font) (*node, error) {
	return e.finish(&node{T: "row"}, v.Style, v.Children, parent)
}

func (v Stack) encode(e *encoder, parent *font) (*node, error) {
	return e.finish(&node{T: "stack"}, v.Style, v.Children, parent)
}

func (Spacer) encode(e *encoder, parent *font) (*node, error) {
	return e.finish(&node{T: "spacer"}, Style{}, nil, parent)
}

func (v Divider) encode(e *encoder, parent *font) (*node, error) {
	return e.finish(&node{T: "divider"}, v.Style, nil, parent)
}

func (v Rectangle) encode(e *encoder, parent *font) (*node, error) {
	return e.finish(&node{T: "rectangle", Color: encodeColor(v.Fill)}, v.Style, nil, parent)
}

func (v Progress) encode(e *encoder, parent *font) (*node, error) {
	return e.finish(progressNode("progress", v.Value, v.Start, v.End), v.Style, nil, parent)
}

func (v Gauge) encode(e *encoder, parent *font) (*node, error) {
	return e.finish(progressNode("gauge", v.Value, v.Start, v.End), v.Style, nil, parent)
}

func progressNode(kind string, value float64, start, end time.Time) *node {
	n := &node{T: kind, Value: new(min(max(value, 0), 1))}
	if !start.IsZero() && !end.IsZero() && end.After(start) {
		n.Start = new(float64(start.Unix()) + float64(start.Nanosecond())/1e9)
		n.End = new(float64(end.Unix()) + float64(end.Nanosecond())/1e9)
	}
	return n
}

func (v Button) encode(e *encoder, parent *font) (*node, error) {
	return e.finish(&node{T: "button", Action: v.Action}, v.Style, v.Children, parent)
}

// applyStyle sets a node's layout and look from s; its font is mergeFont's.
func applyStyle(n *node, s Style) {
	if s.Gap != 0 {
		n.Gap = new(float64(s.Gap))
	}
	n.Items, n.Justify = pick(aligns[:], s.AlignItems), pick(aligns[:], s.Justify)
	if p := s.Padding; p != (core.Edges{}) {
		n.Padding = &[4]float64{float64(p.Top), float64(p.Right), float64(p.Bottom), float64(p.Left)}
	}
	if s.Width > 0 {
		n.Width = new(float64(s.Width))
	}
	if s.Height > 0 {
		n.Height = new(float64(s.Height))
	}
	n.FillW, n.FillH = s.FillWidth, s.FillHeight
	if c := encodeColor(s.Background); c != nil {
		n.BG = c
	}
	if c := encodeColor(s.Color); c != nil && n.T != "rectangle" {
		n.Color = c
	}
	if s.CornerRadius > 0 {
		n.Radius = new(float64(s.CornerRadius))
	}
	if s.MaxLines > 0 {
		n.MaxLines = new(s.MaxLines)
	}
	if s.MinScale > 0 && s.MinScale < 1 {
		n.MinScale = new(float64(s.MinScale))
	}
	switch s.TextAlign {
	case core.TextAlignCenter:
		n.TextAlign = "center"
	case core.TextAlignEnd, core.TextAlignRight:
		n.TextAlign = "end"
	}
	n.Link, n.Accent = s.Link, s.Accented
}

// mergeFont returns the font of a view of style s inside a view of the
// font parent; nil for the system's.
func mergeFont(parent *font, s Style) *font {
	if s.FontSize == 0 && s.TextStyle == NoTextStyle && s.FontWeight == 0 && s.FontDesign == DefaultDesign && !s.Italic && s.FontVariant == 0 {
		return parent
	}
	var f font
	if parent != nil {
		f = *parent
	}
	switch {
	case s.FontSize > 0:
		f.Size, f.Style = new(float64(s.FontSize)), ""
	case s.TextStyle != NoTextStyle:
		f.Size, f.Style = nil, pick(textStyles[:], s.TextStyle)
	}
	if s.FontWeight != 0 {
		f.Weight = min(max(int(s.FontWeight), 100), 900)
	}
	if s.FontDesign != DefaultDesign {
		f.Design = pick(fontDesigns[:], s.FontDesign)
	}
	f.Italic = f.Italic || s.Italic
	if s.FontVariant&core.FontVariantNormal != 0 {
		f.Digits, f.SmallCaps = false, false
	}
	f.Digits = f.Digits || s.FontVariant&core.FontTabularNums != 0
	f.SmallCaps = f.SmallCaps || s.FontVariant&core.FontSmallCaps != 0
	return &f
}

type dirLock struct {
	mu   sync.Mutex
	refs int
}

// dirLocks serializes filesystem writes per widget kind or activity directory
// so concurrent updates cannot interleave image writes, timeline replacement
// and stale-image pruning.
var dirLocks struct {
	mu    sync.Mutex
	locks map[string]*dirLock
}

func lockDir(dir string) func() {
	key := filepath.Clean(dir)
	dirLocks.mu.Lock()
	if dirLocks.locks == nil {
		dirLocks.locks = map[string]*dirLock{}
	}
	l := dirLocks.locks[key]
	if l == nil {
		l = &dirLock{}
		dirLocks.locks[key] = l
	}
	l.refs++
	dirLocks.mu.Unlock()

	l.mu.Lock()
	return func() {
		l.mu.Unlock()
		dirLocks.mu.Lock()
		l.refs--
		if l.refs == 0 {
			delete(dirLocks.locks, key)
		}
		dirLocks.mu.Unlock()
	}
}

// timelineOrder returns entries in the order a timeline shows them: zero dates stamped now, then by date, earliest first, keeping the order of equal dates.
func timelineOrder(entries []Entry, now time.Time) []Entry {
	out := slices.Clone(entries)
	for i := range out {
		if out[i].Date.IsZero() {
			out[i].Date = now
		}
	}
	slices.SortStableFunc(out, func(a, b Entry) int { return a.Date.Compare(b.Date) })
	return out
}

// currentEntry is the entry a timeline shows at now, in timelineOrder: the last whose date has passed, or the earliest when none has. ok is false without entries.
func currentEntry(entries []Entry, now time.Time) (cur Entry, ok bool) {
	ordered := timelineOrder(entries, now)
	if len(ordered) == 0 {
		return Entry{}, false
	}
	cur = ordered[0]
	for _, e := range ordered[1:] {
		if e.Date.After(now) {
			break
		}
		cur = e
	}
	return cur, true
}

// writeTimeline writes the timeline of entries into dir, in timelineOrder, with its images, and removes the images of the timeline it replaces.
func writeTimeline(dir string, entries []Entry, now time.Time) error {
	e := &encoder{images: map[string][]byte{}}
	ordered := timelineOrder(entries, now)
	tl := timeline{V: timelineVersion, Entries: make([]entry, 0, len(ordered))}
	for _, en := range ordered {
		out := entry{Date: float64(en.Date.UnixNano()) / 1e9, URL: en.URL}
		var err error
		if out.View, err = e.node(en.View, nil); err != nil {
			return err
		}
		if out.BG, err = e.node(en.Background, nil); err != nil {
			return err
		}
		for fam, v := range en.Families {
			n, err := e.node(v, nil)
			if err != nil {
				return err
			}
			if n != nil {
				if out.Families == nil {
					out.Families = map[Family]*node{}
				}
				out.Families[fam] = n
			}
		}
		for fam, v := range en.FamilyBackgrounds {
			n, err := e.node(v, nil)
			if err != nil {
				return err
			}
			if n != nil {
				if out.FamilyBGs == nil {
					out.FamilyBGs = map[Family]*node{}
				}
				out.FamilyBGs[fam] = n
			}
		}
		tl.Entries = append(tl.Entries, out)
	}
	data, err := json.Marshal(tl)
	if err != nil {
		return err
	}
	unlock := lockDir(dir)
	defer unlock()
	if err := writeImages(dir, e.images); err != nil {
		return err
	}
	if err := writeAtomic(filepath.Join(dir, timelineFile), data); err != nil {
		return err
	}
	return pruneImages(dir, e.images)
}

// writeImages writes images into dir, which it makes, by their names.
func writeImages(dir string, images map[string][]byte) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	for name, img := range images {
		path := filepath.Join(dir, name)
		if _, err := os.Stat(path); err == nil {
			continue // named by its contents
		}
		if err := writeAtomic(path, img); err != nil {
			return err
		}
	}
	return nil
}

// pruneImages removes the images of dir that are not among keep.
func pruneImages[V any](dir string, keep map[string]V) error {
	old, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	for _, f := range old {
		if name := f.Name(); strings.HasPrefix(name, imagePrefix) {
			if _, ok := keep[name]; !ok {
				os.Remove(filepath.Join(dir, name))
			}
		}
	}
	return nil
}

// writeAtomic writes a file through a temporary one renamed over it, so
// that the extension never reads half of it.
func writeAtomic(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".tmp-")
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Chmod(f.Name(), 0o644)
	}
	if err == nil {
		err = os.Rename(f.Name(), path)
	}
	if err != nil {
		os.Remove(f.Name())
		return fmt.Errorf("writing %s: %w", filepath.Base(path), err)
	}
	return nil
}
