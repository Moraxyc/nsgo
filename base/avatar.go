package base

import (
	"math"
	"slices"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/nsgo-dev/nsgo/core"
)

// AvatarStatus is where an Avatar's image is.
type AvatarStatus uint8

const (
	// AvatarIdle has no image.
	AvatarIdle AvatarStatus = iota
	AvatarLoading
	AvatarLoaded
	AvatarError
)

// Avatar is a person's picture, or a fallback while it loads, when it
// fails and when there is none. Its parts are the fallback and the image
// over it, both as large as the avatar, then its children, what shows over
// the picture. The image is transparent until it has loaded, then the
// fallback goes, so loading lays nothing out again. It is one image for
// assistive technology, labelled with the person's name, and sizes,
// shapes and colors are the app's.
type Avatar struct {
	// Src is the picture; an empty URI is none.
	Src     core.ImageSource
	SrcFunc func() core.ImageSource
	// Name is what assistive technology says, unless Label does, and the
	// fallback's initials when Fallback is nil.
	Name string
	// Label is what assistive technology says, over Name.
	Label     string
	LabelFunc func() string
	// Decorative hides it from assistive technology, a picture beside the
	// name it shows, as HTML's alt="".
	Decorative bool
	// FallbackDelay is how long the fallback waits while the image loads,
	// so one that loads within it shows without the fallback flashing
	// first; math.Inf(1) is no fallback while it loads. In milliseconds,
	// as nsgo-tsx's fallbackDelay.
	FallbackDelay float64
	// OnStatusChange hears the image's status change.
	OnStatusChange func(status AvatarStatus)
	Fallback       core.Node
	Class          string
	Style          core.Style
	StyleFunc      func() core.Style
	ImageClass     string
	ImageStyle     core.Style
	// ImageResizeMode is how the image fills the avatar.
	ImageResizeMode core.ResizeMode
	FallbackClass   string
	FallbackStyle   core.Style
	Children        []core.Node
	TestID          string
	// OnLayout, OnFocusIn, OnFocusOut and Tooltip are its view's, as a core.View's.
	OnLayout              func(core.Bounds)
	OnFocusIn, OnFocusOut func()
	Tooltip               core.Node
}

var (
	avatarFullStyle     = core.Style{Width: core.Pct(100), Height: core.Pct(100)}
	avatarInsetStyle    = core.Style{Position: core.Absolute, Left: core.Pt(0), Top: core.Pt(0), Right: core.Pt(0), Bottom: core.Pt(0)}
	avatarOpacity0Style = core.Style{Opacity: core.Alpha(0)}
	avatarOpacity1Style = core.Style{Opacity: core.Alpha(1)}
	avatarHiddenTrue    = func() bool { return true }
)

