---
title: Glisser-déposer
description: Glisser des valeurs entre les vues, et des fichiers hors de l'application.
group: Concepts clés
order: 29
---

## Dans l'application

`base/dragdrop` relie une `Source` et une `Target` dans une même `Area` :

```go
import "github.com/nsgo-dev/nsgo/base/dragdrop"

dragdrop.Area{Children: []core.Node{
	dragdrop.Source{
		View: core.View{
			Label: "Film", TestID: "poster",
			Style: core.Style{Width: core.Pt(80), Height: core.Pt(80)},
			Children: []core.Node{core.Text{Content: "Poster"}},
		},
		Data: func() any { return filmID },
		Preview: func(any) core.Node { return core.Text{Content: "Film"} },
	},
	dragdrop.Target{
		View: core.View{
			TestID: "playlist",
			Style: core.Style{Width: core.Pt(160), Height: core.Pt(80)},
			Children: []core.Node{core.Text{Content: "Playlist"}},
		},
		Accept: func(value any) bool { _, ok := value.(string); return ok },
		OnDrop: func(e dragdrop.Event) { addToPlaylist(e.Data.(string)) },
	},
}}
```

- `Data` s'exécute au début du glissement. Renvoyez une slice pour glisser plusieurs éléments ; renvoyez nil pour désactiver le glissement.
- `Preview` suit le pointeur ; sans elle, l'étiquette de la source s'affiche.
- `Accept` décide de ce qu'une cible accepte, et `OnDrop` le traite. `OnEnter` et `OnLeave` peuvent mettre la cible en évidence.
- `Activation: dragdrop.AfterLongPress` attend un appui long, pour qu'un balayage fasse toujours défiler.
- `OnEnd` dit si l'élément a été déposé.

Le glissement est un raccourci : proposez un élément de menu ou un bouton pour la même action. Testez-le avec `app.DragTo("id:poster", "id:playlist")` ([tests](testing.md)).

Les fichiers déposés depuis d'autres applications arrivent par `OnFileDrop`. `core.FileFromURL` ouvre l'URL d'un fichier en `core.File` et, sur ordinateur, `core.DirectoryFromURL` celle d'un dossier en `core.Directory`, qui se lit comme un dossier choisi.

## Fichiers hors de l'application

`Desktop.DragFiles` permet à une vue de glisser des fichiers vers le Finder, l'Explorateur, la messagerie ou toute application qui accepte des fichiers :

```go
core.View{
	Label: "Recording", OnPress: func(core.PressEvent) { open(rec) },
	Desktop: core.DesktopViewProps{
		DragFiles:      func() []string { return []string{rec.Path} },
		OnDragFilesEnd: func(op core.DragOperation) { status.Set(op.String()) },
	},
	Children: []core.Node{thumbnail(rec)},
}
```

- L'autre application copie les fichiers ; `DragFilesMove` lui permet de les déplacer.
- `OnDragFilesEnd` rapporte `core.DragCopied`, `DragMoved`, `DragLinked` ou `DragCancelled`.
- Sur iOS et Android, le glissement commence quand la vue est maintenue et l'autre application copie toujours.
- Sur macOS, Windows, Linux, iOS et Android, `Desktop.LoadDragFile` n'écrit un fichier que lorsque l'autre application le demande (sous Linux, lors de la lecture de `text/uri-list` ; les gestionnaires de fichiers qui préchargent les URI au survol peuvent l'appeler avant le dépôt).
- Sur Android, les dossiers et les fichiers hors du stockage de l'application sont laissés de côté.
- Sur le web, `DragFiles` renvoie des URL ; seuls les navigateurs Chromium sous Windows et macOS enregistrent un fichier déposé hors de la page, et seulement le premier.

Testez-le avec `app.DragFilesOut("id:recording", core.DragCopied)`.
