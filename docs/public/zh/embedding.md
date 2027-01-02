---
title: 嵌入
description: 把 NSGo 应用放进你自己的 iOS、tvOS、Android、桌面或 Web 应用中。
group: 构建与发布
order: 88
---

嵌入让现有应用一次迁移一个界面到 NSGo。每个视图运行一份独立的应用，有自己的状态。

## 构建可嵌入的应用

可嵌入的应用就是普通应用，用 `-embed` 构建：

```sh
nsgo build -embed -target ios examples/embedded
nsgo build -embed -target tvos examples/embedded
nsgo build -embed -target android_arm64 examples/embedded
nsgo build -target web examples/embedded
```

iOS 和 tvOS 得到 `<Name>.xcframework` 和 `<Name>Resources`，Android 得到 `<Name>.aar`，Web 得到带 `nsgo.json` 的目录。`examples/embed-ios`、`embed-android`、`embed-desktop` 和 `embed-web` 展示了各种宿主。

## iOS 与 tvOS

1. 把 framework 作为静态库添加（不嵌入），把资源目录作为文件夹引用添加。
2. 启动时调用一次 `NSGoStart()`。
3. 显示一个 `NSGoView`：

```swift
import Embedded
import UIKit

@main
final class AppDelegate: UIResponder, UIApplicationDelegate {
	func application(_ app: UIApplication, didFinishLaunchingWithOptions: [UIApplication.LaunchOptionsKey: Any]?) -> Bool {
		NSGoStart()
		return true
	}
}

let view = NSGoView(frame: .zero)
view.params = ["user": "Ada"]              // cx.HostParams()
view.dataDirectory = documents.path        // 存储所在的位置
view.localeIdentifier = "de-CH"            // 替换系统语言
view.setFontScale(1.3)
view.overrideUserInterfaceStyle = .dark
view.tokens = ["accent": "#cf222e"]        // 覆盖应用主题
view.handle("time") { _, reply in reply(Date().description, nil) }
view.send("message", ["text": "Hello"])    // cx.OnHostEvent("message", …)
view.onOpenURL = { url in router.open(url) }
view.onError = { message in log(message) }
view.onStopped = { reason in replace(view) } // 见“应用停止时”
view.register(component: "host.badge") { context in Badge(context) }
```

- `params`、`dataDirectory` 等启动参数要在视图加入窗口前设置。
- 宿主的隐私清单需要声明 NSGo 使用的 API：`CA92.1`、`C617.1` 和 `35F9.1`（`-dynamic` framework 自带声明）。
- Go 代码要链接 C 库时，照 cgo 的方式传：`CGO_LDFLAGS="-L<目录> -l<库>"`。`-slices` 只构建该库具备的切片：`device`、`simulator` 或 `catalyst`，可以带架构（`-slices device,simulator/arm64`）。
- 一个进程只能有一份 Go 运行时。宿主如果已经链接了一个 Go 静态库，改为在应用的 main 包里引入那个库的导出包，让 `NSGoStart` 和宿主自己的导出都来自这一个 framework。
- 使用 `base/terminal` 的应用还需要 `GhosttyVT.xcframework`，选择 **Embed & Sign**。

### 小组件

应用有 `widgets` 或实时活动时，iOS 构建还会写出 `<Name>Widgets`。其中的扩展由你自己的 target 签名，用你的 Bundle ID、团队和 App Group：

1. 添加一个 **Widget Extension** target，删掉 Xcode 在其中生成的文件。
2. 只给它一个 **Run Script** 阶段：`"$SRCROOT/EmbeddedWidgets/copy-extension.sh"`。
3. 设置这些构建设置：

   ```
   // The project
   NSGO_APP_GROUP = group.com.example.host
   NSGO_APP_GROUP[sdk=macosx*] = $(DEVELOPMENT_TEAM).com.example.host  // Mac Catalyst

   // The widget extension target
   INFOPLIST_FILE = EmbeddedWidgets/Widgets-Info.plist
   CODE_SIGN_ENTITLEMENTS = EmbeddedWidgets/Widgets.entitlements
   ENABLE_APP_SANDBOX = YES
   ENTITLEMENTS_DESTINATION = Signature
   CODE_SIGN_INJECT_BASE_ENTITLEMENTS[sdk=iphonesimulator*] = NO
   ENABLE_USER_SCRIPT_SANDBOXING = NO
   ```

