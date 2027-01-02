package main

import (
	"fmt"

	"github.com/nsgo-dev/nsgo/core"

	"github.com/nsgo-dev/nsgo/examples/gallery/locales"
	"github.com/nsgo-dev/nsgo/ui"
)

const lorem = "Native text, typeset once on the engine with the platform's text engine and drawn on the main thread without any layout work."

// bodyStyle is body text's type; bodyInk its color, for a StyleFunc.
var bodyStyle = core.Style{FontSize: 15, LineHeight: 22}

func bodyInk(cx *core.Scope) func() core.Style {
	return func() core.Style { return core.Style{Color: core.ColorText} }
}

// linkStyle is a link's look, for a span's StyleFunc.
func linkStyle(cx *core.Scope) func() core.Style {
	return func() core.Style {
		return core.Style{
			TextDecoration:      core.TextDecorationUnderline,
			Color:               core.ColorAccent,
			TextDecorationColor: core.ColorAccent.Faded(0.5),
		}
	}
}

// specimenRow is a labeled specimen: a quiet label (and the property it
// shows, in code) above the text.
func specimenRow(cx *core.Scope, lbl, codeText string, first bool, children ...core.Node) core.Node {
	s := core.Style{Gap: 8}
	if !first {
		s = s.Merge(core.Style{Padding: core.Edges{Top: 12}, Borders: core.Edges{Top: 1}, BorderColors: core.EdgeColors{Top: ui.ColorLine}})
	}
	head := core.HStack(
		core.Style{AlignItems: core.AlignBaseline, Gap: 8},
		core.Text{Content: lbl, Style: core.Style{FlexGrow: 1, FontSize: 13, Color: core.ColorTextMuted}},
	)
	if codeText != "" {
		head.Children = append(head.Children, core.Text{Content: codeText, MaxLines: 1, Style: core.Style{FontSize: 12, FontFamily: ui.Mono, Color: ui.ColorFaint}})
	}
	return core.VStack(s, append([]core.Node{head}, children...)...)
}

func linksCard(cx *core.Scope) core.Node {
	tr := locales.For(cx)
	tapped := core.NewSignal(cx, tr.TextNothingYet())
	set := func(s string) func(core.PressEvent) { return func(core.PressEvent) { tapped.Set(s) } }
	b := bodyStyle.Merge(core.Style{Color: core.ColorText})
	b.FontSize, b.LineHeight = 16, 25
	link := core.Style{
		TextDecoration:      core.TextDecorationUnderline,
		Color:               core.ColorAccent,
		TextDecorationColor: core.ColorAccent.Faded(0.5),
	}
	boldLink := link
	boldLink.FontWeight = ui.Bold
	return Card{Title: tr.TextSpansAndLinks(), Description: tr.TextSpansWithPressesOfTheir(), Children: []core.Node{
		core.Text{OnPress: set(tr.TextTheSentenceNotALink()), Style: b, TestID: "links", Spans: []core.Span{
			{Content: tr.TextByContinuingYouAgreeTo()},
			{Content: tr.TextTermsOfService(), Style: link, OnPress: set(tr.TextTermsOfService())},
			{Content: tr.TextAndThe()},
			{Content: tr.TextPrivacyPolicy(), Style: link, OnPress: set(tr.TextPrivacyPolicy())},
			{Content: tr.TextWhichMention()},
			{Content: tr.TextBold(), Style: core.Style{FontWeight: ui.Bold}},
			{Content: "links", Style: boldLink, OnPress: set(tr.TextALinkInsideBoldText())},
			{Content: tr.TextToo(), Style: core.Style{FontWeight: ui.Bold}},
			{Content: "."},
		}},
	}, Footer: []core.Node{
		Caption{Label: tr.TextPressed(), Note: tapped.Get},
	}}
}

