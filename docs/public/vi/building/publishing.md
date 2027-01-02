---
title: Phát hành và cập nhật
description: Phát hành trên GitHub và itch.io, và để ứng dụng tự cập nhật qua các kênh và phát hành theo giai đoạn.
group: Xây dựng và phát hành
order: 86
---

## Phát hành trên GitHub

Bản build máy tính ghi `install.sh` và `install.ps1` vào `dist/releases`, cài từ repository GitHub trong `release.github`, hoặc Git remote `origin`. Tải lên các tệp của bản phát hành:

```sh
gh release create v1.2.0 dist/releases/*.*
```

Sau đó người dùng cài hoặc cập nhật bằng một dòng lệnh mà bản build in ra:

```sh
curl -fsSL https://github.com/me/hello/releases/latest/download/install.sh | sh    # macOS and Linux
```

```powershell
irm https://github.com/me/hello/releases/latest/download/install.ps1 | iex         # Windows
```

Script kiểm tra checksum, rồi dùng ảnh đĩa, trình quản lý gói Linux hoặc trình cài đặt Windows im lặng. `HELLO_VERSION=1.1.0` (tên ứng dụng của bạn viết hoa) chọn một bản phát hành. Các script bao gồm mọi hệ máy tính trong `build.targets`, nên khi nhiều máy, mỗi máy build một phần bằng `-target`, chỉ cần tải lên script của một máy bất kỳ.

## Phát hành trên itch.io

```yaml
itch:
  project: example/my-game
  channels:
    macos_arm64: osx-arm64-beta
```

Khi đã đặt `BUTLER_API_KEY`, build và tải lên:

```sh
nsgo build -channel none -installers=false -target web,macos_arm64
nsgo publish itch -target web,macos_arm64
```

