package diff

import (
	"maps"
	"slices"

	"github.com/nsgo-dev/nsgo/core"
)

// stylesMemo holds the parts' styles: styles, or what fn returns as it
// changes. Reading it is tracked, so a part's style follows. Unchanged fn
// reruns reuse the previous *Styles without allocating or notifying downstream
// computations.
func stylesMemo(cx *core.Scope, styles Styles, fn func() Styles) *core.Memo[*Styles] {
	if fn == nil {
		cached := &styles
		return core.NewMemo(cx, func() *Styles { return cached })
	}
	var cached *Styles
	return core.NewMemo(cx, func() *Styles {
		next := fn()
		if cached != nil && stylesEqual(cached, &next) {
			return cached
		}
		cp := new(Styles)
		*cp = next
		cached = cp
		return cached
	})
}

// wordTextStyleMemo derives a deduplicated word-highlight text style from looks,
// stripping box properties drawn separately by wordBoxes. Downstream span
// builders only invalidate when a word's text styling actually changes.
func wordTextStyleMemo(cx *core.Scope, looks *core.Memo[*Styles], pick func(*Styles) *core.Style) *core.Memo[*core.Style] {
	var cached *core.Style
	return core.NewMemo(cx, func() *core.Style {
		next := *pick(looks.Get())
		// The word's box draws these (wordBoxes).
		next.Background, next.Gradients, next.CornerRadius = 0, nil, 0
		if cached != nil && styleEqual(cached, &next) {
			return cached
		}
		cp := new(core.Style)
		*cp = next
		cached = cp
		return cached
	})
}

// decorationsEqual reports whether a and b describe the same decorations,
// treating nil and empty slices as equal with zero allocations.
func decorationsEqual(a, b []Decoration) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !decorationEqual(&a[i], &b[i]) {
			return false
		}
	}
	return true
}

func decorationEqual(a, b *Decoration) bool {
	return a.Side == b.Side &&
		a.File == b.File &&
		a.Range == b.Range &&
		a.Class == b.Class &&
		a.LineClass == b.LineClass &&
		a.Token == b.Token &&
		styleEqual(&a.Style, &b.Style) &&
		styleEqual(&a.LineStyle, &b.LineStyle)
}

