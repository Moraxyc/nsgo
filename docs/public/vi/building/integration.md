---
title: Tích hợp hệ thống
description: Khởi động khi đăng nhập, mở tài liệu và liên kết, nhận nội dung chia sẻ, xem trước tệp trong QuickLook và phát hành App Clip.
group: Xây dựng và phát hành
order: 82
---

## Khởi động khi đăng nhập

`desktop.SetLaunchAtLogin(cx, on)` khởi động ứng dụng khi đăng nhập, và `desktop.LaunchAtLogin(cx, done)` đọc cài đặt. `desktop.LaunchedAtLogin(cx)` cho biết lần khởi động này có phải từ đăng nhập không, để khởi động ẩn. Flatpak hỏi người dùng qua một portal. Snap tự khai báo tệp tự khởi động:

```yaml
apps:
  app:
    command: bin/app
    autostart: app.desktop
```

Mặc định Flatpak không đọc được cài đặt này: `desktop.LaunchAtLogin` trả về câu trả lời cuối cùng của portal trong lần chạy này, và false sau khi khởi động lại cho đến khi ứng dụng đặt lại. Để đọc trạng thái của hệ thống, kể cả sau thay đổi bên ngoài ứng dụng, hãy thêm thư mục tự khởi động vào `finish-args` trong bản sao `flatpak/<id>.yml` của bạn, vì mỗi lần build đều ghi lại tệp đó:

```yaml
finish-args:
  - --filesystem=xdg-config/autostart:ro
```

Tệp `.flatpak` do `nsgo build` ghi ra không có quyền này. Người dùng có thể cấp bằng `flatpak override --user --filesystem=xdg-config/autostart:ro <id>`.

## Loại tệp

`file_types` đăng ký các tài liệu mà ứng dụng mở, trên macOS, Windows, Linux, iOS, Android và HarmonyOS:

```yaml
file_types:
  - name: Flow File
    extensions: [flow]
    # id: dev.example.hello.flow   # <id>.<first extension> by default; another's ID imports its type
    # icon: assets/Flow.icns       # macOS document icon; or a square PNG
    # role: viewer                 # editor by default
    # conforms: [public.json]      # public.data by default
    # mime: [application/json]     # existing MIME types; otherwise inferred on Linux
```

Ứng dụng nhận chúng bằng `desktop.OnOpenFiles`, kể cả khi đang chạy:

```go
desktop.OnOpenFiles(cx, func(paths []string) { open(paths[0]) })
```

- Trên Windows và Linux, đường dẫn tệp trong đối số khởi động sẽ được mở; `nsgo.LaunchFiles(parse)` cho ứng dụng dòng lệnh quyết định đối số nào là tệp.
- iOS, Android và HarmonyOS sao chép tài liệu vào tệp tạm; chuyển chúng vào `cx.DataDir()` để giữ lại.
- Android chọn ứng dụng theo loại nội dung, không theo phần mở rộng: với phần mở rộng riêng, ứng dụng được gợi ý cho mọi tệp không rõ loại. Hãy ghi `platforms` không có `android` để tránh điều này.
- `desktop.AddRecentFile` thêm vào Mở gần đây và Jump List.
- `desktop.SetDockMenu` đặt hành động trên icon ứng dụng ở Dock hoặc thanh tác vụ.
- `desktop.SetAppIcon` đổi icon của ứng dụng đang chạy trên Dock hoặc trên nút thanh tác vụ của các cửa sổ, và `nil` khôi phục icon trong gói; thay đổi chỉ kéo dài đến khi ứng dụng thoát, nên hãy đặt lại khi khởi động, và trên Linux `desktop.CanSetAppIcon` là false.

## Liên kết

`url_schemes` cho ứng dụng liên kết như `myapp://settings`:

```yaml
url_schemes: [myapp]
# app_links: [links.example.com]  # HTTPS hosts for the full app
```

```go
desktop.OnOpenLinks(cx, func(links []string) { show(links[0]) })
```

