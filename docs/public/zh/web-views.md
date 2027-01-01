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
- `Evaluate` 接受一个表达式，以 JSON 给出结果，并会等待 Promise；语句要放进函数：`(() => { ... })()`。无论页面的内容安全策略如何都能用，只有在 Web 上，同时拒绝 `eval` 和内联脚本的策略会让它报错。
- `OnNavigationStateChange` 报告 URL、标题和历史记录。
- `UserAgent` 替换用户代理；`UserAgentSuffix` 在后面追加。
- `InjectedJavaScriptBeforeContent` 在页面自己的脚本之前运行脚本。
- Windows 用 WebView2 Runtime 显示网页，Linux 用 WebKitGTK 6.0，Android 用系统的 WebView 提供程序（通常是 Android System WebView）。没有安装，或在 Android 上被停用时，视图显示占位内容，`OnError` 收到一次包装 `core.ErrWebEngineMissing` 的 `*core.WebError`：请提示用户安装或启用它，并重新启动应用。
- 从第一帧起就处于 `DisplayNone` 下的视图不会创建，首次显示前什么也不加载，用户从未打开的标签页因此不占用网页进程；要提前加载页面，对它的 `Ref` 调用 `Reload`。之后再隐藏的视图会继续运行。Linux 上页面总要等到显示才加载。
- `RunInBackground` 让页面在视图看不见时（例如窗口隐藏时）继续运行，适用于 macOS 14、iOS 17 及以上。不设置时，WebKit 会在页面最后一次显示的几分钟后，或从未显示过的页面加载几秒后，把它连同定时器一起挂起。设置后定时器仍会像浏览器的后台标签页那样变慢，iOS 也仍会在后台挂起整个应用。Windows、Linux、Android 和 Web 不会因为页面看不见而挂起它。

tvOS 和小程序没有网页视图：那里 `cx.Env().HasWebView()` 为 false，视图会通过 `OnError` 报错。在这些目标上请显示别的内容。

### 权限与限制

- **摄像头和麦克风**：把 `Media` 设为 `core.WebCamera`、`core.WebMicrophone` 或两者，并在 `nsgo.yaml` 中声明权限（[系统权限](permissions.md)）。在 Web 上只有其他网站的页面能采集，HTML 没有来源，不能采集。
- **指针锁定**：在 macOS、Windows、Linux 和 Web 上，页面可以像在浏览器里一样在点击后锁定指针，供游戏或 3D 查看器使用，按 Escape 释放。Mac App Store 构建（`nsgo build -channel store`）和 iOS 会拒绝：WebKit 只能通过私有 API 允许，App 审核可能不通过。Android 的网页视图也会拒绝。
- **页面能加载什么**：`Subresources` 限制脚本、图片和请求，比如对不是你写的 HTML 用 `&core.WebSubresources{Schemes: []string{"data"}}`。
- **页面能去哪里**：`AllowNavigation` 把一个视图限制在 `[]string{"example.com", "*.example.com"}` 这样的主机上：它的来源、`Ref.Load` 以及顶层导航到的页面。在有 `Access` 的作用域中，它收窄作用域授予的主机，从不放宽；空列表拒绝所有网页。列表未包含的基础 URL 会从 HTML 中去掉；在 `WebViewCapabilities().FilterNavigation` 为 false 的目标（Web）上，除非列表是 `"*"`，URL 来源会以 `core.ErrWebRestrictionUnsupported` 失败关闭。页面里的框架可以显示其他主机，由 `Subresources` 限制。在 Linux 上，被拒绝的导航的请求（包括表单数据）仍可能到达对方主机，但其页面不会显示；要让页面无法向该主机发送任何内容，请同时设置不含该主机的 `Subresources`。
- **存储配置**：`cx.Env().HasIsolatedWebDataStore()` 为 true 时，`DataStore` 把 cookie、`localStorage` 和 IndexedDB 保存在一个有名字的持久存储中，与其他名字和默认存储分开（`Incognito` 只在内存中保存数据，且优先）。在 macOS 和 Linux 上，与页面不同源的框架是例外，默认存储也一样：WebKit 只把它的 `localStorage` 和 IndexedDB 保留到应用退出，因此请让框架用 `window.parent.postMessage` 把必须保留的数据（比如内嵌游戏的存档）交给页面。iOS 也使用 WebKit，应按同样情况处理；Windows 会像页面的存储一样保留框架的存储；Android、HarmonyOS 和 Web 未经测试。在不支持的目标上，未设 `Incognito` 的非空 `DataStore` 会以 `core.ErrWebDataStoreUnsupported` 失败关闭。
- **弹窗**：`OnOpenWindow` 接收新窗口请求，由你打开 URL 或忽略。无论哪种，发出请求的页面从 `window.open` 得到的都是 `null`，和被弹窗拦截器拦下一样，页面无法区分。自己的页面应该用 `window.nsgo.postMessage` 把 URL 发给应用，由应用打开并答复。不是你写的页面如果因此提示弹窗被拦截，或者自己跳转到那个 URL，可以设置 `InjectedJavaScriptBeforeContent`，让它得到一个已关闭的窗口：

  ```js
  const open = window.open;
  window.open = (...args) => open.apply(window, args) ?? { closed: true, close() {}, focus() {} };
  ```
