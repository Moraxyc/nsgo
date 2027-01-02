---
title: Terminal
description: Ein Programm in einem Terminal ausführen oder eine entfernte Sitzung zeigen.
group: Kernkonzepte
order: 35
---

## Eine Sitzung

`base/terminal` führt eine Terminalsitzung aus und zeigt sie; `ui/terminal` ergänzt das Aussehen von `ui`, ein Kontextmenü und eine Touch-Tastenleiste. Die App erstellt die Sitzung und schließt sie.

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

- Desktops führen ein lokales Programm aus; setze `Command`, um es zu wählen.
- Telefone und Browser verbinden sich über `Options.Conn` mit einem entfernten Programm, einem `io.ReadWriteCloser` wie einem WebSocket-Adapter.
- Der Browser-Build bettet libghostty-vt als WebAssembly ein, ohne Installation.

## Aussehen

- `Font`, `Theme` und `DarkTheme` setzen Schrift und Farben.
- `MinimumContrast: 4.5` hält Text auf jedem Hintergrund lesbar.
- `Padding` und `PaddingColor` setzen den Raum um das Raster.
- `Options.Cursor` und `CursorBlink` setzen den Cursor.

## Suche

`Search(text)` markiert Treffer, `SearchNext` und `SearchPrevious` gehen sie durch, und `EndSearch` löscht sie.

## Tasten und Zoom

`Keybinds` ändert Kürzel. Standardmäßig zoomen `mod+=` und `mod+-`, und `mod+0` setzt zurück.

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

`Ref.SetFontSize` und `Ref.Perform` führen Aktionen aus den eigenen Steuerelementen der App aus.

## Maus und Menüs

- Programme, die die Maus anfordern, bekommen Klicks und Ziehen; Umschalt wählt weiterhin aus, sofern das Programm die Taste nicht anfordert; `MouseShiftCapture` ändert das. Ein `MouseReporting`, das false zurückgibt, behält die Maus für die Auswahl.
- `ReadOnly: true` zeigt die Ausgabe des Programms, ohne ihm Tasten, Einfügungen, die Maus oder den Fokus zu senden; Auswählen, Kopieren, Suchen und Scrollen funktionieren weiter.
- Rechtsklick öffnet Kopieren, Einsetzen, Alles auswählen und Leeren. `RightClickAction` ändert das.
- Programme können mit dem Kitty-Protokoll Bilder zeigen; `Options.ImageLimit` begrenzt ihren Speicher.

## Links und Zwischenablage

- Befehlstaste-Klick (Strg-Klick unter Windows und Linux) öffnet URLs und lokale Dateipfade.
- Programme können die Zwischenablage nur lesen oder schreiben, wenn `AllowClipboardRead` und `AllowClipboardWrite` es erlauben.
