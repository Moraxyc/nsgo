package core

import (
	"cmp"
	"math"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// Tailwind CSS classes (`flex-row gap-4 p-4 bg-white dark:bg-zinc-900`), ported from NSH's nsh-core tailwind module: class strings are parsed into cached rules, and a node resolves them for its environment and states. Utilities and variants mean what they mean in Tailwind CSS 4; what has no native meaning is an unknown class.
//
// Later utilities win over earlier ones; variant rules apply after plain
// ones in Tailwind's variant order; important ones (`!p-4`, `p-4!`) after
// the inline style. A node's style is its classes', then its Style over
// them.

// Class states a variant can need, as NSH's tailwind::state.
const (
	classPressed uint16 = 1 << iota
	classHovered
	classFocused
	classDisabled
	classSelected
	classChecked
	classIndeterminate
	classFocusWithin
	classAriaBusy
	classAriaChecked
	classExpanded
	classAriaPressed
	classAriaSelected
	classFocusVisible
	classAriaInvalid
)

// classStates are the class states in the order of StateStyles.slots.
var classStates = [stateCount]uint16{classChecked, classIndeterminate, classSelected, classFocusWithin, classHovered,
	classFocused, classFocusVisible, classPressed, classAriaBusy, classAriaChecked, classExpanded, classAriaInvalid, classAriaPressed,
	classAriaSelected, classDisabled}

// classVariantOf returns the state bit and rank for a state variant name,
// including group-* and peer-*.
func classVariantOf(name string) (struct{ bit, order uint16 }, bool) {
	switch name {
	case "checked":
		return struct{ bit, order uint16 }{classChecked, rankChecked}, true
	case "indeterminate":
		return struct{ bit, order uint16 }{classIndeterminate, rankIndeterminate}, true
	case "selected":
		return struct{ bit, order uint16 }{classSelected, rankSelected}, true
	case "focus-within":
		return struct{ bit, order uint16 }{classFocusWithin, rankFocusWithin}, true
	case "hover":
		return struct{ bit, order uint16 }{classHovered, rankHover}, true
	case "focus":
		return struct{ bit, order uint16 }{classFocused, rankFocus}, true
	case "focus-visible":
		return struct{ bit, order uint16 }{classFocusVisible, rankFocusVisible}, true
	case "active":
		return struct{ bit, order uint16 }{classPressed, rankActive}, true
	case "disabled":
		return struct{ bit, order uint16 }{classDisabled, rankDisabled}, true
	case "aria-busy":
		return struct{ bit, order uint16 }{classAriaBusy, rankAriaBusy}, true
	case "aria-checked":
		return struct{ bit, order uint16 }{classAriaChecked, rankAriaChecked}, true
	case "aria-expanded":
		return struct{ bit, order uint16 }{classExpanded, rankAriaExpanded}, true
	case "aria-invalid":
		return struct{ bit, order uint16 }{classAriaInvalid, rankAriaInvalid}, true
	case "aria-pressed":
		return struct{ bit, order uint16 }{classAriaPressed, rankAriaPressed}, true
	case "aria-selected":
		return struct{ bit, order uint16 }{classAriaSelected, rankAriaSelected}, true
	}
	return struct{ bit, order uint16 }{}, false
}

// Positions among siblings: first:, last:, odd:, even:, only:.
const (
	positionFirst uint8 = 1 << iota
	positionLast
	positionOdd
	positionEven
	positionOnly
)

// Pointer media feature conditions: pointer-fine:, pointer-coarse:.
const (
	condPointerFine uint8 = 1 << iota
	condPointerCoarse
)

// tri is a condition on a boolean: either, true or false.
type tri int8

const (
	either tri = iota
	yes
	no
)

func (t tri) holds(v bool) bool { return t == either || (t == yes) == v }

// classCond is when a rule applies: all of it must hold.
type classCond struct {
	dark, landscape, rtl, reduceMotion, increaseContrast tri
	minWidth, maxWidth                                   Points // 0: none
	platform                                             OS     // "": any
	pointer                                              uint8  // condPointer* bitmask; 0: any
	states, notStates                                    uint16
	data                                                 string // data-*:'s name
	group                                                *classGroup
	peers                                                []classPeer
	has                                                  []*classSelector
	position                                             uint8
	placeholder, selection                               bool
	// container is the @container a query reads ("" the nearest), when
	// hasContainer; containerMin and containerMax are its widths (0: none).
	container                  string
	hasContainer               bool
	containerMin, containerMax Points
}

// classGroup is a group-* variant: the states of the nearest group named
// name ("" any).
type classGroup struct {
	name   string
	states uint16
	data   string
}

// classPeer is one peer-* condition on a preceding sibling with the marker name.
type classPeer struct {
	name              string
	states, notStates uint16
	data              string
}

// classKey is a variant's place in Tailwind's variant order.
type classKey struct {
	order uint16
	value int64 // a breakpoint's, or a group's inner variant
	name  string
}

func (a classKey) compare(b classKey) int {
	if c := cmp.Compare(a.order, b.order); c != 0 {
		return c
	}
	if c := cmp.Compare(a.value, b.value); c != 0 {
		return c
	}
	return strings.Compare(a.name, b.name)
}

// classRank orders rules as Tailwind sorts them by their variants: the
// highest variant decides, then the next; plain utilities come first.
// Up to two variants (e.g. dark:hover:) are stored inline without allocating.
type classRank struct {
	n      uint8
	inline [2]classKey
	extra  []classKey // used when n > 2; highest first
}

func (r *classRank) len() int {
	if r.n <= 2 {
		return int(r.n)
	}
	return len(r.extra)
}

func (r *classRank) slice() []classKey {
	if r.n <= 2 {
		return r.inline[:r.n]
	}
	return r.extra
}

func (r *classRank) add(k classKey) {
	switch r.n {
	case 0:
		r.inline[0] = k
		r.n = 1
		return
	case 1:
		c := k.compare(r.inline[0])
		if c == 0 {
			return
		}
		if c > 0 {
			r.inline[1] = r.inline[0]
			r.inline[0] = k
		} else {
			r.inline[1] = k
		}
		r.n = 2
		return
	case 2:
		c0 := k.compare(r.inline[0])
		if c0 == 0 {
			return
		}
		c1 := k.compare(r.inline[1])
		if c1 == 0 {
			return
		}
		r.extra = make([]classKey, 3)
		if c0 > 0 {
			r.extra[0], r.extra[1], r.extra[2] = k, r.inline[0], r.inline[1]
		} else if c1 > 0 {
			r.extra[0], r.extra[1], r.extra[2] = r.inline[0], k, r.inline[1]
		} else {
			r.extra[0], r.extra[1], r.extra[2] = r.inline[0], r.inline[1], k
		}
		r.n = 3
		return
	}
	i, found := slices.BinarySearchFunc(r.extra, k, func(a, b classKey) int { return b.compare(a) })
	if !found {
		r.extra = slices.Insert(r.extra, i, k)
	}
}

func (a classRank) compare(b classRank) int {
	as, bs := a.slice(), b.slice()
	for i := range min(len(as), len(bs)) {
		if c := as[i].compare(bs[i]); c != 0 {
			return c
		}
	}
	return cmp.Compare(len(as), len(bs))
}

// The places of the variants in Tailwind's order.
const (
	rankGroup         = 1
	rankPeer          = 2
	rankSelection     = 10
	rankPlaceholder   = 11
	rankFirst         = 20
	rankLast          = 21
	rankOnly          = 22
	rankOdd           = 23
	rankEven          = 24
	rankChecked       = 30
	rankIndeterminate = 31
	rankSelected      = 32
	rankFocusWithin   = 33
	rankHover         = 34
	rankFocus         = 35
	rankFocusVisible  = 36
	rankActive        = 37
	rankEnabled       = 38
	rankDisabled      = 39
	rankAriaBusy      = 40
	rankAriaChecked   = 41
	rankAriaExpanded  = 42
	rankAriaInvalid   = 43
	rankAriaPressed   = 44
	rankAriaSelected  = 45
	rankData          = 46
	rankHas           = 47
	rankMotionSafe    = 48
	rankMotionReduce  = 49
	rankContrastMore  = 50
	rankMax           = 51
	rankMin           = 52
	// Container queries, which Tailwind registers after the breakpoints:
	// @max-* widest first, then @* and @min-* narrowest first.
	rankContainerMax  = 53
	rankContainerMin  = 54
	rankPortrait      = 60
	rankLandscape     = 61
	rankLTR           = 62
	rankRTL           = 63
	rankDark          = 64
	rankPointerCoarse = 65
	rankPointerFine   = 66
	rankIOS           = 70
	rankAndroid       = 71
	rankWeb           = 72
	rankArbitrary     = 100
)

// classDecl is what a utility sets.
type classDecl func(s *Style, p *classProps, env *classEnv)

// classProps are what classes set that is not a field of one style: the
// view's props, which an explicit prop wins over, and the parts several
// utilities build one field from.
type classProps struct {
	// spaceX and spaceY are space-x-* and space-y-*: the margins the view
	// gives its children but the last.
	spaceX, spaceY Points
	// spaceImportant is set for space-*!, which wins over margins.
	spaceImportant       bool
	hasSpaceX, hasSpaceY bool
	reverseX, reverseY   bool

	// The parts of one style's shadows, filters, gradient and tracking.
	ringWidth          Points
	ringColor          Color
	hasRing, ringInset bool
	// insetRingWidth is inset-ring-*'s, inside the view's edge.
	insetRingWidth Points
	insetRingColor Color
	hasInsetRing   bool
	// flexRow is set by flex: a row unless a direction is set.
	flexRow bool
	// shadowAlpha is shadow-*/n's: the alpha every layer takes, of its
	// color; dropAlpha and textShadowAlpha the same for drop and text
	// shadows. 0 keeps the layers' own.
	shadowAlpha, dropAlpha, textShadowAlpha float32
	// dropColor is drop-shadow-<color>'s.
	dropColor Color
	// outlineStyle is outline-solid's and the like, whatever their place.
	outlineStyle BorderStyle
	// leading is set by leading-*, which wins over a text size's own
	// line height, as Tailwind's var(--tw-leading) does.
	leading bool
	// state is set on a state's props: what it leaves unset is the
	// view's.
	state            bool
	shadows          []BoxShadow
	hasShadow        bool
	shadowColor      Color
	insetShadows     []BoxShadow
	insetShadowColor Color
	// ringOffset is ring-offset-*'s width, a solid band of
	// ringOffsetColor (white without one) between the view and its ring.
	ringOffset      Points
	ringOffsetColor Color
	// textShadow is text-shadow-*'s, textShadowColor its color.
	textShadow      *BoxShadow
	textShadowColor Color
	filters         []filterPart
	backdrop        []filterPart
	gradient        gradientParts
	trackingEm      float32
	hasTracking     bool
}

// resolveCurrent resolves currentColor expressions in s and p against s.Color
// when s itself sets a concrete text color. When s inherits its text color,
// deferred colors stay packed in Color fields until the view resolves against
// its inherited text color.
func (p *classProps) resolveCurrent(s *Style) {
	if s.Color == CurrentColor {
		s.Color = 0
	}
	text := s.Color
	if text == 0 || text.IsDeferred() {
		return
	}
	resolveField := func(c *Color) {
		if !c.IsDeferred() || driver.ColorUsesPalette(*c) {
			return
		}
		*c = SetColor(driver.ResolveColor(*c, text, nil))
	}
	if s.hasDeferredColorFields() {
		resolveField(&s.Background)
		resolveField(&s.BorderColor)
		resolveField(&s.BorderColors.Top)
		resolveField(&s.BorderColors.Right)
		resolveField(&s.BorderColors.Bottom)
		resolveField(&s.BorderColors.Left)
		resolveField(&s.OutlineColor)
		resolveField(&s.ShadowColor)
		resolveField(&s.TintColor)
		resolveField(&s.TextDecorationColor)
		resolveField(&s.TextShadowColor)
		resolveField(&s.SelectionColor)
		resolveField(&s.CaretColor)
		resolveField(&s.PlaceholderColor)
	}
	resolveProp := func(c *Color, preserveZero bool) {
		if !c.IsDeferred() || driver.ColorUsesPalette(*c) {
			return
		}
		r := driver.ResolveColor(*c, text, nil)
		if !preserveZero {
			r = SetColor(r)
		}
		*c = r
	}
	resolveProp(&p.ringColor, false)
	resolveProp(&p.insetRingColor, false)
	resolveProp(&p.shadowColor, false)
	resolveProp(&p.insetShadowColor, false)
	resolveProp(&p.ringOffsetColor, false)
	resolveProp(&p.textShadowColor, false)
	resolveProp(&p.dropColor, false)
	resolveProp(&p.gradient.from.color, true)
	resolveProp(&p.gradient.via.color, true)
	resolveProp(&p.gradient.to.color, true)
}

// filterPart is one filter function a utility sets.
type filterPart struct {
	kind   FilterKind
	amount float32
	shadow BoxShadow
}

// filter sets a filter function, replacing one of its kind.
func (p *classProps) filter(kind FilterKind, amount float32, backdrop bool) {
	list := &p.filters
	if backdrop {
		list = &p.backdrop
	}
	for i := range *list {
		if (*list)[i].kind == kind {
			(*list)[i].amount = amount
			return
		}
	}
	*list = append(*list, filterPart{kind: kind, amount: amount})
}

// gradientParts are bg-linear-to-*, from-*, via-* and to-*.
type gradientParts struct {
	kind          GradientKind
	angle         float32
	corner        GradientCorner
	set, none     bool
	from, via, to gradientStop
	// arbitrary is set by an arbitrary angle: bg-linear-[25deg].
	arbitrary bool
}

type gradientStop struct {
	color Color
	at    Length
	set   bool
	// legacy is set by an arbitrary color CSS mixes in sRGB: #f00, rgb().
	legacy bool
}

// inherit fills what a state's gradient leaves unset with the view's: a
// state that changes one stop keeps the rest.
func (g *gradientParts) inherit(base gradientParts) {
	if !g.from.set && !g.via.set && !g.to.set || g.set || g.none {
		return
	}
	kind, from, via, to := base, g.from, g.via, g.to
	*g = kind
	for _, st := range []struct{ dst, src *gradientStop }{{&g.from, &from}, {&g.via, &via}, {&g.to, &to}} {
		if st.src.set {
			*st.dst = *st.src
		} else if st.src.at != (Length{}) {
			st.dst.at = st.src.at
		}
	}
}

// filterOrder is the order Tailwind applies filter functions in.
var filterOrder = []FilterKind{FilterBlur, FilterBrightness, FilterContrast, FilterDropShadow, FilterGrayscale,
	FilterHueRotate, FilterInvert, FilterSaturate, FilterSepia, FilterOpacity}

// finish builds the fields of s that several utilities make: its
// shadows (rings under shadows), filters, gradient and letter spacing.
func (p *classProps) finish(s *Style) {
	// tint gives a shadow layer color c, alpha too, as Tailwind's
	// --tw-shadow-color does, at alpha when a size's modifier sets one.
	tint := func(sh BoxShadow, c Color, alpha float32) BoxShadow {
		switch {
		case c != 0 && alpha > 0:
			sh.Color = withAlpha(c, alpha)
		case c != 0:
			sh.Color = c
		case alpha > 0:
			if sh.Color.IsDeferred() {
				sh.Color = sh.Color.Faded(alpha)
			} else {
				sh.Color = withAlpha(sh.Color|0xff, alpha)
			}
		}
		return sh
	}
	ringColor := func(c Color) Color {
		if c != 0 {
			return c
		}
		if s.Color != 0 && !s.Color.IsDeferred() {
			return s.Color
		}
		return CurrentColor
	}
	if p.flexRow && s.Direction == 0 {
		s.Direction = Row
	}
	switch {
	case p.outlineStyle == BorderNone:
		s.OutlineWidth, s.OutlineStyle = 0, BorderNone
	case p.outlineStyle != 0:
		s.OutlineStyle = p.outlineStyle
		if s.OutlineWidth == 0 && !p.state {
			// A style alone is CSS's initial medium width.
			s.OutlineWidth = 3
		}
	case s.OutlineWidth != 0 && !p.state:
		s.OutlineStyle = BorderSolid
	}
	p.resolveCurrent(s)
	if p.hasRing || p.hasShadow || p.insetShadows != nil || p.hasInsetRing {
		capN := len(p.insetShadows) + len(p.shadows)
		if p.hasInsetRing {
			capN++
		}
		if p.hasRing {
			capN++
			if p.ringOffset > 0 && !p.ringInset {
				capN++
			}
		}
		out := make([]BoxShadow, 0, capN)
		for _, sh := range p.insetShadows {
			out = append(out, tint(sh, p.insetShadowColor, 0))
		}
		if p.hasInsetRing {
			out = append(out, BoxShadow{Spread: p.insetRingWidth, Color: ringColor(p.insetRingColor), Inset: true})
		}
		if p.hasRing {
			c := ringColor(p.ringColor)
			if p.ringOffset > 0 && !p.ringInset {
				oc := p.ringOffsetColor
				if oc == 0 {
					oc = RGB(0xffffff)
				}
				out = append(out, BoxShadow{Spread: p.ringOffset, Color: oc})
			}
			spread := p.ringWidth
			if !p.ringInset {
				spread += p.ringOffset
			}
			out = append(out, BoxShadow{Spread: spread, Color: c, Inset: p.ringInset})
		}
		for _, sh := range p.shadows {
			out = append(out, tint(sh, p.shadowColor, p.shadowAlpha))
		}
		s.Shadows = out
	}
	if sh := p.textShadow; sh != nil {
		t := tint(*sh, p.textShadowColor, p.textShadowAlpha)
		s.TextShadowColor = t.Color
		s.TextShadowOffset, s.TextShadowRadius = t.Offset, t.Blur
	}
	build := func(parts []filterPart) []Filter {
		var out []Filter
		for _, k := range filterOrder {
			for _, f := range parts {
				if f.kind == k {
					sh := f.shadow
					if k == FilterDropShadow {
						sh = tint(sh, p.dropColor, p.dropAlpha)
					}
					out = append(out, Filter{Kind: f.kind, Amount: f.amount, Shadow: sh})
				}
			}
		}
		return out
	}
	if p.filters != nil {
		s.Filters = build(p.filters)
	}
	if p.backdrop != nil {
		s.BackdropFilters = build(p.backdrop)
	}
	if g := p.gradient; g.none {
		s.Gradients = []Gradient{}
	} else if g.set && (g.from.set || g.via.set || g.to.set) {
		// Tailwind's stops: from, via, to; a missing end is transparent
		// of the other's color.
		transparentOf := func(c Color) Color {
			if c.IsDeferred() {
				return c.Faded(0)
			}
			return Color(uint32(c) &^ 0xff)
		}
		from, to := g.from, g.to
		if !from.set {
			from.color = transparentOf(to.color)
		}
		if !to.set {
			to.color = transparentOf(from.color)
			if g.via.set {
				to.color = transparentOf(g.via.color)
			}
		}
		stops := []ColorStop{{Color: from.color, At: cmpOr(from.at, Pct(0))}}
		if g.via.set {
			stops = append(stops, ColorStop{Color: g.via.color, At: cmpOr(g.via.at, Pct(50))})
		}
		stops = append(stops, ColorStop{Color: to.color, At: cmpOr(to.at, Pct(100))})
		gr := Gradient{Kind: g.kind, Angle: g.angle, ToCorner: g.corner, Stops: stops}
		// Tailwind writes in oklab but at an arbitrary angle, where CSS
		// mixes legacy colors in sRGB.
		if g.arbitrary && (!g.from.set || g.from.legacy) && (!g.via.set || g.via.legacy) && (!g.to.set || g.to.legacy) {
			gr.Space = ColorSpaceSRGB
		}
		s.Gradients = []Gradient{gr}
	}
	if p.hasTracking {
		s.LetterSpacing = Points(p.trackingEm) * cmpOr(s.FontSize, DefaultFontSize)
	}
}

type classRule struct {
	cond      classCond
	decl      classDecl
	rank      classRank
	important bool
	relations []classRelation
	// resolvedState preserves state backgrounds when relational matching has already evaluated the state on its originating element.
	resolvedState bool
}

// Each arbitrary variant selects from the preceding variant's target. Its condition belongs to that preceding target, not the final one.
type classRelation struct {
	selector  *classSelector
	condition classCond
}

// classList is a parsed class string.
type classList struct {
	tw    *tailwindTheme
	theme *Theme
	// tokens is the host token set the string was parsed with.
	tokens uint64
	class  string
	// plain holds variant-free, non-important rules in source order. They always
	// precede all rules in rules (which carry variants, !important, or relations).
	plain []classDecl
	rules []classRule
	// env is set when the rules depend on the environment: the
	// appearance, the window, the direction, the platform, the pointer,
	// the motion or contrast setting or the theme's colors.
	env bool
	// stepTokens is set when the rules include a named radius or text step
	// (rounded-md, text-sm) that reads theme/host tokens when present.
	stepTokens bool
	// positional is set when they depend on the node's place among its
	// siblings.
	positional bool
	// groups are the groups the view is: "" for `group`, item for
	// `group/item`.
	groups []string
	peers  []string
	// peerDependent is set when rules follow preceding siblings.
	peerDependent bool
	unknown       []string
	// hasImportant is set when any rule carries the ! important modifier.
	hasImportant bool
	// hasStates is set when any rule targets a state, data, or group slot.
	hasStates bool
	// spacing is set when the view gives its children margins.
	spacing    bool
	relational bool
	// relationScope is how far the list's selectors reach: 0 its own subtree, 1 its parent's, 2 the whole tree (relationScope).
	relationScope uint8
	// watch is the states the rules read of the view itself once matched, reach those they read of the views their selectors reach.
	watch, reach uint16
	// containers are the containers the view is: "" for `@container`,
	// side for `@container/side`.
	containers []string
	// container is set when rules read an ancestor container's width.
	container bool
}

// classEnv is what a node's classes are resolved for.
type classEnv struct {
	dark, contrast bool
	window         Size
	rtl            bool
	reduce         bool
	os             OS
	pointer        Pointer
	position       uint8
	palette        *Palette
	tw             *tailwindTheme
	// theme gives the tokens classes name as variables: rounded-(--radius).
	theme *Theme
	// hostColors are the host's tokens, whose names classes know as the theme's.
	hostColors hostColors
	// fontSize is what em-based utilities (tracking-*) measure against.
	fontSize Points
	// peer matches a preceding sibling; nil when resolving outside a tree.
	peer func(classPeer) bool
	has  func(*classSelector) bool
	// container returns the content width of the nearest ancestor
	// container named name ("" any), false without one; nil outside a
	// tree.
	container func(name string) (Points, bool)
}

// classSource is a class string, its subtree's themes and the host token set over them.
type classSource struct {
	tw     *tailwindTheme
	theme  *Theme
	tokens uint64
	class  string
}

// parsedFor reports whether l was parsed for env's themes and host tokens.
func (l *classList) parsedFor(env *classEnv) bool {
	return l.tw == env.tw && l.theme == env.theme && l.tokens == env.hostColors.id
}

// parseClasses parses a class string for Tailwind's default theme.
func parseClasses(s string) *classList { return defaultTailwindTheme().parse(s) }

// UnknownClasses returns the classes of s that are no utility of
// Tailwind's default theme, in order: what an element would log and
// ignore. A tool checks classes written for it with it before they draw.
func UnknownClasses(s string) []string { return slices.Clone(parseClasses(s).unknown) }

// parseClasses caches a class string on its graph, with the color names of env's theme and of the host's tokens. A theme is read-only after SetTheme.
func (rt *runtime) parseClasses(env *classEnv, s string) *classList {
	if !tailwindEnabled {
		return nil
	}
	t := env.theme.tailwind()
	key := classSource{t, env.theme, env.hostColors.id, s}
	if l, ok := rt.classCache.Get(key); ok {
		return l
	}
	l := t.parseFor(s, env.theme, env.hostColors)
	rt.classCache.Put(key, l)
	return l
}

func (t *tailwindTheme) parse(s string) *classList {
	return t.parseFor(s, &defaultThemeTemplate, hostColors{})
}

func (t *tailwindTheme) parseFor(s string, theme *Theme, host hostColors) *classList {
	parser := *t
	parser.palette, parser.hostColors = theme, host
	l := &classList{tw: t, theme: theme, tokens: host.id, class: s}
	if s != "" {
		l.plain = make([]classDecl, 0, strings.Count(s, " ")+1)
	}
	for i := 0; i < len(s); {
		b := s[i]
		if b == ' ' || b == '\t' || b == '\n' || b == '\r' || b == '\v' || b == '\f' {
			i++
			continue
		}
		if b >= utf8.RuneSelf {
			r, sz := utf8.DecodeRuneInString(s[i:])
			if unicode.IsSpace(r) {
				i += sz
				continue
			}
		}
		start := i
		for i < len(s) {
			b = s[i]
			if b == ' ' || b == '\t' || b == '\n' || b == '\r' || b == '\v' || b == '\f' {
				break
			}
			if b >= utf8.RuneSelf {
				r, sz := utf8.DecodeRuneInString(s[i:])
				if unicode.IsSpace(r) {
					break
				}
				i += sz
				continue
			}
			i++
		}
		token := s[start:i]
		if !parser.parseToken(l, token) {
			l.unknown = append(l.unknown, token)
		}
	}
	// Stable: equal ranks keep the order of the string.
	// Plain rules (no variants, not important) always precede variant/important rules.
	if len(l.rules) > 1 {
		slices.SortStableFunc(l.rules, func(a, b classRule) int {
			if a.important != b.important {
				if a.important {
					return 1
				}
				return -1
			}
			return a.rank.compare(b.rank)
		})
	}
	return l
}

// splitVariants splits a token at the colons outside brackets: the
// variants, then the utility.
func splitVariants(token string) []string {
	return splitVariantsInto(token, nil)
}

func splitVariantsInto(token string, parts []string) []string {
	depth, start := 0, 0
	var quote byte
	for i := 0; i < len(token); i++ {
		c := token[i]
		if quote != 0 {
			if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '\'', '"':
			quote = c
		case '[', '(':
			depth++
		case ']', ')':
			depth--
		case ':':
			if depth == 0 {
				parts = append(parts, token[start:i])
				start = i + 1
			}
		}
	}
	return append(parts, token[start:])
}

func (t *tailwindTheme) parseToken(l *classList, token string) bool {
	var utility string
	var variants []string
	var vbuf [6]string
	if strings.IndexByte(token, ':') < 0 {
		utility = token
	} else {
		parts := splitVariantsInto(token, vbuf[:0])
		utility, variants = parts[len(parts)-1], parts[:len(parts)-1]
	}
	important := false
	if u, ok := strings.CutPrefix(utility, "!"); ok {
		utility, important = u, true
	} else if u, ok := strings.CutSuffix(utility, "!"); ok {
		utility, important = u, true
	}
	if len(variants) == 0 {
		if utility == "peer" {
			l.peers = append(l.peers, "")
			return true
		}
		if name, ok := strings.CutPrefix(utility, "peer/"); ok && name != "" {
			l.peers = append(l.peers, name)
			return true
		}
		if utility == "group" {
			l.groups = append(l.groups, "")
			return true
		}
		if name, ok := strings.CutPrefix(utility, "group/"); ok {
			l.groups = append(l.groups, name)
			return true
		}
		if utility == "@container" {
			l.containers = append(l.containers, "")
			return true
		}
		if name, ok := strings.CutPrefix(utility, "@container/"); ok && name != "" {
			l.containers = append(l.containers, name)
			return true
		}
	}
	var cond classCond
	var rank classRank
	var relations []classRelation
	for _, v := range variants {
		if selector, arbitraryVariant := arbitrary(v); arbitraryVariant {
			if cond.placeholder || cond.selection {
				return false
			}
			if !strings.Contains(selector, "&") {
				selector = "&:is(" + selector + ")"
			}
			s, ok := parseClassSelector(selector, false)
			if !ok {
				return false
			}
			for _, steps := range s.choices {
				anchors := 0
				for _, step := range steps {
					if step.part.anchor {
						anchors++
					}
				}
				if anchors != 1 {
					return false
				}
			}
			relations = append(relations, classRelation{s, cond})
			cond = classCond{}
			rank.add(classKey{order: rankArbitrary, name: selector})
			continue
		}
		k, ok := t.variant(v, &cond)
		if !ok {
			return false
		}
		rank.add(k)
	}
	if ignoredUtility(utility) {
		return true
	}
	t.sawStep = false
	decl, env := t.utility(utility)
	step := t.sawStep
	t.sawStep = false
	if decl == nil {
		return false
	}
	if len(variants) == 0 && !important {
		l.plain = append(l.plain, decl)
		l.env = l.env || env
		l.stepTokens = l.stepTokens || step
		l.spacing = l.spacing || strings.HasPrefix(strings.TrimPrefix(utility, "-"), "space-")
		return true
	}
	if (cond.placeholder || cond.selection) && !colorOnly(utility, cond.placeholder) {
		return false
	}
	if important {
		l.hasImportant = true
	}
	if cond.states != 0 || cond.data != "" || cond.group != nil {
		l.hasStates = true
	}
	l.rules = append(l.rules, classRule{cond: cond, decl: decl, rank: rank, important: important, relations: relations})
	// The states a rule reads of the view with the classes are its own; the others are read of views its selectors reach.
	own := &cond
	if len(relations) > 0 {
		own = &relations[0].condition
		l.reach |= cond.watch()
		for i, relation := range relations {
			l.reach |= relation.selector.watch
			if i > 0 {
				l.reach |= relation.condition.watch()
			}
		}
	}
	l.watch |= own.states | own.notStates
	for _, sel := range own.has {
		l.reach |= sel.watch
	}
	if len(relations) > 0 || len(cond.has) > 0 {
		l.relational, l.env = true, true
		for _, sel := range cond.has {
			l.relationScope = max(l.relationScope, sel.scopeMode())
		}
		for _, relation := range relations {
			l.relationScope = max(l.relationScope, relation.selector.scopeMode())
			for _, sel := range relation.condition.has {
				l.relationScope = max(l.relationScope, sel.scopeMode())
			}
		}
	}
	l.env = l.env || env || cond.dark != either || cond.landscape != either || cond.rtl != either ||
		cond.reduceMotion != either || cond.increaseContrast != either || cond.minWidth != 0 || cond.maxWidth != 0 || cond.platform != "" || cond.pointer != 0
	l.stepTokens = l.stepTokens || step
	l.positional = l.positional || cond.position != 0
	l.container = l.container || cond.hasContainer || slices.ContainsFunc(relations, func(r classRelation) bool { return r.condition.hasContainer })
	l.peerDependent = l.peerDependent || len(cond.peers) > 0
	l.spacing = l.spacing || strings.HasPrefix(strings.TrimPrefix(utility, "-"), "space-")
	return true
}

// colorOnly reports whether a utility under placeholder: or selection:
// sets the one color the pseudo-element has: a placeholder's text color,
// a selection's background.
func colorOnly(u string, placeholder bool) bool {
	if placeholder {
		return strings.HasPrefix(u, "text-")
	}
	return strings.HasPrefix(u, "bg-")
}

// ignoredUtility reports utilities whose CSS is a rendering hint or what
// every native view already is: accepted, doing nothing.
func ignoredUtility(u string) bool {
	switch u {
	case "isolation-auto", "appearance-none", "appearance-auto",
		"will-change-auto", "will-change-scroll", "will-change-contents", "will-change-transform", "box-border":
		return true
	}
	_, ok := arbitrary(strings.TrimPrefix(u, "will-change-"))
	return ok && strings.HasPrefix(u, "will-change-")
}

// variant applies variant v to cond and returns its place.
func (t *tailwindTheme) variant(v string, c *classCond) (classKey, bool) {
	key := func(order uint16) (classKey, bool) { return classKey{order: order}, true }
	if inner, has := strings.CutPrefix(v, "has-"); has {
		selector, ok := arbitrary(inner)
		if !ok {
			if _, known := classVariantOf(inner); !known {
				return classKey{}, false
			}
			selector = ":" + inner
		}
		s, ok := parseClassSelector(selector, true)
		if !ok {
			return classKey{}, false
		}
		c.has = append(c.has, s)
		return classKey{order: rankHas, name: selector}, true
	}
	switch v {
	case "selection":
		c.selection = true
		return key(rankSelection)
	case "placeholder":
		c.placeholder = true
		return key(rankPlaceholder)
	case "first":
		c.position |= positionFirst
		return key(rankFirst)
	case "last":
		c.position |= positionLast
		return key(rankLast)
	case "only":
		c.position |= positionOnly
		return key(rankOnly)
	case "odd":
		c.position |= positionOdd
		return key(rankOdd)
	case "even":
		c.position |= positionEven
		return key(rankEven)
	case "enabled":
		c.notStates |= classDisabled
		return key(rankEnabled)
	case "motion-safe":
		c.reduceMotion = no
		return key(rankMotionSafe)
	case "motion-reduce":
		c.reduceMotion = yes
		return key(rankMotionReduce)
	case "contrast-more":
		c.increaseContrast = yes
		return key(rankContrastMore)
	case "portrait":
		c.landscape = no
		return key(rankPortrait)
	case "landscape":
		c.landscape = yes
		return key(rankLandscape)
	case "ltr":
		c.rtl = no
		return key(rankLTR)
	case "rtl":
		c.rtl = yes
		return key(rankRTL)
	case "dark":
		c.dark = yes
		return key(rankDark)
	case "pointer-coarse":
		c.pointer |= condPointerCoarse
		return key(rankPointerCoarse)
	case "pointer-fine":
		c.pointer |= condPointerFine
		return key(rankPointerFine)
	case "ios":
		c.platform = OSIOS
		return key(rankIOS)
	case "android":
		c.platform = OSAndroid
		return key(rankAndroid)
	case "web":
		c.platform = OSWeb
		return key(rankWeb)
	}
	if b, ok := classVariantOf(v); ok {
		c.states |= b.bit
		return key(b.order)
	}
	if name, ok := dataVariant(v); ok {
		c.data = name
		return classKey{order: rankData, name: name}, true
	}
	if rest, ok := strings.CutPrefix(v, "peer-"); ok {
		state, name, named := strings.Cut(rest, "/")
		if named && name == "" {
			return classKey{}, false
		}
		p := classPeer{name: name}
		order := uint16(rankEnabled)
		switch {
		case state == "enabled":
			p.notStates = classDisabled
		default:
			if b, ok := classVariantOf(state); ok {
				p.states, order = b.bit, b.order
			} else if data, ok := dataVariant(state); ok {
				p.data, order = data, rankData
			} else {
				return classKey{}, false
			}
		}
		c.peers = append(c.peers, p)
		return classKey{order: rankPeer, value: int64(order), name: name + "/" + p.data}, true
	}
	if rest, ok := strings.CutPrefix(v, "group-"); ok {
		state, name, _ := strings.Cut(rest, "/")
		b, known := classVariantOf(state)
		data, isData := dataVariant(state)
		if !known && !isData {
			return classKey{}, false
		}
		if c.group == nil {
			c.group = &classGroup{name: name}
		} else if c.group.name != name {
			return classKey{}, false
		}
		if isData {
			c.group.data = data
			return classKey{order: rankGroup, value: rankData, name: name + "/" + data}, true
		}
		c.group.states |= b.bit
		return classKey{order: rankGroup, value: int64(b.order), name: name}, true
	}
	if query, ok := strings.CutPrefix(v, "@"); ok {
		return t.containerVariant(query, c)
	}
	// Breakpoints: md:, max-md:, min-[600px]:, max-[600px]:.
	name, isMax := strings.CutPrefix(v, "max-")
	if !isMax {
		name = strings.TrimPrefix(v, "min-")
	}
	var width Points
	named := int64(0)
	if a, ok := arbitrary(name); ok {
		w, ok := t.length(a)
		if !ok {
			return classKey{}, false
		}
		width = w
	} else {
		// Tailwind sorts a theme's breakpoints, in rem, after arbitrary
		// ones, in px.
		named = 1 << 40
		i := slices.IndexFunc(t.breakpoints, func(b breakpoint) bool { return b.name == name })
		if i < 0 {
			return classKey{}, false
		}
		width = t.breakpoints[i].width
	}
	thousandths := int64(width * 1000)
	if isMax {
		if c.maxWidth == 0 || width < c.maxWidth {
			c.maxWidth = width
		}
		return classKey{order: rankMax, value: named - thousandths}, true
	}
	c.minWidth = max(c.minWidth, width)
	return classKey{order: rankMin, value: thousandths}, true
}

// containerVariant applies a container query without its @ (md, max-md,
// min-[480px], [480px], each with an optional /name), which holds against
// the content width of the nearest ancestor @container of that name.
func (t *tailwindTheme) containerVariant(query string, c *classCond) (classKey, bool) {
	// The name follows the last / outside the brackets: @[30rem]/main.
	name := ""
	if i := strings.LastIndexByte(query, '/'); i >= 0 && !strings.Contains(query[i:], "]") {
		query, name = query[:i], query[i+1:]
		if name == "" || strings.ContainsAny(name, "[]") {
			return classKey{}, false
		}
	}
	// One container a rule: @md/a:@max-lg/b: cannot hold at once.
	if c.hasContainer && c.container != name {
		return classKey{}, false
	}
	size, isMax := strings.CutPrefix(query, "max-")
	if !isMax {
		size = strings.TrimPrefix(query, "min-")
	}
	var width Points
	named := int64(0)
	if a, ok := arbitrary(size); ok {
		w, ok := t.length(a)
		if !ok {
			return classKey{}, false
		}
		width = w
	} else {
		w, ok := t.containers[size]
		if !ok {
			return classKey{}, false
		}
		width, named = w, 1<<40
	}
	c.container, c.hasContainer = name, true
	thousandths := int64(width * 1000)
	if isMax {
		if c.containerMax == 0 || width < c.containerMax {
			c.containerMax = width
		}
		return classKey{order: rankContainerMax, value: named - thousandths, name: name}, true
	}
	c.containerMin = max(c.containerMin, width)
	return classKey{order: rankContainerMin, value: thousandths, name: name}, true
}

// dataVariant reads data-<name>: Tailwind's boolean form, of lower case
// letters, digits and dashes.
func dataVariant(v string) (string, bool) {
	name, ok := strings.CutPrefix(v, "data-")
	if !ok || name == "" {
		return "", false
	}
	for _, c := range name {
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-') {
			return "", false
		}
	}
	return name, true
}

