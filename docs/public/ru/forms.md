---
title: Формы
description: Текстовые поля, фокус, клавиатура, выбор и проверка.
group: Основные концепции
order: 28
---

## Текстовые поля

`ui.Input` — текстовое поле платформы. С `Value` и `OnChange` текст хранит приложение:

```go
name, email := core.NewSignal(cx, ""), &core.Ref{}

ui.Input{
	Value:         name.Get,
	OnChange:      name.Set,
	Placeholder:   "Your name",
	ReturnKeyType: core.ReturnKeyNext,
	OnSubmit:      func(string) { email.Focus() },
}
```

- `Masked` скрывает символы; `Multiline` переносит строки и растёт.
- `Readonly` позволяет выделять, но не править; `Disabled` отключает поле.
- `KeyboardType` выбирает клавиатуру телефона, например `core.KeyboardEmail`.
- `AutoComplete` подсказывает системе, что заполнять автоматически.
- `MaxLength` ограничивает длину.
- `OnKeyPress` и `OnPaste` слышат клавиши и вставки.
- `Suggest` с `ui.SuggestList` предлагает варианты после `@` или другого триггера.

## Фокус и клавиатура

`Ref.Focus()` ставит фокус в поле; `cx.DismissKeyboard()` закрывает клавиатуру телефона. `OnFocus` и `OnBlur` следят за фокусом.

```go
email := &core.Ref{}
ui.Input{Ref: email, Placeholder: "you@example.com"}
email.Focus()
```

Держите содержимое над клавиатурой телефона через `core.EnvKeyboard`; оно движется вместе с анимацией клавиатуры:

```go
core.VStack(core.Style{
	Padding:    core.All(16),
	PaddingEnv: core.EnvEdges{Bottom: core.EnvKeyboard},
	Gap:        12,
}, form...)
```

Прокручиваемое представление может прятать клавиатуру при перетаскивании:

```go
core.Scroll{Behavior: core.ScrollBehavior{
	KeyboardDismissMode:       core.KeyboardDismissOnDrag,
	KeyboardShouldPersistTaps: core.KeyboardTapsHandled,
}, Children: []core.Node{form}}
```

## Выбор

- `ui.Switch`: настройка, которая применяется сразу.
- `ui.Checkbox`: отмечено, не отмечено или смешанное состояние.
- `ui.RadioGroup` и `ui.Radio`: один из нескольких вариантов.
- `ui.Select`: один из многих, в выпадающем списке или листе.
- `ui.NumberInput`: число с `Min`, `Max`, `Step` и `Precision`.
- `ui.DatePicker` (`DefaultMonth` — месяц, на котором открывается пустой), `ui.TimeField`, `ui.ColorPicker`, `ui.TagInput` и `ui.OtpInput` (`Validation: base.OtpInputAlphanumeric` принимает буквы наряду с цифрами).

```go
notifications := core.NewSignal(cx, true)
ui.Switch{Checked: notifications.Get, OnChange: notifications.Set, Label: "Notifications"}

size := core.NewSignal(cx, "m")
ui.Select[string]{
	Options:  []ui.Option[string]{{Value: "s", Label: "Small"}, {Value: "m", Label: "Medium"}, {Value: "l", Label: "Large"}},
	Value:    size.Get,
	OnChange: size.Set,
	Label:    "Size",
}
```

```go
gravity := core.NewSignal(cx, 9.81)
ui.NumberInput{Value: gravity.Get, OnChange: gravity.Set, Min: 0, Max: 100, Step: 0.1, Precision: 0.01, Label: "Gravity"}
```

## Сгруппированные строки

`ui.FormSection` кладёт строки на карточку с заголовком сверху, подписью снизу и разделителем между строками. `ui.FormRow` — одна строка: заголовок, подробность, иконка или элемент управления.

- `CardStyle` меняет карточку; `DividerInset` настраивает разделители.
- `LeadingWidth`, `TileSize` и `MinHeight` задают размеры строки.
- `TileColor` и `IconColor` задают цвета значка и его плитки, `SymbolFunc` и `IconColorFunc` заставляют значок следовать за состоянием, `TitleMaxLines` и `DetailMaxLines` ограничивают число строк текста, `ValueStyle` задаёт стиль значения, а `Accessory: ui.FormRowAccessoryExternal` завершает стрелкой строку, которая ведёт из приложения.
- `IconVariant: ui.FormRowIconPlain` показывает значок в его цвете без плитки, например для состояния.
- `Menu` — контекстное меню строки; `SwipeLeading` и `SwipeTrailing` — действия, которые открывает свайп; их предлагают и экранные дикторы. Полный свайп выполняет первое действие, если это `ui.SwipeActionDanger`.
- Для единственного выбора оберните раздел в `base.RadioGroup` и дайте строкам `Role: core.RoleRadio` и `Accessory: ui.FormRowAccessoryCheck` — галочку у строки, которая `Checked`. В `ui.FormList` группа не нужна.

