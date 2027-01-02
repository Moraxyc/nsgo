---
title: Text
description: Text mit Spans, Schriften, Auswahl und Dokumenten anzeigen.
group: Kernkonzepte
order: 23
---

## Ein Text

`core.Text` ist ein Absatz, angeordnet von der Text-Engine der Plattform. Er bricht innerhalb seiner Box um.

```go
core.Text{Content: "Hello from NSGo", Style: core.Style{
	FontSize:   15,
	LineHeight: 22,
	FontWeight: core.FontWeightSemibold,
}}
```

- `Content` ist fest; `ContentFunc` folgt Signalen.
- `MaxLines` begrenzt die Zeilen, und `EllipsizeMode` platziert das „…“.
- `AdjustsFontSizeToFit` verkleinert Text, bis er passt, bis hinunter zu `MinimumFontScale`.
- Text erbt `FontSize`, `Color`, `LineHeight` und andere Textfelder von den umgebenden Views, wie in CSS.

## Abschnitte und Links

`Spans` baut einen Text aus Abschnitten, jeder mit eigenem Stil. Ein Span mit `OnPress` ist ein Link.

```go
core.Text{Style: core.Style{FontSize: 15}, Spans: []core.Span{
	{Content: "By continuing you agree to the "},
	{Content: "terms", Style: core.Style{TextDecoration: core.TextDecorationUnderline}, OnPress: openTerms},
	{Content: " and the "},
	{Content: "privacy policy", Style: core.Style{TextDecoration: core.TextDecorationUnderline}, OnPress: openPrivacy},
	{Content: "."},
}}
```

- `SpansFunc` baut Spans neu, wenn sich Signale ändern, und aktualisiert nur, was abweicht.
- `Background` und `CornerRadius` eines Spans zeichnen eine Box hinter seine Wörter.
- `Attachment` setzt eine View, etwa ein Icon, in die Zeile:

```go
core.Text{Style: core.Style{FontSize: 17, LineHeight: 24}, Spans: []core.Span{
	{Content: "Search with "},
	{Attachment: core.Icon{SVGFunc: lucide.Search, Style: core.Style{FontSize: 17}}},
	{Content: " NSGo"},
}}
```

## Schriften

`FontFamily` nimmt eine Familie oder eine Liste im CSS-Stil, wobei jede Familie Zeichen abdeckt, die den vorherigen fehlen. `core.FontMonospace` ist die dicktengleiche Schrift des Systems. `FontAxes` und `FontFeatures` setzen variable Achsen und OpenType-Features.

Liefere Schriften unter `resources/` aus und registriere sie beim Start, oder registriere später Bytes:

```go
func main() { nsgo.Run(Root, nsgo.Fonts("fonts/Inter-Regular.ttf", "fonts/Inter-Bold.ttf")) }

families, err := cx.RegisterFont(data) // TrueType, OpenType, Sammlung, WOFF 1.0 oder WOFF2
```

Die zurückgegebenen Namen für `Style.FontFamily` stammen aus der Schrift, nicht aus dem Dateinamen. WOFF2 unterstützt einzelne Schnitte, keine Sammlungen. Der komprimierte Datenstrom, die entpackten Tabellen und die rekonstruierte Schrift dürfen jeweils höchstens 64 MiB groß sein. Fehlerhafte Datenströme führen zu einem Fehler, ohne registrierte Schriften zu ersetzen. Im Web wird der Text aktualisiert, sobald der Browser die Schrift geladen hat.

`Language` setzt die Sprache eines Textes, was regionale Zeichenformen wählt, etwa japanische Kanji:

```go
core.Text{Spans: []core.Span{
	{Content: "日本語: "},
	{Content: "直 骨 角", Style: core.Style{Language: "ja"}},
}}
```

Text folgt der Textgröße des Nutzers, außer mit `NoFontScaling`; `MaxFontSizeMultiplier` begrenzt sie.

`FontSmoothing: core.FontSmoothingAntialiased` oder die Klasse `antialiased` zeichnet hellere, graustufen-geglättete Glyphen auf macOS (auch in Eingabefeldern) und im Web, wie CSS' `-webkit-font-smoothing: antialiased`; Text und Eingabefelder erben es, und `FontSmoothingAuto` (`subpixel-antialiased`) stellt die Darstellung der Plattform wieder her.

## Auswahl

`SelectableOn` lässt den Nutzer einen Text auswählen und kopieren. Eine `View` mit `Selectable` wählt ihre Texte gemeinsam aus, wie eine Webseite. `OnTextSelection` meldet die Auswahl als Text, Markdown und HTML.

`cx.MeasureText` misst einen String in einer Schrift.

## Dokumente

`base/textview` zeigt Markdown oder HTML: Überschriften, Listen, Tabellen, Code, Bilder, Formeln und Links.

```go
textview.TextView{
	Markdown: "## NSGo\n\nNative views from **Go**.",
	Styles:   ui.TextViewStyles(cx),
	OnLinkPress: func(e textview.LinkPressEvent) {
		if strings.HasPrefix(e.URL, "#") {
			return
		}
		cx.OpenURL(e.URL, nil)
	},
}
```

- **Formeln und Diagramme**: Füge [NSGo Rich](https://github.com/nsgo-dev/nsgo-rich) (`rich.Plugins()` für beides oder einzeln `nsgo-rich/formula` / `nsgo-rich/diagram` für Link-Isolation) zu `Plugins` hinzu, um TeX und Mermaid zu zeichnen. Jedes `textview.Plugin` kann eine Code-Sprache zeichnen.
- **Streaming**: `Options.Streaming` zeigt ein Dokument, das in Stücken ankommt, etwa eine Chat-Antwort, ohne halb geschriebenes Markdown aufblitzen zu lassen. `FadeIn` blendet neue Zeichen ein.
- **Suche**: Ein `textview.Search` findet und markiert Text über Views hinweg:

```go
search := textview.NewSearch(cx)
textview.ProvideSearch(cx, search)
search.SetQuery("readme")
search.Open()
```

## Rich-Text-Bearbeitung

`ui/richeditor.View` bearbeitet Rich Text im Aussehen des Themes; `base/richeditor` hat die ungestylte Form. Auf Telefonen wählt ein langer Druck aus, und das Bearbeitungsmenü des Systems bietet Kopieren, Ausschneiden und Einsetzen.

Für ein eigenes Textsteuerelement öffnet `Ref.OpenEditMenu` das Bearbeitungsmenü des Systems über einem fokussierten `core.Input`.
