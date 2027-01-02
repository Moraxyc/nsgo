---
title: Trascinamento
description: Trascina valori tra le viste, e file fuori dall'app.
group: Concetti chiave
order: 29
---

## Dentro l'app

`base/dragdrop` collega una `Source` e un `Target` dentro una stessa `Area`:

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

- `Data` viene eseguito all'inizio del trascinamento. Restituisci una slice per trascinare più voci; restituisci nil per disattivare il trascinamento.
- `Preview` segue il puntatore; senza, compare l'etichetta della sorgente.
- `Accept` decide cosa accetta un target, e `OnDrop` lo gestisce. `OnEnter` e `OnLeave` possono evidenziare il target.
- `Activation: dragdrop.AfterLongPress` attende una pressione prolungata, così uno scorrimento fa ancora scorrere.
- `OnEnd` riporta se la voce è stata rilasciata.

Il trascinamento è una scorciatoia: offri una voce di menu o un pulsante per la stessa azione. Testalo con `app.DragTo("id:poster", "id:playlist")` ([test](testing.md)).

I file rilasciati da altre app arrivano tramite `OnFileDrop`. `core.FileFromURL` apre l'URL di un file come `core.File` e, su desktop, `core.DirectoryFromURL` apre quello di una cartella come `core.Directory`, che si legge come una cartella scelta.

## File fuori dall'app

`Desktop.DragFiles` permette a una vista di trascinare file nel Finder, in Esplora risorse, nella posta o in qualsiasi app che accetta file:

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

- L'altra app copia i file; `DragFilesMove` le permette di spostarli.
- `OnDragFilesEnd` riporta `core.DragCopied`, `DragMoved`, `DragLinked` o `DragCancelled`.
- Su iOS e Android il trascinamento inizia tenendo premuta la vista e l'altra app copia sempre.
- Su macOS, Windows, Linux, iOS e Android, `Desktop.LoadDragFile` scrive un file solo quando l'altra app lo chiede (su Linux alla richiesta di `text/uri-list`; i file manager che precaricano gli URI al passaggio possono chiamarlo prima del rilascio).
- Su Android le cartelle e i file fuori dalla memoria propria dell'app vengono esclusi.
- Sul web `DragFiles` restituisce URL; solo i browser Chromium su Windows e macOS salvano un file rilasciato fuori dalla pagina, e solo il primo.

Testalo con `app.DragFilesOut("id:recording", core.DragCopied)`.
