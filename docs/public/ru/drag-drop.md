---
title: Перетаскивание
description: Перетаскивайте значения между представлениями и файлы за пределы приложения.
group: Основные концепции
order: 29
---

## Внутри приложения

`base/dragdrop` связывает `Source` и `Target` внутри одной `Area`:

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

- `Data` выполняется в начале перетаскивания. Верните срез, чтобы тащить несколько элементов; верните nil, чтобы отключить перетаскивание.
- `Preview` следует за указателем; без него показывается подпись источника.
- `Accept` решает, что принимает цель, а `OnDrop` это обрабатывает. `OnEnter` и `OnLeave` могут подсветить цель.
- `Activation: dragdrop.AfterLongPress` ждёт долгого нажатия, чтобы свайп по-прежнему прокручивал.
- `OnEnd` сообщает, был ли элемент брошен.

Перетаскивание — это сокращение: дайте для того же действия пункт меню или кнопку. Тестируйте его через `app.DragTo("id:poster", "id:playlist")` ([тестирование](testing.md)).

Файлы, брошенные из других приложений, приходят через `OnFileDrop`. `core.FileFromURL` открывает URL файла как `core.File`, а на компьютерах `core.DirectoryFromURL` открывает URL папки как `core.Directory`, который читается так же, как выбранная папка.

## Файлы за пределы приложения

`Desktop.DragFiles` позволяет представлению тащить файлы в Finder, Проводник, почту или любое приложение, принимающее файлы:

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

- Другое приложение копирует файлы; `DragFilesMove` позволяет ему их перемещать.
- `OnDragFilesEnd` сообщает `core.DragCopied`, `DragMoved`, `DragLinked` или `DragCancelled`.
- На iOS и Android перетаскивание начинается, когда представление удерживают, и другое приложение всегда копирует.
- На macOS, Windows, Linux, iOS и Android `Desktop.LoadDragFile` записывает файл, лишь когда его запросит другое приложение (в Linux — при чтении `text/uri-list`; файловые менеджеры, заранее читающие URI при наведении, могут вызывать его до сброса).
- На Android папки и файлы вне собственного хранилища приложения пропускаются.
- В вебе `DragFiles` возвращает URL; файл, брошенный за пределами страницы, сохраняют только браузеры на Chromium в Windows и macOS, и только первый.

Тестируйте через `app.DragFilesOut("id:recording", core.DragCopied)`.
