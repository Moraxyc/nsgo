---
title: Terminale
description: Esegui un programma o mostra una sessione remota in un terminale.
group: Concetti chiave
order: 35
---

## Una sessione

`base/terminal` esegue una sessione di terminale e la mostra; `ui/terminal` aggiunge l'aspetto di `ui`, un menu contestuale e una barra di tasti touch. L'app crea la sessione e la chiude.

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

- Su desktop esegue un programma locale; imposta `Command` per sceglierlo.
- Telefoni e browser si collegano a un programma remoto tramite `Options.Conn`, un `io.ReadWriteCloser` come un adattatore WebSocket.
- La build per browser incorpora libghostty-vt come WebAssembly, senza nulla da installare.

## Aspetto

- `Font`, `Theme` e `DarkTheme` impostano font e colori.
- `MinimumContrast: 4.5` mantiene il testo leggibile su qualsiasi sfondo.
- `Padding` e `PaddingColor` impostano lo spazio attorno alla griglia.
- `Options.Cursor` e `CursorBlink` impostano il cursore.

## Ricerca

`Search(text)` evidenzia le corrispondenze, `SearchNext` e `SearchPrevious` le scorrono, ed `EndSearch` le cancella.

## Tasti e zoom

`Keybinds` cambia le scorciatoie. Per impostazione predefinita `mod+=` e `mod+-` fanno zoom e `mod+0` reimposta.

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

`Ref.SetFontSize` e `Ref.Perform` eseguono azioni dai controlli dell'app.

## Mouse e menu

- I programmi che richiedono il mouse ricevono clic e trascinamenti; Maiusc seleziona comunque, a meno che il programma non lo richieda; `MouseShiftCapture` cambia questo comportamento. Un `MouseReporting` che restituisce false lascia il mouse alla selezione.
- `ReadOnly: true` mostra l'output del programma senza inviargli tasti, incollature, il mouse o il focus; selezione, copia, ricerca e scorrimento funzionano ancora.
- Il clic destro apre Copia, Incolla, Seleziona tutto e Cancella. `RightClickAction` lo cambia.
- I programmi possono mostrare immagini con il protocollo Kitty; `Options.ImageLimit` ne limita la memoria.

## Link e appunti

- Cmd-clic (Ctrl-clic su Windows e Linux) apre URL e percorsi di file locali.
- I programmi non possono leggere né scrivere gli appunti senza `AllowClipboardRead` e `AllowClipboardWrite`.
