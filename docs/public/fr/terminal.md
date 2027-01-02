---
title: Terminal
description: Exécuter un programme ou afficher une session distante dans un terminal.
group: Concepts clés
order: 35
---

## Une session

`base/terminal` exécute une session de terminal et l'affiche ; `ui/terminal` ajoute l'apparence de `ui`, un menu contextuel et une barre de touches tactile. L'application crée la session et la ferme.

```go
t, err := terminal.New(terminal.Options{CursorBlink: true})
if err != nil {
	return core.Text{Content: err.Error()}
}
cx.Cleanup(func() { t.Close() })
return terminal.View{
	Terminal: t, AutoFocus: true,
	MinimumContrast: 4.5, PaddingColor: terminal.PaddingExtend,
	Style: core.Style{FlexGrow: 1},
}
```

- Sur ordinateur, il exécute un programme local ; fixez `Command` pour le choisir.
- Téléphones et navigateurs se connectent à un programme distant via `Options.Conn`, un `io.ReadWriteCloser` comme un adaptateur WebSocket.
- La version navigateur embarque libghostty-vt en WebAssembly, sans rien à installer.

## Apparence

- `Font`, `Theme` et `DarkTheme` fixent la police et les couleurs.
- `MinimumContrast: 4.5` garde le texte lisible sur tout fond.
- `Padding` et `PaddingColor` fixent l'espace autour de la grille.
- `Options.Cursor` et `CursorBlink` règlent le curseur.

## Recherche

`Search(text)` surligne les correspondances, `SearchNext` et `SearchPrevious` les parcourent, et `EndSearch` les efface.

## Touches et zoom

`Keybinds` change les raccourcis. Par défaut, `mod+=` et `mod+-` zooment et `mod+0` réinitialise.

```go
ref := &terminal.Ref{}
view := terminal.View{
	Terminal: session, Ref: ref,
	Keybinds: []terminal.Keybind{
		{Key: "ctrl+shift+k", Action: terminal.ClearScreen},
		{Key: "mod+=", Action: terminal.IncreaseFontSize, Amount: 2},
	},
}
```

`Ref.SetFontSize` et `Ref.Perform` exécutent des actions depuis les contrôles de l'application.

## Souris et menus

- Les programmes qui demandent la souris reçoivent clics et glissements ; Maj sélectionne toujours, sauf si le programme la demande ; `MouseShiftCapture` change ce choix. Un `MouseReporting` qui renvoie false garde la souris pour la sélection.
- `ReadOnly: true` affiche la sortie du programme sans lui envoyer les touches, les collages, la souris ni le focus ; sélectionner, copier, chercher et défiler fonctionnent toujours.
- Le clic droit ouvre Copier, Coller, Tout sélectionner et Effacer. `RightClickAction` le change.
- Les programmes peuvent afficher des images avec le protocole Kitty ; `Options.ImageLimit` plafonne leur mémoire.

## Liens et presse-papiers

- Cmd-clic (Ctrl-clic sur Windows et Linux) ouvre les URL et chemins de fichiers locaux.
- Les programmes ne peuvent lire ni écrire le presse-papiers sans `AllowClipboardRead` et `AllowClipboardWrite`.