Sau lần tải lên web đầu tiên, đặt loại game là HTML trên itch.io ([Butler](https://itch.io/docs/butler/pushing.html)).

## Cập nhật

`updates` khiến ứng dụng tự cập nhật, theo cách của từng nền tảng:

```yaml
updates:
  key: zE0hx2FZwwHy6X7LbEP3GjTTE3KWfCAp5gsaBysC+vg=  # the public key nsgo keygen prints
  # channel: store                    # direct, store, steam or none; direct by default with a key, none without
  # feed: https://example.com/hello/  # where the release manifest and installers are; by default the latest GitHub release
  # mirrors: [https://mirror.example/]  # tried before the feed on Linux, Windows, macOS and Android
  # automatic: false                  # check only when asked; true by default
  # automatic_downloads: true          # download updates on their own; false by default
  # legacy_appcasts: false            # stop writing the appcasts apps built with NSGo 0.6 update through; true by default
```

1. Chạy `nsgo keygen` (hoặc `nsgo keygen -hybrid` để có cặp khóa hậu lượng tử ML-DSA-65 và Ed25519). Commit khóa công khai dưới dạng `updates.key`; giữ khóa bí mật trong `NSGO_UPDATES_KEY` ở nơi build bản phát hành, như secret của CI.
2. Khi có `NSGO_UPDATES_KEY`, mỗi bản build trực tiếp ký trình cài đặt và ghi `nsgo-update.yaml`, một manifest được ký nguyên khối liệt kê gói của mọi đích, mà Linux, Windows, macOS và Android đọc. Bản build còn ghi `appcast-<target>.xml`, feed mà các bản được build bằng NSGo 0.6 dùng để cập nhật; hãy đặt `legacy_appcasts: false` khi người dùng của bạn đã chuyển sang bản mới. Tải chúng lên cùng trình cài đặt. Khi thay trình cài đặt hoặc APK, các feed cũ và tổng kiểm tra của chúng cho đích đó sẽ bị xóa. Các kênh Windows dùng chung tệp cài đặt, nên hãy dùng thư mục đầu ra riêng cho từng kênh.
3. `-release-notes notes.md` thêm [ghi chú phát hành](#ghi-chú-phát-hành), được lời nhắc cập nhật hiển thị.

| Nền tảng | Cách cập nhật |
| --- | --- |
| macOS | Ứng dụng tải và kiểm tra ảnh đĩa mới, xác nhận ứng dụng bên trong được ký bởi cùng một nhóm, rồi tự thay thế khi thoát; menu ứng dụng có mục Kiểm tra cập nhật…. Ứng dụng không thể thay thế, như ứng dụng nằm trong thư mục người dùng không ghi được, sẽ mở trang phát hành |
| Windows | Ứng dụng tải và xác minh trình cài đặt mới, rồi chạy nó ở chế độ im lặng khi khởi động lại; bản di động thay tệp thực thi của nó |
| Linux, Android | Ứng dụng tải và kiểm tra gói, rồi cài khi người dùng đồng ý |
| iOS | App Store cập nhật nó |
| Web | `updater.Check` đề nghị tải lại phiên bản mới |

### Kiểm tra bản phát hành trực tiếp

Trước khi gộp các nguồn cấp hoặc tải tệp lên, hãy kiểm tra ngoại tuyến từng bản phát hành `direct`. Lệnh dùng `updates.key` để xác minh chữ ký của bộ cài đặt, đồng thời kiểm tra URL và tổng kiểm SHA-256. Lệnh cũng xác minh chữ ký của `nsgo-update.yaml` và kích thước của từng gói. Nếu thiếu tệp hoặc chữ ký, lệnh sẽ báo lỗi.

Với `-json`, ngay cả khi cờ hoặc cấu hình dự án không hợp lệ, stdout vẫn có báo cáo chứa `passed: false` và `errors`.

```sh
nsgo publish preflight updates -target macos_universal,windows_x64 -channel direct -installers \
  -version 1.2.0 -build-number 12 -previous-build 11 -json
```

Dùng lại các giá trị đã truyền cho `nsgo build`, kể cả `-name`, `-id`, `-output` và `-release-channel` nếu đã đặt. Mặc định, lệnh kiểm tra các đích tạo appcast trong `build.targets`. Mọi đích chỉ định bằng `-target` đều bắt buộc trừ khi hệ thống tương ứng bị loại bằng `-skip-installers` trong cùng lệnh. `skipped` liệt kê các đích đã bỏ qua. Phép kiểm tra thất bại nếu không còn đích nào. Thêm `-previous-build` để yêu cầu số bản dựng lớn hơn hoặc phiên bản mới hơn nếu không có số bản dựng.

Dùng cùng giá trị `-phased-rollout` như khi dựng để kiểm tra khoảng thời gian giữa các đợt. `-phased-rollout 0` yêu cầu phát hành ngay cho tất cả người dùng. `-manifest feed/nsgo-update.yaml` kiểm tra bản phát hành trong một [nguồn cập nhật](#nguồn-cập-nhật-của-nhiều-kênh-phát-hành) thay vì trong manifest riêng của nó.

### Ký các gói build ở nơi khác

`nsgo sign updates` ghi và ký `nsgo-update.yaml` cho các gói không do `nsgo build` tạo ra, chẳng hạn bản build bằng Nix, bằng các khóa trong `NSGO_UPDATES_KEY`:

```sh
nsgo sign updates -o dist/nsgo-update.yaml -version 1.2.0 -build-number 12 \
  linux_x64=dist/hello.deb windows_x64:exe=dist/hello.exe
```

- Để các gói trong thư mục của manifest: manifest liệt kê chúng bằng đường dẫn tương đối, nên bản mirror của thư mục sẽ phục vụ tất cả.
- Tên tệp cho biết loại của từng gói; nếu không, hãy ghi loại sau đích: `dmg`, `zip`, `setup`, `exe`, `deb`, `pacman`, `appimage` hoặc `apk`.
- Manifest đã có ở `-o` là nền: đích được liệt kê sẽ thay các gói của nó, và manifest khác truyền làm đối số sẽ thêm các đích của nó, như các máy build những đích khác nhau cần.
- `-patch-from previous/nsgo-update.yaml` chỉ tới manifest của một bản phát hành trước, nằm cạnh các gói của nó: với mỗi AppImage, tệp thực thi di động và APK, lệnh ghi một bản vá từ gói của bản đó cạnh gói mới (`GÓI.from-PHIÊNBẢN.patch`) và liệt kê nó. Hãy tải các bản vá lên cùng các gói: bản cài từ gói đó chỉ tải bản vá, các bản khác tải cả gói.
- `NSGO_UPDATES_KEY` có thể chứa nhiều khóa bí mật cách nhau bằng dấu cách, và mỗi khóa đều ký. Chạy lại lệnh với một khóa khác sẽ thêm chữ ký của khóa đó, để xoay vòng khóa hoặc chuyển sang khóa lai.

### Nguồn cập nhật của nhiều kênh phát hành

Kênh phát hành là các khối để bạn tự lắp ghép: NSGo không đặt tên kênh nào ngoài luồng mặc định và không quyết định nơi lưu trữ chúng. `nsgo sign feed` gộp các manifest phát hành thành một nguồn cập nhật đã ký liệt kê bản mới nhất của từng kênh, để bạn giữ một nguồn cho mọi kênh, hoặc mỗi kênh một nguồn, trên bất kỳ máy chủ nào:

```sh
nsgo sign feed -o feed/nsgo-update.yaml \
  dist/releases/nsgo-update.yaml=https://example.com/downloads/1.3.0-beta.1/nsgo-update.yaml
```

- Bản phát hành cùng kênh và cùng số bản dựng sẽ thay bản trong nguồn. Mỗi kênh giữ bản mới nhất của nó, hoặc `-keep N` bản, và bỏ các bản cũ hơn. Người dùng chỉ được đề xuất bản mới nhất.
- Nguồn đã có tại `-o` là nền. Mọi manifest phải được ký bằng một khóa trong `NSGO_UPDATES_KEY`, khóa này cũng ký kết quả.
- `MANIFEST=URL` cho biết manifest đó được phục vụ ở đâu, để các gói của nó được tải từ đó khi chúng không nằm cạnh nguồn.

Linux, Windows, macOS và Android đọc nguồn `nsgo-update.yaml` dưới `updates.feed` và lấy bản mới nhất trên kênh của người dùng hoặc luồng mặc định. Có những kênh nào và kênh nào bao gồm kênh nào do ứng dụng [cấu hình](#cấu-hình-khi-chạy).

Một cách bố trí trên GitHub, chỉ để làm ví dụ: đặt nguồn cạnh bản ổn định mới nhất, bản mà `releases/latest/download/` phục vụ, và trỏ tới gói của các bản phát hành trước bằng URL tuyệt đối.

```sh
# Một bản beta phát hành dưới dạng bản phát hành trước: thêm vào nguồn của bản ổn định mới nhất.
gh release download v1.2.0 -p nsgo-update.yaml -D feed
nsgo sign feed -o feed/nsgo-update.yaml \
  dist/releases/nsgo-update.yaml=https://github.com/OWNER/REPO/releases/download/v1.3.0-beta.1/nsgo-update.yaml
gh release upload v1.2.0 feed/nsgo-update.yaml --clobber

# Một bản ổn định: đưa nguồn trước đó vào manifest của bản mới trước khi tải lên.
gh release download v1.2.0 -p nsgo-update.yaml -D previous
nsgo sign feed -o dist/releases/nsgo-update.yaml \
  previous/nsgo-update.yaml=https://github.com/OWNER/REPO/releases/download/v1.2.0/nsgo-update.yaml
```

### Ghi chú phát hành

Ghi chú phát hành viết bằng Markdown. Đưa ghi chú mặc định, được mọi ngôn ngữ không có ghi chú riêng hiển thị, rồi từng bản dịch với [thẻ ngôn ngữ](../localization.md) của nó, như `zh-Hans`:

```sh
nsgo build -release-notes notes.md -release-notes zh-Hans=notes.zh-Hans.md -release-notes ja=notes.ja.md
```

- Ghi chú đến 4 KB nằm trong `nsgo-update.yaml`. Ghi chú dài hơn được đưa vào `nsgo-update-notes-<phiên bản>.<ngôn ngữ>.md` bên cạnh, được manifest đã ký cố định: hãy tải lên cùng manifest. Ghi chú của mỗi ngôn ngữ tối đa 64 KB.
- `nsgo sign updates` nhận cùng `-release-notes`.
- Feed giữ các bản phát hành trước (`nsgo sign feed -keep N`) cũng giữ ghi chú của chúng, nên người dùng chậm vài bản vẫn thấy mỗi bản đã thay đổi gì.
- Lời nhắc cập nhật hiển thị ghi chú của từng bản phát hành kể từ phiên bản của người dùng, dưới dạng văn bản thuần, bằng ngôn ngữ ứng dụng đang hiển thị.

### Kênh phát hành và phát hành theo giai đoạn

- `-release-channel beta` chỉ cung cấp bản phát hành cho người dùng đã đăng ký bằng `updater.SetChannel(cx, "beta")`. Hãy duy trì một `feed` gộp các mục của các kênh.
- `-phased-rollout 24h` tiếp cận thêm một phần bảy người dùng mỗi ngày; kiểm tra thủ công nhận ngay.

### Bản sao (mirror)

Linux, Windows, macOS và Android đọc `nsgo-update.yaml` và các gói của nó qua `updates.mirrors` trước, mỗi mục là một tiền tố https đặt trước URL đầy đủ, như `https://mirror.example/https://github.com/OWNER/REPO/releases/latest/download/nsgo-update.yaml`, rồi mới đến chính nguồn.

- Nguồn thành công lần trước được thử đầu tiên. Một lần kiểm tra chia thời gian của nó cho từng nguồn, và bản tải dừng ở một nguồn sẽ tiếp tục từ nguồn kế tiếp.
- Chữ ký của manifest và SHA-256 của từng gói quyết định thứ được cài, nên một mirror có thể hỏng nhưng không thể thay đổi bản cập nhật. Manifest cũ hơn bản ứng dụng đã chấp nhận sẽ bị từ chối.
- `updater.SetMirrors(cx, list)` thay danh sách, chẳng hạn bằng các nguồn người dùng chọn; `nil` khôi phục danh sách trong `nsgo.yaml`. `updater.Mirrors(cx)` cho biết danh sách hiện tại.
- `updatehttp.Use(client)`, từ `github.com/nsgo-dev/nsgo/updater/updatehttp`, gửi các yêu cầu này qua `*http.Client` của chính ứng dụng, chẳng hạn một client dùng proxy của người dùng. Chỉ khi đó ứng dụng mới liên kết `net/http`.

### Kênh

Kênh quyết định ai cập nhật ứng dụng. `-channel` ghi đè `updates.channel`:

| Kênh | Cho | Cập nhật |
| --- | --- | --- |
| `direct` | GitHub, trang web của bạn, Homebrew và winget | Ứng dụng tự cập nhật |
| `store` | Cửa hàng ứng dụng và Flathub | Cửa hàng lo ([gói cửa hàng](stores.md)) |
| `steam` | Steam | Steam lo ([depot](stores.md#depot-steam)) |
| `none` | Bản phân phối Linux và người đóng gói lại | Không gì |

Đừng bao giờ tải bản build trực tiếp lên cửa hàng. Bản phát hành trực tiếp cũng ghi Homebrew cask và manifest winget vào `dist/releases`. Ứng dụng được cài bởi cửa hàng, Flatpak, Nix, Scoop hoặc TestFlight để việc cập nhật cho chúng.

### Bản trên Linux

Trên Linux, khi khởi động ứng dụng xem bản của nó đến từ đâu, và mặc định chỉ cập nhật những gì NSGo phát hành:

| Bản | Mặc định |
| --- | --- |
| AppImage trong thư mục người dùng ghi được | Tự thay thế |
| Gói `.deb` hoặc Arch do `nsgo build` tạo cho `direct` | Cài bản tiếp theo qua apt (nếu không có thì dpkg) hoặc pacman, hoặc đưa ra trang khi không có tác tử polkit nào hỏi mật khẩu |
| Tệp thực thi không do gì cài đặt, hoặc AppImage chỉ đọc | Đưa ra trang phát hành |
| Mọi gói khác: của bản phân phối, PPA hay AUR, rpm, Nix, Guix, Homebrew, Flatpak hoặc Snap | Để trình quản lý gói của nó lo |

`nsgo build` đánh dấu các gói direct của nó trong siêu dữ liệu (`NSGo-Channel: direct`, `xdata = nsgo-channel=direct`), thứ mà gói được dựng lại từ tệp của bản phát hành không mang theo, nên người đóng gói không phải đổi gì. Để tự quyết định, đặt chính sách trước `nsgo.Run`:

```go
updater.Configure(updater.Config{Policy: func(o updater.Origin) updater.Action {
	if o.Manager == "pacman" {
		return updater.ActionPackage // cập nhật cả bản dựng AUR
	}
	return updater.DefaultPolicy(o)
}})
```

Chính sách trả về `ActionPackage`, `ActionReplace`, `ActionPage` hoặc `ActionNone`: cài gói, thay AppImage, đưa ra trang, hoặc để yên bản đó.

### Bản trên Windows

Trên Windows, bản nằm trong thư mục mà trình cài đặt đã cài sẽ chạy trình cài đặt của bản phát hành tiếp theo; trình cài đặt cài im lặng và mở lại ứng dụng khi các trình xử lý `OnQuitRequest` của ứng dụng cho phép thoát. Nếu một trình xử lý hủy, ứng dụng vẫn chạy và trình cài đặt sẽ cài khi ứng dụng thoát lần tới. `windows.portable: true` phát hành thêm riêng tệp thực thi, `<name>-<version>-windows-<arch>.exe`, cho người dùng chạy nó ở nơi họ đặt:

| Bản | Mặc định |
| --- | --- |
| Do trình cài đặt cài, dù người dùng hay winget chạy nó | Chạy trình cài đặt tiếp theo |
| Tệp thực thi di động, trong thư mục người dùng ghi được | Tự thay thế, giữ tệp cũ dưới tên `<name>.exe.old` đến lần mở tiếp theo |
| Một trong hai, trong thư mục người dùng không ghi được | Đưa ra trang của bản phát hành |
| Do Scoop hoặc gói MSIX cài, hoặc do winget cài dưới dạng gói di động | Để việc cập nhật cho chúng |

Tệp thực thi di động mang thông báo giấy phép bên trong, nên gói của nó không được chứa gì khác: không tài nguyên, thư viện, lệnh hay `windows.command_line`. `updater.Origin` báo trình cài đặt là `Manager: "setup"` và bản di động là `OriginPortable`, và cùng `Policy` quyết định. `Manager` là `"winget"` khi manifest do NSGo ghi đã chạy trình cài đặt hoặc winget đã cài một gói di động, và là `"Scoop"` hoặc `"MSIX"` với bản của chúng. Trên macOS, ứng dụng do Homebrew cask cài là `OriginBundle` với `Manager: "Homebrew"`, tự thay thế như mọi ứng dụng khác, vì cask khai báo `auto_updates true`.

### Kiểm tra từ ứng dụng

- `updater.Check(cx)` kiểm tra ngay, như mục menu; `updater.CheckInBackground(cx)` chỉ lên tiếng khi có bản mới; `updater.CheckDaily(cx)` tối đa một lần mỗi ngày.
- `updater.Status(cx)` theo dõi trạng thái, kể cả tiến độ tải trên Linux, Windows, macOS và Android.
- `updater.SetAutomaticChecks`, `updater.SetAutomaticDownloads` và `updater.SetChannel` giữ lựa chọn của người dùng.
- Khi bật tải tự động, `updates.automatic_downloads`, một lần kiểm tra nền tải phiên bản mới mà không hỏi: Linux, Windows và macOS cài nó khi ứng dụng thoát, còn Android đề nghị cài sau khi tải xong.
- `updater.CapabilityOf(cx)` cho biết bản này cập nhật thế nào, và trên Linux, Windows và macOS nó đến từ đâu (`Origin`), không cần yêu cầu mạng.

Bản build phát triển không bao giờ cập nhật.

### Giao diện cập nhật của riêng bạn

`updater.Check` hiện thông báo của NSGo. Để hiện giao diện của bạn, dùng đúng các bước nó dùng:

```go
updater.Find(cx, false, func(u updater.Update) {
	if !u.Found() {
		return
	}
	// Hiện u.Version và ghi chú trong u.Releases: mọi bản phát hành kể từ bản đang chạy.
	if u.Size == 0 {
		cx.OpenURL(u.Page, nil) // bản này không tự cài được
		return
	}
	updater.Download(cx, u, func(err error) {
		if err == nil {
			updater.InstallOnQuit(cx) // hoặc updater.Install(cx, nil) để khởi động lại ngay
		}
	})
})
```

- `true` cho `Find` kiểm tra như các lần kiểm tra tự động, gồm cả phát hành theo giai đoạn. Nó cũng tìm thấy phiên bản người dùng đã bỏ qua trong cửa sổ của NSGo: đừng thông báo về `updater.Status(cx).Skipped`.
- `Notes` của mỗi bản phát hành là Markdown bằng ngôn ngữ ứng dụng hiển thị, nếu không thì là ghi chú mặc định. Ghi chú lưu trong tệp bên cạnh manifest có `Markdown` rỗng cho đến khi `updater.LoadNotes(cx, r.Notes, func(markdown string, err error) {…})` đọc chúng. Hiển thị bằng `ui.TextView{Markdown: markdown}`.
- `updater.Status(cx)` theo dõi việc tải (`Phase`, `Loaded`, `Total`) cho đến khi bản cập nhật sẵn sàng (`PhaseReady`).
- `Install` cài ngay và khởi động lại. `InstallOnQuit` cài khi ứng dụng thoát, trên Linux, Windows và macOS; trình cài đặt của Android hỏi người dùng, nên ở đó hãy dùng `Install`.

### Cấu hình khi chạy

`updater.Configure`, gọi trước `nsgo.Run`, thay cho những gì `nsgo build` lấy từ `updates` trong `nsgo.yaml`, cho ứng dụng dựng theo cách khác, như bằng `go build` hay Nix, hoặc quyết định khi khởi động:

```go
updater.Configure(updater.Config{
	Version:  version, // như bản dựng của bạn đặt
	Feed:     "https://example.com/downloads/nsgo-update.yaml",
	Keys:     []string{"mldsa65-ed25519:…"}, // updates.key
	Feeds:    map[string]string{"nightly": "https://example.com/nightly/nsgo-update.yaml"},
	Channels: map[string][]string{"nightly": {"beta", ""}},
	Schedule: &updater.Schedule{Checks: true, Downloads: true},
})
nsgo.Run(app)
```

- Mỗi trường được đặt thay cho giá trị trong `nsgo.yaml`; trường để trống giữ nguyên. Còn có `Mirrors`, `Target` và `Policy`.
- Bản dựng không do `nsgo build` tạo sẽ tự cập nhật khi nó chỉ ra một nguồn; `nsgo dev` không bao giờ kiểm tra.
- `Feeds` cho một kênh manifest riêng, còn `Channels` cho biết một kênh lấy thêm những kênh nào. Kênh không được nêu lấy bản của chính nó và của luồng mặc định.
- Linux, Windows, macOS và Android đọc nó.
