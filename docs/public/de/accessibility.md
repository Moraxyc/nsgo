---
title: Barrierefreiheit
description: Labels, Rollen, Werte, Aktionen und Fokus für Screenreader und Tastaturen.
group: Kernkonzepte
order: 32
---

Die Komponenten von `ui` sind bereits barrierefrei. Diese Seite gilt für Views, die du selbst baust.

## Was ein Screenreader liest

- `Label`: was er sagt. Ein Text ohne Label liest seinen Inhalt.
- `Role`: was es ist, etwa `core.RoleButton`, `RoleHeader`, `RoleCheckbox` oder `RoleAdjustable`.
- `Hint`: was das Aktivieren bewirkt.
- `LabelFunc` und `HintFunc` folgen Signalen, etwa einem Sprachwechsel.
- `KeyShortcuts` (`KeyShortcutsFunc`) sagt einem Screenreader, welche Tasten das Steuerelement auslösen, geschrieben wie bei `cx.OnKey`, Alternativen durch Leerzeichen getrennt, etwa `"mod+k"` oder `"3 f5"`. Es bindet keine Taste: Rufen Sie zusätzlich `cx.OnKey` auf. `base.Button`, `base.Toggle`, `base.Checkbox` und `base.MenuItem` nehmen es an, und Steuerelemente von `ui` mit `Shortcut` melden diesen. macOS, Windows, Linux (ab GTK 4.18) und das Web melden es; iOS, Android und die übrigen Plattformen haben keine Eigenschaft dafür.

```go
core.View{
	Role:  core.RoleButton,
	Label: "Add to cart",
	Hint:  "Adds the item and opens the cart",
	OnPress: add,
	Children: []core.Node{core.Icon{SVGFunc: lucide.ShoppingCart}},
}
```

`Accessible` liest eine Gruppe als ein Element, sodass Name und Preis einer Karte zusammen kommen:

```go
core.View{Accessible: true, Label: "Apples, $1.20 a kilo", Children: []core.Node{
	core.Text{Content: "Apples"},
	core.Text{Content: "$1.20 a kilo"},
}}
```

- `AccessibilityElementsHidden` verbirgt Dekoration, etwa einen Chevron.
- `AccessibilityValue` gibt einen Wert, etwa die Zahl eines Schiebereglers.
- `AccessibilityOrientation` sagt, in welche Richtung ein Steuerelement läuft, etwa ein senkrechter Schieberegler; `base.Slider` setzt sie.
- `Checked`, `Selected`, `Expanded`, `Busy` und `Invalid` melden den Zustand eines Steuerelements.
- `AccessibilityCurrent` markiert das aktuelle Element einer Menge, etwa die Seite einer Seitennummerierung oder den Schritt eines Assistenten; `base.Pagination`, `base.Link`, `ui.Breadcrumbs` und `ui.Stepper` setzen sie.

## Sichtbare Labels

`LabelFor` verknüpft einen Text mit einem Steuerelement: Ein Druck auf den Text fokussiert das Steuerelement, und der Text benennt es.

```go
field := new(core.Ref)
return core.View{Children: []core.Node{
	core.Text{Content: "Email", LabelFor: field},
	base.Input{Ref: field},
}}
```

`LabelledBy` benennt ein Steuerelement aus mehreren Elementen.

## Aktionen

`AccessibilityActions` listet, was ein Screenreader an einem Element tun kann, etwa erhöhen und verringern; `OnAccessibilityAction` verarbeitet sie.

```go
core.View{
	Role: core.RoleAdjustable,
	Label: "Quantity",
	AccessibilityValue: func() core.AccessibilityValue {
		return core.AccessibilityValue{Max: 10, Now: float32(n.Get()), Text: fmt.Sprintf("%d items", n.Get())}
	},
	AccessibilityActions: []core.AccessibilityAction{{Name: core.ActionIncrement}, {Name: core.ActionDecrement}},
	OnAccessibilityAction: func(name string) {
		if name == core.ActionIncrement {
			n.Update(func(v int) int { return v + 1 })
		} else {
			n.Update(func(v int) int { return v - 1 })
		}
	},
	Children: quantityControls,
}
```

## Live-Änderungen

`LiveRegion` kündigt den Text einer View an, wenn er sich ändert. `core.LiveRegionPolite` wartet; `LiveRegionAssertive` unterbricht. `cx.Announce` spricht eine Meldung.

```go
core.Text{ContentFunc: func() string { return fmt.Sprintf("%d items in the basket", count.Get()) },
	LiveRegion: core.LiveRegionPolite}
```

## Fokus und Tastatur

Auf Desktops, im Web und auf Apple TV sind Views, die Drücke annehmen, Tab-Stopps. Return und Leertaste drücken die fokussierte View, und Pfeiltasten bewegen sich durch Tabs, Radiogruppen und Menüs.

- `NoFocus` entfernt einen Stopp; `Focusable` fügt einen hinzu.
- `Style.FocusVisible` zeichnet einen Fokusring nur für Tastaturfokus.
- `Ref.Focus()` verschiebt den Fokus; `core.FocusedRef(cx)` merkt sich, wo er war, um ihn später wiederherzustellen.
- Telefone mit Hardware-Tastatur können drückbare Elemente ebenfalls fokussieren.

## Die Einstellungen des Nutzers

`cx.Env()` meldet `ScreenReader()`, `ReduceMotion()`, `IncreaseContrast()`, `FontScale()` und `RTL()`. Text folgt der Textgröße des Nutzers, außer mit `NoFontScaling`.
