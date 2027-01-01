package core

import (
	"hash/maphash"
	"maps"
	"math"
	"slices"

	"github.com/nsgo-dev/nsgo/core/internal/parse"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/layout"
)

// Read-only sentinels shared by nodes whose fields are at their defaults so
// reads never nil-check and plain views allocate nothing extra.
var (
	zeroStyle        Style
	zeroViewProps    driver.ViewProps
	defaultTextProps = driver.ViewProps{Role: RoleText}
	defaultViewStyle = driver.DefaultViewStyle
	noHandlers       handlers
	zeroExtra        nodeExtra
)

const internCacheSize = 1024

type styleBucket struct {
	first *Style
	rest  []*Style
}

type mergedClassStyleKey struct {
	base, normal, important *Style
}

// styleIntern shares immutable *Style values across nodes in one engine using
// two bounded generations, as parseCache and measureCache do.
type styleIntern struct {
	seed        maphash.Seed
	now, old    map[uint64]styleBucket
	nowCount    int
	last        [4]*Style
	classMerges parse.Cache[mergedClassStyleKey, *Style]
}

func (c *styleIntern) remember(s *Style) {
	c.last[3] = c.last[2]
	c.last[2] = c.last[1]
	c.last[1] = c.last[0]
	c.last[0] = s
}

func (b styleBucket) find(s *Style) *Style {
	if b.first != nil && sameStyle(b.first, s) {
		return b.first
	}
	for _, cand := range b.rest {
		if sameStyle(cand, s) {
			return cand
		}
	}
	return nil
}

func (c *styleIntern) intern(s *Style) *Style {
	if s == nil || isZeroStyle(s) {
		return &zeroStyle
	}
	// Styles carrying per-node AnimatedStyle or CustomCursor buffers stay private.
	if s.Animated != nil || s.CursorImage != nil {
		return new(*s)
	}
	for i, cand := range c.last {
		if cand == nil {
			break
		}
		if sameStyle(cand, s) {
			if i > 0 {
				copy(c.last[1:i+1], c.last[:i])
				c.last[0] = cand
			}
			return cand
		}
	}
	if c.seed == (maphash.Seed{}) {
		c.seed = maphash.MakeSeed()
	}
	h := hashStyle(c.seed, s)
	if cand := c.now[h].find(s); cand != nil {
		c.remember(cand)
		return cand
	}
	if cand := c.old[h].find(s); cand != nil {
		c.put(h, cand)
		c.remember(cand)
		return cand
	}
	stored := c.cloneImmutable(s)
	c.put(h, stored)
	c.remember(stored)
	return stored
}

func (c *styleIntern) put(h uint64, s *Style) {
	if c.now == nil {
		c.now = make(map[uint64]styleBucket)
	}
	if c.nowCount >= internCacheSize {
		c.old, c.now = c.now, c.old
		if c.now == nil {
			c.now = make(map[uint64]styleBucket)
		} else {
			clear(c.now)
		}
		c.nowCount = 0
	}
	b := c.now[h]
	if b.first == nil {
		b.first = s
	} else {
		b.rest = append(b.rest, s)
	}
	c.now[h] = b
	c.nowCount++
}

func (c *styleIntern) clear() {
	c.now = nil
	c.old = nil
	c.nowCount = 0
	c.last = [4]*Style{}
	c.classMerges.Clear()
}

// resolveClassMerge returns the shared merged *Style for an immutable inline
// base combined with static normal and important class styles when none of
// them carry state styles or per-node pointers, or nil when the slow restyle
// path must run.
func (c *styleIntern) resolveClassMerge(base, normal, important *Style) *Style {
	k := mergedClassStyleKey{base: base, normal: normal, important: important}
	if cached, ok := c.classMerges.Get(k); ok {
		return cached
	}
	if base.Animated != nil || base.CursorImage != nil ||
		base.hasStateStyles() || normal.hasStateStyles() || important.hasStateStyles() {
		return nil
	}
	s := *base
	if normal != &zeroStyle {
		if base == &zeroStyle {
			s = *normal
		} else {
			s = mergeStyles(*normal, s)
		}
	}
	if important != &zeroStyle {
		s = mergeStyles(s, *important)
	}
	if s.hasZeroSentinel() {
		s = s.unzeroed()
	}
	interned := c.intern(&s)
	c.classMerges.Put(k, interned)
	return interned
}

// cloneImmutable copies s and detaches slices/nested pointers so external
// mutation after mounting can never corrupt a shared interned *Style.
func (c *styleIntern) cloneImmutable(s *Style) *Style {
	cp := *s
	if cp.Gradients != nil {
		gs := make([]Gradient, len(cp.Gradients))
		for i, g := range cp.Gradients {
			if g.Stops != nil {
				g.Stops = slices.Clone(g.Stops)
			}
			gs[i] = g
		}
		cp.Gradients = gs
	}
	if cp.Shadows != nil {
		cp.Shadows = slices.Clone(cp.Shadows)
	}
	if cp.Filters != nil {
		cp.Filters = slices.Clone(cp.Filters)
	}
	if cp.BackdropFilters != nil {
		cp.BackdropFilters = slices.Clone(cp.BackdropFilters)
	}
	if cp.Mask != nil {
		m := *cp.Mask
		if m.Stops != nil {
			m.Stops = slices.Clone(m.Stops)
		}
		cp.Mask = &m
	}
	if cp.Transforms != nil {
		cp.Transforms = slices.Clone(cp.Transforms)
	}
	if cp.StrokeDash != nil {
		cp.StrokeDash = slices.Clone(cp.StrokeDash)
	}
	if cp.FontAxes != nil {
		cp.FontAxes = maps.Clone(cp.FontAxes)
	}
	if cp.FontFeatures != nil {
		cp.FontFeatures = maps.Clone(cp.FontFeatures)
	}
	if cp.GroupStyle != nil {
		g := *cp.GroupStyle
		c.internStateSet(g.states())
		cp.GroupStyle = &g
	}
	c.internStateSet(cp.states())
	return &cp
}