// stylesEqual reports whether a and b are structurally identical across every
// part style without reflection or heap allocations.
func stylesEqual(a, b *Styles) bool {
	if a == b {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return styleEqual(&a.Side, &b.Side) &&
		styleEqual(&a.Gutter, &b.Gutter) &&
		styleEqual(&a.LineNumber, &b.LineNumber) &&
		styleEqual(&a.LineNumberAdded, &b.LineNumberAdded) &&
		styleEqual(&a.LineNumberDeleted, &b.LineNumberDeleted) &&
		styleEqual(&a.Content, &b.Content) &&
		styleEqual(&a.Line, &b.Line) &&
		styleEqual(&a.LineAdded, &b.LineAdded) &&
		styleEqual(&a.LineDeleted, &b.LineDeleted) &&
		styleEqual(&a.Filler, &b.Filler) &&
		styleEqual(&a.WordAdded, &b.WordAdded) &&
		styleEqual(&a.WordDeleted, &b.WordDeleted) &&
		styleEqual(&a.IndicatorAdded, &b.IndicatorAdded) &&
		styleEqual(&a.IndicatorDeleted, &b.IndicatorDeleted) &&
		styleEqual(&a.Separator, &b.Separator) &&
		styleEqual(&a.HunkActions, &b.HunkActions) &&
		styleEqual(&a.FileHeader, &b.FileHeader) &&
		styleEqual(&a.LineSelected, &b.LineSelected) &&
		styleEqual(&a.Annotation, &b.Annotation) &&
		styleEqual(&a.AddAnnotation, &b.AddAnnotation) &&
		styleEqual(&a.Region, &b.Region)
}

// styleEqual reports whether a and b are identical in every field of core.Style,
// preserving nil vs empty slice/map distinctions without reflection or allocations.
func styleEqual(a, b *core.Style) bool {
	if a == b {
		return true
	}
	if a == nil || b == nil {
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
		a.Animated != b.Animated || !a.CursorImage.Equal(b.CursorImage) {
		return false
	}
	if a.Color != b.Color || a.FontFamily != b.FontFamily || a.Language != b.Language ||
		a.FontSize != b.FontSize || a.FontWeight != b.FontWeight || a.FontStyle != b.FontStyle ||
		a.FontVariant != b.FontVariant || a.LineHeight != b.LineHeight || a.LineHeightMultiple != b.LineHeightMultiple ||
		a.LineHeightEm != b.LineHeightEm || a.LetterSpacing != b.LetterSpacing || a.LetterSpacingEm != b.LetterSpacingEm ||
		a.TextAlign != b.TextAlign || a.TextIndent != b.TextIndent || a.TextDecoration != b.TextDecoration || a.TextDecorationStyle != b.TextDecorationStyle ||
		a.TextDecorationColor != b.TextDecorationColor || a.TextDecorationThickness != b.TextDecorationThickness ||
		a.TextUnderlineOffset != b.TextUnderlineOffset || a.TextTransform != b.TextTransform || a.FontSmoothing != b.FontSmoothing ||
		a.TextShadowColor != b.TextShadowColor || a.TextShadowOffset != b.TextShadowOffset || a.TextShadowRadius != b.TextShadowRadius ||
		a.TextAlignVertical != b.TextAlignVertical || a.SelectionColor != b.SelectionColor ||
		a.CaretColor != b.CaretColor || a.PlaceholderColor != b.PlaceholderColor ||
		!a.Fill.Equal(b.Fill) || !a.Stroke.Equal(b.Stroke) || a.StrokeWidth != b.StrokeWidth ||
		a.WhiteSpace != b.WhiteSpace || a.LineBreak != b.LineBreak || a.UserSelect != b.UserSelect ||
		a.NumberOfLines != b.NumberOfLines || a.TextOverflow != b.TextOverflow ||
		a.PointerEvents != b.PointerEvents || a.ObjectFit != b.ObjectFit || a.WritingDirection != b.WritingDirection ||
		a.BackgroundClip != b.BackgroundClip || a.Group != b.Group {
		return false
	}
	if (a.Gradients == nil) != (b.Gradients == nil) || !slices.EqualFunc(a.Gradients, b.Gradients, gradientEqual) ||
		(a.Shadows == nil) != (b.Shadows == nil) || !slices.EqualFunc(a.Shadows, b.Shadows, core.BoxShadow.Equal) ||
		(a.Filters == nil) != (b.Filters == nil) || !slices.EqualFunc(a.Filters, b.Filters, core.Filter.Equal) ||
		(a.BackdropFilters == nil) != (b.BackdropFilters == nil) || !slices.EqualFunc(a.BackdropFilters, b.BackdropFilters, core.Filter.Equal) ||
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
	return styleEqual(a.Hover, b.Hover) && styleEqual(a.Focus, b.Focus) && styleEqual(a.Active, b.Active) &&
		styleEqual(a.Selected, b.Selected) && styleEqual(a.Checked, b.Checked) && styleEqual(a.Indeterminate, b.Indeterminate) &&
		styleEqual(a.Disabled, b.Disabled) && styleEqual(a.FocusWithin, b.FocusWithin) && styleEqual(a.AriaBusy, b.AriaBusy) &&
		styleEqual(a.AriaChecked, b.AriaChecked) && styleEqual(a.Expanded, b.Expanded) && styleEqual(a.Pressed, b.Pressed) &&
		styleEqual(a.AriaSelected, b.AriaSelected) && styleEqual(a.FocusVisible, b.FocusVisible) && styleEqual(a.AriaInvalid, b.AriaInvalid) &&
		dataStylesEqual(a.Data, b.Data)
}

func gradientEqual(a, b core.Gradient) bool {
	return a.Kind == b.Kind && a.Angle == b.Angle && a.ToCorner == b.ToCorner &&
		a.Circle == b.Circle && a.Extent == b.Extent && a.Center == b.Center &&
		a.Repeating == b.Repeating && a.Space == b.Space &&
		(a.Stops == nil) == (b.Stops == nil) && slices.EqualFunc(a.Stops, b.Stops, core.ColorStop.Equal)
}

func groupStyleEqual(a, b *core.GroupStyle) bool {
	if a == b {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return a.Name == b.Name &&
		styleEqual(a.Hover, b.Hover) && styleEqual(a.Focus, b.Focus) && styleEqual(a.Active, b.Active) &&
		styleEqual(a.Selected, b.Selected) && styleEqual(a.Checked, b.Checked) && styleEqual(a.Indeterminate, b.Indeterminate) &&
		styleEqual(a.Disabled, b.Disabled) && styleEqual(a.FocusWithin, b.FocusWithin) && styleEqual(a.AriaBusy, b.AriaBusy) &&
		styleEqual(a.AriaChecked, b.AriaChecked) && styleEqual(a.Expanded, b.Expanded) && styleEqual(a.Pressed, b.Pressed) &&
		styleEqual(a.AriaSelected, b.AriaSelected) && styleEqual(a.FocusVisible, b.FocusVisible) && styleEqual(a.AriaInvalid, b.AriaInvalid) &&
		dataStylesEqual(a.Data, b.Data)
}

func dataStylesEqual(a, b []core.DataStyle) bool {
	if (a == nil) != (b == nil) || len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Name != b[i].Name || !styleEqual(a[i].Style, b[i].Style) {
			return false
		}
	}
	return true
}
