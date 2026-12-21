---
title: 图片与图标
description: 显示来自 URL、资源、字节或像素的图片，并绘制图标。
group: 核心概念
order: 24
---

## 图片

`core.Image` 显示来自 URL、文件、应用资源或字节的位图或 SVG。平台在后台加载、解码和缓存。

```go
core.Image{
	Source: core.Src("https://example.com/cover.jpg"),
	ResizeMode: core.Cover,
	Style: core.Style{Width: core.Pt(160), Height: core.Pt(100), CornerRadius: 12},
}
```

- `ResizeMode`：`core.Cover` 填满并裁剪，`core.Contain` 完整显示，`core.Center` 保持原始尺寸。
- `TintColor` 着色，`BlurRadius` 模糊，`ObjectPosition` 对齐。
- `Sampling: core.ImageSamplingNearest` 让像素画保持清晰。
- 给图片设置尺寸，或在来源中给出尺寸：都没有时它是 0×0。
- GIF 和 WebP 动画会播放；SVG 在任何尺寸下都清晰。
- `core.RasterizeSVG` 用纯 Go 在任意 goroutine 上把 SVG 文档按固定尺寸（单边不超过 8192、总像素不超过 16 Mi，忽略 `<text>`）栅格化为预乘 RGBA 像素，按 `preserveAspectRatio` 缩放居中，可交给 `core.ImageSource.Pixels` 显示。
- 如果要[从 SVG 生成 PNG 应用图标](building/configuration.md#从-svg-生成图标)，用 `image/svg.Rasterize` 直接传入 SVG 字节，它会把 `<text>` 等不支持的特性作为错误报告，而不是静默略过。

## 资源

`resources/` 下的文件随应用发布。用 `asset:` 加载；`Scales` 按屏幕选择 `@2x` 和 `@3x` 文件：

```go
core.Image{Source: core.ImageSource{
	URI:    "asset:images/cover.png",
	Scales: core.ScalesOf(1, 2, 3),
}}
```

- `Placeholder` 在加载时显示，`FadeDuration` 让图片淡入。
- `ImageSource.Headers` 在 Apple 平台、Windows、Linux 和 Android 上为 HTTP(S) 图片附带请求头（如 `Authorization`、`Cookie`、`Referer`）；挂载时拷贝并规范化，按请求头隔离缓存、跨源重定向时剥离自定义头，且含敏感头时绕过共享磁盘缓存。Web、鸿蒙和小程序忽略 `Headers`。
- `OnLoad` 和 `OnError` 跟踪加载结果。
- `cx.PrefetchImage` 预先下载；`cx.ImageSize` 不显示就读取尺寸。
- `cx.SetImageCacheLimit` 设置内存缓存，默认 32 MiB。
- `MaxPixels` 限制图片解码的长边像素上限，目前在 Apple 平台上生效（`0` 表示按视图尺寸决定）。

## 应用绘制的帧

`Pixels` 显示应用写入的 `*image.RGBA`，比如视频解码器或模拟器的帧，不需要编码。每帧写入同一个缓冲区并递增 `Version`：

```go
frame := image.NewRGBA(image.Rect(0, 0, 960, 540))
version := core.NewSignal(cx, uint64(0))
var tick func(time.Time)
tick = func(at time.Time) {
	if decoder.WriteDue(at, frame) { // writes the next frame into frame.Pix
		version.Set(version.Get() + 1)
	}
	cx.RequestAnimationFrame(tick)
}
cx.RequestAnimationFrame(tick)

core.Image{ResizeMode: core.Contain, SourceFunc: func() core.ImageSource {
	return core.ImageSource{Pixels: frame, Version: version.Get()}
}}
```

`core.Canvas` 和 `core.Shader` 也以同样方式接受像素。

## 截取视图

`cx.Capture(&ref, done)` 给出已挂载视图的 PNG 字节，传 `nil` 则截取整个窗口。它包含画布、着色器和原生视图，除小程序、鸿蒙和 watchOS 外的平台都支持。要分享截图，把它写入缓存目录的文件，再传给 `core.ShareOptions.Files`。

网页视图的 `Ref.Snapshot(core.WebSnapshot{FullPage: true}, done)` 渲染整个页面，即使它不在屏幕上。

## 图标

`core.Icon` 用当前文字颜色绘制 SVG，高度等于字号：

```go
core.Icon{SVG: lucide.Search, Style: core.Style{FontSize: 20}, Label: "搜索"}
```

`icons/lucide` 提供全部 Lucide 图标，比如 `lucide.ArrowUpRight`。除非用 `Label` 命名，图标对屏幕阅读器是隐藏的。

## 带样式的图片

`ui.Image` 把图片放在圆角框里，加载时显示占位，失败时显示图标：

```go
ui.Image{
	Source:      core.Src("asset:images/cover.png"),
	Label:       "封面",
	ResizeMode:  core.Cover,
	AspectRatio: 16.0 / 9.0,
	Placeholder: ui.Skeleton{Style: core.Style{Height: core.Pt(180)}},
}
```

设置 `Source.Pixels` 后，`ui.Image` 会立即显示像素缓冲区，跳过占位图且不触发加载事件。未指定 `AspectRatio` 或 `Source.Size` 时，图片沿用缓冲区的宽高比。

## 不依赖视图解码

`core.DecodeImage` 和 `core.DecodeImageFile` 在任意 goroutine 上用平台自带的解码器解码位图（Apple 平台用 ImageIO，Linux 用 glycin，Windows 用 WIC），输出预乘 sRGB；Linux 和 Windows 会回退到 Go 解码器，其余目标返回 `core.ErrImageDecodeUnsupported`。Apple 平台和 glycin 对所有格式都按方向摆正，WIC 和 Go 解码器只按 EXIF 方向摆正 JPEG。`core.ProbeImage` 和 `core.ProbeImageFile` 不请求帧，只读出解码后会得到的尺寸：

```go
decoded, err := core.DecodeImageFile(ctx, path, core.DecodeImageOptions{MaxEdge: 1024})
if err == nil {
	thumb.Set(decoded.Image)
}
```

- `DecodeImageOptions.MaxEdge` 限制长边的像素数，`MaxPixels` 限制缩放前的源像素数，在所有平台上最多为 `12032 * 9024`，容得下 1.08 亿像素的照片（为零或更大时用这个上限）。
- `DecodedImage` 包含 `Image` 以及原始的 `Width` 和 `Height`。
- 失败时的错误包装 `core.ImageDecode`，文件读取失败时包装 `core.ImageNetwork`，和图片加载的错误一致；`errors.Is` 仍能匹配 `core.ErrImageDecodeUnsupported` 和 `core.ErrImageTooLarge`。
- Linux 和 Windows 还能读取 BMP。
