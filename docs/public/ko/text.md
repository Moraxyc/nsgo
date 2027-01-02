---
title: 텍스트
description: 스팬, 글꼴, 선택, 문서로 텍스트를 표시합니다.
group: 핵심 개념
order: 23
---

## 텍스트

`core.Text`는 하나의 문단이며, 플랫폼의 텍스트 엔진이 조판합니다. 박스 안에서 줄바꿈됩니다.

```go
core.Text{Content: "Hello from NSGo", Style: core.Style{
	FontSize:   15,
	LineHeight: 22,
	FontWeight: core.FontWeightSemibold,
}}
```

- `Content`는 고정, `ContentFunc`는 시그널을 따릅니다.
- `MaxLines`는 줄 수를 제한하고, `EllipsizeMode`는 "…"의 위치를 정합니다.
- `AdjustsFontSizeToFit`은 들어갈 때까지 글자를 줄입니다(하한은 `MinimumFontScale`).
- 텍스트는 CSS처럼 둘러싼 뷰에서 `FontSize`, `Color`, `LineHeight` 등을 상속합니다.

## 스팬과 링크

`Spans`는 각자 스타일이 있는 조각들로 텍스트를 만듭니다. `OnPress`가 있는 스팬은 링크입니다.

```go
core.Text{Style: core.Style{FontSize: 15}, Spans: []core.Span{
	{Content: "By continuing you agree to the "},
	{Content: "terms", Style: core.Style{TextDecoration: core.TextDecorationUnderline}, OnPress: openTerms},
	{Content: " and the "},
	{Content: "privacy policy", Style: core.Style{TextDecoration: core.TextDecorationUnderline}, OnPress: openPrivacy},
	{Content: "."},
}}
```

- `SpansFunc`는 시그널에 따라 스팬을 다시 만들고, 바뀐 부분만 업데이트합니다.
- 스팬의 `Background`와 `CornerRadius`는 글자 뒤에 상자를 그립니다.
- `Attachment`는 아이콘 같은 뷰를 줄 안에 넣습니다.

```go
core.Text{Style: core.Style{FontSize: 17, LineHeight: 24}, Spans: []core.Span{
	{Content: "Search with "},
	{Attachment: core.Icon{SVGFunc: lucide.Search, Style: core.Style{FontSize: 17}}},
	{Content: " NSGo"},
}}
```

## 글꼴

`FontFamily`는 글꼴 이름이나 CSS식 목록을 받으며, 뒤 글꼴이 앞 글꼴에 없는 글자를 채웁니다. `core.FontMonospace`는 시스템의 고정폭 글꼴입니다. `FontAxes`와 `FontFeatures`는 가변 축과 OpenType 기능을 설정합니다.

글꼴은 `resources/`에 두고 시작할 때 등록하거나, 나중에 바이트를 등록합니다.

```go
func main() { nsgo.Run(Root, nsgo.Fonts("fonts/Inter-Regular.ttf", "fonts/Inter-Bold.ttf")) }

families, err := cx.RegisterFont(data) // TrueType, OpenType, 컬렉션, WOFF 1.0 또는 WOFF2
```

반환된 이름은 `Style.FontFamily`에 바로 사용할 수 있습니다. 이름은 파일명이 아니라 글꼴 데이터에서 읽습니다. WOFF2는 단일 글꼴만 지원하며 컬렉션은 지원하지 않습니다. 압축 스트림, 압축을 푼 테이블, 복원된 글꼴은 각각 최대 64 MiB입니다. 잘못된 스트림은 기존 글꼴을 교체하지 않고 오류를 반환합니다. 웹에서는 브라우저가 글꼴을 불러오면 텍스트가 갱신됩니다.

`Language`는 텍스트의 언어를 정해 일본어 한자 같은 지역별 글자 모양을 고릅니다.

```go
core.Text{Spans: []core.Span{
	{Content: "日本語: "},
	{Content: "直 骨 角", Style: core.Style{Language: "ja"}},
}}
```

텍스트는 사용자의 글자 크기를 따릅니다(`NoFontScaling` 제외). `MaxFontSizeMultiplier`로 상한을 둡니다.

`FontSmoothing: core.FontSmoothingAntialiased` 또는 `antialiased` 클래스는 CSS의 `-webkit-font-smoothing: antialiased`처럼 macOS(입력란 포함)와 웹에서 그레이스케일 안티앨리어싱으로 더 가는 글리프를 그립니다. 텍스트와 입력란은 이를 상속하며, `FontSmoothingAuto`(`subpixel-antialiased`)는 플랫폼의 렌더링으로 되돌립니다.

## 선택

`SelectableOn`은 텍스트를 선택하고 복사할 수 있게 합니다. `Selectable`이 있는 `View`는 웹 페이지처럼 안의 텍스트를 함께 선택합니다. `OnTextSelection`은 선택을 텍스트, Markdown, HTML로 보고합니다.

`cx.MeasureText`는 글꼴에서 문자열의 크기를 잽니다.

## 문서

`base/textview`는 Markdown이나 HTML을 보여 줍니다. 제목, 목록, 표, 코드, 이미지, 수식, 링크를 지원합니다.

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

- **수식과 다이어그램**: [NSGo Rich](https://github.com/nsgo-dev/nsgo-rich)(둘 다 쓰려면 `rich.Plugins()`, 링크 격리가 필요하면 `nsgo-rich/formula` / `nsgo-rich/diagram`을 개별적으로)를 `Plugins`에 넣으면 TeX와 Mermaid를 그립니다. 어떤 `textview.Plugin`이든 코드 언어를 그릴 수 있습니다.
- **스트리밍**: `Options.Streaming`은 채팅 답변처럼 조금씩 도착하는 문서를, 반쯤 쓴 Markdown이 깜빡이지 않게 보여 줍니다. `FadeIn`은 새 글자를 서서히 나타냅니다.
- **검색**: `textview.Search`는 여러 뷰에 걸쳐 텍스트를 찾아 강조합니다.

```go
search := textview.NewSearch(cx)
textview.ProvideSearch(cx, search)
search.SetQuery("readme")
search.Open()
```

## 리치 텍스트 편집

`ui/richeditor.View`는 테마의 외형으로 리치 텍스트를 편집하고, `base/richeditor`는 스타일 없는 형태입니다. 휴대폰에서는 길게 눌러 선택하며, 시스템 편집 메뉴가 복사, 잘라내기, 붙여넣기를 제공합니다.

사용자 지정 텍스트 컨트롤에서는 `Ref.OpenEditMenu`로 포커스된 `core.Input` 위에 시스템 편집 메뉴를 엽니다.
