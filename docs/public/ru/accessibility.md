---
title: Доступность
description: Подписи, роли, значения, действия и фокус для экранных дикторов и клавиатур.
group: Основные концепции
order: 32
---

Компоненты `ui` уже доступны. Эта страница — о представлениях, которые вы строите сами.

## Что читает экранный диктор

- `Label`: что он произносит. Текст без подписи читает своё содержимое.
- `Role`: что это, например `core.RoleButton`, `RoleHeader`, `RoleCheckbox` или `RoleAdjustable`.
- `Hint`: что делает активация.
- `LabelFunc` и `HintFunc` следуют сигналам, например смене языка.
- `KeyShortcuts` (`KeyShortcutsFunc`) сообщает программе чтения с экрана, какие клавиши активируют элемент; запись та же, что у `cx.OnKey`, варианты разделяются пробелом, например `"mod+k"` или `"3 f5"`. Само по себе оно ничего не привязывает: вызовите и `cx.OnKey`. Его принимают `base.Button`, `base.Toggle`, `base.Checkbox` и `base.MenuItem`, а элементы `ui` с `Shortcut` сообщают это сочетание. Его передают macOS, Windows, Linux (GTK 4.18 и новее) и веб; в iOS, Android и на остальных платформах такого свойства нет.

```go
core.View{
	Role:  core.RoleButton,
	Label: "Add to cart",
	Hint:  "Adds the item and opens the cart",
	OnPress: add,
	Children: []core.Node{core.Icon{SVGFunc: lucide.ShoppingCart}},
}
```

`Accessible` читает группу как один элемент, чтобы название и цена карточки звучали вместе:

```go
core.View{Accessible: true, Label: "Apples, $1.20 a kilo", Children: []core.Node{
	core.Text{Content: "Apples"},
	core.Text{Content: "$1.20 a kilo"},
}}
```

- `AccessibilityElementsHidden` скрывает украшения, например шеврон.
- `AccessibilityValue` задаёт значение, например число ползунка.
- `AccessibilityOrientation` сообщает направление элемента, например вертикального ползунка; `base.Slider` задаёт её сам.
- `Checked`, `Selected`, `Expanded`, `Busy` и `Invalid` сообщают состояние элемента.
- `AccessibilityCurrent` отмечает текущий элемент набора, например страницу пагинации или шаг мастера; `base.Pagination`, `base.Link`, `ui.Breadcrumbs` и `ui.Stepper` задают его сами.

## Видимые подписи

`LabelFor` связывает текст с элементом: нажатие на текст ставит фокус на элемент, а текст его называет.

```go
field := new(core.Ref)
return core.View{Children: []core.Node{
	core.Text{Content: "Email", LabelFor: field},
	base.Input{Ref: field},
}}
```

`LabelledBy` называет элемент по нескольким другим элементам.

## Действия

`AccessibilityActions` перечисляет, что экранный диктор может сделать с элементом, например увеличить и уменьшить; `OnAccessibilityAction` их обрабатывает.

```go
core.View{
	Role: core.RoleAdjustable,
	Label: "Quantity",
	AccessibilityValue: func() core.AccessibilityValue {
		return core.AccessibilityValue{Max: 10, Now: float32(n.Get()), Text: fmt.Sprintf("%d items", n.Get())}
	},
	AccessibilityActions: []core.AccessibilityAction{{Name: core.ActionIncrement}, {Name: core.ActionDecrement}},
	OnAccessibilityAction: func(name string) {
		if name == core.ActionIncrement {
			n.Update(func(v int) int { return v + 1 })
		} else {
			n.Update(func(v int) int { return v - 1 })
		}
	},
	Children: quantityControls,
}
```

## Живые изменения

`LiveRegion` объявляет текст представления, когда он меняется. `core.LiveRegionPolite` ждёт; `LiveRegionAssertive` прерывает. `cx.Announce` произносит одно сообщение.

```go
core.Text{ContentFunc: func() string { return fmt.Sprintf("%d items in the basket", count.Get()) },
	LiveRegion: core.LiveRegionPolite}
```

## Фокус и клавиатура

На компьютерах, в вебе и на Apple TV представления, принимающие нажатия, — остановки Tab. Return и пробел нажимают представление в фокусе, а стрелки перемещают по вкладкам, группам переключателей и меню.

- `NoFocus` убирает остановку; `Focusable` добавляет.
- `Style.FocusVisible` рисует кольцо фокуса только при фокусе с клавиатуры.
- `Ref.Focus()` перемещает фокус; `core.FocusedRef(cx)` запоминает, где он был, чтобы потом вернуть.
- Телефоны с аппаратной клавиатурой тоже могут фокусировать нажимаемые элементы.

## Настройки пользователя

`cx.Env()` сообщает `ScreenReader()`, `ReduceMotion()`, `IncreaseContrast()`, `FontScale()` и `RTL()`. Текст следует размеру текста пользователя, если не задан `NoFontScaling`.