// arbitrary returns the value of `[value]`, underscores as spaces.
func arbitrary(s string) (string, bool) {
	if v, ok := strings.CutPrefix(s, "["); ok {
		if v, ok := strings.CutSuffix(v, "]"); ok && v != "" {
			return strings.ReplaceAll(v, "_", " "), true
		}
	}
	return "", false
}

// length reads a CSS length as points: px, rem and em (of the theme's
// rem), pt, or 0.
func (t *tailwindTheme) length(s string) (Points, bool) {
	s = strings.TrimSpace(s)
	scale := float64(1)
	switch {
	case strings.HasSuffix(s, "px"):
		s = s[:len(s)-2]
	case strings.HasSuffix(s, "rem"):
		s, scale = s[:len(s)-3], float64(t.rem)
	case strings.HasSuffix(s, "em"):
		s, scale = s[:len(s)-2], float64(t.rem)
	case strings.HasSuffix(s, "pt"):
		s, scale = s[:len(s)-2], 4.0/3
	default:
		// A length needs a unit, as in CSS, but for 0.
		if s != "0" {
			return 0, false
		}
	}
	f, err := strconv.ParseFloat(s, 32)
	if err != nil || math.IsInf(f, 0) || math.IsNaN(f) {
		return 0, false
	}
	p := Points(f * scale)
	if !isFinite32(float32(p)) {
		return 0, false
	}
	return p, true
}

