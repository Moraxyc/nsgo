---
title: Văn bản
description: Hiển thị văn bản với đoạn, phông chữ, vùng chọn và tài liệu.
group: Khái niệm cốt lõi
order: 23
---

## Một đoạn văn bản

`core.Text` là một đoạn văn, do engine văn bản của nền tảng bố cục. Nó xuống dòng trong hộp của mình.

```go
core.Text{Content: "Hello from NSGo", Style: core.Style{
	FontSize:   15,
	LineHeight: 22,
	FontWeight: core.FontWeightSemibold,
}}
```

- `Content` cố định; `ContentFunc` theo signal.
- `MaxLines` giới hạn số dòng, và `EllipsizeMode` đặt dấu "…".
- `AdjustsFontSizeToFit` thu nhỏ chữ cho vừa, tối thiểu đến `MinimumFontScale`.
- Văn bản thừa kế `FontSize`, `Color`, `LineHeight` và các trường văn bản khác từ view xung quanh, như CSS.

## Đoạn con và liên kết

`Spans` dựng văn bản từ các đoạn con, mỗi đoạn có kiểu riêng. Đoạn có `OnPress` là một liên kết.

```go
core.Text{Style: core.Style{FontSize: 15}, Spans: []core.Span{
	{Content: "By continuing you agree to the "},
	{Content: "terms", Style: core.Style{TextDecoration: core.TextDecorationUnderline}, OnPress: openTerms},
	{Content: " and the "},
	{Content: "privacy policy", Style: core.Style{TextDecoration: core.TextDecorationUnderline}, OnPress: openPrivacy},
	{Content: "."},
}}
```

- `SpansFunc` dựng lại các đoạn khi signal đổi, chỉ cập nhật phần khác biệt.
- `Background` và `CornerRadius` của một đoạn vẽ hộp phía sau chữ của nó.
- `Attachment` đặt một view, như icon, vào trong dòng:

```go
core.Text{Style: core.Style{FontSize: 17, LineHeight: 24}, Spans: []core.Span{
	{Content: "Search with "},
	{Attachment: core.Icon{SVGFunc: lucide.Search, Style: core.Style{FontSize: 17}}},
	{Content: " NSGo"},
}}
```

## Phông chữ

`FontFamily` nhận một họ phông hoặc danh sách kiểu CSS, mỗi họ phủ các ký tự mà họ trước thiếu. `core.FontMonospace` là phông đơn cách của hệ thống. `FontAxes` và `FontFeatures` đặt trục biến thiên và tính năng OpenType.

Kèm phông chữ trong `resources/` và đăng ký khi khởi động, hoặc đăng ký byte sau:

```go
func main() { nsgo.Run(Root, nsgo.Fonts("fonts/Inter-Regular.ttf", "fonts/Inter-Bold.ttf")) }

families, err := cx.RegisterFont(data) // TrueType, OpenType, bộ sưu tập, WOFF 1.0 hoặc WOFF2
```

Tên trả về cho `Style.FontFamily` được đọc từ nội dung phông chữ chứ không phải tên tệp. WOFF2 chỉ hỗ trợ một phông chữ, không hỗ trợ bộ sưu tập. Luồng nén, các bảng sau khi giải nén và phông chữ được khôi phục đều có giới hạn riêng là 64 MiB. Luồng không hợp lệ sẽ trả về lỗi mà không thay thế phông chữ đã đăng ký. Trên web, văn bản được cập nhật khi trình duyệt tải xong phông chữ.

`Language` đặt ngôn ngữ của văn bản, giúp chọn dạng ký tự theo vùng, như kanji tiếng Nhật:

```go
core.Text{Spans: []core.Span{
	{Content: "日本語: "},
	{Content: "直 骨 角", Style: core.Style{Language: "ja"}},
}}
```

Văn bản theo cỡ chữ của người dùng trừ khi đặt `NoFontScaling`; `MaxFontSizeMultiplier` giới hạn nó.

`FontSmoothing: core.FontSmoothingAntialiased`, hoặc lớp `antialiased`, vẽ glyph nhạt hơn với khử răng cưa thang xám trên macOS (kể cả ô nhập) và web, như `-webkit-font-smoothing: antialiased` của CSS; văn bản và ô nhập kế thừa nó, và `FontSmoothingAuto` (`subpixel-antialiased`) trả lại cách vẽ của nền tảng.

## Vùng chọn

`SelectableOn` cho người dùng chọn và sao chép văn bản. `View` có `Selectable` chọn các văn bản bên trong cùng lúc, như trang web. `OnTextSelection` báo vùng chọn dạng văn bản, Markdown và HTML.

`cx.MeasureText` đo một chuỗi theo phông chữ.

## Tài liệu

`base/textview` hiển thị Markdown hoặc HTML: tiêu đề, danh sách, bảng, mã, ảnh, công thức và liên kết.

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

- **Công thức và sơ đồ**: thêm [NSGo Rich](https://github.com/nsgo-dev/nsgo-rich) (`rich.Plugins()` cho cả hai, hoặc tách riêng `nsgo-rich/formula` / `nsgo-rich/diagram` để cô lập kích thước liên kết) vào `Plugins` để vẽ TeX và Mermaid. Bất kỳ `textview.Plugin` nào cũng vẽ được một ngôn ngữ mã.
- **Streaming**: `Options.Streaming` hiển thị tài liệu đến từng phần, như câu trả lời chat, mà không nháy Markdown viết dở. `FadeIn` làm ký tự mới hiện dần.
- **Tìm kiếm**: `textview.Search` tìm và tô sáng văn bản qua nhiều view:

```go
search := textview.NewSearch(cx)
textview.ProvideSearch(cx, search)
search.SetQuery("readme")
search.Open()
```

## Soạn văn bản định dạng

`ui/richeditor.View` soạn văn bản định dạng theo giao diện của chủ đề; `base/richeditor` có dạng không kiểu dáng. Trên điện thoại, nhấn giữ để chọn và menu chỉnh sửa của hệ thống có Sao chép, Cắt và Dán.

Với điều khiển văn bản tự viết, `Ref.OpenEditMenu` mở menu chỉnh sửa của hệ thống trên một `core.Input` đang focus.
