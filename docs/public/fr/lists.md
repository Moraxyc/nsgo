---
title: Listes et défilement
description: Vues défilantes natives, et listes qui ne construisent que les lignes à l'écran.
group: Concepts clés
order: 26
---

## Une vue défilante

`core.Scroll` est la vue défilante de la plateforme : lancers, rebonds et barres de défilement sont natifs. Les enfants s'empilent en colonne, ou en ligne avec `Horizontal`.

```go
core.Scroll{Style: core.Style{FlexGrow: 1}, Children: []core.Node{
	core.VStack(core.Style{Padding: core.All(16), Gap: 12}, rows...),
}}
```

Mettez la marge intérieure sur le contenu, pas autour de la vue défilante, pour que la barre reste au bord.

- `Behavior` règle la pagination, l'accrochage, le rebond et quand le clavier se cache.
- `OnRefresh` et `Refreshing` ajoutent le tirer pour actualiser.
- `OnLoadMore` s'exécute près de la fin, pour charger la page suivante, mais pas tant que `LoadingMore` renvoie true.
- `MinZoomScale` et `MaxZoomScale` permettent le zoom par pincement.
- `OnScroll` rapporte le décalage ; `Ref` fait défiler depuis le code avec `ScrollTo`, `ScrollToEnd` et `ScrollBy`, et jusqu'à la ligne d'un `core.Each` avec `RevealKey`.

```go
page := core.Scroll{
	OnScroll: func(e core.ScrollEvent) { y.Set(e.Offset.Y) },
	Behavior: core.ScrollBehavior{
		Paging:                    true,
		KeyboardDismissMode:       core.KeyboardDismissOnDrag,
		KeyboardShouldPersistTaps: core.KeyboardTapsHandled,
	},
	Children: []core.Node{...},
}
```

## Une liste

`core.List` affiche n'importe quel nombre de lignes et ne construit que celles proches de l'écran. `Count` dit combien, `Row` en construit une, et `Key` garde chaque ligne avec son élément.

```go
core.List{
	Count:         func() int { return len(items.Get()) },
	Key:           func(i int) any { return items.Get()[i].ID },
	EstimatedSize: 56,
	Row: func(cx *core.Scope, r core.ListRow) core.Node {
		return core.VStack(core.Style{Padding: core.All(12)},
			core.Text{ContentFunc: func() string { return items.Get()[r.Index()].Title }},
		)
	},
}
```

Les lignes sont recyclées : lisez `r.Index()` dans des fonctions comme `ContentFunc`, pas une seule fois en construisant la ligne.

- `Header`, `Footer`, `Empty` et `Separator` remplissent autour et entre les lignes.
- `NumColumns` fait une grille ; `Horizontal` défile en travers.
- `StickyHeaderIndices` épingle des lignes, comme les en-têtes de section.
- `OnLoadMore` s'exécute près de la fin, pour charger la page suivante.
- `Alignment: core.ListAlignEnd` commence à la fin et suit les nouvelles lignes, comme un chat.
- `Ref.ScrollToIndex` fait défiler jusqu'à une ligne.

```go
core.List{Ref: list, Count: count, EstimatedSize: 64, Row: row, OnLoadMore: loadMore,
	StickyHeaderIndices: headers(cx), Footer: core.View{Style: core.Style{Height: core.Pt(24)}}}
```

## Listes groupées

`ui.FormList` affiche des lignes sur des cartes, en sections titrées, comme des réglages ou des éléments par jour, et sur iOS comme le tableau du système lui-même quand `ui.Adapt.System` est activé : [une page de lignes](forms.md#une-page-de-lignes).

## Tableaux

`base/datatable` affiche un million de lignes avec en-tête collant, colonnes fixes, tri, sélection, et colonnes redimensionnables et déplaçables. `base.Table` est un tableau simple pour peu de données, et `base/plot` dessine des graphiques.
