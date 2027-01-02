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
- 给图片设置尺寸，或在来源中给出正的有限尺寸：都没有（或尺寸无效）时它是 0×0。文件名末尾的 `@2x` 或 `@1.5x` 仅在写成普通正十进制数时按比例换算像素与点，其余后缀按每点 1 像素加载。
- GIF、WebP 和 APNG 动画默认播放；设 `Still: true` 只解码首帧而不播放帧动画，或用 `StillFunc` 跟随状态（如列表复用行切换到另一张图片时）。SVG 在任何尺寸下都清晰。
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

## 压缩纹理

`core.ImageSource.Compressed` 携带块压缩纹理（`BC1`、`BC3`、单通道的 `BC4` 与双通道的 `BC5`、无符号和有符号 HDR 的 `BC6H`、`BC7`、线性与 sRGB 的 `ETC2` RGB8/RGBA8、单通道的 `EAC` R11 与双通道的 `EAC` RG11，以及线性与 sRGB 的 `ASTC` 4×4），可附带各级 mip；`ImageSource.Data` 或 `URI` 也识别未压缩或 zlib 压缩的 Khronos KTX 2.0（`.ktx2`）容器：

```go
atlas := core.ImageSource{
	Compressed: &core.CompressedImage{
		Format: core.CompressedASTC4x4UnormSRGB,
		Width:  2048,
		Height: 2048,
		Data:   astcBlocks,
	},
}
```

- `core.Image`、`core.Canvas`（`DrawImage*`、`DrawTintedImage*`、`DrawAtlas`、`DrawVertices`）、`core.Shader` 和 `gpu.Device.CreateTextureFromImage` 像接受其他图片一样接受压缩来源。
- GPU 支持该格式的后端直接上传压缩块（Apple 目标用 Metal，Android 用 OpenGL ES 3.0，网页的着色器和带着色的画布操作用 WebGL 2），内存里不展开整张 RGBA；不支持的格式和用 CPU 绘制的后端把第 0 级解码为 RGBA 一次并缓存，`BC6H` 截到 [0, 1]，而 `gpu.Device.CreateTextureFromImage` 会以 `ErrUnsupported` 拒绝它，除非描述符要求 `FormatRGBA8Unorm`。
- `cx.ImageSize` 按 `Compressed` 来源的尺寸立即作答，`cx.KeepImage` 把它固定在后端的图片缓存里。

## 截取视图

`cx.Capture(&ref, done)` 给出已挂载视图的 PNG 字节，传 `nil` 则截取整个窗口。它包含画布、着色器和原生视图，除小程序、鸿蒙和 watchOS 外的平台都支持。要分享截图，把它写入缓存目录的文件，再传给 `core.ShareOptions.Files`。

网页视图的 `Ref.Snapshot(core.WebSnapshot{FullPage: true}, done)` 渲染整个页面，即使它不在屏幕上。

## 图标

`core.Icon` 用当前文字颜色绘制 SVG，高度等于字号：

```go
core.Icon{SVGFunc: lucide.Search, Style: core.Style{FontSize: 20}, Label: "搜索"}
```

`icons/lucide` 提供全部 Lucide 图标，比如 `lucide.ArrowUpRight`。除非用 `Label` 命名，图标对屏幕阅读器是隐藏的。

### SF Symbols

`Icon.Symbol` 在 macOS、iOS、iPadOS、tvOS 和 watchOS 上原生显示 SF Symbol。在其他平台、Web 上，以及系统没有这个符号时，图标绘制它的 SVG；SVG 以 `SVGFunc` 传入时，Apple 平台从不解析它：

```go
core.Icon{
	SVGFunc: lucide.Heart,
	Symbol: &core.Symbol{
		Name:   "heart.fill",
		Mode:   core.SymbolPalette, // 或 SymbolHierarchical、SymbolMulticolor
		Colors: []core.Color{red, pink},
		Effect: core.SymbolPulse, // 设置期间一直播放
	},
	Label: "喜欢",
}
```