// matches reports whether cond's environment holds in env.
func (c *classCond) matches(env *classEnv) bool {
	for _, p := range c.peers {
		if env.peer == nil || !env.peer(p) {
			return false
		}
	}
	for _, s := range c.has {
		if env.has == nil || !env.has(s) {
			return false
		}
	}
	if c.hasContainer {
		// As CSS: without such a container the query does not hold.
		if env.container == nil {
			return false
		}
		w, ok := env.container(c.container)
		if !ok || c.containerMin != 0 && w < c.containerMin || c.containerMax != 0 && w >= c.containerMax {
			return false
		}
	}
	w := env.window
	return c.dark.holds(env.dark) && c.rtl.holds(env.rtl) && c.reduceMotion.holds(env.reduce) && c.increaseContrast.holds(env.contrast) &&
		c.landscape.holds(w.Width > w.Height) && (c.minWidth == 0 || w.Width >= c.minWidth) &&
		(c.maxWidth == 0 || w.Width < c.maxWidth) && (c.platform == "" || c.platform == env.os) &&
		c.matchesPointer(env.pointer) && env.position&c.position == c.position
}

func (c *classCond) matchesPointer(p Pointer) bool {
	switch c.pointer {
	case 0:
		return true
	case condPointerFine:
		return p == PointerFine
	case condPointerCoarse:
		return p == PointerCoarse
	default:
		// Contradictory pointer variants (e.g. pointer-fine:pointer-coarse:).
		return false
	}
}

