---
title: Web view, video và camera
description: Hiển thị trang web, phát video và xem trước camera ngay trong ứng dụng.
group: Khái niệm cốt lõi
order: 25
---

## Web view

`core.WebView` hiển thị trang web hoặc HTML.

```go
core.WebView{Source: core.WebSource{Src: "https://nsgo.dev"}, Style: core.Style{FlexGrow: 1}}
```

- Gắn một `core.Ref` để gọi `Load`, `Reload`, `GoBack`, `GoForward` và `Evaluate`.
- `OnNavigationStateChange` báo URL, tiêu đề và lịch sử.
- `UserAgent` thay user agent; `UserAgentSuffix` nối thêm vào nó.
- `InjectedJavaScriptBeforeContent` chạy script trước script của trang.
- View nằm dưới `DisplayNone` ngay từ khung hình đầu sẽ không được tạo và không tải gì cho đến khi hiện lần đầu, nên các tab không bao giờ mở không tốn tiến trình web; gọi `Reload` trên `Ref` của nó để tải trang sớm hơn. Nếu bị ẩn sau đó, nó vẫn chạy. Trên Linux trang luôn chờ đến khi được hiện.
- `RunInBackground` giữ trang tiếp tục chạy khi view của nó không nhìn thấy được, chẳng hạn trong cửa sổ bị ẩn, trên macOS 14 và iOS 17 trở lên. Nếu không, WebKit tạm dừng trang, kể cả bộ hẹn giờ, vài phút sau lần hiện cuối, hoặc vài giây sau khi tải nếu chưa từng hiện. Bộ hẹn giờ của trang vẫn chậm lại, như trong tab nền của trình duyệt, và iOS vẫn tạm dừng cả ứng dụng khi ở nền. Windows, Linux, Android và web không tạm dừng trang chỉ vì nó không nhìn thấy được.

tvOS và mini program không có web view: ở đó `cx.Env().HasWebView()` là false, và view báo lỗi qua `OnError`. Hãy hiển thị thứ khác trên các target này.

### Quyền và giới hạn

- **Camera và micro**: đặt `Media` thành `core.WebCamera`, `core.WebMicrophone` hoặc cả hai, và khai báo quyền trong `nsgo.yaml` ([quyền](permissions.md)). Trên web chỉ trang của trang web khác mới ghi được, không phải HTML, vốn tải mà không có nguồn gốc.
- **Khóa con trỏ**: trên macOS, Windows, Linux và web, trang có thể khóa con trỏ sau một lần nhấp như trong trình duyệt, cho trò chơi hoặc trình xem 3D, và Escape sẽ nhả ra. Bản dựng Mac App Store (`nsgo build -channel store`) và iOS từ chối: WebKit chỉ cho phép qua API riêng tư, thứ App Review có thể bác bỏ. Chế độ xem web của Android cũng từ chối.
- **Trang được tải gì**: `Subresources` hạn chế script, ảnh và yêu cầu, như `&core.WebSubresources{Schemes: []string{"data"}}` cho HTML không do bạn viết.
- **Trang được đi đâu**: `AllowNavigation` giới hạn một view trong các host như `[]string{"example.com", "*.example.com"}`: nguồn của nó, `Ref.Load` và các trang nó điều hướng tới ở cấp cao nhất. Trong một phạm vi có `Access`, nó thu hẹp các host mà phạm vi cấp và không bao giờ nới rộng; danh sách rỗng từ chối mọi trang web. HTML mất URL gốc mà danh sách bỏ ra, và ở nơi `WebViewCapabilities().FilterNavigation` là false (web), nguồn URL thất bại an toàn với `core.ErrWebRestrictionUnsupported` trừ khi danh sách là `"*"`.
- **Popup**: `OnOpenWindow` nhận yêu cầu mở cửa sổ mới; tự mở URL hoặc bỏ qua.
- **Toàn màn hình**: trang, hoặc khung có `allow="fullscreen"`, có thể hiển thị một phần tử toàn màn hình như trong trình duyệt, và `OnFullScreenChange` báo cho ứng dụng khi bắt đầu và kết thúc. macOS và iOS hiển thị phần tử trong một cửa sổ riêng. Trên Windows và Linux, cửa sổ của ứng dụng chuyển sang toàn màn hình nhưng phần tử chỉ lấp đầy view, nên hãy để view lấp đầy cửa sổ cho đến khi kết thúc. Trên Android phần tử che cửa sổ của activity và các thanh hệ thống được ẩn; nút Quay lại hoặc việc ẩn view sẽ kết thúc; ứng dụng nhúng ứng dụng của bạn không cần thêm mã.
- **Tải xuống**: `OnDownload` lưu tệp vào thư mục dữ liệu của ứng dụng; thiếu nó, việc tải xuống bị hủy.
- **Âm thanh**: `Muted` tắt tiếng trang.
- **Bố cục điện thoại**: `Mobile` hiển thị trang như trên điện thoại, trên máy tính.
- **Công cụ nhà phát triển**: trừ bản phát hành của `nsgo build`, công cụ nhà phát triển của engine có thể mở trang: menu Develop của Safari cho macOS 13.3 và iOS 16.4 trở lên, mục Inspect trong menu ngữ cảnh của trang trên Windows và Linux, và `chrome://inspect` cho Android. Đặt `Inspectable` để cho phép cả trong bản phát hành, chẳng hạn bản dành cho người kiểm thử.

## Video

`core.Video` phát tệp hoặc URL trong trình phát của nền tảng.

```go
core.Video{Source: "https://video.example/clip.mp4", Controls: true}
```

- `Paused`, `Rate` và `Muted` điều khiển phát; dạng `Func` của chúng theo signal. `OnPlay` và `OnPause` báo các nút điều khiển sẵn có, nên hãy giữ trạng thái của bạn đồng bộ.
- `OnLoad` cho `VideoInfo`, như tốc độ có đổi được không.
- `Headers` gửi header HTTP, như `Referer`, trên Android, nền tảng Apple và Linux.
- `AudioSource` phát âm thanh từ tệp riêng trên nền tảng Apple.
- Video trong suốt dùng được với HEVC alpha trên nền tảng Apple, WebM VP9 alpha trên Linux và trình duyệt hỗ trợ. Nơi không giữ được alpha, `OnError` nhận `*core.MediaError` với `core.MediaErrorAlphaUnsupported`.

Trên Linux, video cần plug-in của GStreamer, gồm `scaletempo` để đổi tốc độ và `souphttpsrc` cho HTTP.

## Xem trước camera

`core.CameraPreview` hiển thị camera trực tiếp trong bố cục của bạn, trên macOS.

```go
core.CameraPreview{
    Mirrored: true,
    Style:    core.Style{Width: core.Pt(160), Height: core.Pt(160), CornerRadius: 80},
    OnError:  func(err error) { log.Print(err) },
}
```

- `Device` chọn một trong `cx.Env().Cameras()`; để trống nghĩa là camera mặc định.
- Lần đầu nó xin quyền camera, cần `NSCameraUsageDescription` trong `apple.info`. Bị từ chối thì `OnError` nhận `core.CodeDenied`.
- `cx.Env().CanPreviewCamera()` cho biết nền tảng có hỗ trợ không.