符号沿用继承的字号、字重和文字颜色，像所在文字里的一个字符那样确定大小和对齐；`Weight` 和 `Scale` 改变笔画和大小，`Variable` 加 `Value` 填充可变符号的图层。`ref.PlaySymbolEffect(core.SymbolBounce)` 播放一次效果，`SymbolFunc` 给出新的 `Name` 时以系统的过渡替换符号。SF Symbols 只能出现在 Apple 平台的应用里，所以 SVG 要用其他图稿，比如 Lucide 的。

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

## 图片方向

在 macOS、iOS、tvOS、Android、Windows、Linux 和网页上，NSGo 解码 JPEG、PNG 和 WebP 时会按 EXIF 方向摆正，手机横着拍的照片不需要应用再处理。画面、`OnLoad`、`cx.ImageSize`、`core.ProbeImage` 和 `core.DecodeImage` 都用摆正后的尺寸。浏览器可能按原始方向显示 WebP。`Pixels` 按应用给的样子绘制。

## 不依赖视图解码

`core.DecodeImage` 和 `core.DecodeImageFile` 在任意 goroutine 上用平台自带的解码器解码位图（Apple 平台用 ImageIO，Linux 用 glycin，Windows 用 WIC，Android 用运行时的 `ImageDecoder`），输出预乘 sRGB；Linux 和 Windows 会回退到 Go 解码器，其余目标返回 `core.ErrImageDecodeUnsupported`。图片会[按方向摆正](#图片方向)，`MaxEdge` 也按摆正后的尺寸计算。`core.ProbeImage` 和 `core.ProbeImageFile` 不请求帧，只读出解码后会得到的尺寸：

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

### 动画的每一帧

`core.DecodeImageFrames` 读取 APNG、GIF 或动态 WebP 的每一帧，例如用来拼精灵图。调用时只检查文件，不解码像素，所以先拿到尺寸、播放次数和每帧时长；遍历 `Frames` 时才逐帧解码：

```go
frames, err := core.DecodeImageFrames(ctx, data, core.DecodeImageOptions{MaxEdge: 256})
if err != nil {
	return err
}
i := 0
for img, err := range frames.Frames {
	if err != nil {
		return err
	}
	sheet.Add(img, frames.Delays[i])
	i++
}
```

- 每张图都是叠加了前面各帧的完整画布，按 EXIF 方向摆正，格式为预乘 RGBA。图片归你所有，可以保留，但全部留下时每帧每像素占 4 字节。
- `Width` 和 `Height` 是源图尺寸，图片本身不超过 `MaxEdge`。`Delays` 与 NSGo 播放时一致，10 毫秒及以下按 100 毫秒算；`Plays` 为 0 表示无限循环。
- `MaxPixels` 限制的是单张画布，含义与 `DecodeImage` 相同，不是所有帧的总和。处理不可信的文件时，可以在遍历前根据 `Width`、`Height` 和 `len(Delays)` 限制耗时，也可以中途 `break`，或者结束 `ctx`（它会作为最后一个错误返回）。
- 每次遍历都从第一帧开始，可以提前停止。使用 `Frames` 期间不要修改 `data`。
- 文件被截断时调用直接失败；只缺结尾标记的 GIF 除外，浏览器也能播放它。某一帧内部损坏时，前面的帧照常给出，随后返回错误并结束遍历。
- 静态图片给出一帧，时长为 0，就是 `DecodeImage` 得到的图片，遍历时由平台解码。动画在所有平台上都用 Go 解码，不应用内嵌的颜色配置文件。在不支持 `DecodeImage` 的目标上，动画以及静态 PNG、GIF、WebP 仍可用 Go 解码。
- 动态 AVIF 或 HEIF 返回 `core.ErrImageDecodeUnsupported`。
