---
title: Texte
description: Afficher du texte avec des segments, des polices, la sélection et des documents.
group: Concepts clés
order: 23
---

## Un texte

`core.Text` est un paragraphe, mis en page par le moteur de texte de la plateforme. Il passe à la ligne dans sa boîte.

```go
core.Text{Content: "Hello from NSGo", Style: core.Style{
	FontSize:   15,
	LineHeight: 22,
	FontWeight: core.FontWeightSemibold,
}}
```

- `Content` est fixe ; `ContentFunc` suit des signaux.
- `MaxLines` limite les lignes, et `EllipsizeMode` place le « … ».
- `AdjustsFontSizeToFit` réduit le texte pour qu'il tienne, jusqu'à `MinimumFontScale`.
- Le texte hérite de `FontSize`, `Color`, `LineHeight` et d'autres champs de texte des vues qui l'entourent, comme en CSS.

## Segments et liens

`Spans` construit un texte à partir de segments, chacun avec son style. Un segment avec `OnPress` est un lien.

```go
core.Text{Style: core.Style{FontSize: 15}, Spans: []core.Span{
	{Content: "By continuing you agree to the "},
	{Content: "terms", Style: core.Style{TextDecoration: core.TextDecorationUnderline}, OnPress: openTerms},
	{Content: " and the "},
	{Content: "privacy policy", Style: core.Style{TextDecoration: core.TextDecorationUnderline}, OnPress: openPrivacy},
	{Content: "."},
}}
```

- `SpansFunc` reconstruit les segments quand les signaux changent, en ne mettant à jour que ce qui diffère.
- `Background` et `CornerRadius` d'un segment dessinent une boîte derrière ses mots.
- `Attachment` place une vue, comme une icône, dans la ligne :

```go
core.Text{Style: core.Style{FontSize: 17, LineHeight: 24}, Spans: []core.Span{
	{Content: "Search with "},
	{Attachment: core.Icon{SVGFunc: lucide.Search, Style: core.Style{FontSize: 17}}},
	{Content: " NSGo"},
}}
```

## Polices

`FontFamily` prend une famille ou une liste à la CSS, chaque famille couvrant les caractères qui manquent aux précédentes. `core.FontMonospace` est la police à chasse fixe du système. `FontAxes` et `FontFeatures` règlent les axes variables et les fonctionnalités OpenType.

Livrez les polices sous `resources/` et enregistrez-les au démarrage, ou enregistrez des octets plus tard :

```go
func main() { nsgo.Run(Root, nsgo.Fonts("fonts/Inter-Regular.ttf", "fonts/Inter-Bold.ttf")) }

families, err := cx.RegisterFont(data) // TrueType, OpenType, collection, WOFF 1.0 ou WOFF2
```

Les noms renvoyés pour `Style.FontFamily` proviennent de la fonte, pas du nom du fichier. WOFF2 accepte une seule fonte, pas les collections. Le flux compressé, les tables décompressées et la fonte reconstituée sont chacun limités à 64 Mio. Un flux invalide renvoie une erreur sans remplacer les fontes enregistrées. Sur le web, le texte est actualisé dès que le navigateur a chargé la fonte.

`Language` fixe la langue d'un texte, ce qui choisit les formes régionales des caractères, comme les kanji japonais :

```go
core.Text{Spans: []core.Span{
	{Content: "日本語: "},
	{Content: "直 骨 角", Style: core.Style{Language: "ja"}},
}}
```

Le texte suit la taille de texte de l'utilisateur, sauf avec `NoFontScaling` ; `MaxFontSizeMultiplier` la plafonne.

`FontSmoothing: core.FontSmoothingAntialiased`, ou la classe `antialiased`, dessine des glyphes plus légers, lissés en niveaux de gris, sur macOS (champs de saisie compris) et le web, comme `-webkit-font-smoothing: antialiased` en CSS ; le texte et les champs de saisie en héritent, et `FontSmoothingAuto` (`subpixel-antialiased`) rétablit le rendu de la plateforme.

## Sélection

`SelectableOn` permet à l'utilisateur de sélectionner et copier un texte. Une `View` avec `Selectable` sélectionne ses textes ensemble, comme une page web. `OnTextSelection` rapporte la sélection en texte, Markdown et HTML.

`cx.MeasureText` mesure une chaîne dans une police.

## Documents

`base/textview` affiche du Markdown ou du HTML : titres, listes, tableaux, code, images, formules et liens.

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

- **Formules et diagrammes** : ajoutez [NSGo Rich](https://github.com/nsgo-dev/nsgo-rich) (`rich.Plugins()` pour les deux, ou `nsgo-rich/formula` / `nsgo-rich/diagram` séparément pour isoler l'édition de liens) à `Plugins` pour dessiner du TeX et du Mermaid. Tout `textview.Plugin` peut dessiner un langage de code.
- **Flux** : `Options.Streaming` affiche un document qui arrive par morceaux, comme une réponse de chat, sans faire clignoter du Markdown à moitié écrit. `FadeIn` fait apparaître les nouveaux caractères en fondu.
- **Recherche** : un `textview.Search` trouve et surligne du texte à travers les vues :

```go
search := textview.NewSearch(cx)
textview.ProvideSearch(cx, search)
search.SetQuery("readme")
search.Open()
```

## Édition de texte enrichi

`ui/richeditor.View` édite du texte enrichi avec l'apparence du thème ; `base/richeditor` en a la forme sans style. Sur téléphone, un appui long sélectionne et le menu d'édition du système propose Copier, Couper et Coller.

Pour un contrôle de texte personnalisé, `Ref.OpenEditMenu` ouvre le menu d'édition du système sur un `core.Input` focalisé.