func (c *styleIntern) internStateSet(st stateSet) {
	for i := range st.slots {
		if p := *st.slots[i]; p != nil {
			*st.slots[i] = c.intern(p)
		}
	}
	if *st.data != nil {
		ds := make([]DataStyle, len(*st.data))
		for i, d := range *st.data {
			if d.Style != nil {
				d.Style = c.intern(d.Style)
			}
			ds[i] = d
		}
		*st.data = ds
	}
}

func (rt *runtime) internStyle(s *Style) *Style {
	if rt == nil {
		if s == nil || isZeroStyle(s) {
			return &zeroStyle
		}
		return new(*s)
	}
	return rt.styles.intern(s)
}

func (t *Tree) internStyle(s *Style) *Style {
	return t.rt.internStyle(s)
}

// isZeroStyle reports whether every field of s is at its zero value.
func isZeroStyle(s *Style) bool {
	return sameStyle(s, &zeroStyle)
}

// hasStateStyles reports whether s defines any state style, Data style, or GroupStyle.
func (s *Style) hasStateStyles() bool {
	return s.GroupStyle != nil || len(s.Data) > 0 ||
		s.Hover != nil || s.Focus != nil || s.Active != nil || s.Selected != nil ||
		s.Checked != nil || s.Indeterminate != nil || s.Disabled != nil ||
		s.FocusWithin != nil || s.AriaBusy != nil || s.AriaChecked != nil ||
		s.Expanded != nil || s.Pressed != nil || s.AriaSelected != nil ||
		s.FocusVisible != nil || s.AriaInvalid != nil
}

// hasZeroSentinel reports whether s holds the Zero sentinel in any field unzeroed clears.
func (s *Style) hasZeroSentinel() bool {
	return s.Margin.Top == Zero || s.Margin.Right == Zero || s.Margin.Bottom == Zero || s.Margin.Left == Zero ||
		s.Padding.Top == Zero || s.Padding.Right == Zero || s.Padding.Bottom == Zero || s.Padding.Left == Zero ||
		s.Borders.Top == Zero || s.Borders.Right == Zero || s.Borders.Bottom == Zero || s.Borders.Left == Zero ||
		s.Gap == Zero || s.RowGap == Zero || s.ColumnGap == Zero || s.BorderWidth == Zero || s.CornerRadius == Zero
}