func inlineCard(cx *core.Scope) core.Node {
	tr := locales.For(cx)
	tints := ui.TintsOf(cx)
	fin := ui.FinOf(cx)
	likes := core.NewSignal(cx, 3)
	b := bodyStyle.Merge(core.Style{Color: core.ColorText})
	b.FontSize, b.LineHeight = 16, 28
	return Card{Title: tr.TextInlineViewsAndImages(), Description: tr.TextTheyWrapWithTheLine(), Children: []core.Node{
		core.Text{Style: b, Spans: []core.Span{
			{Content: tr.TextMadeWith()},
			{Attachment: core.Image{Source: core.ImageSource{Data: logoPNG}, Style: core.Style{Width: core.Pt(18), Height: core.Pt(18), CornerRadius: 5}}},
			{Content: tr.TextNsgoStatus()},
			{Attachment: core.View{
				Style:     core.Style{Direction: core.Row, AlignItems: core.AlignCenter, CornerRadius: 9, Padding: core.Symmetric(0, 8), Height: core.Pt(18), Gap: 4},
				StyleFunc: func() core.Style { return core.Style{Background: tints.Up()} },
				Children: []core.Node{
					core.View{Style: core.Style{Width: core.Pt(6), Height: core.Pt(6), CornerRadius: 3, Background: core.ColorSuccess}},
					core.Text{Content: tr.TextLive(), Style: core.Style{FontSize: 11, FontWeight: core.FontWeightBold, LetterSpacing: 0.5, Color: core.ColorSuccess}},
				},
			}},
			{Content: tr.TextAndAButtonInsideThe()},
			{Attachment: ui.Press{OnPress: func() { likes.Update(func(n int) int { return n + 1 }) }, Scale: 0.9, Label: tr.TextLike(), HitSlop: 10, Children: []core.Node{
				core.View{
					Style:     core.Style{CornerRadius: 11, Padding: core.Symmetric(0, 9), Height: core.Pt(22), JustifyContent: core.JustifyCenter, Background: ui.ColorRaised, BorderWidth: 1, BorderColor: core.ColorBorder},
					StyleFunc: func() core.Style { return fin.Raised().Style() },
					Children: []core.Node{
						core.Text{ContentFunc: core.Format("♥ %d", likes), Style: core.Style{FontSize: 13, Color: core.ColorAccent}},
					},
				},
			}}},
			{Content: tr.TextThatTakesPressesOfIts()},
		}},
	}}
}