// Render implements core.Node.
func (a Avatar) Render(cx *core.Scope) core.Node {
	label, labelFunc := a.Label, a.LabelFunc
	switch {
	case labelFunc != nil:
		read := labelFunc
		name := a.Name
		label = ""
		labelFunc = func() string {
			if l := read(); l != "" {
				return l
			}
			return name
		}
	case label == "":
		label = a.Name
	}
	hasLabel := label != "" || labelFunc != nil
	important := core.ImportantAuto
	if a.Decorative || !hasLabel {
		important = core.ImportantNoHideDescendants
	}
	fbStyle := avatarFullStyle
	if !a.FallbackStyle.IsZero() {
		fbStyle = fbStyle.Merge(a.FallbackStyle)
	}

	// Fast path: static avatar with no image source needs no status signals,
	// effects, Show, or Dynamic regions.
	if a.SrcFunc == nil && a.Src.URI == "" {
		content := a.Fallback
		if content == nil {
			content = core.Text{Content: initials(a.Name)}
		}
		fallback := core.View{Class: a.FallbackClass, Style: fbStyle, AccessibilityElementsHidden: avatarHiddenTrue, Children: []core.Node{content}}
		var children []core.Node
		if len(a.Children) == 0 {
			children = []core.Node{fallback}
		} else {
			children = make([]core.Node, 1+len(a.Children))
			children[0] = fallback
			copy(children[1:], a.Children)
		}
		return core.View{Class: a.Class, Style: a.Style, StyleFunc: a.StyleFunc, Role: core.RoleImage, Label: label, LabelFunc: labelFunc, TestID: a.TestID, OnLayout: a.OnLayout, OnFocusIn: a.OnFocusIn, OnFocusOut: a.OnFocusOut, Tooltip: a.Tooltip,
			Accessible: !a.Decorative && hasLabel, ImportantForAccessibility: important,
			Children: children}
	}

	statusOf := func(uri string) AvatarStatus {
		if uri == "" {
			return AvatarIdle
		}
		return AvatarLoading
	}
	var source *core.Memo[string]
	var initialURI string
	if a.SrcFunc != nil {
		srcFn := a.SrcFunc
		source = core.NewMemo(cx, func() string { return srcFn().URI })
		initialURI = source.GetUntracked()
	} else {
		initialURI = a.Src.URI
	}
	status := core.NewSignal(cx, statusOf(initialURI))
	reported := AvatarIdle
	onStatusChange := a.OnStatusChange
	set := func(next AvatarStatus) {
		status.Set(next)
		if reported != next {
			reported = next
			if onStatusChange != nil {
				onStatusChange(next)
			}
		}
	}
	if source != nil {
		cx.Effect(func() {
			next := statusOf(source.Get())
			cx.Untrack(func() { set(next) })
		})
	} else {
		cx.Effect(func() {
			cx.Untrack(func() { set(statusOf(initialURI)) })
		})
	}
	delay, forever := fallbackDelay(a.FallbackDelay)
	var fallbackWhen func() bool
	if forever || delay > 0 {
		waits := func(s AvatarStatus) bool { return s == AvatarLoading }
		waited := core.NewSignal(cx, !waits(status.GetUntracked()))
		var stop func() bool
		cx.Effect(func() {
			waiting := waits(status.Get())
			cx.Untrack(func() {
				if stop != nil {
					stop()
					stop = nil
				}
				waited.Set(!waiting)
				if waiting && !forever {
					stop = cx.AfterFunc(delay, func() { waited.Set(true) })
				}
			})
		})
		fallbackWhen = func() bool { return status.Get() != AvatarLoaded && waited.Get() }
	} else {
		fallbackWhen = func() bool { return status.Get() != AvatarLoaded }
	}
	fbContent, fbClass, fbName := a.Fallback, a.FallbackClass, a.Name
	fallback := core.Show{When: fallbackWhen, Then: func(*core.Scope) core.Node {
		content := fbContent
		if content == nil {
			content = core.Text{Content: initials(fbName)}
		}
		return core.View{Class: fbClass, Style: fbStyle, AccessibilityElementsHidden: avatarHiddenTrue, Children: []core.Node{content}}
	}}
	imgStyle := avatarInsetStyle
	if !a.ImageStyle.IsZero() {
		imgStyle = imgStyle.Merge(a.ImageStyle)
	}
	imgStyleFunc := func() core.Style {
		if status.Get() == AvatarLoaded {
			return avatarOpacity1Style
		}
		return avatarOpacity0Style
	}
	var image core.Node
	if source != nil {
		srcFn := a.SrcFunc
		imgClass, imgResize := a.ImageClass, a.ImageResizeMode
		image = core.Dynamic(func(*core.Scope) core.Node {
			// An image of its own for each source, so a late event of the old
			// one is not heard as the new one's.
			uri := source.Get()
			if uri == "" {
				return nil
			}
			return core.Image{Class: imgClass, Source: core.Untracked(cx, srcFn), ResizeMode: imgResize, Style: imgStyle,
				StyleFunc:      imgStyleFunc,
				ElementsHidden: true, OnLoadStart: func() { set(AvatarLoading) },
				OnLoad: func(core.Size) { set(AvatarLoaded) }, OnError: func(error) { set(AvatarError) }}
		})
	} else {
		image = core.Image{Class: a.ImageClass, Source: a.Src, ResizeMode: a.ImageResizeMode, Style: imgStyle,
			StyleFunc:      imgStyleFunc,
			ElementsHidden: true, OnLoadStart: func() { set(AvatarLoading) },
			OnLoad: func(core.Size) { set(AvatarLoaded) }, OnError: func(error) { set(AvatarError) }}
	}
	var children []core.Node
	if len(a.Children) == 0 {
		children = []core.Node{fallback, image}
	} else {
		children = make([]core.Node, 2+len(a.Children))
		children[0], children[1] = fallback, image
		copy(children[2:], a.Children)
	}
	return core.View{Class: a.Class, Style: a.Style, StyleFunc: a.StyleFunc, Role: core.RoleImage, Label: label, LabelFunc: labelFunc, TestID: a.TestID, OnLayout: a.OnLayout, OnFocusIn: a.OnFocusIn, OnFocusOut: a.OnFocusOut, Tooltip: a.Tooltip,
		Accessible: !a.Decorative && hasLabel, ImportantForAccessibility: important,
		Children: children}
}

