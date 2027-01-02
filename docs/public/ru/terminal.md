---
title: Терминал
description: Запускайте программу или показывайте удалённую сессию в терминале.
group: Основные концепции
order: 35
---

## Сессия

`base/terminal` запускает сессию терминала и показывает её; `ui/terminal` добавляет оформление `ui`, контекстное меню и сенсорную панель клавиш. Приложение создаёт сессию и закрывает её.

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

- На компьютерах запускается локальная программа; задайте `Command`, чтобы её выбрать.
- Телефоны и браузеры подключаются к удалённой программе через `Options.Conn` — `io.ReadWriteCloser`, например адаптер WebSocket.
- Сборка для браузера встраивает libghostty-vt как WebAssembly, ничего устанавливать не нужно.

## Оформление

- `Font`, `Theme` и `DarkTheme` задают шрифт и цвета.
- `MinimumContrast: 4.5` сохраняет читаемость текста на любом фоне.
- `Padding` и `PaddingColor` задают поле вокруг сетки.
- `Options.Cursor` и `CursorBlink` настраивают курсор.

## Поиск

`Search(text)` подсвечивает совпадения, `SearchNext` и `SearchPrevious` переходят по ним, а `EndSearch` их убирает.

## Клавиши и масштаб

`Keybinds` меняет сочетания клавиш. По умолчанию `mod+=` и `mod+-` масштабируют, а `mod+0` сбрасывает.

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

`Ref.SetFontSize` и `Ref.Perform` выполняют действия из собственных элементов управления приложения.

## Мышь и меню

- Программы, запросившие мышь, получают клики и перетаскивания; Shift по-прежнему выделяет, если программа его не запросит; `MouseShiftCapture` это меняет. `MouseReporting`, возвращающий false, оставляет мышь для выделения.
- `ReadOnly: true` показывает вывод программы, не отправляя ей клавиши, вставки, мышь и фокус; выделение, копирование, поиск и прокрутка работают.
- Правый клик открывает «Копировать», «Вставить», «Выделить всё» и «Очистить». `RightClickAction` это меняет.
- Программы могут показывать изображения по протоколу Kitty; `Options.ImageLimit` ограничивает их память.

## Ссылки и буфер обмена

- Cmd-клик (Ctrl-клик на Windows и Linux) открывает URL и пути к локальным файлам.
- Программы не могут читать и писать буфер обмена, если это не разрешают `AllowClipboardRead` и `AllowClipboardWrite`.
