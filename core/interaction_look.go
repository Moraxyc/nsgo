package core

import (
	"slices"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// interactionLookSingle packs an InteractionLook with its Rest patch and one
// state patch (Hover or Active) into a single heap allocation.
type interactionLookSingle struct {
	look  driver.InteractionLook
	rest  driver.VisualPatch
	patch driver.VisualPatch
}

// interactionLookBoth packs an InteractionLook with Rest, Hover, and Active
// patches into a single heap allocation.
type interactionLookBoth struct {
	look   driver.InteractionLook
	rest   driver.VisualPatch
	hover  driver.VisualPatch
	active driver.VisualPatch
}

// interactionLook computes pre-resolved visual-only patches for hover and
// active states so platforms can paint pointer feedback on the main thread
// immediately without waiting for an engine round trip. It returns nil when
// the node has no eligible hover/active visual overrides, and returns prev
// without allocating when the resolved patches match prev.
func (n *node) interactionLook(current driver.ViewStyle, prev *driver.InteractionLook, currentIsRest bool) *driver.InteractionLook {
	s := n.style
	hasHover := s.Hover != nil && isVisualOnlyStyle(s.Hover)
	hasActive := s.Active != nil && n.takesPresses() && isVisualOnlyStyle(s.Active)
	if (!hasHover && !hasActive) || s.GroupStyle != nil || current.Effects != nil || current.Transition != (driver.Transition{}) {
		return nil
	}
	p := n.labelProps()
	if p.Disabled || n.part.Disabled {
		return nil
	}
	var restStyleVal Style
	restStyle := s
	var restVS driver.ViewStyle
	pal := n.palette()
	if n.states&(stateHovered|statePressed) != 0 {
		restStyleVal = n.resolveWithoutHoverActive(&p)
		restStyle = &restStyleVal
		restStyle.fillViewStyleWithPalette(&restVS, n.frame.Size, n.color, n.rtl, pal)
		restVS.Clip = restVS.Clip || n.confines
		if restVS.Material == 0 {
			restVS.Material = n.material
		}
		restVS.Elevation = n.elevation
		restVS.Hidden = current.Hidden
		if restVS.Effects != nil || restVS.Transition != (driver.Transition{}) {
			return nil
		}
	} else if currentIsRest {
		restVS = current
	} else {
		restStyle.fillViewStyleWithPalette(&restVS, n.frame.Size, n.color, n.rtl, pal)
		restVS.Clip = restVS.Clip || n.confines
		if restVS.Material == 0 {
			restVS.Material = n.material
		}
		restVS.Elevation = n.elevation
		restVS.Hidden = current.Hidden
		if restVS.Effects != nil || restVS.Transition != (driver.Transition{}) {
			return nil
		}
	}

	shown := statesOf(n.styleStates()&^(stateHovered|statePressed), &p, n.part.Data)
	var hoverPatch, activePatch driver.VisualPatch
	var okHover, okActive bool
	if hasHover {
		okHover = fillVisualOnlyPatch(&hoverPatch, restStyle, s.outranked(s.Hover, hoverState, &shown), restVS, n.frame.Size, n.color, n.rtl, pal)
	}
	if hasActive {
		okActive = fillVisualOnlyPatch(&activePatch, restStyle, s.outranked(s.Active, activeState, &shown), restVS, n.frame.Size, n.color, n.rtl, pal)
	}
	if !okHover && !okActive {
		return nil
	}
	restPatch := restPatchValue(restVS, okHover, hoverPatch, okActive, activePatch)
	if prev != nil &&
		prev.Rest != nil && *prev.Rest == restPatch &&
		visualPatchMatches(prev.Hover, okHover, hoverPatch) &&
		visualPatchMatches(prev.Active, okActive, activePatch) {
		return prev
	}
	return newInteractionLook(restPatch, okHover, hoverPatch, okActive, activePatch)
}

// outranked returns st, the style of the state in slot, with the styles of the shown states that rank above it merged over it, so the native look keeps the order withStates merges them in. It returns st itself when there are none.
func (s *Style) outranked(st *Style, slot int, shown *shownStates) *Style {
	styles := s.states()
	out := st
	over := func(on bool, above *Style) {
		if !on || above == nil {
			return
		}
		merged := mergeStyles(*out, *above)
		out = &merged
	}
	for i := slot + 1; i < stateCount; i++ {
		over(shown.on[i], *styles.slots[i])
	}
	for _, d := range *styles.data {
		over(slices.Contains(shown.data, d.Name), d.Style)
	}
	return out
}

func visualPatchMatches(prev *driver.VisualPatch, has bool, cur driver.VisualPatch) bool {
	if !has {
		return prev == nil
	}
	return prev != nil && *prev == cur
}

func newInteractionLook(rest driver.VisualPatch, hasHover bool, hover driver.VisualPatch, hasActive bool, active driver.VisualPatch) *driver.InteractionLook {
	if hasHover && hasActive {
		b := &interactionLookBoth{
			rest:   rest,
			hover:  hover,
			active: active,
		}
		b.look.Rest = &b.rest
		b.look.Hover = &b.hover
		b.look.Active = &b.active
		return &b.look
	}
	b := &interactionLookSingle{
		rest: rest,
	}
	b.look.Rest = &b.rest
	if hasHover {
		b.patch = hover
		b.look.Hover = &b.patch
	} else {
		b.patch = active
		b.look.Active = &b.patch
	}
	return &b.look
}

// resolveWithoutHoverActive resolves n's style with hovered and pressed cleared
// so InteractionLook.Rest stays accurate even while the node is currently hovered
// or pressed on the engine side.
func (n *node) resolveWithoutHoverActive(p *driver.ViewProps) Style {
	own := *n.base
	if n.dyn != nil {
		own = own.Merge(*n.dyn)
	}
	merged := n.withClasses(own)
	st := n.styleStates() &^ (stateHovered | statePressed)
	out := merged.withStates(statesOf(st, p, n.part.Data), shownStates{})
	if n.cls != nil && n.cls.related && n.cls.important != &zeroStyle {
		out = mergeStyles(out, *n.cls.important)
	}
	if out.hasZeroSentinel() {
		out = out.unzeroed()
	}
	n.applyEnvStyle(&out)
	return out
}

// isVisualOnlyStyle reports whether s only sets main-thread-safe visual
// properties (Background, BorderColor, BorderColors, Opacity, Transform,
// Transforms), with every other field strictly at its zero value (preserving
// nil vs empty-slice/map distinctions as sameStyle does).
func isVisualOnlyStyle(s *Style) bool {
	if s == nil {
		return false
	}
	if s.Display != 0 || s.Position != 0 || s.Direction != 0 || s.Wrap != 0 ||
		s.JustifyContent != 0 || s.AlignItems != 0 || s.AlignSelf != 0 ||
		s.AlignContent != 0 || s.JustifyItems != 0 || s.JustifySelf != 0 ||
		s.FlexGrow != 0 || s.FlexShrink != (FlexShrink{}) || s.FlexBasis != (Length{}) ||
		s.Width != (Length{}) || s.Height != (Length{}) || s.MinWidth != (Length{}) || s.MinHeight != (Length{}) ||
		s.MaxWidth != (Length{}) || s.MaxHeight != (Length{}) || s.AspectRatio != 0 ||
		s.BoxSizing != 0 || s.Top != (Length{}) || s.Right != (Length{}) || s.Bottom != (Length{}) || s.Left != (Length{}) ||
		s.RowByDefault || s.PhysicalEdges != (PhysicalEdges{}) || s.LayoutDirection != 0 ||
		s.ZIndex != 0 || s.Margin != (Edges{}) || s.AutoMargin != 0 || s.Padding != (Edges{}) ||
		s.MarginPercent != 0 || s.PaddingPercent != 0 ||
		s.PaddingEnv != zeroStyle.PaddingEnv || s.MarginEnv != zeroStyle.MarginEnv ||
		s.Gap != 0 || s.RowGap != 0 || s.ColumnGap != 0 ||
		s.GridTemplateColumns != "" || s.GridTemplateRows != "" ||
		s.GridAutoColumns != "" || s.GridAutoRows != "" ||
		s.GridAutoFlow != 0 || s.GridRow != (GridLines{}) || s.GridColumn != (GridLines{}) {
		return false
	}
	if s.BackgroundInsetTop != (Length{}) || s.BackgroundInsetBottom != (Length{}) ||
		s.CornerRadius != 0 || s.CornerRadii != (Corners{}) || s.BorderCurve != 0 ||
		s.BorderWidth != 0 || s.Borders != (Edges{}) || s.PhysicalBorders != (PhysicalBorders{}) || s.BorderStyle != 0 ||
		s.OutlineWidth != 0 || s.OutlineOffset != 0 || s.OutlineColor != 0 || s.OutlineStyle != 0 ||
		s.Visibility != 0 || s.Overflow != 0 || s.OverflowX != 0 || s.OverflowY != 0 ||
		s.ShadowColor != 0 || s.ShadowOffset != (Point{}) || s.ShadowRadius != 0 ||
		s.BackdropMaterial != 0 || s.GlassEffect != 0 || s.GlassInteractive ||
		s.BlendMode != 0 || s.TintColor != 0 || s.Cursor != 0 ||
		s.ObjectPosition != (ObjectPosition{}) || s.VerticalAlign != 0 || s.BaselineShift != (Length{}) ||
		s.TransformOrigin != (ObjectPosition{}) || s.TransformOriginZ != 0 ||
		s.Perspective != 0 || s.BackfaceHidden ||
		s.Transition != (driver.Transition{}) || !s.Animation.Equal(KeyframeAnimation{}) ||
		s.Animated != nil || s.CursorImage != nil {
		return false
	}
	if s.Color != 0 || s.FontFamily != "" || s.Language != "" ||
		s.FontSize != 0 || s.FontWeight != 0 || s.FontStyle != 0 || s.FontVariant != 0 ||
		s.LineHeight != 0 || s.LineHeightMultiple != 0 || s.LineHeightEm != 0 ||
		s.LetterSpacing != 0 || s.LetterSpacingEm != 0 ||
		s.TextAlign != 0 || s.TextIndent != 0 || s.LineBreak != 0 || s.TextDecoration != 0 || s.TextDecorationStyle != 0 ||
		s.TextDecorationColor != 0 || s.TextDecorationThickness != (Length{}) || s.TextUnderlineOffset != (Length{}) ||
		s.TextTransform != 0 || s.FontSmoothing != 0 ||
		s.TextShadowColor != 0 || s.TextShadowOffset != (Point{}) || s.TextShadowRadius != 0 ||
		s.TextAlignVertical != 0 || s.SelectionColor != 0 ||
		s.CaretColor != 0 || s.PlaceholderColor != 0 ||
		!s.Fill.Equal(Paint{}) || !s.Stroke.Equal(Paint{}) || s.StrokeWidth != 0 ||
		s.WhiteSpace != 0 || s.UserSelect != 0 ||
		s.NumberOfLines != 0 || s.TextOverflow != 0 ||
		s.PointerEvents != 0 || s.ObjectFit != 0 || s.WritingDirection != 0 ||
		s.BackgroundClip != 0 || s.Group != "" {
		return false
	}
	if s.Gradients != nil || s.Shadows != nil || s.Filters != nil || s.BackdropFilters != nil ||
		s.StrokeDash != nil || s.FontAxes != nil || s.FontFeatures != nil ||
		s.ClipPath != nil || s.Mask != nil || s.GroupStyle != nil {
		return false
	}
	return s.Hover == nil && s.Focus == nil && s.Active == nil &&
		s.Selected == nil && s.Checked == nil && s.Indeterminate == nil &&
		s.Disabled == nil && s.FocusWithin == nil && s.AriaBusy == nil &&
		s.AriaChecked == nil && s.Expanded == nil && s.Pressed == nil &&
		s.AriaSelected == nil && s.FocusVisible == nil && s.AriaInvalid == nil &&
		s.Data == nil
}

func resolveSideBorderColor(side, fallback Color, width Points, current Color, pal driver.ColorLookup) Color {
	if side.IsDeferred() {
		return driver.ResolveColor(side, current, pal)
	}
	if side != 0 {
		return side
	}
	return resolveBorderColor(fallback, width, current, pal)
}

// diffVisualPatch returns a VisualPatch when stateStyle only sets main-thread-safe
// visual properties (background, border color, opacity, transform) with no layout,
// text, backdrop, cursor or effect changes.
func diffVisualPatch(restStyle Style, stateStyle *Style, restVS driver.ViewStyle, size Size, color Color, rtl bool, pal driver.ColorLookup) *driver.VisualPatch {
	if stateStyle == nil || !isVisualOnlyStyle(stateStyle) {
		return nil
	}
	var patch driver.VisualPatch
	if !fillVisualOnlyPatch(&patch, &restStyle, stateStyle, restVS, size, color, rtl, pal) {
		return nil
	}
	return &patch
}

// fillVisualOnlyPatch populates out for a stateStyle already verified by
// isVisualOnlyStyle without copying Style or running a full ViewStyle resolve.
func fillVisualOnlyPatch(out *driver.VisualPatch, restStyle, stateStyle *Style, restVS driver.ViewStyle, size Size, color Color, rtl bool, pal driver.ColorLookup) bool {
	if restVS.Effects != nil {
		return false
	}
	if restStyle.hasZeroSentinel() {
		return fillVisualPatchSlow(out, *restStyle, stateStyle, restVS, size, color, rtl, pal)
	}
	if len(restStyle.Shadows) != 0 || len(restStyle.Gradients) != 0 || restStyle.BackgroundClip == BackgroundClipText ||
		len(restStyle.Filters) != 0 || len(restStyle.BackdropFilters) != 0 || restStyle.Mask != nil || restStyle.ClipPath != nil {
		if restStyle.effectsWithPalette(size, color, pal) != nil {
			return false
		}
	}

	var patch driver.VisualPatch
	changed := false

	if stateStyle.Background != 0 {
		bg := resolveColor(stateStyle.Background, color, pal)
		if bg != restVS.Background {
			patch.Background = bg
			patch.HasBackground = true
			changed = true
		}
	}

	if stateStyle.BorderColor != 0 || stateStyle.BorderColors != (EdgeColors{}) {
		mergedBorderColor := restStyle.BorderColor
		if stateStyle.BorderColor != 0 {
			mergedBorderColor = stateStyle.BorderColor
		}
		mergedBorderColors := EdgeColors{
			Top:    cmpOr(stateStyle.BorderColors.Top, restStyle.BorderColors.Top),
			Right:  cmpOr(stateStyle.BorderColors.Right, restStyle.BorderColors.Right),
			Bottom: cmpOr(stateStyle.BorderColors.Bottom, restStyle.BorderColors.Bottom),
			Left:   cmpOr(stateStyle.BorderColors.Left, restStyle.BorderColors.Left),
		}
		var targetBorderWidth Points
		var targetBorderColor Color
		var targetBorders Edges
		var targetBorderColors EdgeColors
		if restStyle.BorderWidth != 0 || mergedBorderColor != 0 {
			bw := validEdge(restStyle.BorderWidth, false)
			targetBorderWidth = bw
			targetBorderColor = resolveBorderColor(mergedBorderColor, bw, color, pal)
		}
		if restStyle.Borders != (Edges{}) || mergedBorderColors != (EdgeColors{}) {
			w := restStyle.borders()
			c := EdgeColors{
				Top:    resolveSideBorderColor(mergedBorderColors.Top, mergedBorderColor, w.Top, color, pal),
				Right:  resolveSideBorderColor(mergedBorderColors.Right, mergedBorderColor, w.Right, color, pal),
				Bottom: resolveSideBorderColor(mergedBorderColors.Bottom, mergedBorderColor, w.Bottom, color, pal),
				Left:   resolveSideBorderColor(mergedBorderColors.Left, mergedBorderColor, w.Left, color, pal),
			}
			if rtl {
				w.Left, w.Right = mirrored(w.Left, w.Right, restStyle.PhysicalBorders.Widths)
				c.Left, c.Right = mirrored(c.Left, c.Right, restStyle.PhysicalBorders.Colors)
			}
			if w == All(w.Top) && c == AllColors(c.Top) {
				targetBorderWidth, targetBorderColor = w.Top, c.Top
			} else {
				targetBorderWidth, targetBorderColor, targetBorders, targetBorderColors = 0, 0, w, c
			}
		}
		if restStyle.BorderStyle == BorderNone || restStyle.BorderStyle == BorderHidden {
			targetBorderWidth, targetBorders, targetBorderColors = 0, Edges{}, EdgeColors{}
		}
		if targetBorderWidth != restVS.BorderWidth || targetBorders != restVS.Borders {
			return false
		}
		if targetBorderColor != restVS.BorderColor {
			patch.BorderColor = targetBorderColor
			patch.HasBorderColor = true
			changed = true
		}
		if targetBorderColors != restVS.BorderColors {
			patch.BorderColors = targetBorderColors
			patch.HasBorderColors = true
			changed = true
		}
	}

	if stateStyle.Opacity != (Opacity{}) {
		op := stateStyle.Opacity.Value()
		if op != restVS.Opacity {
			patch.Opacity = op
			patch.HasOpacity = true
			changed = true
		}
	}

	if stateStyle.Transform != (Transform{}) || stateStyle.Transforms != nil {
		mt, msteps := mergeTransforms(restStyle.Transform, restStyle.Transforms, stateStyle.Transform, stateStyle.Transforms)
		var tr Transform
		if len(msteps) != 0 || mt.TranslateXPercent != 0 || mt.TranslateYPercent != 0 {
			tr = resolveFrameTransform(mt, msteps, size)
		} else if mt != (Transform{}) {
			tr = mt
		}
		if tr != restVS.Transform {
			patch.Transform = tr
			patch.HasTransform = true
			changed = true
		}
	}

	if !changed {
		return false
	}
	*out = patch
	return true
}

func fillVisualPatchSlow(out *driver.VisualPatch, restStyle Style, stateStyle *Style, restVS driver.ViewStyle, size Size, color Color, rtl bool, pal driver.ColorLookup) bool {
	merged := mergeStyles(restStyle, *stateStyle)
	if merged.hasZeroSentinel() {
		merged = merged.unzeroed()
	}
	targetVS := merged.viewStyleWithPalette(size, color, rtl, pal)
	targetVS.Clip = restVS.Clip
	targetVS.Material, targetVS.Elevation = restVS.Material, restVS.Elevation
	targetVS.Hidden = restVS.Hidden
	if targetVS.Effects != nil {
		return false
	}

	var patch driver.VisualPatch
	changed := false
	if targetVS.Background != restVS.Background {
		patch.Background = targetVS.Background
		patch.HasBackground = true
		changed = true
	}
	if targetVS.BorderColor != restVS.BorderColor {
		patch.BorderColor = targetVS.BorderColor
		patch.HasBorderColor = true
		changed = true
	}
	if targetVS.BorderColors != restVS.BorderColors {
		patch.BorderColors = targetVS.BorderColors
		patch.HasBorderColors = true
		changed = true
	}
	if targetVS.Opacity != restVS.Opacity {
		patch.Opacity = targetVS.Opacity
		patch.HasOpacity = true
		changed = true
	}
	if targetVS.Transform != restVS.Transform {
		patch.Transform = targetVS.Transform
		patch.HasTransform = true
		changed = true
	}
	if !changed || patch.Apply(restVS) != targetVS {
		return false
	}
	*out = patch
	return true
}

// restPatchValue captures the rest values of every visual field touched by
// hover or active patches without allocating.
func restPatchValue(restVS driver.ViewStyle, hasHover bool, hover driver.VisualPatch, hasActive bool, active driver.VisualPatch) driver.VisualPatch {
	var p driver.VisualPatch
	if hasHover && hover.HasBackground || hasActive && active.HasBackground {
		p.Background = restVS.Background
		p.HasBackground = true
	}
	if hasHover && hover.HasBorderColor || hasActive && active.HasBorderColor {
		p.BorderColor = restVS.BorderColor
		p.HasBorderColor = true
	}
	if hasHover && hover.HasBorderColors || hasActive && active.HasBorderColors {
		p.BorderColors = restVS.BorderColors
		p.HasBorderColors = true
	}
	if hasHover && hover.HasOpacity || hasActive && active.HasOpacity {
		p.Opacity = restVS.Opacity
		p.HasOpacity = true
	}
	if hasHover && hover.HasTransform || hasActive && active.HasTransform {
		p.Transform = restVS.Transform
		p.HasTransform = true
	}
	return p
}

// restPatchFor captures the rest values of every visual field touched by hover
// or active patches so leaving hover/active restores rest immediately on the
// main thread even before the engine commit arrives.
func restPatchFor(restVS driver.ViewStyle, hover, active *driver.VisualPatch) *driver.VisualPatch {
	var hp, ap driver.VisualPatch
	hasH := hover != nil
	if hasH {
		hp = *hover
	}
	hasA := active != nil
	if hasA {
		ap = *active
	}
	p := restPatchValue(restVS, hasH, hp, hasA, ap)
	return &p
}
