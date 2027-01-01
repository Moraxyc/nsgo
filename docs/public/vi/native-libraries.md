---
title: Thư viện native
description: Cung cấp thư viện dùng chung dựng sẵn và framework Apple cùng package Go.
group: Bộ công cụ
order: 59
---

Package Go nạp thư viện native qua purego sẽ cung cấp nó kèm `nsgo-natives.yaml` trong thư mục của mình. Khi ứng dụng import package, NSGo kiểm tra các tệp, ký và đóng gói chúng. Tác giả ứng dụng không phải làm gì thêm.

Các bản build cho macOS, Windows, Linux và Android arm64 mặc định tắt cgo. Khi cgo tắt cho một mục tiêu, `nsgo build` và `nsgo check` từ chối cgo trong các package của ứng dụng, kể cả các package được import từ module của ứng dụng, cảnh báo nếu một phụ thuộc được build mà không dùng các tệp cgo của nó và từ chối các stub đã biết là không hoạt động; `nsgo add` kiểm tra tương tự cho những package sắp thêm và các phụ thuộc của chúng. Để dùng SQLite không cần cgo, hãy dùng `github.com/ncruces/go-sqlite3` hoặc dialector `gormlite` của nó cho GORM thay cho `github.com/mattn/go-sqlite3`. Khi ứng dụng thật sự cần cgo (như SQLCipher hoặc binding C/Objective-C), hãy bật theo từng mục tiêu bằng [`build.cgo`](building/configuration.md#cờ-tag-và-cờ-linker) trong `nsgo.yaml`. NSGo không tự đóng gói các thư viện C dùng chung mà bản build cgo liên kết, đồng thời `nsgo build` và `nsgo package` sẽ báo lỗi khi tệp thực thi liên kết các thư viện dùng chung ngoài hệ thống chưa được khai báo: hãy liên kết tĩnh hoặc khai báo chúng trong một `nsgo-natives.yaml`, cùng các gói Linux của chúng dưới `linux`.

## Khai báo thư viện

```yaml
version: 2
libraries:
  macos_arm64:
    - name: libexample.dylib
      path: lib/macos-arm64/libexample.dylib
      sha256: "<64 hexadecimal digits for this file>"
      licenses: [licenses/LICENSE, licenses/NOTICE]
  macos_x64:
    - name: libexample.dylib
      url: https://downloads.example.org/v1.0/macos-x64/libexample.dylib
      sha256: "<64 hexadecimal digits for this file>"
      licenses: [licenses/LICENSE, licenses/NOTICE]
  windows_arm64: []
  windows_x64: []
  linux_arm64: []
  linux_x64: []
  ios:
    - name: Example.framework
      url: https://downloads.example.org/v1.0/ios/Example
      sha256: "<64 hexadecimal digits for this file>"
      licenses: [licenses/LICENSE, licenses/NOTICE]
  ios_simulator:
    - name: Example.framework
      path: lib/ios-simulator/Example
      sha256: "<64 hexadecimal digits for this file>"
      licenses: [licenses/LICENSE, licenses/NOTICE]
  tvos: []
  tvos_simulator: []
```

- Liệt kê mọi target mà package build được; `[]` nghĩa là ở đó không cần gì.
- Mỗi thư viện có `name`, một `path` trong package hoặc một `url` https, `sha256` của nó, và `licenses`, được đưa vào phần ghi chú của ứng dụng.
- `macos_universal` gộp hai mục macOS bằng `lipo`.
- Android, HarmonyOS, watchOS, web và mini program không đóng gói gì từ tệp này.

## Đóng gói và nạp

| Target | Thư viện đặt ở đâu |
| --- | --- |
| macOS | `<app>.app/Contents/Frameworks` |
| Windows, Linux, terminal | Cạnh tệp thực thi |
| iOS và tvOS | `<app>.app/Frameworks/<Name>.framework/<Name>` |

Nạp thư viện từ thư mục đó, tương đối với tệp thực thi. Khai báo cả mọi thư viện mà nó phụ thuộc.

## Framework iOS và tvOS

Framework phải là thư viện động arm64 cho đúng nền tảng, không mới hơn hệ điều hành tối thiểu của ứng dụng, với install name `@rpath/<Name>.framework/<Name>`. NSGo viết `Info.plist` của nó và ký cùng ứng dụng. `nsgo build -embed` chưa mang theo framework được.

## Gói Linux

`linux` nêu các gói hệ thống mà `.deb` và gói Arch của ứng dụng nên phụ thuộc hoặc khuyến nghị:

```yaml
version: 2
libraries:
  # ...
linux:
  linux_x64:
    depends:
      deb: [libva2, libva-drm2, libpulse0]
      arch: [libva, libpulse]
    recommends:
      deb: [va-driver-all]
      arch: ["intel-media-driver: hardware decoding on Intel GPUs"]
  linux_arm64:
    depends:
      deb: [libavcodec61, libavformat61, libpulse0]
      arch: [ffmpeg, libpulse]
```

## Giữ tệp khi vendoring

Nhúng manifest và giấy phép để `go mod vendor` giữ lại chúng:

```go
import "embed"

//go:embed nsgo-natives.yaml licenses/*
var _ embed.FS
```