// sameStyle reports whether a and b are identical in every field, preserving
// nil vs empty-slice distinctions (which Merge's setSlice relies on).
func sameStyle(a, b *Style) bool {
	if a == b {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	// Fast-reject on the fields that most commonly distinguish sibling styles
	// (span colors/weights, view backgrounds, sizes, flex direction, padding).
	if a.Color != b.Color || a.Background != b.Background || a.FontSize != b.FontSize ||
		a.FontWeight != b.FontWeight || a.Width != b.Width || a.Height != b.Height ||
		a.Direction != b.Direction || a.Padding != b.Padding || a.FlexGrow != b.FlexGrow {
		return false
	}
	if a.Display != b.Display || a.Position != b.Position || a.Direction != b.Direction || a.Wrap != b.Wrap ||
		a.JustifyContent != b.JustifyContent || a.AlignItems != b.AlignItems || a.AlignSelf != b.AlignSelf ||
		a.AlignContent != b.AlignContent || a.JustifyItems != b.JustifyItems || a.JustifySelf != b.JustifySelf ||
		a.FlexGrow != b.FlexGrow || a.FlexShrink != b.FlexShrink || a.FlexBasis != b.FlexBasis ||
		a.Width != b.Width || a.Height != b.Height || a.MinWidth != b.MinWidth || a.MinHeight != b.MinHeight ||
		a.MaxWidth != b.MaxWidth || a.MaxHeight != b.MaxHeight || a.AspectRatio != b.AspectRatio ||
		a.BoxSizing != b.BoxSizing || a.Top != b.Top || a.Right != b.Right || a.Bottom != b.Bottom || a.Left != b.Left ||
		a.RowByDefault != b.RowByDefault || a.PhysicalEdges != b.PhysicalEdges || a.LayoutDirection != b.LayoutDirection ||
		a.ZIndex != b.ZIndex || a.Margin != b.Margin || a.AutoMargin != b.AutoMargin || a.Padding != b.Padding ||
		a.MarginPercent != b.MarginPercent || a.PaddingPercent != b.PaddingPercent ||
		a.PaddingEnv != b.PaddingEnv || a.MarginEnv != b.MarginEnv ||
		a.Gap != b.Gap || a.RowGap != b.RowGap || a.ColumnGap != b.ColumnGap ||
		a.GridTemplateColumns != b.GridTemplateColumns || a.GridTemplateRows != b.GridTemplateRows ||
		a.GridAutoColumns != b.GridAutoColumns || a.GridAutoRows != b.GridAutoRows ||
		a.GridAutoFlow != b.GridAutoFlow || a.GridRow != b.GridRow || a.GridColumn != b.GridColumn {
		return false
	}
	if a.Background != b.Background || a.BackgroundInsetTop != b.BackgroundInsetTop || a.BackgroundInsetBottom != b.BackgroundInsetBottom ||
		a.CornerRadius != b.CornerRadius || a.CornerRadii != b.CornerRadii || a.BorderCurve != b.BorderCurve ||
		a.BorderWidth != b.BorderWidth || a.Borders != b.Borders || a.BorderColor != b.BorderColor ||
		a.BorderColors != b.BorderColors || a.PhysicalBorders != b.PhysicalBorders || a.BorderStyle != b.BorderStyle ||
		a.OutlineWidth != b.OutlineWidth || a.OutlineOffset != b.OutlineOffset || a.OutlineColor != b.OutlineColor ||
		a.OutlineStyle != b.OutlineStyle || a.Opacity != b.Opacity || a.Visibility != b.Visibility ||
		a.Overflow != b.Overflow || a.OverflowX != b.OverflowX || a.OverflowY != b.OverflowY ||
		a.ShadowColor != b.ShadowColor || a.ShadowOffset != b.ShadowOffset || a.ShadowRadius != b.ShadowRadius ||
		a.BackdropMaterial != b.BackdropMaterial || a.GlassEffect != b.GlassEffect || a.GlassInteractive != b.GlassInteractive ||
		a.BlendMode != b.BlendMode || a.TintColor != b.TintColor || a.Cursor != b.Cursor ||
		a.ObjectPosition != b.ObjectPosition || a.VerticalAlign != b.VerticalAlign || a.BaselineShift != b.BaselineShift ||
		a.Transform != b.Transform || a.TransformOrigin != b.TransformOrigin || a.TransformOriginZ != b.TransformOriginZ ||
		a.Perspective != b.Perspective || a.BackfaceHidden != b.BackfaceHidden ||
		a.Transition != b.Transition || !a.Animation.Equal(b.Animation) ||
		a.Animated != b.Animated || a.CursorImage != b.CursorImage {
		return false
	}
	if a.Color != b.Color || a.FontFamily != b.FontFamily || a.Language != b.Language ||
		a.FontSize != b.FontSize || a.FontWeight != b.FontWeight || a.FontStyle != b.FontStyle ||
		a.FontVariant != b.FontVariant || a.LineHeight != b.LineHeight || a.LineHeightMultiple != b.LineHeightMultiple ||
		a.LineHeightEm != b.LineHeightEm || a.LetterSpacing != b.LetterSpacing || a.LetterSpacingEm != b.LetterSpacingEm ||
		a.TextAlign != b.TextAlign || a.TextIndent != b.TextIndent || a.LineBreak != b.LineBreak || a.TextDecoration != b.TextDecoration || a.TextDecorationStyle != b.TextDecorationStyle ||
		a.TextDecorationColor != b.TextDecorationColor || a.TextDecorationThickness != b.TextDecorationThickness ||
		a.TextUnderlineOffset != b.TextUnderlineOffset || a.TextTransform != b.TextTransform || a.FontSmoothing != b.FontSmoothing ||
		a.TextShadowColor != b.TextShadowColor || a.TextShadowOffset != b.TextShadowOffset || a.TextShadowRadius != b.TextShadowRadius ||
		a.TextAlignVertical != b.TextAlignVertical || a.SelectionColor != b.SelectionColor ||
		a.CaretColor != b.CaretColor || a.PlaceholderColor != b.PlaceholderColor ||
		!a.Fill.Equal(b.Fill) || !a.Stroke.Equal(b.Stroke) || a.StrokeWidth != b.StrokeWidth ||
		a.WhiteSpace != b.WhiteSpace || a.UserSelect != b.UserSelect ||
		a.NumberOfLines != b.NumberOfLines || a.TextOverflow != b.TextOverflow ||
		a.PointerEvents != b.PointerEvents || a.ObjectFit != b.ObjectFit || a.WritingDirection != b.WritingDirection ||
		a.BackgroundClip != b.BackgroundClip || a.Group != b.Group {
		return false
	}
	if (a.Gradients == nil) != (b.Gradients == nil) || !slices.EqualFunc(a.Gradients, b.Gradients, gradientEqual) ||
		(a.Shadows == nil) != (b.Shadows == nil) || !slices.EqualFunc(a.Shadows, b.Shadows, BoxShadow.Equal) ||
		(a.Filters == nil) != (b.Filters == nil) || !slices.EqualFunc(a.Filters, b.Filters, Filter.Equal) ||
		(a.BackdropFilters == nil) != (b.BackdropFilters == nil) || !slices.EqualFunc(a.BackdropFilters, b.BackdropFilters, Filter.Equal) ||
		(a.Transforms == nil) != (b.Transforms == nil) || !slices.Equal(a.Transforms, b.Transforms) ||
		(a.StrokeDash == nil) != (b.StrokeDash == nil) || !slices.Equal(a.StrokeDash, b.StrokeDash) ||
		(a.FontAxes == nil) != (b.FontAxes == nil) || !maps.Equal(a.FontAxes, b.FontAxes) ||
		(a.FontFeatures == nil) != (b.FontFeatures == nil) || !maps.Equal(a.FontFeatures, b.FontFeatures) {
		return false
	}
	if (a.ClipPath == nil) != (b.ClipPath == nil) || a.ClipPath != nil && *a.ClipPath != *b.ClipPath {
		return false
	}
	if a.Mask != b.Mask {
		if a.Mask == nil || b.Mask == nil || !gradientEqual(*a.Mask, *b.Mask) {
			return false
		}
	}
	if !groupStyleEqual(a.GroupStyle, b.GroupStyle) {
		return false
	}
	return sameStyle(a.Hover, b.Hover) && sameStyle(a.Focus, b.Focus) && sameStyle(a.Active, b.Active) &&
		sameStyle(a.Selected, b.Selected) && sameStyle(a.Checked, b.Checked) && sameStyle(a.Indeterminate, b.Indeterminate) &&
		sameStyle(a.Disabled, b.Disabled) && sameStyle(a.FocusWithin, b.FocusWithin) && sameStyle(a.AriaBusy, b.AriaBusy) &&
		sameStyle(a.AriaChecked, b.AriaChecked) && sameStyle(a.Expanded, b.Expanded) && sameStyle(a.Pressed, b.Pressed) &&
		sameStyle(a.AriaSelected, b.AriaSelected) && sameStyle(a.FocusVisible, b.FocusVisible) && sameStyle(a.AriaInvalid, b.AriaInvalid) &&
		dataStylesEqual(a.Data, b.Data)
}

func gradientEqual(a, b Gradient) bool {
	return a.Kind == b.Kind && a.Angle == b.Angle && a.ToCorner == b.ToCorner &&
		a.Circle == b.Circle && a.Extent == b.Extent && a.Center == b.Center &&
		a.Repeating == b.Repeating && a.Space == b.Space &&
		(a.Stops == nil) == (b.Stops == nil) && slices.EqualFunc(a.Stops, b.Stops, ColorStop.Equal)
}

func groupStyleEqual(a, b *GroupStyle) bool {
	if a == b {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return a.Name == b.Name &&
		sameStyle(a.Hover, b.Hover) && sameStyle(a.Focus, b.Focus) && sameStyle(a.Active, b.Active) &&
		sameStyle(a.Selected, b.Selected) && sameStyle(a.Checked, b.Checked) && sameStyle(a.Indeterminate, b.Indeterminate) &&
		sameStyle(a.Disabled, b.Disabled) && sameStyle(a.FocusWithin, b.FocusWithin) && sameStyle(a.AriaBusy, b.AriaBusy) &&
		sameStyle(a.AriaChecked, b.AriaChecked) && sameStyle(a.Expanded, b.Expanded) && sameStyle(a.Pressed, b.Pressed) &&
		sameStyle(a.AriaSelected, b.AriaSelected) && sameStyle(a.FocusVisible, b.FocusVisible) && sameStyle(a.AriaInvalid, b.AriaInvalid) &&
		dataStylesEqual(a.Data, b.Data)
}

func dataStylesEqual(a, b []DataStyle) bool {
	if (a == nil) != (b == nil) || len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Name != b[i].Name || !sameStyle(a[i].Style, b[i].Style) {
			return false
		}
	}
	return true
}

func hashStyle(seed maphash.Seed, s *Style) uint64 {
	var h maphash.Hash
	h.SetSeed(seed)
	writeStyleHash(&h, s)
	return h.Sum64()
}

func f32bits(f float32) uint32 {
	if f == 0 {
		return 0
	}
	return math.Float32bits(f)
}

func f64bits(f float64) uint64 {
	if f == 0 {
		return 0
	}
	return math.Float64bits(f)
}

type styleHashScalars struct {
	// Non-float scalar fields packed contiguously for single-pass memhash.
	Display, Position            uint8
	Direction, Wrap              uint8
	JustifyContent, AlignItems   uint8
	AlignSelf, AlignContent      uint8
	JustifyItems, JustifySelf    uint8
	BoxSizing, LayoutDirection   uint8
	RowByDefault, BackfaceHidden bool
	GlassInteractive             bool
	PhysicalEdges                PhysicalEdges
	PhysicalBorders              PhysicalBorders
	AutoMargin                   Sides
	MarginPercent                Sides
	PaddingPercent               Sides
	GridAutoFlow                 GridFlow
	BackgroundClip               BackgroundClip
	BorderCurve, BorderStyle     uint8
	OutlineStyle, Visibility     uint8
	Overflow, OverflowX          Overflow
	OverflowY                    Overflow
	BackdropMaterial             BackdropMaterial
	GlassEffect                  GlassEffect
	BlendMode                    BlendMode
	Cursor                       Cursor
	VerticalAlign                VerticalAlign
	FontWeight                   FontWeight
	FontStyle                    FontStyle
	FontVariant                  FontVariant
	TextAlign                    TextAlign
	LineBreak                    LineBreak
	TextDecoration               TextDecoration
	TextDecorationStyle          TextDecorationStyle
	TextTransform                TextTransform
	FontSmoothing                FontSmoothing
	TextAlignVertical            TextAlignVertical
	WhiteSpace                   WhiteSpace
	UserSelect                   UserSelect
	TextOverflow                 EllipsizeMode
	PointerEvents                PointerEvents
	ObjectFit                    ResizeMode
	WritingDirection             WritingDirection
	AnimEasing                   driver.Curve
	AnimFill                     driver.KeyframeFill
	ZIndex                       int
	NumberOfLines                int
	AnimDuration                 int64
	AnimDelay                    int64
	AnimIterations               int
	AnimFrameRate                uint64
	Background                   Color
	BorderColor                  Color
	BorderColors                 EdgeColors
	OutlineColor                 Color
	ShadowColor                  Color
	TintColor                    Color
	Color                        Color
	TextDecorationColor          Color
	TextShadowColor              Color
	SelectionColor               Color
	CaretColor                   Color
	PlaceholderColor             Color
	FlexGrow                     uint32
	AspectRatio                  uint32
	Gap, RowGap, ColumnGap       uint32
	CornerRadius, BorderWidth    uint32
	OutlineWidth, OutlineOffset  uint32
	ShadowRadius                 uint32
	TransformOriginZ             uint32
	Perspective                  uint32
	FontSize, LineHeight         uint32
	LineHeightMultiple           uint32
	LineHeightEm                 uint32
	LetterSpacing                uint32
	LetterSpacingEm              uint32
	TextIndent                   uint32
	TextShadowRadius             uint32
	StrokeWidth                  uint32

	// Composite comparable structs.
	FlexShrink              FlexShrink
	FlexBasis               Length
	Width, Height           Length
	MinWidth, MinHeight     Length
	MaxWidth, MaxHeight     Length
	Top, Right              Length
	Bottom, Left            Length
	Margin, Padding         Edges
	BackgroundInsetTop      Length
	BackgroundInsetBottom   Length
	CornerRadii             Corners
	Borders                 Edges
	Opacity                 Opacity
	ShadowOffset            Point
	ObjectPosition          ObjectPosition
	BaselineShift           Length
	Transform               Transform
	TransformOrigin         ObjectPosition
	Transition              Transition
	TextDecorationThickness Length
	TextUnderlineOffset     Length
	TextShadowOffset        Point
}

func writeStyleHash(h *maphash.Hash, s *Style) {
	if s == nil {
		h.WriteByte(0)
		return
	}
	h.WriteByte(1)
	maphash.WriteComparable(h, styleHashScalars{
		Display:                 uint8(s.Display),
		Position:                uint8(s.Position),
		Direction:               uint8(s.Direction),
		Wrap:                    uint8(s.Wrap),
		JustifyContent:          uint8(s.JustifyContent),
		AlignItems:              uint8(s.AlignItems),
		AlignSelf:               uint8(s.AlignSelf),
		AlignContent:            uint8(s.AlignContent),
		JustifyItems:            uint8(s.JustifyItems),
		JustifySelf:             uint8(s.JustifySelf),
		BoxSizing:               uint8(s.BoxSizing),
		LayoutDirection:         uint8(s.LayoutDirection),
		RowByDefault:            s.RowByDefault,
		BackfaceHidden:          s.BackfaceHidden,
		GlassInteractive:        s.GlassInteractive,
		PhysicalEdges:           s.PhysicalEdges,
		PhysicalBorders:         s.PhysicalBorders,
		AutoMargin:              s.AutoMargin,
		MarginPercent:           s.MarginPercent,
		PaddingPercent:          s.PaddingPercent,
		GridAutoFlow:            s.GridAutoFlow,
		BackgroundClip:          s.BackgroundClip,
		BorderCurve:             uint8(s.BorderCurve),
		BorderStyle:             uint8(s.BorderStyle),
		OutlineStyle:            uint8(s.OutlineStyle),
		Visibility:              uint8(s.Visibility),
		Overflow:                s.Overflow,
		OverflowX:               s.OverflowX,
		OverflowY:               s.OverflowY,
		BackdropMaterial:        s.BackdropMaterial,
		GlassEffect:             s.GlassEffect,
		BlendMode:               s.BlendMode,
		Cursor:                  s.Cursor,
		VerticalAlign:           s.VerticalAlign,
		FontWeight:              s.FontWeight,
		FontStyle:               s.FontStyle,
		FontVariant:             s.FontVariant,
		TextAlign:               s.TextAlign,
		LineBreak:               s.LineBreak,
		TextDecoration:          s.TextDecoration,
		TextDecorationStyle:     s.TextDecorationStyle,
		TextTransform:           s.TextTransform,
		FontSmoothing:           s.FontSmoothing,
		TextAlignVertical:       s.TextAlignVertical,
		WhiteSpace:              s.WhiteSpace,
		UserSelect:              s.UserSelect,
		TextOverflow:            s.TextOverflow,
		PointerEvents:           s.PointerEvents,
		ObjectFit:               s.ObjectFit,
		WritingDirection:        s.WritingDirection,
		AnimEasing:              s.Animation.Easing,
		AnimFill:                s.Animation.Fill,
		ZIndex:                  s.ZIndex,
		NumberOfLines:           s.NumberOfLines,
		AnimDuration:            int64(s.Animation.Duration),
		AnimDelay:               int64(s.Animation.Delay),
		AnimIterations:          s.Animation.Iterations,
		AnimFrameRate:           f64bits(s.Animation.FrameRate),
		Background:              s.Background,
		BorderColor:             s.BorderColor,
		BorderColors:            s.BorderColors,
		OutlineColor:            s.OutlineColor,
		ShadowColor:             s.ShadowColor,
		TintColor:               s.TintColor,
		Color:                   s.Color,
		TextDecorationColor:     s.TextDecorationColor,
		TextShadowColor:         s.TextShadowColor,
		SelectionColor:          s.SelectionColor,
		CaretColor:              s.CaretColor,
		PlaceholderColor:        s.PlaceholderColor,
		FlexGrow:                f32bits(s.FlexGrow),
		AspectRatio:             f32bits(s.AspectRatio),
		Gap:                     f32bits(float32(s.Gap)),
		RowGap:                  f32bits(float32(s.RowGap)),
		ColumnGap:               f32bits(float32(s.ColumnGap)),
		CornerRadius:            f32bits(float32(s.CornerRadius)),
		BorderWidth:             f32bits(float32(s.BorderWidth)),
		OutlineWidth:            f32bits(float32(s.OutlineWidth)),
		OutlineOffset:           f32bits(float32(s.OutlineOffset)),
		ShadowRadius:            f32bits(float32(s.ShadowRadius)),
		TransformOriginZ:        f32bits(float32(s.TransformOriginZ)),
		Perspective:             f32bits(float32(s.Perspective)),
		FontSize:                f32bits(float32(s.FontSize)),
		LineHeight:              f32bits(float32(s.LineHeight)),
		LineHeightMultiple:      f32bits(s.LineHeightMultiple),
		LineHeightEm:            f32bits(s.LineHeightEm),
		LetterSpacing:           f32bits(float32(s.LetterSpacing)),
		LetterSpacingEm:         f32bits(s.LetterSpacingEm),
		TextIndent:              f32bits(float32(s.TextIndent)),
		TextShadowRadius:        f32bits(float32(s.TextShadowRadius)),
		StrokeWidth:             f32bits(float32(s.StrokeWidth)),
		FlexShrink:              s.FlexShrink,
		FlexBasis:               s.FlexBasis,
		Width:                   s.Width,
		Height:                  s.Height,
		MinWidth:                s.MinWidth,
		MinHeight:               s.MinHeight,
		MaxWidth:                s.MaxWidth,
		MaxHeight:               s.MaxHeight,
		Top:                     s.Top,
		Right:                   s.Right,
		Bottom:                  s.Bottom,
		Left:                    s.Left,
		Margin:                  s.Margin,
		Padding:                 s.Padding,
		BackgroundInsetTop:      s.BackgroundInsetTop,
		BackgroundInsetBottom:   s.BackgroundInsetBottom,
		CornerRadii:             s.CornerRadii,
		Borders:                 s.Borders,
		Opacity:                 s.Opacity,
		ShadowOffset:            s.ShadowOffset,
		ObjectPosition:          s.ObjectPosition,
		BaselineShift:           s.BaselineShift,
		Transform:               s.Transform,
		TransformOrigin:         s.TransformOrigin,
		Transition:              s.Transition,
		TextDecorationThickness: s.TextDecorationThickness,
		TextUnderlineOffset:     s.TextUnderlineOffset,
		TextShadowOffset:        s.TextShadowOffset,
	})
	maphash.WriteComparable(h, s.PaddingEnv)
	maphash.WriteComparable(h, s.MarginEnv)
	if s.GridTemplateColumns != "" || s.GridTemplateRows != "" || s.GridAutoColumns != "" || s.GridAutoRows != "" ||
		s.GridRow != (GridLines{}) || s.GridColumn != (GridLines{}) {
		h.WriteByte(11)
		h.WriteString(string(s.GridTemplateColumns))
		h.WriteByte(0)
		h.WriteString(string(s.GridTemplateRows))
		h.WriteByte(0)
		h.WriteString(string(s.GridAutoColumns))
		h.WriteByte(0)
		h.WriteString(string(s.GridAutoRows))
		maphash.WriteComparable(h, s.GridRow)
		maphash.WriteComparable(h, s.GridColumn)
	}
	if s.FontFamily != "" || s.Language != "" || s.Group != "" {
		h.WriteByte(12)
		h.WriteString(s.FontFamily)
		h.WriteByte(0)
		h.WriteString(s.Language)
		h.WriteByte(0)
		h.WriteString(s.Group)
	}
	s.Animation.Keyframes.WriteHash(h)
	if s.Fill.IsSet() {
		h.WriteByte(14)
		s.Fill.WriteHash(h)
	}
	if s.Stroke.IsSet() {
		h.WriteByte(15)
		s.Stroke.WriteHash(h)
	}
	if s.Gradients != nil {
		h.WriteByte(16)
		maphash.WriteComparable(h, len(s.Gradients)+1)
		for i := range s.Gradients {
			writeGradientHash(h, &s.Gradients[i])
		}
	}
	if s.Shadows != nil {
		h.WriteByte(17)
		maphash.WriteComparable(h, len(s.Shadows)+1)
		for _, sh := range s.Shadows {
			sh.WriteHash(h)
		}
	}
	if s.Filters != nil {
		h.WriteByte(18)
		maphash.WriteComparable(h, len(s.Filters)+1)
		for _, f := range s.Filters {
			f.WriteHash(h)
		}
	}
	if s.BackdropFilters != nil {
		h.WriteByte(19)
		maphash.WriteComparable(h, len(s.BackdropFilters)+1)
		for _, f := range s.BackdropFilters {
			f.WriteHash(h)
		}
	}
	if s.Mask != nil {
		h.WriteByte(2)
		writeGradientHash(h, s.Mask)
	}
	if s.ClipPath != nil {
		h.WriteByte(7)
		maphash.WriteComparable(h, *s.ClipPath)
	}
	if s.Transforms != nil {
		h.WriteByte(20)
		maphash.WriteComparable(h, len(s.Transforms)+1)
		for _, tr := range s.Transforms {
			maphash.WriteComparable(h, tr)
		}
	}
	if s.StrokeDash != nil {
		h.WriteByte(21)
		maphash.WriteComparable(h, len(s.StrokeDash)+1)
		for _, d := range s.StrokeDash {
			maphash.WriteComparable(h, d)
		}
	}
	if s.FontAxes != nil {
		h.WriteByte(4)
		h.WriteString(driver.EncodeFontAxes(s.FontAxes))
	}
	if s.FontFeatures != nil {
		h.WriteByte(5)
		h.WriteString(driver.EncodeFontFeatures(s.FontFeatures))
	}
	if s.GroupStyle != nil {
		h.WriteByte(3)
		h.WriteString(s.GroupStyle.Name)
		writeStateSetHash(h, s.GroupStyle.states())
	}
	if s.hasStateStyles() {
		writeStateSetHash(h, s.states())
	}
}

func writeGradientHash(h *maphash.Hash, g *Gradient) {
	maphash.WriteComparable(h, g.Kind)
	maphash.WriteComparable(h, g.Angle)
	maphash.WriteComparable(h, g.ToCorner)
	maphash.WriteComparable(h, g.Circle)
	maphash.WriteComparable(h, g.Extent)
	maphash.WriteComparable(h, g.Center)
	maphash.WriteComparable(h, g.Repeating)
	maphash.WriteComparable(h, g.Space)
	if g.Stops != nil {
		maphash.WriteComparable(h, len(g.Stops)+1)
		for _, st := range g.Stops {
			st.WriteHash(h)
		}
	}
}

func writeStateSetHash(h *maphash.Hash, st stateSet) {
	for i := range st.slots {
		if p := *st.slots[i]; p != nil {
			h.WriteByte(byte(i + 1))
			writeStyleHash(h, p)
		}
	}
	if *st.data != nil {
		maphash.WriteComparable(h, len(*st.data)+1)
		for _, d := range *st.data {
			h.WriteString(d.Name)
			writeStyleHash(h, d.Style)
		}
	}
}

type layoutStyleBucket struct {
	first *layout.Style
	rest  []*layout.Style
}

// layoutStyleIntern shares immutable *layout.Style values across nodes in one engine.
type layoutStyleIntern struct {
	seed        maphash.Seed
	now, old    map[uint64]layoutStyleBucket
	nowCount    int
	last0       *layout.Style
	last1       *layout.Style
	activeStats *layout.Stats
}

func (c *layoutStyleIntern) clear() {
	c.now = nil
	c.old = nil
	c.nowCount = 0
	c.last0 = nil
	c.last1 = nil
}

func (b layoutStyleBucket) find(s *layout.Style) *layout.Style {
	if b.first != nil && b.first.Equal(s) {
		return b.first
	}
	for _, cand := range b.rest {
		if cand.Equal(s) {
			return cand
		}
	}
	return nil
}

func (c *layoutStyleIntern) intern(s *layout.Style) *layout.Style {
	if c.last0 != nil && c.last0.Equal(s) {
		return c.last0
	}
	if c.last1 != nil && c.last1.Equal(s) {
		c.last0, c.last1 = c.last1, c.last0
		return c.last0
	}
	if c.seed == (maphash.Seed{}) {
		c.seed = maphash.MakeSeed()
	}
	h := hashLayoutStyle(c.seed, s)
	if cand := c.now[h].find(s); cand != nil {
		c.last1, c.last0 = c.last0, cand
		return cand
	}
	if cand := c.old[h].find(s); cand != nil {
		c.put(h, cand)
		c.last1, c.last0 = c.last0, cand
		return cand
	}
	stored := new(layout.Style)
	*stored = *s
	c.put(h, stored)
	c.last1, c.last0 = c.last0, stored
	return stored
}

func (c *layoutStyleIntern) put(h uint64, s *layout.Style) {
	if c.now == nil {
		c.now = make(map[uint64]layoutStyleBucket)
	}
	if c.nowCount >= internCacheSize {
		c.old, c.now = c.now, c.old
		if c.now == nil {
			c.now = make(map[uint64]layoutStyleBucket)
		} else {
			clear(c.now)
		}
		c.nowCount = 0
	}
	b := c.now[h]
	if b.first == nil {
		b.first = s
	} else {
		b.rest = append(b.rest, s)
	}
	c.now[h] = b
	c.nowCount++
}

type layoutStyleHashKey struct {
	Display                    layout.Display
	ItemIsTable                bool
	ItemIsReplaced             bool
	ItemIsCompressibleReplaced bool
	BoxSizing                  layout.BoxSizing
	Direction                  layout.Direction
	Overflow                   layout.Point[layout.Overflow]
	Contain                    layout.Contain
	Position                   layout.Position
	AlignItems                 layout.Align
	JustifyItems               layout.Align
	AlignSelf                  layout.Align
	JustifySelf                layout.Align
	AlignContent               layout.AlignContent
	JustifyContent             layout.AlignContent
	TextAlign                  layout.TextAlign
	FlexDirection              layout.FlexDirection
	FlexWrap                   layout.FlexWrap
	GridAutoFlow               layout.GridAutoFlow
	ScrollbarWidth             uint32
	FlexGrow                   uint32
	FlexShrink                 layout.Opt
	Inset                      layout.Rect[layout.Length]
	Size                       layout.Size[layout.Length]
	MinSize                    layout.Size[layout.Length]
	MaxSize                    layout.Size[layout.Length]
	AspectRatio                layout.Opt
	Margin                     layout.Rect[layout.Length]
	Padding                    layout.Rect[layout.Length]
	Border                     layout.Rect[layout.Length]
	Gap                        layout.Size[layout.Length]
	FlexBasis                  layout.Length
	GridRow                    layout.Line[layout.GridPlacement]
	GridColumn                 layout.Line[layout.GridPlacement]
	GridTemplateRowsLen        int
	GridTemplateColumnsLen     int
	GridTemplateRowNamesLen    int
	GridTemplateColumnNamesLen int
	GridTemplateAreasRows      uint16
	GridTemplateAreasCols      uint16
	GridTemplateAreasLen       int
	GridAutoRowsLen            int
	GridAutoColumnsLen         int
}

func hashLayoutStyle(seed maphash.Seed, s *layout.Style) uint64 {
	var h maphash.Hash
	h.SetSeed(seed)
	maphash.WriteComparable(&h, layoutStyleHashKey{
		Display:                    s.Display,
		ItemIsTable:                s.ItemIsTable,
		ItemIsReplaced:             s.ItemIsReplaced,
		ItemIsCompressibleReplaced: s.ItemIsCompressibleReplaced,
		BoxSizing:                  s.BoxSizing,
		Direction:                  s.Direction,
		Overflow:                   s.Overflow,
		Contain:                    s.Contain,
		Position:                   s.Position,
		AlignItems:                 s.AlignItems,
		JustifyItems:               s.JustifyItems,
		AlignSelf:                  s.AlignSelf,
		JustifySelf:                s.JustifySelf,
		AlignContent:               s.AlignContent,
		JustifyContent:             s.JustifyContent,
		TextAlign:                  s.TextAlign,
		FlexDirection:              s.FlexDirection,
		FlexWrap:                   s.FlexWrap,
		GridAutoFlow:               s.GridAutoFlow,
		ScrollbarWidth:             f32bits(s.ScrollbarWidth),
		FlexGrow:                   f32bits(s.FlexGrow),
		FlexShrink:                 s.FlexShrink,
		Inset:                      s.Inset,
		Size:                       s.Size,
		MinSize:                    s.MinSize,
		MaxSize:                    s.MaxSize,
		AspectRatio:                s.AspectRatio,
		Margin:                     s.Margin,
		Padding:                    s.Padding,
		Border:                     s.Border,
		Gap:                        s.Gap,
		FlexBasis:                  s.FlexBasis,
		GridRow:                    s.GridRow,
		GridColumn:                 s.GridColumn,
		GridTemplateRowsLen:        len(s.GridTemplateRows),
		GridTemplateColumnsLen:     len(s.GridTemplateColumns),
		GridTemplateRowNamesLen:    len(s.GridTemplateRowNames),
		GridTemplateColumnNamesLen: len(s.GridTemplateColumnNames),
		GridTemplateAreasRows:      s.GridTemplateAreas.Rows,
		GridTemplateAreasCols:      s.GridTemplateAreas.Columns,
		GridTemplateAreasLen:       len(s.GridTemplateAreas.Areas),
		GridAutoRowsLen:            len(s.GridAutoRows),
		GridAutoColumnsLen:         len(s.GridAutoColumns),
	})
	return h.Sum64()
}

func (rt *runtime) internLayoutStyle(s *layout.Style) *layout.Style {
	if rt == nil {
		return new(*s)
	}
	return rt.layoutStyles.intern(s)
}

func (rt *runtime) internViewStyle(vs driver.ViewStyle) *driver.ViewStyle {
	if vs == defaultViewStyle {
		return &defaultViewStyle
	}
	// Effects and CursorImage carry freshly-allocated pointers that cannot match
	// by struct equality; caching them would only retain dead entries.
	if rt == nil || vs.Effects != nil || vs.CursorImage != nil {
		return new(vs)
	}
	if cached, ok := rt.viewStyles.Get(vs); ok {
		return cached
	}
	cp := vs
	rt.viewStyles.Put(vs, &cp)
	return &cp
}

func (rt *runtime) internViewProps(p driver.ViewProps) *driver.ViewProps {
	if p == zeroViewProps {
		return &zeroViewProps
	}
	if p == defaultTextProps {
		return &defaultTextProps
	}
	// Skip interning props carrying per-node pointers, unique IDs/labels, or
	// per-row accessibility positions so transient instances do not churn the cache.
	if rt == nil || p.TestID != "" || p.Label != "" ||
		p.LabelFor != 0 || p.ActiveDescendant != 0 || p.ScrollTarget != 0 || p.TabAfter != 0 ||
		p.Position != (AccessibilityPosition{}) ||
		p.LabelledBy != nil || p.Controls != nil || p.Document != nil ||
		p.Actions != nil || p.SelectionActions != nil || p.Ripple != nil ||
		p.DragFiles != nil || p.LoadDragFile != nil || p.DropValueTypes != nil {
		return nil
	}
	if cached, ok := rt.viewProps.Get(p); ok {
		return cached
	}
	cp := p
	rt.viewProps.Put(p, &cp)
	return &cp
}

func (rt *runtime) internTextFields(tf textFields) *textFields {
	if rt == nil {
		return new(tf)
	}
	if cached, ok := rt.textFieldCache.Get(tf); ok {
		return cached
	}
	cp := tf
	rt.textFieldCache.Put(tf, &cp)
	return &cp
}

// StyleState names a per-state style slot on an Element, matching Style's
// state fields and NSH's activeStyle / hoverStyle / focusStyle / ... props.
type StyleState uint8

const (
	StyleChecked StyleState = iota
	StyleIndeterminate
	StyleSelected
	StyleFocusWithin
	StyleHover
	StyleFocus
	StyleFocusVisible
	StyleActive
	StyleAriaBusy
	StyleAriaChecked
	StyleExpanded
	StyleAriaInvalid
	StylePressed
	StyleAriaSelected
	StyleDisabled
)

func (s StyleState) valid() bool { return int(s) < stateCount }

// SharedStyle is an immutable Style snapshot that can be shared across many
// elements and surfaces without copying or re-interning its fields on each
// node. Create one with ShareStyle (or Style.Share); nil represents the zero
// Style.
type SharedStyle struct {
	style Style
}

var zeroSharedStyle SharedStyle

// ShareStyle returns an immutable SharedStyle snapshot of s. Slices, maps,
// nested pointers and state styles are detached so later edits to s cannot
// affect elements sharing the returned value.
func ShareStyle(s Style) *SharedStyle {
	if isZeroStyle(&s) {
		return &zeroSharedStyle
	}
	var intern styleIntern
	cp := intern.cloneImmutable(&s)
	if ci := cp.CursorImage; ci != nil {
		c := *ci
		if len(c.Image.Headers) > 0 {
			c.Image.Headers = driver.NormalizeImageHeaders(c.Image.Headers)
		} else {
			c.Image.Headers = nil
		}
		if len(c.Image2x.Headers) > 0 {
			c.Image2x.Headers = driver.NormalizeImageHeaders(c.Image2x.Headers)
		} else {
			c.Image2x.Headers = nil
		}
		cp.CursorImage = &c
	}
	return &SharedStyle{style: *cp}
}

// Share returns an immutable SharedStyle snapshot of s.
func (s Style) Share() *SharedStyle { return ShareStyle(s) }

// Style returns a copy of s's underlying Style value (the zero Style for nil).
func (s *SharedStyle) Style() Style {
	if s == nil {
		return Style{}
	}
	return s.style
}

// IsZero reports whether s is nil or has every field at its zero value.
func (s *SharedStyle) IsZero() bool {
	return s == nil || s == &zeroSharedStyle || isZeroStyle(&s.style)
}

func (s *SharedStyle) ptr() *Style {
	if s == nil || s == &zeroSharedStyle {
		return &zeroStyle
	}
	return &s.style
}