## Страница строк

`ui.FormList` — прокручиваемая страница из разделов: настройки, форма или тысячи строк, сгруппированных по дням. С `ui.Adapt{System: ui.SystemAuto}` на iOS это собственная таблица системы, `UITableView`, с её ячейками, свайпами, меню и крупным текстом. В других местах она выглядит как `ui` и строит строки длинного `core.Each` по мере того, как они появляются при прокрутке.

```go
ui.FormList{
	OnRefresh: reload, Refreshing: refreshing.Get,
	OnLoadMore: nextPage, LoadingMore: loading.Get,
	Children: []core.Node{
		core.Each(days.Get, func(d Day) string { return d.Name }, func(cx *core.Scope, day func() Day, _ func() int) core.Node {
			return ui.FormSection{TitleFunc: func() string { return day().Name }, Children: []core.Node{
				core.Each(func() []Build { return day().Builds }, func(b Build) int { return b.ID }, func(cx *core.Scope, build func() Build, _ func() int) core.Node {
					return ui.FormRow{
						Icon: lucide.CircleCheck, Symbol: "checkmark.circle.fill", IconVariant: ui.FormRowIconPlain, IconColor: core.ColorSuccess,
						TitleFunc: func() string { return build().Title }, DetailFunc: func() string { return build().Branch },
						Value:         func() string { return build().Took },
						OnPress:       func() { open(build().ID) },
						Menu:          []core.Node{ui.MenuItem{Text: "Copy link", Symbol: "link", OnSelect: func() { copyLink(build()) }}},
						SwipeTrailing: []ui.SwipeAction{{Label: "Delete", Symbol: "trash", Variant: ui.SwipeActionDanger, OnPress: func() { remove(build().ID) }}},
					}
				}),
			}}
		}),
	},
}
```

- Её дети — `ui.FormSection`, `ui.FormRow`, любые другие представления и области, которые их добавляют и убирают, например `core.Each` и `core.Show`. Представление, которое не является `ui.FormRow`, например `ui.FormField` или фрагмент журнала, на iOS показывается внутри ячейки: шириной с карточку и своей собственной высоты. Задайте своей строке боковые отступы `ui.FormRowMargin(cx)`, чтобы её тексты начинались и заканчивались там же, где у остальных строк.
- Передайте `Ref` в `Scroll` у `ui.NavHeader`, чтобы получить большой заголовок. `Ref.RevealKey(id, core.RevealOptions{})` прокручивает к строке `core.Each` по её ключу.
- `OnLoadMore` срабатывает у конца, но не пока `LoadingMore` возвращает true: тогда там виден индикатор.
- Её конец не перекрывают безопасная зона, плавающая панель `ui.TabShell` и клавиатура: не добавляйте для них отступы.
- Строка, которой нужно то, чего нет в системной ячейке, например `Leading`, `Below` или `Style`, сохраняет вид `ui` внутри своей ячейки.

## Проверка

Правила принадлежат приложению: храните ошибку в сигнале, задавайте её в `OnSubmit` или `OnBlur` и показывайте через `core.Show`:

```go
address := core.NewSignal(cx, "")
err := core.NewSignal(cx, "")
core.VStack(core.Style{Gap: 4},
	ui.Input{
		Value:    address.Get,
		OnChange: func(v string) { address.Set(v); err.Set("") },
		Label:    "Email",
		OnSubmit: func(string) {
			if !strings.Contains(address.Get(), "@") {
				err.Set("Enter an email address.")
			}
		},
	},
	core.Show{
		When: func() bool { return err.Get() != "" },
		Then: func(*core.Scope) core.Node {
			return core.Text{ContentFunc: err.Get, Style: core.Style{FontSize: 12, Color: core.ColorDanger}}
		},
	},
)
```

`AnimateLayout` на `Ref` окружающего представления анимирует появление сообщения.
