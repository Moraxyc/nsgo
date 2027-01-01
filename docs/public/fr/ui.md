---
title: Référence des composants
description: Les composants les plus utilisés, leurs variantes, états et accessibilité.
group: Composants
order: 40
---

Voici les composants de `ui` : stylés, thématisés et accessibles. Chaque page commence par l'exemple le plus court. La [galerie](https://nsgo.dev/gallery/) montre chaque composant dans le navigateur.

## Adapter aux appareils et aux fenêtres

Les composants ont la même taille, la même forme et le même aspect sur chaque appareil. `ui.SetAdapt` à la racine les adapte, chaque aspect à part :

```go
func Root(cx *core.Scope) core.Node {
	ui.SetAdapt(cx, ui.Adapt{Touch: ui.TouchAuto, Compact: ui.CompactAuto, System: ui.SystemAuto})
	// ...
}
```

- `Touch` donne aux boutons 40, 44 et 48 points de haut, aux champs la hauteur d'un bouton par défaut et aux lignes de formulaire au moins 48 points. `ui.TouchAuto` l'applique sur les écrans tactiles, dans le navigateur d'un téléphone aussi.
- `Compact` ouvre les dialogues, menus et sélecteurs dans des feuilles depuis le bas. `ui.CompactAuto` l'applique tant que la fenêtre fait moins de 600 points de large.
- `System` affiche l'interrupteur propre à la plateforme. `ui.SystemAuto` l'applique sur macOS et iOS ; `ui.SystemOn` ajoute Android. Sur iOS, les boutons, menus, listes de choix, onglets segmentés, barres de progression, jauges et indicateurs de chargement sont aussi ceux d'UIKit, en Liquid Glass à partir d'iOS 26, une `ui.FormList` est son tableau ([une page de lignes](forms.md#une-page-de-lignes)), et les sections de formulaire placées ailleurs prennent les mesures du système ; un contrôle qui demande ce qu'UIKit n'a pas, comme une liste avec recherche, garde l'apparence d'ui. `Symbol`, à côté d'`Icon`, nomme le SF Symbol qu'ils y affichent à sa place, comme `ui.Button{Icon: lucide.Share, Symbol: "square.and.arrow.up"}`.
- Chaque aspect est désactivé tant qu'il n'est pas défini ; `ui.TouchOn` et `ui.CompactOn` l'appliquent sur chaque appareil. Un `SetAdapt` plus profond vaut pour son sous-arbre ; pour changer un aspect, modifiez `ui.AdaptOf(cx)`.

## Actions

- [Button](ui/button.md) : boutons, boutons icônes et liens.

## Texte et saisie

- [Text](ui/text.md) : paragraphes, segments et liens.
- [Input](ui/input.md) : champs de texte.
- [Checkbox](ui/checkbox.md), [Switch](ui/switch.md), [Select](ui/select.md) et [Slider](ui/slider.md).

## Collections

- [List](ui/list.md) : n'importe quel nombre de lignes, avec sélection.
- [Scroll](ui/scroll.md) : vues défilantes avec pagination, accrochage, zoom et actualisation.

## Navigation

- [Tabs](ui/tabs.md) : listes d'onglets, contrôles segmentés et barre d'onglets du système.

## Superpositions

- [Dialog](ui/dialog.md) : modales, feuilles et alertes.
- [Menu](ui/menu.md) : menus et menus contextuels.

## Toasts

`ui.Toaster` affiche de courts messages qui partent d'eux-mêmes. `Limit` les met en file, `ToastContent.Action` ajoute un bouton, et `Toasts.Style` les restyle tous.

## Plus dans la galerie

Tableaux, graphiques, éditeur de code, texte enrichi, terminal, dock, palette de commandes, et sélecteurs de couleur, de date et d'emoji.

Certains grands composants peuvent être copiés dans votre application pour les modifier : chat, éditeur de code, graphe de commits, vue de diff, sélecteur de fichiers, diagramme de flux, éditeur enrichi et terminal. Voir [Copier des composants](copying-components.md).
