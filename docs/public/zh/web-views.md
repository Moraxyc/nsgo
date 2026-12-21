---
title: 网页视图、视频与摄像头
description: 在应用内显示网页、播放视频和预览摄像头画面。
group: 核心概念
order: 25
---

## 网页视图

`core.WebView` 显示网页或 HTML。

```go
core.WebView{Source: core.WebSource{Src: "https://nsgo.dev"}, Style: core.Style{FlexGrow: 1}}
```

- 绑定 `core.Ref` 后可以调用 `Load`、`Reload`、`GoBack`、`GoForward` 和 `Evaluate`。
- `OnNavigationStateChange` 报告 URL、标题和历史记录。
- `UserAgent` 替换用户代理；`UserAgentSuffix` 在后面追加。
- `InjectedJavaScriptBeforeContent` 在页面自己的脚本之前运行脚本。

tvOS 和小程序没有网页视图：那里 `cx.Env().HasWebView()` 为 false，视图会通过 `OnError` 报错。在这些目标上请显示别的内容。

### 权限与限制

- **摄像头和麦克风**：把 `Media` 设为 `core.WebCamera`、`core.WebMicrophone` 或两者，并在 `nsgo.yaml` 中声明权限（[系统权限](permissions.md)）。
- **页面能加载什么**：`Subresources` 限制脚本、图片和请求，比如对不是你写的 HTML 用 `&core.WebSubresources{Schemes: []string{"data"}}`。
- **弹窗**：`OnOpenWindow` 接收新窗口请求，由你打开 URL 或忽略。
- **下载**：`OnDownload` 把文件保存到应用的数据目录；没有它时下载会被取消。
- **声音**：`Muted` 让页面静音。
- **手机布局**：`Mobile` 在桌面上以手机的方式显示页面。

## 视频

`core.Video` 用平台的播放器播放文件或 URL。

```go
core.Video{Source: "https://video.example/clip.mp4", Controls: true}
```

- `Paused`、`Rate` 和 `Muted` 控制播放，它们的 `Func` 形式跟随 signal。`OnPlay` 和 `OnPause` 报告内置控件的操作，请据此同步你的状态。
- `OnLoad` 给出 `VideoInfo`，比如能否调节倍速。
- `Headers` 在 Android、Apple 平台和 Linux 上发送 HTTP 请求头，比如 `Referer`。
- `AudioSource` 在 Apple 平台上从单独的文件播放声音。
- `core.CanPlayMedia("video/webm; codecs=\"vp9,opus\"")` 像浏览器的 `canPlayType` 一样回答平台的播放器能否播放某种类型：容器和列出的每种编码都能播放时为 `core.MediaProbably`，只有试了才知道时为 `core.MediaMaybe`（比如只给了容器没给编码），否则为 `core.MediaUnsupported`。Linux 由 GStreamer 回答，Windows 由 Media Foundation 回答，Apple 平台由 AVFoundation 回答，网页由浏览器回答；Android 总是回答 `core.MediaMaybe`。
- `core.MediaDecoders` 接受同样的类型，返回负责解码的组件名称，供诊断使用：Linux 按尝试顺序列出每种编码的 GStreamer 解码器，如 `avdec_h264`；其它平台不透露选用了哪个解码器，因此返回播放器名称 `mediafoundation`、`avfoundation` 或 `browser`。类型不受支持时以及在 Android 上为空。
- 透明视频：Apple 平台用带 alpha 的 HEVC，Linux 和支持的浏览器用带 alpha 的 VP9 WebM。保不住 alpha 时，`OnError` 收到 `Reason` 为 `core.MediaErrorAlphaUnsupported` 的 `*core.MediaError`。

在 Linux 上，视频需要 GStreamer 插件，倍速需要 `scaletempo`，HTTP 需要 `souphttpsrc`。

## 摄像头预览

`core.CameraPreview` 在 macOS 上把实时摄像头画面放进你的布局。

```go
core.CameraPreview{
    Mirrored: true,
    Style:    core.Style{Width: core.Pt(160), Height: core.Pt(160), CornerRadius: 80},
    OnError:  func(err error) { log.Print(err) },
}
```

- `Device` 从 `cx.Env().Cameras()` 中选择摄像头；留空表示默认摄像头。
- 首次显示时会请求摄像头权限，需要 `apple.info` 中的 `NSCameraUsageDescription`。被拒绝时 `OnError` 收到 `core.CodeDenied`。
- `cx.Env().CanPreviewCamera()` 说明平台是否支持。
