---
title: Button
description: Boutons, leurs variantes et tailles, boutons icônes et liens.
group: Composants
order: 41
---

`ui.Button` exécute `OnPress` quand on appuie dessus.

```go preview=button/basic
ui.Button{Text: "Save", OnPress: save}
ui.Button{Text: "Cancel", Variant: ui.ButtonSecondary, OnPress: cancel}
```

## Variantes et tailles

- `Variant` : `ButtonPrimary` (par défaut), `ButtonSecondary`, `ButtonOutline`, `ButtonGhost`, `ButtonTinted`, `ButtonDanger`, `ButtonGhostTinted` ou `ButtonGhostDanger`.
- `Size` : `SizeDefault`, `SizeSmall` ou `SizeLarge`. Les tailles tactiles de [`ui.SetAdapt`](../ui.md) rendent les boutons plus hauts.
- `Icon` ajoute une icône en tête ; `Flex` partage la largeur d'une ligne.

```go preview=button/variants
ui.Button{Text: "Delete", Variant: ui.ButtonOutline, OnPress: remove}
ui.Button{Text: "Continue", Size: ui.SizeLarge, OnPress: next}
ui.Button{Text: "Save", Icon: lucide.Check, Flex: 1, OnPress: save}
```

`Style` dispose le bouton, par exemple pour remplir son conteneur :

```go
ui.Button{Text: "Continue", Size: ui.SizeLarge,
    Style: core.Style{Width: core.Pct(100), Height: core.Pt(50)}, OnPress: next}
```

## Boutons icônes

`ui.IconButton` est une icône seule. Donnez-lui un `Label` : les lecteurs d'écran le lisent, et les ordinateurs l'affichent en infobulle.

```go preview=button/icon
ui.IconButton{Icon: lucide.Trash, Label: "Delete", Variant: ui.IconButtonGhost, OnPress: remove}
```

## États

`Disabled` prend une fonction, donc il suit un signal :

```go
ui.Button{Text: "Saving…", Disabled: saving.Get, OnPress: save}
```

`Busy` affiche un indicateur et ignore les appuis pendant une action. `BusyLabel` affiche un message à côté.

```go preview=button/busy
ui.Button{Text: "Save", Busy: saving.Get, BusyLabel: "Saving…", OnPress: save}
```

`Shortcut` affiche les touches après le texte, comme `⌘↩`. L'application lie elle-même les touches.

```go
ui.Button{Text: "Send to " + agent, Shortcut: "mod+enter", Variant: ui.ButtonPrimary, Flex: 1, Style: core.Style{MinWidth: core.Pt(0)}, OnPress: send}
```

## Liens

`ui.Link{Text: "Docs", Href: "/docs"}` est un lien dans la couleur d'accent.

## Accessibilité

Un bouton se lit comme un bouton nommé par son texte ; `Label` remplace le nom. Entrée et Espace appuient sur un bouton focalisé.

Besoin d'un bouton à votre image ? Utilisez [`base.Button`](../authoring/base.md#button).
