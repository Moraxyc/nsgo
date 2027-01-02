---
title: ドラッグ＆ドロップ
description: ビュー間で値をドラッグし、アプリの外へファイルをドラッグする。
group: コアコンセプト
order: 29
---

## アプリ内

`base/dragdrop` は 1 つの `Area` の中で `Source` と `Target` をつなぎます。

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

- `Data` はドラッグ開始時に実行されます。スライスを返せば複数の項目を、nil を返せばドラッグを無効にします。
- `Preview` はポインタについていき、なければソースのラベルが表示されます。
- `Accept` でターゲットが受け取るものを決め、`OnDrop` で処理します。`OnEnter` と `OnLeave` でターゲットを強調できます。
- `Activation: dragdrop.AfterLongPress` は長押しを待つので、スワイプでスクロールできます。
- `OnEnd` はドロップされたかを報告します。

ドラッグは近道です。同じ操作のメニュー項目かボタンも用意してください。`app.DragTo("id:poster", "id:playlist")` でテストします（[テスト](testing.md)）。

ほかのアプリからドロップされたファイルは `OnFileDrop` に届きます。`core.FileFromURL` はファイルの URL を `core.File` として開き、デスクトップでは `core.DirectoryFromURL` がフォルダの URL を `core.Directory` として開きます。選択したフォルダと同じように読めます。

## アプリの外へファイルを

`Desktop.DragFiles` でビューから Finder、エクスプローラー、メール、ファイルを受け取る任意のアプリへファイルをドラッグできます。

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

- 相手のアプリはファイルをコピーし、`DragFilesMove` を付けると移動も許可します。
- `OnDragFilesEnd` は `core.DragCopied`、`DragMoved`、`DragLinked`、`DragCancelled` を報告します。
- iOS と Android ではビューを長押しするとドラッグが始まり、相手のアプリは常にコピーします。
- macOS、Windows、Linux、iOS、Android では、`Desktop.LoadDragFile` は相手のアプリがファイルを求めたときに初めて書き込みます（Linux では `text/uri-list` の要求時に実行されるため、ホバー中に URI を先読みするファイルマネージャーではドロップ前に呼ばれることがあります）。
- Android では、フォルダーとアプリ自身のストレージ外のファイルは除かれます。
- Web では `DragFiles` は URL を返します。ページの外へドロップしたファイルを保存するのは Windows と macOS の Chromium 系ブラウザーだけで、最初の 1 つに限られます。

`app.DragFilesOut("id:recording", core.DragCopied)` でテストします。
