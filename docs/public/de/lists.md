---
title: Listen und Scrollen
description: Native Scroll-Views und Listen, die nur die Zeilen auf dem Bildschirm bauen.
group: Kernkonzepte
order: 26
---

## Eine Scroll-View

`core.Scroll` ist die eigene Scroll-View der Plattform: Schwung, Federn und Scrollleisten sind nativ. Kinder stapeln sich in einer Spalte, oder mit `Horizontal` in einer Zeile.

```go
core.Scroll{Style: core.Style{FlexGrow: 1}, Children: []core.Node{
	core.VStack(core.Style{Padding: core.All(16), Gap: 12}, rows...),
}}
```

Setze den Innenabstand auf den Inhalt, nicht um die Scroll-View, damit die Scrollleiste am Rand bleibt.

- `Behavior` setzt Paging, Einrasten, Federn und wann die Tastatur verschwindet.
- `OnRefresh` und `Refreshing` fügen Ziehen zum Aktualisieren hinzu.
- `OnLoadMore` läuft nahe dem Ende, um die nächste Seite zu laden, aber nicht, solange `LoadingMore` true zurückgibt.
- `MinZoomScale` und `MaxZoomScale` erlauben Zoomen mit zwei Fingern.
- `OnScroll` meldet den Versatz; `Ref` scrollt aus dem Code mit `ScrollTo`, `ScrollToEnd` und `ScrollBy` und mit `RevealKey` zur Zeile eines `core.Each`.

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

## Eine Liste

`core.List` zeigt beliebig viele Zeilen und baut nur die in der Nähe des Bildschirms. `Count` sagt, wie viele, `Row` baut eine, und `Key` hält jede Zeile bei ihrem Eintrag.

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

Zeilen werden wiederverwendet: Lies `r.Index()` in Funktionen wie `ContentFunc`, nicht einmal beim Bauen der Zeile.

- `Header`, `Footer`, `Empty` und `Separator` füllen um und zwischen den Zeilen.
- `NumColumns` macht ein Raster; `Horizontal` scrollt quer.
- `StickyHeaderIndices` heftet Zeilen an, etwa Abschnittsüberschriften.
- `OnLoadMore` läuft nahe dem Ende, um die nächste Seite zu laden.
- `Alignment: core.ListAlignEnd` beginnt am Ende und folgt neuen Zeilen, wie ein Chat.
- `Ref.ScrollToIndex` scrollt zu einer Zeile.

```go
core.List{Ref: list, Count: count, EstimatedSize: 64, Row: row, OnLoadMore: loadMore,
	StickyHeaderIndices: headers(cx), Footer: core.View{Style: core.Style{Height: core.Pt(24)}}}
```

## Gruppierte Listen

`ui.FormList` zeigt Zeilen auf Karten, in Abschnitten mit Titeln, etwa Einstellungen oder Einträge nach Tagen, und auf iOS als eigene Tabelle des Systems, wenn `ui.Adapt.System` eingeschaltet ist: [eine Seite aus Zeilen](forms.md#eine-seite-aus-zeilen).

## Tabellen

`base/datatable` zeigt eine Million Zeilen mit fixierter Kopfzeile, festen Spalten, Sortierung, Auswahl sowie verschieb- und größenänderbaren Spalten. `base.Table` ist eine einfache Tabelle für kleine Daten, und `base/plot` zeichnet Diagramme.
