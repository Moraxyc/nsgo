---
title: Button
description: Кнопки, их варианты и размеры, кнопки-иконки и ссылки.
group: Компоненты
order: 41
---

`ui.Button` выполняет `OnPress` при нажатии.

```go preview=button/basic
ui.Button{Text: "Save", OnPress: save}
ui.Button{Text: "Cancel", Variant: ui.ButtonSecondary, OnPress: cancel}
```

## Варианты и размеры

- `Variant`: `ButtonPrimary` (по умолчанию), `ButtonSecondary`, `ButtonOutline`, `ButtonGhost`, `ButtonTinted`, `ButtonDanger`, `ButtonGhostTinted` или `ButtonGhostDanger`.
- `Size`: `SizeDefault`, `SizeSmall` или `SizeLarge`. С сенсорными размерами [`ui.SetAdapt`](../ui.md) кнопки выше.
- `Icon` добавляет иконку впереди; `Flex` делит ширину строки.

```go preview=button/variants
ui.Button{Text: "Delete", Variant: ui.ButtonOutline, OnPress: remove}
ui.Button{Text: "Continue", Size: ui.SizeLarge, OnPress: next}
ui.Button{Text: "Save", Icon: lucide.Check, Flex: 1, OnPress: save}
```

`Style` задаёт раскладку кнопки, например чтобы она заполняла контейнер:

```go
ui.Button{Text: "Continue", Size: ui.SizeLarge,
    Style: core.Style{Width: core.Pct(100), Height: core.Pt(50)}, OnPress: next}
```

## Кнопки-иконки

`ui.IconButton` — одна иконка. Дайте ей `Label`: его читают экранные дикторы, а на компьютерах он показывается подсказкой.

```go preview=button/icon
ui.IconButton{Icon: lucide.Trash, Label: "Delete", Variant: ui.IconButtonGhost, OnPress: remove}
```

## Состояния

`Disabled` принимает функцию и потому следует сигналу:

```go
ui.Button{Text: "Saving…", Disabled: saving.Get, OnPress: save}
```

`Busy` показывает индикатор и игнорирует нажатия, пока идёт действие. `BusyLabel` показывает рядом сообщение.

```go preview=button/busy
ui.Button{Text: "Save", Busy: saving.Get, BusyLabel: "Saving…", OnPress: save}
```

`Shortcut` показывает клавиши после текста, например `⌘↩`. Клавиши привязывает само приложение.

```go
ui.Button{Text: "Send to " + agent, Shortcut: "mod+enter", Variant: ui.ButtonPrimary, Flex: 1, Style: core.Style{MinWidth: core.Pt(0)}, OnPress: send}
```

## Ссылки

`ui.Link{Text: "Docs", Href: "/docs"}` — ссылка акцентного цвета.

## Доступность

Кнопка читается как кнопка с именем из её текста; `Label` заменяет имя. Return и пробел нажимают кнопку в фокусе.

Нужна кнопка со своим оформлением? Используйте [`base.Button`](../authoring/base.md#button).
