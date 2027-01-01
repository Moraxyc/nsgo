---
title: Текст
description: Показывайте текст с фрагментами, шрифтами, выделением и документами.
group: Основные концепции
order: 23
---

## Текст

`core.Text` — один абзац, который раскладывает текстовый движок платформы. Он переносится внутри своего блока.

```go
core.Text{Content: "Hello from NSGo", Style: core.Style{
	FontSize:   15,
	LineHeight: 22,
	FontWeight: core.FontWeightSemibold,
}}
```

- `Content` неизменен; `ContentFunc` следует сигналам.
- `MaxLines` ограничивает число строк, а `EllipsizeMode` размещает «…».
- `AdjustsFontSizeToFit` уменьшает текст, пока он не влезет, до `MinimumFontScale`.
- Текст наследует `FontSize`, `Color`, `LineHeight` и другие текстовые поля от окружающих представлений, как в CSS.

## Фрагменты и ссылки

`Spans` собирает текст из фрагментов, каждый со своим стилем. Фрагмент с `OnPress` — это ссылка.

```go
core.Text{Style: core.Style{FontSize: 15}, Spans: []core.Span{
	{Content: "By continuing you agree to the "},
	{Content: "terms", Style: core.Style{TextDecoration: core.TextDecorationUnderline}, OnPress: openTerms},
	{Content: " and the "},
	{Content: "privacy policy", Style: core.Style{TextDecoration: core.TextDecorationUnderline}, OnPress: openPrivacy},
	{Content: "."},
}}
```

- `SpansFunc` пересобирает фрагменты при изменении сигналов, обновляя только различия.
- `Background` и `CornerRadius` фрагмента рисуют блок за его словами.
- `Attachment` вставляет в строку представление, например иконку:

```go
core.Text{Style: core.Style{FontSize: 17, LineHeight: 24}, Spans: []core.Span{
	{Content: "Search with "},
	{Attachment: core.Icon{SVGFunc: lucide.Search, Style: core.Style{FontSize: 17}}},
	{Content: " NSGo"},
}}
```

## Шрифты

`FontFamily` принимает семейство или список в стиле CSS, где каждое семейство покрывает символы, которых нет в предыдущих. `core.FontMonospace` — моноширинный шрифт системы. `FontAxes` и `FontFeatures` задают вариативные оси и возможности OpenType.

Поставляйте шрифты в `resources/` и регистрируйте их при запуске или регистрируйте байты позже:

```go
func main() { nsgo.Run(Root, nsgo.Fonts("fonts/Inter-Regular.ttf", "fonts/Inter-Bold.ttf")) }

families, err := cx.RegisterFont(data) // TrueType, OpenType, коллекция, WOFF 1.0 или WOFF2
```

Имена для `Style.FontFamily` берутся из самого шрифта, а не из имени файла. WOFF2 поддерживает отдельные шрифты, но не коллекции. Размер сжатого потока, распакованных таблиц и восстановленного шрифта по отдельности ограничен 64 МиБ. При неверном потоке функция возвращает ошибку, не заменяя зарегистрированные шрифты. В веб-версии текст обновляется после загрузки шрифта браузером.

`Language` задаёт язык текста, что выбирает региональные формы символов, например японские кандзи:

```go
core.Text{Spans: []core.Span{
	{Content: "日本語: "},
	{Content: "直 骨 角", Style: core.Style{Language: "ja"}},
}}
```

Текст следует размеру текста пользователя, если не задан `NoFontScaling`; `MaxFontSizeMultiplier` его ограничивает.

`FontSmoothing: core.FontSmoothingAntialiased` или класс `antialiased` рисует более светлые глифы со сглаживанием в оттенках серого на macOS (включая поля ввода) и в вебе, как `-webkit-font-smoothing: antialiased` в CSS; текст и поля ввода наследуют его, а `FontSmoothingAuto` (`subpixel-antialiased`) возвращает отрисовку платформы.

## Выделение

`SelectableOn` позволяет пользователю выделять и копировать текст. `View` с `Selectable` выделяет свои тексты вместе, как веб-страница. `OnTextSelection` сообщает выделение как текст, Markdown и HTML.

`cx.MeasureText` измеряет строку в шрифте.

## Документы

`base/textview` показывает Markdown или HTML: заголовки, списки, таблицы, код, изображения, формулы и ссылки.

```go
textview.TextView{
	Markdown: "## NSGo\n\nNative views from **Go**.",
	Styles:   ui.TextViewStyles(cx),
	OnLinkPress: func(e textview.LinkPressEvent) {
		if strings.HasPrefix(e.URL, "#") {
			return
		}
		cx.OpenURL(e.URL, nil)
	},
}
```

- **Формулы и диаграммы**: добавьте [NSGo Rich](https://github.com/nsgo-dev/nsgo-rich) (`rich.Plugins()` для обоих или по отдельности `nsgo-rich/formula` / `nsgo-rich/diagram` для изоляции линковки) в `Plugins`, чтобы рисовать TeX и Mermaid. Любой `textview.Plugin` может рисовать язык кода.
- **Потоковый вывод**: `Options.Streaming` показывает документ, приходящий частями, например ответ чата, без мелькания недописанного Markdown. `FadeIn` плавно проявляет новые символы.
- **Поиск**: `textview.Search` находит и подсвечивает текст в нескольких представлениях:

```go
search := textview.NewSearch(cx)
textview.ProvideSearch(cx, search)
search.SetQuery("readme")
search.Open()
```

## Редактирование форматированного текста

`ui/richeditor.View` редактирует форматированный текст в оформлении темы; в `base/richeditor` — версия без стиля. На телефонах долгое нажатие выделяет, а системное меню правки предлагает «Скопировать», «Вырезать» и «Вставить».

Для своего текстового элемента `Ref.OpenEditMenu` открывает системное меню правки над `core.Input` в фокусе.
