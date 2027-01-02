---
title: Ziehen und Ablegen
description: Werte zwischen Views ziehen und Dateien aus der App heraus ziehen.
group: Kernkonzepte
order: 29
---

## Innerhalb der App

`base/dragdrop` verbindet eine `Source` und ein `Target` innerhalb einer `Area`:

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

- `Data` läuft beim Start des Ziehens. Gib einen Slice zurück, um mehrere Einträge zu ziehen; gib nil zurück, um das Ziehen abzuschalten.
- `Preview` folgt dem Zeiger; ohne erscheint das Label der Quelle.
- `Accept` entscheidet, was ein Ziel annimmt, und `OnDrop` verarbeitet es. `OnEnter` und `OnLeave` können das Ziel hervorheben.
- `Activation: dragdrop.AfterLongPress` wartet auf einen langen Druck, sodass ein Wischen weiterhin scrollt.
- `OnEnd` meldet, ob der Eintrag abgelegt wurde.

Ziehen ist eine Abkürzung: Biete für dieselbe Aktion einen Menüeintrag oder Button an. Teste es mit `app.DragTo("id:poster", "id:playlist")` ([Testen](testing.md)).

Aus anderen Apps abgelegte Dateien kommen über `OnFileDrop` an. `core.FileFromURL` öffnet die URL einer Datei als `core.File`, und auf Desktops öffnet `core.DirectoryFromURL` die eines Ordners als `core.Directory`, das sich wie ein ausgewählter Ordner lesen lässt.

## Dateien aus der App heraus

`Desktop.DragFiles` lässt eine View Dateien in den Finder, den Explorer, Mail oder jede App ziehen, die Dateien annimmt:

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

- Die andere App kopiert die Dateien; `DragFilesMove` lässt sie sie verschieben.
- `OnDragFilesEnd` meldet `core.DragCopied`, `DragMoved`, `DragLinked` oder `DragCancelled`.
- Unter iOS und Android beginnt das Ziehen, sobald die View gehalten wird, und die andere App kopiert immer.
- Unter macOS, Windows, Linux, iOS und Android schreibt `Desktop.LoadDragFile` eine Datei erst, wenn die andere App danach fragt (unter Linux beim Abruf von `text/uri-list`; Dateimanager, die URIs schon beim Überfahren vorladen, können es vor dem Ablegen auslösen).
- Unter Android werden Ordner und Dateien außerhalb des eigenen Speichers der App ausgelassen.
- Im Web liefert `DragFiles` URLs; nur Chromium-Browser unter Windows und macOS speichern eine außerhalb der Seite abgelegte Datei, und nur die erste.

Teste es mit `app.DragFilesOut("id:recording", core.DragCopied)`.