4. 给应用 target 也加上该 App Group，并把 `App-Info.plist` 的条目放进它的 Info.plist。
5. 把 `NSGoWidgetKit.xcframework` 添加到应用 target，选择 **Embed & Sign**。
6. 小组件和实时活动里有按钮时，把它们的 intent 包含进应用；应用已有 `AppIntentsPackage` 就加到其中：

   ```swift
   import AppIntents
   import NSGoWidgetKit

   @available(iOS 17.0, *)
   struct HostIntents: AppIntentsPackage {
   	static var includedPackages: [any AppIntentsPackage.Type] { [NSGoWidgetIntents.self] }
   }
   ```

- 点按小组件会用条目的链接打开你的应用，链接要用你自己的 URL scheme；用 `view.send` 转给视图。
- 用于 Mac Catalyst 时，在应用和小组件扩展 target 上开启 **Mac Catalyst** 与 **App Sandbox**（`ENABLE_APP_SANDBOX = YES`），并将 `NSGO_APP_GROUP[sdk=macosx*]` 设为带团队前缀的 App Group，例如 `$(DEVELOPMENT_TEAM).com.example.host`（不要使用 `$(TeamIdentifierPrefix)`，Xcode 不会在 `Info.plist` 中展开它）。实时活动仅支持 iOS。

## Android

添加 AAR，并保持原生库解压：

```kotlin
implementation(files("libs/Embedded.aar"))

android { packaging { jniLibs { useLegacyPackaging = true } } }
```

在代码或布局中创建 `NsgoView`。每个视图在第一次获得尺寸时启动应用；`stop()` 结束它。

```java
NsgoView app = new NsgoView(context);
app.setParams(Map.of("user", "Ada"));
app.setStorageDirectory(dir);
app.setLocale(Locale.forLanguageTag("de-CH"));
app.setFontScale(1.3f);
app.setAppearance(NsgoView.APPEARANCE_DARK);
app.setTokens(Map.of("accent", "#cf222e"), null);
app.handle("time", (data, reply) -> reply.resolve(now()));
app.handle("tapped", (data, reply) -> status.setText("tapped " + ((Map<?, ?>) data).get("count")));
app.setOpenUrlHandler(url -> router.open(url));
app.setErrorListener(message -> log(message));
app.setStoppedListener(reason -> replace(app)); // 见“应用停止时”
app.registerComponent("host.badge", Badge::new);
```

把 Activity 的结果转发给每个视图，并在 Activity 中处理配置变化，避免应用重启：

```java
@Override
protected void onActivityResult(int request, int result, Intent data) {
	super.onActivityResult(request, result, data);
	for (NsgoView app : apps) app.activityResult(request, result, data);
}
```

照片、文件和文件夹选择器都靠它返回结果。不转发时，网页的文件输入框按用户取消处理。

- 要让视图离开屏幕而应用继续运行，把它连接到 `NsgoEngine`：

```java
NsgoEngine engine = new NsgoEngine(context.getApplicationContext());
app.attachToEngine(engine);
// 移走视图前：
app.detachFromEngine();
// 稍后复用同一个视图：
app.attachToEngine(engine);
// 宿主结束应用时：
engine.destroy();
```