// fallbackDelay is FallbackDelay's milliseconds as a delay, and whether it
// never ends, past what a timer waits (2^31 - 1 ms, as the web's).
func fallbackDelay(ms float64) (time.Duration, bool) {
	switch {
	case math.IsNaN(ms) || ms <= 0:
		return 0, false
	case ms > math.MaxInt32:
		return 0, true
	}
	return time.Duration(ms * float64(time.Millisecond)), false
}

// initials are name's as gpui-component's avatar takes them: the first
// characters of its first two words, upper case; a single word gives its
// first two letters, or in a script without letter case its first
// character, which stands for a name there.
func initials(name string) string {
	i := 0
	for i < len(name) {
		r, sz := utf8.DecodeRuneInString(name[i:])
		if !unicode.IsSpace(r) {
			break
		}
		i += sz
	}
	if i >= len(name) {
		return ""
	}
	r0, sz0 := utf8.DecodeRuneInString(name[i:])
	i += sz0
	var r1 rune
	hasSecondInWord := false
	for i < len(name) {
		r, sz := utf8.DecodeRuneInString(name[i:])
		if unicode.IsSpace(r) {
			i += sz
			break
		}
		if !hasSecondInWord {
			r1 = r
			hasSecondInWord = true
		}
		i += sz
	}
	for i < len(name) {
		r, sz := utf8.DecodeRuneInString(name[i:])
		if !unicode.IsSpace(r) {
			return upperRunes(r0, r, 2)
		}
		i += sz
	}
	if unicode.IsUpper(r0) || unicode.IsLower(r0) {
		if hasSecondInWord {
			return upperRunes(r0, r1, 2)
		}
		return upperRunes(r0, 0, 1)
	}
	return upperRunes(r0, 0, 1)
}

func upperRunes(r0, r1 rune, n int) string {
	if n == 1 {
		u0 := unicode.ToUpper(r0)
		if u0 < utf8.RuneSelf {
			return string(byte(u0))
		}
		var buf [utf8.UTFMax]byte
		k := utf8.EncodeRune(buf[:], u0)
		return string(buf[:k])
	}
	u0, u1 := unicode.ToUpper(r0), unicode.ToUpper(r1)
	if u0 < utf8.RuneSelf && u1 < utf8.RuneSelf {
		var buf [2]byte
		buf[0], buf[1] = byte(u0), byte(u1)
		return string(buf[:])
	}
	var buf [2 * utf8.UTFMax]byte
	k := utf8.EncodeRune(buf[:], u0)
	k += utf8.EncodeRune(buf[k:], u1)
	return string(buf[:k])
}

// AvatarGroup is a row of avatars that shows the first few and stands for
// the rest with Overflow, after them while more people are in it. Its
// overlap, rings and the overflow's shape are the app's, and assistive
// technology hears a group.
type AvatarGroup struct {
	// Limit is how many of its avatars show, 3 when 0 and none when
	// negative; the others make no views.
	Limit int
	// Total is how many people it stands for when the app passes only the
	// first; 0 is its children's number.
	Total int
	// Overflow stands for the people not shown; the app writes the count.
	Overflow core.Node
	// OverflowLabel is what assistive technology says of it; without it,
	// its content.
	OverflowLabel     string
	OverflowLabelFunc func() string
	OverflowClass     string
	OverflowStyle     core.Style
	Class             string
	Style             core.Style
	StyleFunc         func() core.Style
	Children          []core.Node
	Label             string
	LabelFunc         func() string
	TestID            string
	// OnLayout, OnFocusIn, OnFocusOut and Tooltip are its view's, as a core.View's.
	OnLayout              func(core.Bounds)
	OnFocusIn, OnFocusOut func()
	Tooltip               core.Node
}

// Render implements core.Node.
func (g AvatarGroup) Render(*core.Scope) core.Node {
	limit := g.Limit
	if limit == 0 {
		limit = 3
	}
	children := g.Children[:max(min(limit, len(g.Children)), 0)]
	total := g.Total
	if total <= 0 {
		total = len(g.Children)
	}
	children = slices.Clip(children)
	if total > len(children) && g.Overflow != nil {
		children = append(children, core.View{Accessible: g.OverflowLabel != "" || g.OverflowLabelFunc != nil, Label: g.OverflowLabel, LabelFunc: g.OverflowLabelFunc,
			Class: g.OverflowClass, Style: g.OverflowStyle, Children: []core.Node{g.Overflow}})
	}
	return core.View{Class: g.Class, Style: g.Style, StyleFunc: g.StyleFunc, Role: core.RoleGroup, Label: g.Label, LabelFunc: g.LabelFunc, TestID: g.TestID, OnLayout: g.OnLayout, OnFocusIn: g.OnFocusIn, OnFocusOut: g.OnFocusOut, Tooltip: g.Tooltip,
		Children: children}
}
