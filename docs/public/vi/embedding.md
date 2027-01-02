---
title: Nhúng
description: Đặt ứng dụng NSGo vào ứng dụng iOS, tvOS, Android, máy tính hoặc web của riêng bạn.
group: Xây dựng và phát hành
order: 88
---

Nhúng cho phép ứng dụng có sẵn chuyển sang NSGo từng màn hình một. Mỗi view chạy bản sao ứng dụng riêng, với trạng thái riêng.

## Build ứng dụng nhúng được

Ứng dụng nhúng được là ứng dụng bình thường, build với `-embed`:

```sh
nsgo build -embed -target ios examples/embedded
nsgo build -embed -target tvos examples/embedded
nsgo build -embed -target android_arm64 examples/embedded
nsgo build -target web examples/embedded
```

iOS và tvOS nhận `<Name>.xcframework` và `<Name>Resources`, Android nhận `<Name>.aar`, và web nhận một thư mục có `nsgo.json`. `examples/embed-ios`, `embed-android`, `embed-desktop` và `embed-web` minh họa từng host.

## iOS và tvOS

1. Thêm framework dưới dạng thư viện tĩnh (không nhúng) và thư mục tài nguyên dưới dạng tham chiếu thư mục.
2. Gọi `NSGoStart()` một lần khi khởi động.
3. Hiển thị một `NSGoView`:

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
view.dataDirectory = documents.path        // where storage lives
view.localeIdentifier = "de-CH"            // in place of the system's
view.setFontScale(1.3)
view.overrideUserInterfaceStyle = .dark
view.tokens = ["accent": "#cf222e"]        // over the app's theme
view.handle("time") { _, reply in reply(Date().description, nil) }
view.send("message", ["text": "Hello"])    // cx.OnHostEvent("message", …)
view.onOpenURL = { url in router.open(url) }
view.onError = { message in log(message) }
view.register(component: "host.badge") { context in Badge(context) }
```

- Đặt giá trị khởi động, như `params` và `dataDirectory`, trước khi view nằm trong cửa sổ.
- Manifest quyền riêng tư của host khai báo các API mà NSGo dùng: `CA92.1`, `C617.1` và `35F9.1` (framework `-dynamic` mang manifest riêng).
- Ứng dụng dùng `base/terminal` cũng cần `GhosttyVT.xcframework`, với **Embed & Sign**.

### Widget

Với ứng dụng có `widgets` hoặc Hoạt động trực tiếp, bản build iOS còn ghi ra `<Name>Widgets`. Một target của bạn ký phần mở rộng trong đó, bằng bundle ID, đội và App Group của bạn:

1. Thêm một target **Widget Extension** và xóa các tệp Xcode đặt trong đó.
2. Cho nó đúng một giai đoạn **Run Script**, `"$SRCROOT/EmbeddedWidgets/copy-extension.sh"`.
3. Đặt các thiết lập build này:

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

4. Cho target ứng dụng cùng App Group đó, và đưa các mục của `App-Info.plist` vào Info.plist của nó.
5. Thêm `NSGoWidgetKit.xcframework` vào target ứng dụng, với **Embed & Sign**.
6. Với nút trong widget và Hoạt động trực tiếp, đưa intent của chúng vào ứng dụng; nếu đã có `AppIntentsPackage` thì thêm vào đó:

   ```swift
   import AppIntents
   import NSGoWidgetKit

   @available(iOS 17.0, *)
   struct HostIntents: AppIntentsPackage {
   	static var includedPackages: [any AppIntentsPackage.Type] { [NSGoWidgetIntents.self] }
   }
   ```

- Chạm vào widget mở ứng dụng của bạn bằng liên kết của mục, theo một URL scheme của bạn; chuyển nó đi bằng `view.send`.
- Với Mac Catalyst, bật **Mac Catalyst** và **App Sandbox** (`ENABLE_APP_SANDBOX = YES`) trên target ứng dụng và tiện ích widget, đồng thời đặt `NSGO_APP_GROUP[sdk=macosx*]` thành một App Group có tiền tố nhóm như `$(DEVELOPMENT_TEAM).com.example.host` (không dùng `$(TeamIdentifierPrefix)` vì Xcode để trống nó trong `Info.plist`). Live Activities chỉ có trên iOS.

## Android

Thêm AAR và giữ thư viện native ở dạng giải nén:

```kotlin
implementation(files("libs/Embedded.aar"))

