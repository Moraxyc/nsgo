---
title: Arrastar e soltar
description: Arraste valores entre views, e arquivos para fora do app.
group: Conceitos principais
order: 29
---

## Dentro do app

`base/dragdrop` liga uma `Source` e um `Target` dentro de uma `Area`:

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

- `Data` roda quando o arrasto começa. Retorne uma slice para arrastar vários itens; retorne nil para desativar o arrasto.
- `Preview` segue o ponteiro; sem ele, aparece o rótulo da origem.
- `Accept` decide o que um alvo aceita, e `OnDrop` o trata. `OnEnter` e `OnLeave` podem destacar o alvo.
- `Activation: dragdrop.AfterLongPress` espera um toque longo, para um deslize ainda rolar.
- `OnEnd` informa se o item foi solto.

Arrastar é um atalho: ofereça um item de menu ou botão para a mesma ação. Teste com `app.DragTo("id:poster", "id:playlist")` ([testes](testing.md)).

Arquivos soltos de outros apps chegam por `OnFileDrop`. `core.FileFromURL` abre a URL de um arquivo como `core.File` e, em desktops, `core.DirectoryFromURL` abre a de uma pasta como `core.Directory`, que é lido como uma pasta escolhida.

## Arquivos para fora do app

`Desktop.DragFiles` deixa uma view arrastar arquivos para o Finder, o Explorer, o e-mail ou qualquer app que aceite arquivos:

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

- O outro app copia os arquivos; `DragFilesMove` permite movê-los.
- `OnDragFilesEnd` informa `core.DragCopied`, `DragMoved`, `DragLinked` ou `DragCancelled`.
- No iOS e no Android o arraste começa ao segurar a view e o outro app sempre copia.
- No macOS, Windows, Linux, iOS e Android, `Desktop.LoadDragFile` só grava um arquivo quando o outro app o pede (no Linux ao ler `text/uri-list`; gerenciadores de arquivos que pré-carregam URIs ao passar o cursor podem chamá-lo antes de soltar).
- No Android, pastas e arquivos fora do armazenamento do próprio app ficam de fora.
- Na web, `DragFiles` retorna URLs; só navegadores Chromium no Windows e no macOS salvam um arquivo solto fora da página, e apenas o primeiro.

Teste com `app.DragFilesOut("id:recording", core.DragCopied)`.
