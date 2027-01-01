---
title: Testo
description: Mostra testo con segmenti, font, selezione e documenti.
group: Concetti chiave
order: 23
---

## Un testo

`core.Text` è un paragrafo, impaginato dal motore di testo della piattaforma. Va a capo dentro il suo riquadro.

```go
core.Text{Content: "Hello from NSGo", Style: core.Style{
	FontSize:   15,
	LineHeight: 22,
	FontWeight: core.FontWeightSemibold,
}}
```

- `Content` è fisso; `ContentFunc` segue i segnali.
- `MaxLines` limita le righe, e `EllipsizeMode` posiziona i "…".
- `AdjustsFontSizeToFit` riduce il testo finché ci sta, fino a `MinimumFontScale`.
- Il testo eredita `FontSize`, `Color`, `LineHeight` e altri campi di testo dalle viste attorno, come in CSS.

## Segmenti e link

`Spans` costruisce un testo da segmenti, ognuno con il proprio stile. Un segmento con `OnPress` è un link.

```go
core.Text{Style: core.Style{FontSize: 15}, Spans: []core.Span{
	{Content: "By continuing you agree to the "},
	{Content: "terms", Style: core.Style{TextDecoration: core.TextDecorationUnderline}, OnPress: openTerms},
	{Content: " and the "},
	{Content: "privacy policy", Style: core.Style{TextDecoration: core.TextDecorationUnderline}, OnPress: openPrivacy},
	{Content: "."},
}}
```

- `SpansFunc` ricostruisce i segmenti quando cambiano i segnali, aggiornando solo ciò che differisce.
- `Background` e `CornerRadius` di un segmento disegnano un riquadro dietro le sue parole.
- `Attachment` mette una vista, come un'icona, dentro la riga:

```go
core.Text{Style: core.Style{FontSize: 17, LineHeight: 24}, Spans: []core.Span{
	{Content: "Search with "},
	{Attachment: core.Icon{SVGFunc: lucide.Search, Style: core.Style{FontSize: 17}}},
	{Content: " NSGo"},
}}
```

## Font

`FontFamily` accetta una famiglia o un elenco in stile CSS, in cui ogni famiglia copre i caratteri che mancano alle precedenti. `core.FontMonospace` è il font a spaziatura fissa del sistema. `FontAxes` e `FontFeatures` impostano assi variabili e funzionalità OpenType.

Includi i font in `resources/` e registrali all'avvio, oppure registra dei byte in seguito:

```go
func main() { nsgo.Run(Root, nsgo.Fonts("fonts/Inter-Regular.ttf", "fonts/Inter-Bold.ttf")) }

families, err := cx.RegisterFont(data) // TrueType, OpenType, raccolta, WOFF 1.0 o WOFF2
```

I nomi restituiti per `Style.FontFamily` provengono dal font, non dal nome del file. WOFF2 accetta un solo font, non le raccolte. Il flusso compresso, le tabelle decompresse e il font ricostruito hanno ciascuno un limite di 64 MiB. Un flusso non valido restituisce un errore senza sostituire i font registrati. Sul web il testo si aggiorna quando il browser finisce di caricare il font.

`Language` imposta la lingua di un testo, il che sceglie le forme regionali dei caratteri, come i kanji giapponesi:

```go
core.Text{Spans: []core.Span{
	{Content: "日本語: "},
	{Content: "直 骨 角", Style: core.Style{Language: "ja"}},
}}
```

Il testo segue la dimensione del testo dell'utente, salvo `NoFontScaling`; `MaxFontSizeMultiplier` la limita.

`FontSmoothing: core.FontSmoothingAntialiased`, o la classe `antialiased`, disegna glifi più leggeri con antialiasing in scala di grigi su macOS (input compresi) e sul web, come `-webkit-font-smoothing: antialiased` in CSS; testo e input lo ereditano, e `FontSmoothingAuto` (`subpixel-antialiased`) ripristina il rendering della piattaforma.

## Selezione

`SelectableOn` permette all'utente di selezionare e copiare un testo. Una `View` con `Selectable` seleziona i suoi testi insieme, come una pagina web. `OnTextSelection` riporta la selezione come testo, Markdown e HTML.

`cx.MeasureText` misura una stringa in un font.

## Documenti

`base/textview` mostra Markdown o HTML: titoli, elenchi, tabelle, codice, immagini, formule e link.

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

- **Formule e diagrammi**: aggiungi [NSGo Rich](https://github.com/nsgo-dev/nsgo-rich) (`rich.Plugins()` per entrambi, oppure `nsgo-rich/formula` / `nsgo-rich/diagram` singolarmente per isolare il linking) a `Plugins` per disegnare TeX e Mermaid. Qualsiasi `textview.Plugin` può disegnare un linguaggio di codice.
- **Streaming**: `Options.Streaming` mostra un documento che arriva a pezzi, come la risposta di una chat, senza far lampeggiare Markdown a metà. `FadeIn` fa apparire gradualmente i nuovi caratteri.
- **Ricerca**: un `textview.Search` trova ed evidenzia testo tra più viste:

```go
search := textview.NewSearch(cx)
textview.ProvideSearch(cx, search)
search.SetQuery("readme")
search.Open()
```

## Modifica di testo formattato

`ui/richeditor.View` modifica testo formattato con l'aspetto del tema; `base/richeditor` ne ha la forma senza stile. Sui telefoni, una pressione prolungata seleziona e il menu di modifica del sistema offre Copia, Taglia e Incolla.

Per un controllo di testo personalizzato, `Ref.OpenEditMenu` apre il menu di modifica del sistema su un `core.Input` con il focus.