android { packaging { jniLibs { useLegacyPackaging = true } } }
```

Tạo `NsgoView` trong mã hoặc layout. Mỗi view khởi động ứng dụng khi lần đầu nhận kích thước; `stop()` kết thúc nó.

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
app.registerComponent("host.badge", Badge::new);
```

Chuyển tiếp kết quả activity cho mọi view, và xử lý thay đổi cấu hình trong activity để ứng dụng không khởi động lại:

```java
@Override
protected void onActivityResult(int request, int result, Intent data) {
	super.onActivityResult(request, result, data);
	for (NsgoView app : apps) app.activityResult(request, result, data);
}
```

- Để gỡ view khỏi màn hình mà vẫn giữ ứng dụng chạy, hãy gắn nó vào một `NsgoEngine`:

```java
NsgoEngine engine = new NsgoEngine(context.getApplicationContext());
app.attachToEngine(engine);
// Before taking the view off screen:
app.detachFromEngine();
// Reuse the same view later:
app.attachToEngine(engine);
// When the host ends the app:
engine.destroy();
```

- Để ứng dụng tiếp tục chạy khi activity của nó được tạo lại, hãy giữ engine trong một dịch vụ tiền cảnh. View mới tiếp tục từ chỗ view cũ đã gỡ; view gắn cạnh một view khác mở bề mặt riêng, mà `destroySurface()` kết thúc. Lưu `surfaceId()` của mỗi view cùng `engineId()` của engine: activity được tạo lại sẽ trả cho mỗi view bề mặt của nó bằng `attachToEngine(engine, surfaceId)`. Khi tạo lại, hãy gỡ các view cũ bằng `detachFromEngine()`. Các view dùng chung những signal mà hàm của ứng dụng tạo trước `nsgo.SetMainView` ([ví dụ](https://github.com/nsgo-dev/nsgo/tree/main/examples/embed-android)).
- Khi không có view nào được gắn, thông báo, Now Playing, đầu ra PCM, khung hình video, thay đổi mạng cùng camera và micrô đã được cho phép vẫn hoạt động. Những việc chỉ activity làm được, như xin quyền hoặc bắt đầu `microphone.RecordWAV`, sẽ thất bại ngay.
- `setBackgroundVideoPlaybackEnabled(true)` giữ `core.Video` phát ở nền, với dịch vụ `mediaPlayback` của riêng bạn.
- Để kiểm tra cập nhật của Google Play, thêm `com.google.android.play:app-update:2.1.0` và giữ các lớp của nó ([quy tắc](https://github.com/nsgo-dev/nsgo/blob/main/internal/platform/android/runtime/play-review.pro)).
- Với `mobile.asset_packs`, include từng mô-đun mà bản dựng ghi vào `asset-packs/` trong settings của Gradle, liệt kê chúng trong `assetPacks` của ứng dụng và thêm `com.google.android.play:asset-delivery` để đọc được gói `fast-follow` ngay khi Play tải xong ([gói tài nguyên của cửa hàng](building/stores.md#gói-tài-nguyên-của-cửa-hàng)).
- Với phiên đăng nhập, khai báo scheme callback trên activity và chuyển tiếp liên kết của nó tới `view.openLink`.
- AAR không đăng ký `file_types`: hãy khai báo bộ lọc `VIEW` riêng trên activity và mở tài liệu trong ứng dụng chủ.
- `widgets` của ứng dụng nằm trong AAR, được bản build của host gộp vào: host không phải viết provider. Chạm vào widget sẽ mở activity khởi chạy của host với liên kết của mục làm dữ liệu intent; chuyển nó tới `view.openLink` trong `onCreate` và `onNewIntent`. Để mở activity khác, ghi tên đầy đủ của nó trong `<meta-data android:name="dev.oneo.nsgo.widget.activity" android:value="…" />` của application; chạm sẽ đưa activity đó lên đầu task và đóng các activity phía trên. NSGo có runtime Android đi kèm cũ hơn tính năng widget trong host nhúng sẽ bỏ widget khỏi AAR kèm cảnh báo.

## Máy tính

Host Go đặt `Handle` của mỗi view vào cửa sổ riêng:

```go
channel := core.NewHost()
channel.SetParams(map[string]any{"user": "Ada"})
channel.Handle("time", func(c *core.HostCall) { c.Resolve(time.Now().Format("15:04:05")) })
channel.HandleOpenURL(func(url string, answer func(bool)) {
	answer(strings.HasPrefix(url, "https://example.com/orders/"))
})

view := nsgo.NewView(app.Root, nsgo.HostChannel(channel), nsgo.DataDir(dataDir))
defer view.Close()

view.SetTokens(core.Tokens{Values: map[string]string{"accent": "#cf222e"}})
view.SetLocale("de-CH")
view.SetFontScale(1.3)
view.SetAppearance(core.AppearanceDark)
handle := view.Handle() // an NSView, GtkWidget or child window
```

Khi chạy host bằng `nsgo dev`, các view của nó hiện lỗi build và lỗi hiển thị của ứng dụng và tải lại bằng Command hoặc Control+R, như cửa sổ của ứng dụng.

## Web

Một trang gắn ứng dụng vào một phần tử và đóng vai host của nó:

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
player.hostEvent("message", { text: "Hello from the page" });
</script>
```

- Không có tùy chọn `host`, loader dùng module mà `web.host` chỉ định:

```yaml
web:
  host: host.js
```

- `appearance`, `locale` và `fontScale` thay giá trị của trình duyệt; setter của player đổi chúng sau đó.
- `onProgress` thay thanh tải.
- `onPanic({ message, stack, code })` nhận panic của ứng dụng, kèm dòng `panic:` hoặc `fatal error:` của runtime và vết goroutine, còn `onExit(code)` nhận việc chương trình Go của nó thoát, sau `onPanic`. Mô-đun của `web.host` cũng có thể xuất một trong hai.
- Lưu trữ thuộc về origin của trang. Ứng dụng không động tới lịch sử và tiêu đề của trang.

## Kênh host

`core.Host` là hợp đồng mà mọi host triển khai. Giá trị truyền qua dưới dạng JSON.

- `cx.HostParams()` đọc tham số khởi động.
- `cx.OnHostEvent` nghe sự kiện host gửi đến.
- `cx.CallHost` gọi một trình xử lý của host và nhận câu trả lời; `cx.PostHost` gọi không cần trả lời.
- `Host.HandleOpenURL` thấy `cx.OpenURL` trước và quyết định hệ thống có mở nó không.

## Thành phần native

`core.Native` hiển thị view do host tạo:

```go
core.Native{
	Component: "host.badge",
	PropsFunc: func() map[string]any { return map[string]any{"count": count.Get()} },
	OnEvent:   func(name string, data any) { if name == "tap" { count.Set(0) } },
	Style:     core.Style{MinWidth: core.Pt(120), MinHeight: core.Pt(28)},
}
```

Đăng ký nó bằng `register(component:)` trên iOS, `registerComponent` trên Android hoặc `nsgo.Component` trên máy tính. Web không có.

## Cài đặt

`tokens` ghi đè màu chủ đề theo vai trò, như `accent`. Host cũng đặt ngôn ngữ, cỡ chữ, chế độ hiển thị và thư mục dữ liệu, và nghe lỗi. Panic chỉ dừng ứng dụng của view đó; hãy tạo view mới để khởi động lại. `-embed` không tạo cửa sổ, menu hay icon khay: chúng thuộc về host.