func fontsCard(cx *core.Scope) core.Node {
	tr := locales.For(cx)
	fin := ui.FinOf(cx)
	glow := func() core.Color {
		if cx.Dark() {
			return ui.Alpha(core.ColorAccent, 0.6)
		}
		return ui.Alpha(core.ColorAccent, 0.3)
	}
	drop := func() core.Color {
		if cx.Dark() {
			return ui.Black(0.9)
		}
		return ui.Black(0.22)
	}
	return Card{Title: tr.TextType(), Description: tr.TextCustomFontsWeightsStylesSpacing(), Children: []core.Node{
		specimenRow(cx, tr.TextCustomFonts(), "nsgo.Fonts", true,
			core.Text{Content: tr.TextCustomFonts(), Style: core.Style{FontFamily: "Pacifico", FontSize: 34, LineHeight: 52, Color: core.ColorAccent}},
			core.Text{Spans: []core.Span{{Content: "Go Smallcaps "}, {Content: "and its italic", Style: core.Style{FontStyle: core.FontStyleItalic}}},
				TestID: "app-font", Style: core.Style{FontFamily: "Go Smallcaps", FontSize: 20, Color: core.ColorText}},
		),
		specimenRow(cx, tr.TextWeightStyleSpacing(), "FontWeight, FontStyle", false,
			core.Text{Style: core.Style{FontSize: 17, Color: core.ColorText}, Spans: []core.Span{
				{Content: tr.TextLight(), Style: core.Style{FontWeight: core.FontWeightLight}},
				{Content: tr.TextBold2(), Style: core.Style{FontWeight: ui.Bold}},
				{Content: tr.TextItalic(), Style: core.Style{FontStyle: core.FontStyleItalic}},
				{Content: tr.TextBoth(), Style: core.Style{FontWeight: ui.Bold, FontStyle: core.FontStyleItalic}},
				{Content: tr.TextSpaced(), Style: core.Style{LetterSpacing: 4, Color: core.ColorTextMuted}},
			}}),
		specimenRow(cx, tr.TextDecorations(), "TextDecoration", false,
			core.Text{Style: core.Style{FontSize: 17, Color: core.ColorText}, Spans: []core.Span{
				{Content: tr.TextUnderline(), Style: core.Style{TextDecoration: core.TextDecorationUnderline}},
				{Content: " "},
				{Content: tr.TextStrikethrough(), Style: core.Style{
					TextDecoration:      core.TextDecorationLineThrough,
					Color:               core.ColorTextMuted,
					TextDecorationColor: core.ColorDanger,
				}},
				{Content: " "},
				{Content: tr.TextWavy(), Style: core.Style{
					TextDecoration:      core.TextDecorationUnderline,
					TextDecorationStyle: core.DecorationWavy,
					Color:               ui.ColorInfo,
					TextDecorationColor: ui.ColorInfo,
				}},
			}}),
		specimenRow(cx, tr.TextTransforms(), "TextTransform", false,
			core.Text{Style: core.Style{FontSize: 17, Color: core.ColorText}, Spans: []core.Span{
				{Content: "uppercase ", Style: core.Style{TextTransform: core.TextTransformUppercase}},
				{Content: "capitalized words here", Style: core.Style{TextTransform: core.TextTransformCapitalize, Color: core.ColorTextMuted}},
			}}),
		specimenRow(cx, tr.TextShadows(), "TextShadow…", false,
			core.HStack(
				core.Style{Gap: 12},
				core.Text{Content: tr.TextGlow(), Style: core.Style{FontSize: 26, FontWeight: core.FontWeight(800), TextShadowRadius: 5, Color: core.ColorAccent}, StyleFunc: func() core.Style { return core.Style{TextShadowColor: glow()} }},
				core.View{
					Style:     core.Style{Height: core.Pt(48), Padding: core.Symmetric(0, 14), JustifyContent: core.JustifyCenter, CornerRadius: ui.RadiusControl, BorderCurve: core.BorderCurveContinuous, Background: ui.ColorRaised, BorderWidth: 1, BorderColor: core.ColorBorder},
					StyleFunc: func() core.Style { return fin.Raised().Style() },
					Children: []core.Node{
						core.Text{Content: tr.TextDropShadow(), Style: core.Style{FontSize: 26, FontWeight: core.FontWeight(800), TextShadowOffset: core.Point{X: 2, Y: 3}, TextShadowRadius: 1.5, Color: ui.ColorInfo}, StyleFunc: func() core.Style { return core.Style{TextShadowColor: drop()} }},
					},
				},
			)),
	}}
}

func scalingCard(cx *core.Scope) core.Node {
	tr := locales.For(cx)
	env := cx.Env()
	b := bodyStyle.Merge(core.Style{Color: core.ColorText})
	b.FontSize = 17
	fixed := core.Text{Content: tr.TextFixedSize(), Style: b}
	fixed.NoFontScaling = true
	capped := core.Text{Content: tr.TextAtMost12(), Style: b}
	capped.MaxFontSizeMultiplier = 1.2
	return Card{Title: tr.TextSystemTextSize(), Description: tr.TextEnvFontscaleAndItsLimits(), Actions: []core.Node{
		core.Text{ContentFunc: func() string {
			s := env.FontScale()
			if s == 0 {
				s = 1
			}
			return fmt.Sprintf("%.2f×", s)
		}, Style: core.Style{FontSize: 15, FontWeight: core.FontWeightMedium, Color: core.ColorAccent}},
	}, Children: []core.Node{
		specimenRow(cx, tr.TextDefault(), "", true, core.Text{Content: tr.TextScalesWithTheSystemSetting(), Style: b}),
		specimenRow(cx, tr.TextFixed(), "NoFontScaling", false, fixed),
		specimenRow(cx, tr.TextCapped(), "MaxFontSizeMultiplier: 1.2", false, capped),
	}}
}