- **全屏**：页面和带 `allow="fullscreen"` 的框架可以像在浏览器里一样让元素全屏，`OnFullScreenChange` 告诉应用何时进入和退出。macOS 和 iOS 用单独的窗口显示该元素。Windows 和 Linux 上应用的窗口进入全屏，但元素只填满视图，所以在它退出之前要让视图填满窗口。Android 上该元素会覆盖 activity 的窗口并隐藏系统栏，按返回键或隐藏视图都会让它退出；嵌入你的应用的宿主无需为此编写代码。
- **对话框和文件输入框**：`alert`、`confirm`、`prompt` 显示系统的对话框，以页面的源为标题；`<input type="file">` 打开系统的选择器，都不需要设置；只有嵌入到 Android 宿主时，宿主需要[转发 Activity 的结果](embedding.md#android)。在 macOS 上，用户看不见的窗口里的页面不显示对话框，按用户取消继续执行；选择器也不按 `accept` 过滤文件。
- **下载**：`OnDownloadStart` 在下载正文写入前运行，接收 `core.WebDownloadRequest` 和一次性 `decide(path string)` 回调：传入绝对文件路径会通过同目录临时文件原子重命名保存，传入 `""` 则在写入前取消（丢弃 `decide` 或卸载视图也会安全取消）。在 macOS、iOS（`WKWebView`）和 Windows（`WebView2`）上可异步搭配 `Scope.ChooseSaveDestination`；在 Linux（`WebKitGTK`）上，`decide-destination` 是有超时上限的同步信号，应以程序化方式决定路径，或先 `decide("")` 取消后交由 `Scope.ChooseSaveDestination` 与 `Scope.Download` 处理。Android 的保存对话框不返回路径，因此应选择应用自身存储中的文件，可以立即决定，也可以先询问用户；决定之前不会重新请求下载内容。未设置 `OnDownloadStart` 时，`OnDownload` 将文件保存到应用数据目录的 `downloads/<id>/`；两者都未设置时下载会被取消。无头测试可用 `nsgotest` 的 `App.StartWebDownload`。
- **代理与请求/响应头**：`Proxy`（`core.WebProxy`）在 macOS 14+、iOS 17+、Windows 和 Linux 上通过 HTTP、HTTPS 或 SOCKS5 代理路由流量。`WebView.Headers` 仅作用于初始 URL 请求；由于 `WKWebView` 禁止注册 `http`/`https` 协议处理器且无法通过 `WKContentRuleList` 或导航策略回调改写子资源/`fetch`/XHR 请求头、`WebKitGTK 6.0` 在 UI 进程无法改写请求/响应头、Android 的 `shouldInterceptRequest` 不提供 `POST` 请求体，NSGo 不提供跨平台的子资源请求/响应头改写钩子。需要完整改写请求或响应头时，请将 `WebView.Proxy` 与应用自建的本地 Go HTTP 代理搭配使用。
- **声音**：`Muted` 让页面静音。
- **手机布局**：`Mobile` 在桌面上以手机的方式显示页面。
- **开发者工具**：除 `nsgo build` 的发布构建外，都可以用引擎的开发者工具打开页面：macOS 13.3、iOS 16.4 及以上用 Safari 的“开发”菜单，Windows 和 Linux 用页面右键菜单里的“检查”，Android 用 `chrome://inspect`。要在发布构建里也允许，例如给测试人员的版本，设置 `Inspectable`。

## 视频

`core.Video` 用平台的播放器播放文件或 URL。

```go
core.Video{Source: "https://video.example/clip.mp4", Controls: true}
```

- `Paused`、`Rate` 和 `Muted` 控制播放，它们的 `Func` 形式跟随 signal。`OnPlay` 和 `OnPause` 报告内置控件的操作，请据此同步你的状态。
- `OnLoad` 给出 `VideoInfo`，比如能否调节倍速。
- `Headers` 在 Android、Apple 平台和 Linux 上发送 HTTP 请求头，比如 `Referer`。
- `AudioSource` 在 Apple 平台上从单独的文件播放声音。
- `core.CanPlayMedia("video/webm; codecs=\"vp9,opus\"")` 像浏览器的 `canPlayType` 一样回答平台的播放器能否播放某种类型：容器和列出的每种编码都能播放时为 `core.MediaProbably`，只有试了才知道时为 `core.MediaMaybe`（比如只给了容器没给编码），否则为 `core.MediaUnsupported`。Linux 由 GStreamer 回答，Windows 由 Media Foundation 回答，Apple 平台由 AVFoundation 回答，网页由浏览器回答，Android 由 `MediaCodecList` 的解码器回答，其提取器不读的容器为 `core.MediaMaybe`。
- `core.MediaDecoders` 接受同样的类型，返回负责解码的组件名称，供诊断使用：Linux 按尝试顺序列出每种编码的 GStreamer 解码器，如 `avdec_h264`，Android 按 `MediaPlayer` 的尝试顺序列出 `MediaCodecList` 的解码器，如 `c2.android.avc.decoder`；其它平台不透露选用了哪个解码器，因此返回播放器名称 `mediafoundation`、`avfoundation` 或 `browser`。类型不受支持时为空。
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