- Trên điện thoại, dùng `mobile.OnOpenLinks`.
- Ai cũng viết được liên kết như vậy: hãy kiểm tra nó và hỏi trước khi nó thay đổi điều gì.
- Thử một liên kết bằng `xcrun simctl openurl booted myapp://settings` hoặc `adb shell am start -a android.intent.action.VIEW -d myapp://settings`, hoặc `app.OpenLinks` trong kiểm thử.
- `app_links` liệt kê host HTTPS cho universal link của iOS. Mỗi host phải phục vụ tệp `apple-app-site-association` nêu tên ứng dụng ([hướng dẫn của Apple](https://developer.apple.com/documentation/xcode/supporting-associated-domains)).
- `mobile.OpenedURL(cx)` đọc liên kết đã mở ứng dụng.

## Android App Links

Cùng `app_links` đó mở liên kết HTTPS trong ứng dụng Android:

```yaml
app_links: [example.com, shop.example.com]
```

Mục có đường dẫn chỉ nhận đường dẫn đó, hoặc với `*` ở cuối thì nhận mọi đường dẫn bắt đầu như vậy: `example.com/invite`, `example.com/orders/*`. Trên iOS, tệp `apple-app-site-association` của host quyết định các đường dẫn.

Mỗi host phục vụ `/.well-known/assetlinks.json` với ID ứng dụng và vân tay chứng chỉ ([hướng dẫn của Android](https://developer.android.com/training/app-links/verify-applinks)).

## Nhận nội dung chia sẻ trên Android

Liệt kê các loại mà ứng dụng nhận từ bảng chia sẻ, rồi nhận chúng bằng [`mobile.OnShared`](../services.md#mở-liên-kết-và-tệp):

```yaml
android:
  share_types: [text/plain, 'image/*', application/pdf]
```

## Nhận nội dung chia sẻ trên iOS

`build` thêm một phần mở rộng chia sẻ để lưu những gì được chia sẻ, cho ứng dụng nhận bằng `mobile.OnShared` ở lần mở sau:

```yaml
apple:
  share_types: [public.url, public.plain-text, public.image, com.adobe.pdf]
  # app_group: group.com.example.app  # defaults to group.<id>
sign:
  # share_profile: assets/Share.mobileprovision
```

- Với IPA, cho `<id>` và `<id>.share` cùng App Group trong profile của chúng.
- iOS không cho phần mở rộng chia sẻ mở ứng dụng của nó. `share_open_app: true` vẫn làm vậy, qua một đường không được tài liệu hóa mà khâu duyệt App Store có thể từ chối.
- Từ ngữ của phần mở rộng có thể [dịch](../localization.md#từ-ngữ-của-nsgo).

## Xem trước bằng QuickLook

Trên macOS, Finder có thể xem trước và tạo hình thu nhỏ cho tài liệu của ứng dụng bằng view NSGo:

```yaml
quicklook:
  main: ./cmd/quicklook      # Go main package calling nsgo.RunQuickLook
  # id: dev.example.app.quicklook  # <id>.quicklook by default
  # types: [dev.example.app.doc]   # defaults to all UTIs declared in file_types
quicklook_thumbnail:
  main: ./cmd/thumbnail      # Go main package calling nsgo.RunQuickLookThumbnail
  # id: dev.example.app.thumbnail  # <id>.thumbnail by default
  # types: [dev.example.app.doc]   # defaults to all UTIs declared in file_types
```

Package xem trước gọi `nsgo.RunQuickLook(Preview)`, nhận đường dẫn tệp; package hình thu nhỏ gọi `nsgo.RunQuickLookThumbnail(Thumbnail)`, nhận đường dẫn và kích thước. Cả hai chạy trong sandbox, chỉ có quyền đọc tệp đó. Hình thu nhỏ không vẽ được view GPU, video hay trang web.

## App Clip

App Clip là một phần nhỏ của ứng dụng iOS chạy từ liên kết, mã hoặc thẻ NFC mà không cần cài:

```yaml
app_clip:
  main: ./clip              # the clip's main package, the app's own by default
  domains: [example.com]    # whose links open it
  # name: Hello Clip        # "<name> Clip" by default
  # id: dev.example.hello.Clip  # <id>.Clip by default
  # minimum: "17.0"         # 16.0 by default; 17.0 allows 100 MB when only links open it
  # notifications: true     # ask for notifications for a day
  # location: true          # let the clip confirm where it was opened
```

- `mobile.OpenedURL` đọc liên kết đã mở nó; `mobile.IsAppClip` cho biết mã có đang chạy dưới dạng clip không.
- Clip có thể tới 15 MB (100 MB từ iOS 17 khi chỉ liên kết mở nó); clip có `ui` khoảng 11 MB.
- `nsgo dev -target ios_simulator -clip https://example.com/order?table=12` chạy riêng nó.
- App Clip cần một team Apple Developer trả phí. Với App Store, ký clip bằng `sign.clip_profile`.
- `mobile.ShowAppClipOverlay` gợi ý ứng dụng đầy đủ.

Để chuyển dữ liệu cho ứng dụng đầy đủ, hãy dùng chung App Group; khi đó cả hai dùng cùng `cx.DataDir()` và `cx.Storage()`:

```yaml
apple:
  app_group: group.dev.example.hello
```

Xem `examples/appclip`.

## Widget và Live Activity

`build` và `dev` biên dịch phần mở rộng widget bằng trình biên dịch Swift của Xcode. Với IPA, cho `<id>` và `<id>.widgets` cùng App Group và ký phần mở rộng bằng `sign.widgets_profile`. Android không cần gì thêm. Xem [Widget](../widgets.md) và [Live Activity](../live-activities.md).