func truncationCard(cx *core.Scope) core.Node {
	tr := locales.For(cx)
	b := bodyStyle.Merge(core.Style{Color: core.ColorText})
	head := core.Text{Content: lorem, MaxLines: 1, Style: b}
	head.EllipsizeMode = core.EllipsizeHead
	mid := core.Text{Content: lorem, MaxLines: 1, Style: b}
	mid.EllipsizeMode = core.EllipsizeMiddle
	clip := core.Text{Content: lorem, MaxLines: 1, Style: b}
	clip.EllipsizeMode = core.EllipsizeClip
	return Card{Title: tr.TextTruncation(), Description: tr.TextMaxlinesAndEllipsizemode(), Children: []core.Node{
		specimenRow(cx, tr.TextTwoLinesTail(), "MaxLines: 2", true, core.Text{Content: lorem, MaxLines: 2, Style: b}),
		specimenRow(cx, tr.TextOneLineHead(), "EllipsizeHead", false, head),
		specimenRow(cx, tr.TextOneLineMiddle(), "EllipsizeMiddle", false, mid),
		specimenRow(cx, tr.TextOneLineClip(), "EllipsizeClip", false, clip),
		specimenRow(cx, tr.TextCenteredThreeLines(), "TextAlignCenter", false, core.Text{Content: lorem + " " + lorem, MaxLines: 3, Style: bodyStyle.Merge(core.Style{TextAlign: core.TextAlignCenter, Color: core.ColorTextMuted})}),
	}}
}

const (
	chineseText  = "原生文本在引擎线程上一次排版，在主线程上直接绘制。中文在任意两个汉字之间都可以换行，但句号、逗号和右括号不会出现在行首，左括号也不会留在行尾（就像这样）。"
	japaneseText = "日本語の文章は、ひらがな・カタカナ・漢字に Latin の単語や数字（2024年）を混ぜて組みます。句読点は行頭に来ません。"
	arabicText   = "النص الأصلي يُنضَّد مرة واحدة على خيط المحرك ثم يُرسم على الخيط الرئيسي دون أي عمل إضافي في التخطيط."
)

func cjkCard(cx *core.Scope) core.Node {
	tr := locales.For(cx)
	b := bodyStyle.Merge(core.Style{Color: core.ColorText})
	mid := core.Text{Content: japaneseText, MaxLines: 1, Style: b}
	mid.EllipsizeMode = core.EllipsizeMiddle
	return Card{Title: tr.TextChineseAndJapanese(), Description: tr.TextLinesBreakBetweenCharactersNever(), Children: []core.Node{
		specimenRow(cx, tr.TextChineseParagraph(), "", true, core.Text{Content: chineseText, Style: b}),
		specimenRow(cx, tr.TextJapaneseKanaKanjiAndLatin(), "", false, core.Text{Content: japaneseText, Style: b}),
		specimenRow(cx, tr.TextTwoLinesTail(), "MaxLines: 2", false, core.Text{Content: chineseText, MaxLines: 2, Style: b}),
		specimenRow(cx, tr.TextOneLineMiddle(), "EllipsizeMiddle", false, mid),
	}}
}

func verticalTextCard(cx *core.Scope) core.Node {
	tr := locales.For(cx)
	heading := core.Style{FontSize: 24, LineHeight: 32, FontWeight: core.FontWeightSemibold, Color: core.ColorText}
	colStyle := core.Style{FontSize: 16, LineHeight: 24, Color: core.ColorText, Height: core.Pt(110)}
	return Card{Title: tr.TextVertical(), Description: tr.TextVerticalDescription(), Children: []core.Node{
		specimenRow(cx, tr.TextVerticalHeading(), "WritingModeVerticalRL", true,
			core.HStack(core.Style{AlignItems: core.AlignStart, Gap: 20},
				core.Text{Content: "月華渡口", WritingMode: core.WritingModeVerticalRL, Style: heading},
				core.Text{Content: "「月華（ー）NSGo」", WritingMode: core.WritingModeVerticalRL, Style: core.Style{FontSize: 16, LineHeight: 24, Color: core.ColorTextMuted}},
			),
		),
		specimenRow(cx, tr.TextVerticalColumns(), "Height + MaxLines", false,
			core.HStack(core.Style{AlignItems: core.AlignStart, Gap: 24},
				core.Text{Content: "月華渡口秋風起，一葉扁舟入翠微。", WritingMode: core.WritingModeVerticalRL, Style: colStyle},
				core.Text{Content: "月華渡口秋風起，一葉扁舟入翠微。", WritingMode: core.WritingModeVerticalRL, MaxLines: 1, Style: colStyle.Merge(core.Style{Color: core.ColorTextMuted})},
			),
		),
	}}
}

