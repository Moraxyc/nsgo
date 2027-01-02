---
title: Окна и панели
description: Открывайте и размещайте окна, панели и значки в трее, привязывайте глобальные сочетания клавиш и читайте дисплеи.
group: Возможности платформ
order: 63
---

## Приложение из окон

`nsgo.Run(Root)` показывает одно окно. Чтобы самим открывать окна, панели и значки в трее, передайте вместо этого функцию приложения. Она выполняется один раз, и всё, что она открывает, делит её сигналы:

```go
func main() { nsgo.Run(App) }

func App(app *core.Scope) {
	nsgo.SetMainView(app, Root)
	desktop.NewTray(app, desktop.TrayOptions{Title: "Timer"})
}
```

`nsgo.Run(App, nsgo.StartHidden())` открывает главное окно скрытым, для приложения в трее; `app.MainWindow().Show()` показывает его. Это работает на macOS, Windows и Linux.

## Размер и положение

- `desktop.SetWindowConstraints` ограничивает размер и отключает изменение размера, сворачивание или разворачивание.
- `desktop.SetWindowFrame` перемещает окно и меняет его размер; `desktop.Frame` читает их. Wayland размещает окна сам, поэтому проверяйте `desktop.CanPlaceWindows`.
- `desktop.SetMaximized` разворачивает; `nsgo.WindowMaximized()` открывает главное окно развёрнутым.
- `desktop.SetWindowLevel` держит окно поверх других, а с `WindowLevelScreenSaver` и поверх открытых меню других приложений, как нужно оверлею для снимков экрана; `desktop.SetWindowWorkspaces` показывает его на всех рабочих столах, например для таймера.
- `WindowOptions.Parent` создаёт дочернее окно, которое закрывается вместе с родителем.

Чтобы снова открыть главное окно там, где его оставил пользователь, сохраните его рамку и восстановите её до показа окна:

```go
func App(app *core.Scope) {
	frame := core.NewPersisted(app, "window.frame", core.WindowFrame{}, core.PersistOptions{})
	desktop.SetMainWindowFrame(app, core.Untracked(app, frame.Get))
	nsgo.SetMainView(app, func(cx *core.Scope) core.Node {
		cx.Effect(func() {
			if f := desktop.Frame(cx); f.Width > 0 {
				_ = frame.Set(f)
			}
		})
		return Root(cx)
	})
}
```

Делайте обработчики изменения размера быстрыми: изменение размера ждёт вашу раскладку до 16 мс.

## Заголовки окон

Стандартная строка заголовка берёт цвет верхнего края вашего содержимого, чтобы сливаться с ним. `desktop.TitleBarSystem` оставляет непрозрачную системную строку.

`desktop.TitleBarHidden` убирает строку заголовка, как нужно игре или иммерсивному приложению; кнопки окна остаются. Пометьте свою строку через `Desktop.WindowDrag`, чтобы окно по-прежнему перетаскивалось:

```go
nsgo.Run(App, nsgo.WindowTitleBar(core.TitleBarHidden, 40))
```

`desktop.TitleBar` читает высоту строки и положение кнопок окна. Без строки меню Alt или F10 открывает меню приложения на Windows и Linux.

## Прозрачные окна

`desktop.WindowOptions{Transparent: true}` (или `nsgo.WindowTransparent()`) не рисует фон, поэтому рабочий стол виден везде, где приложение ничего не рисует, например для настольного питомца. `NoShadow` убирает тень, а `SkipTaskbar` убирает окно с панели задач. `desktop.CanMakeWindowsTransparent` сообщает, поддерживает ли это система.

## Окна, пропускающие клики

`desktop.SetWindowPointerEvents` пропускает указатель к окнам ниже: `WindowPointerNone` везде, например для HUD, или `WindowPointerPainted` только там, где ничего не нарисовано, например вокруг настольного питомца:

```go
desktop.OpenPanel(cx, desktop.PanelOptions{Width: 600, Height: 400, PointerEvents: desktop.WindowPointerPainted}, Pet)
```

`HitTestAlpha` у `Image` или `Video` без элементов управления пропускает указатель сквозь прозрачные пиксели и пустое место вокруг вписанного изображения на macOS, Windows и Linux. Окну, не принимающему указатель, нужен другой путь назад, например сочетание клавиш или значок в трее.

## Скрытие от снимков экрана

`ExcludeFromCapture: true` в `WindowOptions` или `PanelOptions` скрывает окно от снимков, записи и демонстрации экрана, например для кнопок записи или запроса пароля. `desktop.CanExcludeWindowsFromCapture` сообщает, работает ли это: на macOS и Windows 10 2004 или новее.

## Панели

`desktop.OpenPanel` открывает окно без рамки поверх остальных, по сочетанию клавиш или значку в трее:

```go
lookup := desktop.OpenPanel(cx, desktop.PanelOptions{Width: 380, Height: 520, Transparent: true, FitContent: true, HideOnBlur: true}, Card)
desktop.RegisterHotKey(cx, "alt+space", lookup.Toggle)
```

- Панели `Transparent` показывают только то, что вы рисуете, так что видны лишь скруглённые углы и тень карточки. `FitContent` подгоняет размер панели под содержимое.
- `HideOnBlur` скрывает её при потере фокуса; `NoActivate` оставляет клавиатуру там, где она была.
- На macOS материал подложки делает рабочий стол за прозрачной панелью матовым:

```go
desktop.OpenPanel(cx, desktop.PanelOptions{Width: 320, Height: 64, Transparent: true}, func(cx *core.Scope) core.Node {
	return core.View{
		Style: core.Style{CornerRadius: 16, BackdropFilters: []core.Filter{core.Blur(30)}},
		IOS:   core.IOSViewProps{BackdropMaterial: core.BackdropThin},
	}
})
```

- `Dock` держит панель у края экрана, например для кандидатов метода ввода:

```go
panel := desktop.OpenPanel(cx, desktop.PanelOptions{
	Width: 320, Height: 80, NoActivate: true,
	Dock: desktop.PanelDock{Edge: core.PlaceBottom, Margin: 12},
}, Candidates)
panel.OnPlacementError(cx, func(err error) { /* offer another presentation */ })
panel.Show()
```

Окно, панель или значок в трее принадлежит переданному scope, поэтому scope приложения сохраняет его после исчезновения кнопки, которая его открыла.

## Значки в трее

`desktop.NewTray` добавляет значок в строку меню или область уведомлений с `Menu`, `OnClick` или `Panel`. `TrayOptions.View` рисует живой значок; `Title` показывает текст рядом на macOS.

macOS скрывает значки, для которых нет места. `tray.Visible()` сообщает, видит ли его пользователь, чтобы приложение могло показать свой элемент вместо него:

```go
tray := desktop.NewTray(app, desktop.TrayOptions{Title: "0:42"})
controls := desktop.OpenPanel(app, desktop.PanelOptions{Width: 160, Height: 44, NoActivate: true}, recordingControls)
app.Effect(func() {
	if tray.Visible() {
		controls.Hide()
	} else {
		controls.Show()
	}
})
```

## Глобальные сочетания клавиш

`desktop.RegisterHotKey` привязывает сочетание, которое работает при любом приложении на переднем плане. `State` сообщает, приняла ли его система, чтобы настройка сочетания могла попросить другое:

```go
shortcut := desktop.RegisterHotKey(cx, "alt+space", launcher.Toggle)
warning := core.Text{ContentFunc: func() string {
	if shortcut.State() == desktop.HotKeyTaken {
		return "Another app uses Alt+Space"
	}
	return ""
}}
```

## Указатель и время простоя

- `desktop.CursorPoint` читает положение указателя, даже вне приложения.
- `desktop.IdleTime` сообщает, сколько времени пользователь не трогал клавиатуру и мышь; `desktop.WatchIdle` сообщает, когда он стал неактивен и вернулся, как статус «отошёл» в чате.

Ни то ни другое не работает на телефонах и в вебе. В большинстве композиторов Wayland работает только `desktop.WatchIdle`: проверяйте `desktop.CanWatchIdle` и `desktop.CanReadIdleTime`.

## Полноэкранный режим

`desktop.SetFullScreen(cx, true, displayID)` заполняет дисплей; `false` выходит из полноэкранного режима. В вебе вызывайте по нажатию. `cx.Env().FullScreen()` следит за состоянием.

## Дисплеи

`cx.Env().Display()` описывает дисплей окна, а `cx.Env().Displays()` перечисляет все, с частотой обновления и поддержкой HDR.

GPU-представление может запросить поверхность HDR через `gpu.ViewProps.ColorSpace`. В `gpu.ColorSpaceExtendedLinearSRGB` значение 1.0 на платформах Apple — это белый SDR, а на дисплее Windows в режиме HDR — 80 нит. Поэтому линейные цвета, у которых 1.0 — белый SDR, например цвета интерфейса, умножайте на `SurfaceSDRWhiteScale`:

```go
OnFrame: func(f *gpu.Frame) {
	// The fragment shader multiplies its linear output by this uniform.
	uniforms.SDRWhite = f.Device().SurfaceSDRWhiteScale()
	draw(f, uniforms)
},
```

Значение следует за настройкой яркости SDR, переключением HDR и переносом окна на другой дисплей. Представление с `OnDemand` тогда рисует кадр, а рисующее без `OnFrame` перерисовывается в `OnSDRWhiteScaleChange`. В любом другом цветовом пространстве оно равно 1, в том числе в sRGB, который используется, когда HDR недоступен (`Device.SurfaceColorSpace`).
