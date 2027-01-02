---
title: Виджеты
description: Показывайте представления приложения на экране «Домой», экране блокировки, рабочем столе Mac и в лаунчере Android.
group: Возможности платформ
order: 74
---

Виджеты показывают сводку приложения, запущено оно или нет, на iPhone, iPad, Mac и Android.

## Вид виджета

Объявите каждый вид в `nsgo.yaml`:

```yaml
widgets:
  - kind: counter
    name: Counter                 # shown in the system's gallery of widgets
    description: Shows the count.
    families: [small, medium, circular]  # also large, extra_large, rectangular and inline
    # platforms: [ios, android]   # the platforms that have the kind, of ios, macos and android; all by default
# apple: { app_group: group.dev.example.hello }  # the shared App Group, group.<id> by default
```

`build` компилирует расширение виджетов Apple компилятором Swift из Xcode; Android рисует то же содержимое как App Widgets. `name` и `description` могут быть ключами каталога, чтобы их переводить. В сборке iOS с `-embed` расширение подписывает проект Xcode хоста ([встраивание](embedding.md#ios-и-tvos)).

Сборке для Mac App Store нужны `apple.app_group` и профили `sign.macos_profile` и `sign.widgets_profile` ([магазины](building/stores.md)).

## Временная шкала

`widget.Update` задаёт, что показывает вид, в виде записей, между которыми система переключается в их даты, без приложения:

```go
err := widget.Update("counter", widget.Entry{
	View: widget.Column{Style: widget.Style{Gap: 4}, Children: []widget.View{
		widget.Text{Content: "Count", Style: widget.Style{TextStyle: widget.Caption, Color: widget.Secondary}},
		widget.Text{Content: strconv.Itoa(n), Style: widget.Style{FontSize: 44, FontWeight: core.FontWeightBold}},
	}},
})
```

- Нулевая `Date` означает «сейчас».
- `Entry.Families` даёт семейству своё представление; `Entry.URL` открывает приложение по касанию.
- В фоне iOS разрешает несколько десятков обновлений в день.
- `widget.Available` сообщает, работают ли виджеты; его можно вызывать до `nsgo.Run`.

## Представления

Представления виджетов раскладываются как в SwiftUI: `Text`, `Symbol`, `Image`, `Column`, `Row`, `Stack`, `Spacer`, `Divider`, `Rectangle`, `Progress`, `Gauge` и `Date`, чьи форматы `Timer` и `Relative` считают сами:

```go
widget.Entry{
	View: widget.Column{Style: widget.Style{Gap: 4}, Children: []widget.View{
		widget.Text{Content: "Next hour in", Style: widget.Style{TextStyle: widget.Caption, Color: widget.Secondary}},
		widget.Date{Time: hour, Format: widget.Timer, Style: widget.Style{TextStyle: widget.Title2, FontVariant: core.FontTabularNums}},
		widget.Progress{Value: 0.4, Style: widget.Style{Color: widget.Accent}},
	}},
}
```

`widget.Primary`, `Secondary` и `Accent` следуют виду.

## Кнопки

`widget.Button` выполняет `widget.OnAction`, не открывая приложение, на Android, а также на iOS 17 и macOS 14 и новее. Зарегистрируйте обработчик в `main` до `nsgo.Run` и вызовите `widget.Update` до его возврата:

```go
widget.Button{Action: "refresh", Children: []widget.View{
    widget.Text{Content: "Refresh"},
}}
```

## Android

Лаунчер выбирает семейство по размеру виджета. Ссылки открывают приложение через схему из `url_schemes`. Будущие записи в фоне могут приходить с опозданием. `Timer` сохраняет насыщенность, дизайн и курсив шрифта, но скруглённого дизайна в Android нет, а до Android 12 насыщенности 200, 600 и 800 показываются ближайшей из имеющихся в системном шрифте. Apple разрешает свои символы только на собственных платформах, поэтому задайте каждому `Symbol` рисуемый здесь `SVG`, например `lucide.Droplet()`: его `currentColor` берёт цвет стиля, а собственные цвета сохраняются. Без него несколько простых имён, таких как `plus`, показываются знаком, а любое другое ничего не рисует и записывает предупреждение. AAR из `-embed` тоже несёт виджеты, так что Gradle-хост получает их вместе с Play Billing ([встраивание](embedding.md#android)). Если приложение не запущено, нажатие кнопки запускает его в фоне, без представлений. Android может завершить его вскоре после возврата обработчика, поэтому сохраняйте изменения в файл, например в `core.AppDirs(id).Data`. Если пользователь ограничил расход батареи приложением, нажатия могут приходить с опозданием, а после принудительной остановки кнопки не работают, пока приложение не откроют.