func rtlTextCard(cx *core.Scope) core.Node {
	tr := locales.For(cx)
	b := bodyStyle.Merge(core.Style{Color: core.ColorText})
	rtl := b
	rtl.WritingDirection = core.WritingRTL
	return Card{Title: tr.TextRightToLeft(), Description: tr.TextArabicAndHebrewMixedWith(), Children: []core.Node{
		specimenRow(cx, tr.TextArabicParagraph(), "WritingRTL", true, core.Text{Content: arabicText, Style: rtl}),
		specimenRow(cx, tr.TextArabicEnglishAndNumbersIn(), "", false, core.Text{Content: "تم شحن الطلب رقم 4521 عبر DHL في 12 مارس، والتسليم خلال 3 أيام.", Style: b}),
		specimenRow(cx, tr.TextHebrew(), "", false, core.Text{Content: "שלום! הגרסה 2.0 של NSGo זמינה עכשיו (גם ב-Linux).", Style: b}),
		specimenRow(cx, tr.TextOneLineTail(), "MaxLines: 1", false, core.Text{Content: arabicText, MaxLines: 1, Style: b}),
	}}
}

func alignmentCard(cx *core.Scope) core.Node {
	tr := locales.For(cx)
	const sentence = "Short, aligned in its box"
	const paragraph = "Justified text spreads the spaces of every line across the box, except on the last line of a paragraph, which stays at its start."
	aligned := func(a core.TextAlign) core.Style {
		s := bodyStyle.Merge(core.Style{Color: core.ColorText})
		s.TextAlign = a
		return s
	}
	return Card{Title: tr.TextAlignment(), Description: tr.TextTextalignInLeftToRight(), Children: []core.Node{
		specimenRow(cx, tr.TextStart(), "TextAlignStart", true, core.Text{Content: sentence, Style: aligned(core.TextAlignStart)}),
		specimenRow(cx, tr.TextCenter(), "TextAlignCenter", false, core.Text{Content: sentence, Style: aligned(core.TextAlignCenter)}),
		specimenRow(cx, tr.TextEnd(), "TextAlignEnd", false, core.Text{Content: sentence, Style: aligned(core.TextAlignEnd)}),
		specimenRow(cx, tr.TextJustify(), "TextAlignJustify", false, core.Text{Content: paragraph, Style: aligned(core.TextAlignJustify)}),
		specimenRow(cx, tr.TextJustifyChinese(), "TextAlignJustify", false, core.Text{Content: chineseText, Style: aligned(core.TextAlignJustify)}),
		specimenRow(cx, tr.TextStartInArabic(), "TextAlignStart", false, core.Text{Content: arabicText, Style: aligned(core.TextAlignStart)}),
	}}
}

func selectionCard(cx *core.Scope) core.Node {
	tr := locales.For(cx)
	b := bodyStyle
	b.Color = core.ColorText
	b.SelectionColor = core.ColorAccent.Faded(0.35)
	own := core.Text{Content: tr.TextThisTextSelectsOnIts(), Style: b}
	own.Selectable = core.SelectableOn
	out := core.Text{Content: tr.TextThisOneStaysOutOf(), Style: b.Merge(core.Style{Color: ui.ColorFaint})}
	out.Selectable = core.SelectableOff
	across := core.VStack(
		core.Style{Gap: 8},
		core.Text{Content: tr.TextASelectableViewSelectsAcross(), Style: b},
		core.Text{Content: tr.TextStartInOneEndIn(), Style: b},
		out,
	)
	across.Selectable = true
	return Card{Title: tr.TextSelection(), Description: Hint(cx, tr.TextLongPressToSelect(), tr.TextDragOrDoubleOrTriple()), Actions: []core.Node{ui.Badge{Text: "NSGo"}}, Children: []core.Node{
		specimenRow(cx, tr.TextOnItsOwn(), "SelectableOn", true, own),
		specimenRow(cx, tr.TextAcrossTexts(), "View.Selectable", false, across),
	}}
}

// textDemo is core.Text: spans and links, inline views, fonts, the
// system's text size, truncation, Chinese, Japanese and right-to-left
// text, alignment and selection.
func textDemo(cx *core.Scope) core.Node {
	return demoPage(cx, pageProps{}, linksCard, inlineCard, fontsCard, scalingCard, truncationCard, cjkCard, verticalTextCard, rtlTextCard, alignmentCard, selectionCard)
}