- 要让应用在 activity 重建期间继续运行，由前台服务持有引擎。新视图从旧视图分离处接着显示；在另一个视图仍连接时连接的视图会打开自己的 surface，用 `destroySurface()` 结束。把各视图的 `surfaceId()` 与引擎的 `engineId()` 一起保存，重建后的 activity 就能用 `attachToEngine(engine, surfaceId)` 让每个视图接回自己的 surface；重建时旧视图要用 `detachFromEngine()` 分离。各视图共享应用函数在 `nsgo.SetMainView` 之前创建的信号（[示例](https://github.com/nsgo-dev/nsgo/tree/main/examples/embed-android)）。
- 没有视图连接时，通知、Now Playing、PCM 输出、视频取帧、网络变化，以及用户已授权的相机和麦克风照常可用。只有 activity 才能做的事，例如请求权限或开始 `microphone.RecordWAV`，会立即失败。
- `setBackgroundVideoPlaybackEnabled(true)` 配合你自己的 `mediaPlayback` 服务，让 `core.Video` 在后台继续播放。
- `setBackgroundAudioPlaybackEnabled(true)` 让 `audio.Player` 脱离窗口后仍可开始和继续播放。由你的 `mediaPlayback` 服务保留同一个视图和引擎。显式调用 `detachFromEngine` 会暂停播放器。
- 要检查 Google Play 更新，添加 `com.google.android.play:app-update:2.1.0` 并保留它的类（[规则](https://github.com/nsgo-dev/nsgo/blob/main/internal/platform/android/runtime/play-review.pro)）。
- 使用 `mobile.asset_packs` 时，在 Gradle 的 settings 里 include 构建写在 `asset-packs/` 下的每个模块，把它们列进应用的 `assetPacks`，并添加 `com.google.android.play:asset-delivery`，Play 下载完 `fast-follow` 包后即可读取（[商店资源包](building/stores.md#商店资源包)）。
- 要使用登录会话，在 Activity 上声明回调 scheme，并把它的链接转发给 `view.openLink`。
- AAR 不注册 `file_types`：请在 Activity 上声明自己的 `VIEW` 过滤器，并由宿主打开文档。
- 应用的 `widgets` 随 AAR 一起提供，由宿主的构建合并，宿主无需编写 provider。点按小组件会打开宿主的启动 Activity，条目的链接作为 intent 的数据；在 `onCreate` 和 `onNewIntent` 中把它传给 `view.openLink`。要打开其他 Activity，在 application 的 `<meta-data android:name="dev.oneo.nsgo.widget.activity" android:value="…" />` 中写明它的完整类名；点按会把它带到所在任务的最上层，并关闭其上的 Activity。内置 Android 运行时早于嵌入宿主小组件支持的 NSGo 会发出警告，并把小组件排除在 AAR 之外。

## 桌面

Go 宿主把每个视图的 `Handle` 放进自己的窗口：

```go
channel := core.NewHost()
channel.SetParams(map[string]any{"user": "Ada"})
channel.Handle("time", func(c *core.HostCall) { c.Resolve(time.Now().Format("15:04:05")) })
channel.HandleOpenURL(func(url string, answer func(bool)) {
	answer(strings.HasPrefix(url, "https://example.com/orders/"))
})

var view *nsgo.View
view = nsgo.NewView(app.Root, nsgo.HostChannel(channel), nsgo.DataDir(dataDir),
	nsgo.OnError(func(err error) { log.Print(err) }),
	nsgo.OnStopped(func(reason error) { replace(view) })) // 见“应用停止时”
defer view.Close()

view.SetTokens(core.Tokens{Values: map[string]string{"accent": "#cf222e"}})
view.SetLocale("de-CH")
view.SetFontScale(1.3)
view.SetAppearance(core.AppearanceDark)
handle := view.Handle() // NSView、GtkWidget 或子窗口
```

用 `nsgo dev` 运行宿主时，它的视图会像应用的窗口一样显示构建和渲染失败，并可用 Command 或 Control+R 重新加载。

## Web

页面把应用挂载到一个元素中，并充当它的宿主：

```html
<div id="app"></div>
<script type="module">
const url = new URL("./Embedded-0.1.0-web/nsgo.json", location.href);
const config = await (await fetch(url)).json();
const { mount } = await import(new URL(config.loader, url));

const player = await mount(document.getElementById("app"), url.href, {
	config,
	params: { user: "Ada" },
	host: {
		call(name) {
			if (name === "time") return new Date().toLocaleTimeString();
			throw new Error(`no host function ${name}`);
		},
		post(name, data) { console.log(name, data); },
		openURL(url) { return url.startsWith("https://example.com/orders/"); },
	},
});
player.hostEvent("message", { text: "来自页面的问候" });
</script>
```

- 没有 `host` 选项时，加载器使用 `web.host` 指定的模块：

```yaml
web:
  host: host.js
```

- `appearance`、`locale` 和 `fontScale` 替代浏览器的设置；播放器的 setter 之后可以修改它们。
- `onProgress` 替换加载进度条。
- `onPanic({ message, stack, code })` 接收应用的 panic，附带运行时的 `panic:` 或 `fatal error:` 那一行和 goroutine 跟踪；`onExit(code)` 在 `onPanic` 之后接收其 Go 程序的退出。`web.host` 模块也可以导出两者。
- 存储属于页面所在的源。应用不会改动页面的历史记录和标题。

## 宿主通道

`core.Host` 是每个宿主都实现的约定。值以 JSON 的方式传递。

- `cx.HostParams()` 读取启动参数。
- `cx.OnHostEvent` 接收宿主发送的事件。
- `cx.CallHost` 调用宿主的处理函数并得到答复；`cx.PostHost` 调用但不需要答复。
- `Host.HandleOpenURL` 先看到 `cx.OpenURL`，并决定系统是否打开它。

## 原生组件

`core.Native` 显示由宿主创建的视图：

```go
core.Native{
	Component: "host.badge",
	PropsFunc: func() map[string]any { return map[string]any{"count": count.Get()} },
	OnEvent:   func(name string, data any) { if name == "tap" { count.Set(0) } },
	Style:     core.Style{MinWidth: core.Pt(120), MinHeight: core.Pt(28)},
}
```

在 iOS 上用 `register(component:)` 注册，Android 上用 `registerComponent`，桌面上用 `nsgo.Component`。Web 没有原生组件。

## 应用停止时

在 iOS、tvOS 和 Android 上，视图会在主线程告诉宿主两件事，`nsgo.NewView` 也为桌面宿主提供同样的两个回调：

- `onError` / `setErrorListener` / `nsgo.OnError` 接收应用没有捕获的每个错误。大多数错误之后应用仍在运行，比如事件处理函数里的 panic，所以要保留视图。
- `onStopped` / `setStoppedListener` / `nsgo.OnStopped` 只调用一次，表示应用已自行停止，这个视图不会再绘制：应用启动失败、引擎出错，或者它的 Android 进程结束了，比如系统回收了内存。没有已知原因时，参数为 null。

用新视图替换已停止的视图：

```swift
func show(in parent: UIView) {
	let view = NSGoView(frame: parent.bounds)
	view.onStopped = { [weak self, weak view] _ in
		view?.removeFromSuperview()
		self?.show(in: parent)
	}
	parent.addSubview(view)
}
```

```java
void show(ViewGroup parent) {
	NsgoView app = new NsgoView(parent.getContext());
	app.setStoppedListener(reason -> {
		app.stop();
		parent.removeView(app);
		show(parent);
	});
	parent.addView(app);
}
```

- 无法启动的应用会立刻再次停止，所以要限制替换次数。
- 使用自己的 `NsgoEngine` 时，调用 `engine.destroy()`，并给新视图一个新引擎。已分离的视图收不到通知：重新连接前先检查 `engine.isAlive()`。
- 停止或释放视图、销毁它的引擎时，两者都不会调用。

## 设置

`tokens` 按角色覆盖主题颜色，比如 `accent`。宿主还设置语言、文字大小、外观和数据目录，并接收错误。一个视图的应用出错，不影响其他视图。`-embed` 不生成窗口、菜单或托盘图标：这些属于宿主。
