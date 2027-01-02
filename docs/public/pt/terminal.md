---
title: Terminal
description: Execute um programa ou mostre uma sessão remota em um terminal.
group: Conceitos principais
order: 35
---

## Uma sessão

`base/terminal` executa uma sessão de terminal e a mostra; `ui/terminal` acrescenta a aparência de `ui`, um menu de contexto e uma barra de teclas para toque. O app cria a sessão e a fecha.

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

- Desktops executam um programa local; defina `Command` para escolhê-lo.
- Celulares e navegadores se conectam a um programa remoto por `Options.Conn`, um `io.ReadWriteCloser` como um adaptador WebSocket.
- O build para navegador embute a libghostty-vt como WebAssembly, sem nada para instalar.

## Aparência

- `Font`, `Theme` e `DarkTheme` definem a fonte e as cores.
- `MinimumContrast: 4.5` mantém o texto legível em qualquer fundo.
- `Padding` e `PaddingColor` definem o espaço em volta da grade.
- `Options.Cursor` e `CursorBlink` definem o cursor.

## Busca

`Search(text)` destaca as ocorrências, `SearchNext` e `SearchPrevious` as percorrem, e `EndSearch` as limpa.

## Teclas e zoom

`Keybinds` muda os atalhos. Por padrão, `mod+=` e `mod+-` dão zoom e `mod+0` redefine.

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

`Ref.SetFontSize` e `Ref.Perform` executam ações a partir dos controles do próprio app.

## Mouse e menus

- Programas que pedem o mouse recebem cliques e arrastos; Shift continua selecionando, a menos que o programa o peça; `MouseShiftCapture` muda esse comportamento. Um `MouseReporting` que retorna false mantém o mouse para seleção.
- `ReadOnly: true` mostra a saída do programa sem enviar a ele teclas, colagens, o mouse ou o foco; selecionar, copiar, buscar e rolar continuam funcionando.
- O clique direito abre Copiar, Colar, Selecionar tudo e Limpar. `RightClickAction` muda isso.
- Programas podem mostrar imagens com o protocolo Kitty; `Options.ImageLimit` limita sua memória.

## Links e área de transferência

- Command-clique (Control-clique no Windows e Linux) abre URLs e caminhos de arquivos locais.
- Programas não podem ler nem escrever a área de transferência, a menos que `AllowClipboardRead` e `AllowClipboardWrite` permitam.