// resolve returns the style the classes give a node in env, the styles
// of states in its state fields, then what important classes give, and
// the props they set.
func (l *classList) resolve(env *classEnv) (normal, important Style, p classProps) {
	var normalProps, importantProps classProps
	p = l.resolveInto(env, &normal, &important, &normalProps, &importantProps)
	return normal, important, p
}

type statePropsEntry struct {
	s *Style
	p classProps
}

type classStateScratch struct {
	buf    [4]statePropsEntry
	styles [4]Style
	used   int
}

var classStateScratchPool = sync.Pool{New: func() any { return &classStateScratch{} }}

func (sc *classStateScratch) release() {
	if sc == nil {
		return
	}
	clear(sc.styles[:sc.used])
	sc.used = 0
	classStateScratchPool.Put(sc)
}

// resolveInto resolves l into caller-owned scratch styles and props so
// indirect rule declarations do not force local Styles to escape to the heap.
func (l *classList) resolveInto(env *classEnv, normal, important *Style, normalProps, importantProps *classProps) (p classProps) {
	p, _ = l.resolveIntoPooled(env, normal, important, normalProps, importantProps, false)
	return p
}

// resolveIntoPooled is resolveInto that, when reuseStateStyles is true and the
// caller interns normal/important immediately before calling release, borrows
// temporary state *Style slots from classStateScratchPool instead of heap-allocating.
func (l *classList) resolveIntoPooled(env *classEnv, normal, important *Style, normalProps, importantProps *classProps, reuseStateStyles bool) (p classProps, sc *classStateScratch) {
	if !tailwindEnabled {
		return
	}
	*normal = Style{}
	*normalProps = classProps{}
	for _, decl := range l.plain {
		decl(normal, normalProps, env)
	}
	if len(l.rules) == 0 {
		*important = Style{}
		*importantProps = classProps{}
		normalProps.finish(normal)
		return *normalProps, nil
	}
	*important = Style{}
	*importantProps = classProps{}
	if l.hasStates {
		sc = classStateScratchPool.Get().(*classStateScratch)
	}
	stateN := 0
	var allocState func() *Style
	if reuseStateStyles {
		allocState = func() *Style {
			if sc == nil {
				sc = classStateScratchPool.Get().(*classStateScratch)
			}
			if sc.used < len(sc.styles) {
				s := &sc.styles[sc.used]
				sc.used++
				*s = Style{}
				return s
			}
			return &Style{}
		}
	}
	var extraParts map[*Style]*classProps
	var extraOrder []*Style
	type stateFill struct{ background, gradient bool }
	var normalFill, importantFill stateFill
	var resolvedFills map[*Style]stateFill
	propsOf := func(s *Style) *classProps {
		if s == normal {
			return normalProps
		}
		if s == important {
			return importantProps
		}
		if sc == nil {
			sc = classStateScratchPool.Get().(*classStateScratch)
		}
		for i := range stateN {
			if sc.buf[i].s == s {
				return &sc.buf[i].p
			}
		}
		if stateN < len(sc.buf) {
			idx := stateN
			stateN++
			sc.buf[idx] = statePropsEntry{s: s, p: classProps{state: true}}
			return &sc.buf[idx].p
		}
		if extraParts == nil {
			extraParts = map[*Style]*classProps{}
		}
		if c := extraParts[s]; c != nil {
			return c
		}
		c := &classProps{state: true}
		extraParts[s] = c
		extraOrder = append(extraOrder, s)
		return c
	}
	for i := range l.rules {
		r := &l.rules[i]
		if len(r.relations) > 0 {
			continue
		}
		if !r.cond.matches(env) {
			continue
		}
		base := normal
		if r.important {
			base = important
		}
		target := base
		switch c := &r.cond; {
		case c.placeholder || c.selection:
			var s Style
			var sp classProps
			r.decl(&s, &sp, env)
			if c.placeholder {
				if s.Color != 0 {
					base.PlaceholderColor = s.Color
				}
			} else {
				if s.Background != 0 {
					base.SelectionColor = s.Background
				}
			}
			continue
		case c.group != nil:
			if base.GroupStyle == nil || base.GroupStyle.Name != c.group.name {
				gs := &GroupStyle{Name: c.group.name}
				if base.GroupStyle != nil {
					*gs = *base.GroupStyle
					gs.Name = c.group.name
				}
				base.GroupStyle = gs
			}
			target = stateStyleWith(c.group.states, c.group.data, base.GroupStyle.states(), allocState)
		case c.states != 0 || c.data != "":
			target = stateStyleWith(c.states, c.data, base.states(), allocState)
		}
		tp := propsOf(target)
		if r.resolvedState {
			var probe Style
			var pp classProps
			r.decl(&probe, &pp, env)
			bg := probe.hasBackground()
			grad := probe.Gradients != nil || pp.gradient != (gradientParts{})
			switch target {
			case normal:
				normalFill.background = normalFill.background || bg
				normalFill.gradient = normalFill.gradient || grad
			case important:
				importantFill.background = importantFill.background || bg
				importantFill.gradient = importantFill.gradient || grad
			default:
				if resolvedFills == nil {
					resolvedFills = map[*Style]stateFill{}
				}
				fill := resolvedFills[target]
				fill.background = fill.background || bg
				fill.gradient = fill.gradient || grad
				resolvedFills[target] = fill
			}
		}
		r.decl(target, tp, env)
	}
	normalProps.finish(normal)
	if normalFill.background && !normalFill.gradient {
		normal.Gradients = []Gradient{}
	}
	if l.hasImportant {
		importantProps.finish(important)
		if importantFill.background && !importantFill.gradient {
			important.Gradients = []Gradient{}
		}
	}
	for i := range stateN {
		s := sc.buf[i].s
		cp := &sc.buf[i].p
		cp.gradient.inherit(normalProps.gradient)
		cp.finish(s)
		if resolvedFills != nil {
			if fill := resolvedFills[s]; fill.background && !fill.gradient {
				s.Gradients = []Gradient{}
			}
		}
	}
	if sc != nil {
		clear(sc.buf[:stateN])
		if !reuseStateStyles || sc.used == 0 {
			classStateScratchPool.Put(sc)
			sc = nil
		}
	}
	for _, s := range extraOrder {
		cp := extraParts[s]
		cp.gradient.inherit(normalProps.gradient)
		cp.finish(s)
		if resolvedFills != nil {
			if fill := resolvedFills[s]; fill.background && !fill.gradient {
				s.Gradients = []Gradient{}
			}
		}
	}
	// A state's background shows over the view's gradient, as feedback:
	// the state hides it unless it has one of its own.
	if len(normal.Gradients) > 0 {
		for _, slot := range normal.states().slots {
			if st := *slot; st != nil && st.hasBackground() && st.Gradients == nil {
				st.Gradients = []Gradient{}
			}
		}
	}
	// The view's props: the important classes' over the others'.
	p = *normalProps
	// Important spacing wins over the children's own margins.
	if importantProps.hasSpaceX || importantProps.hasSpaceY {
		if importantProps.hasSpaceX {
			p.spaceX, p.hasSpaceX, p.reverseX = importantProps.spaceX, true, importantProps.reverseX || p.reverseX
		}
		if importantProps.hasSpaceY {
			p.spaceY, p.hasSpaceY, p.reverseY = importantProps.spaceY, true, importantProps.reverseY || p.reverseY
		}
		p.spaceImportant = true
	}
	return p, sc
}

// stateStyle returns the style of the state core merges last among
// states, made when missing: a rule needing several states applies in
// the one that decides. Disabled is merged after data, the others before.
func stateStyle(states uint16, data string, styles stateSet) *Style {
	return stateStyleWith(states, data, styles, nil)
}

func stateStyleWith(states uint16, data string, styles stateSet, alloc func() *Style) *Style {
	if states&classDisabled == 0 && data != "" {
		return styles.dataStyle(data)
	}
	for i := stateCount - 1; i >= 0; i-- {
		if states&classStates[i] != 0 {
			if *styles.slots[i] == nil {
				if alloc != nil {
					*styles.slots[i] = alloc()
				} else {
					*styles.slots[i] = &Style{}
				}
			}
			return *styles.slots[i]
		}
	}
	return styles.dataStyle(data)
}
