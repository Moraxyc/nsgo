---
title: Tệp và lưu trữ
description: Chọn và lưu tệp, ảnh, đọc tài nguyên đi kèm, lưu dữ liệu, đồng bộ qua đám mây và giữ bí mật.
group: Tính năng nền tảng
order: 65
---

## Ảnh và tệp

`cx.PickImages` hiện bộ chọn ảnh của hệ thống:

```go
cx.PickImages(core.PickOptions{Limit: 1, MaxDimension: 2048}, func(files []core.PickedFile) {
	if len(files) == 1 {
		avatar.Set(files[0].Data)
	}
})
```

- `cx.TakePhoto` mở camera; `cx.Env().CanTakePhoto` cho biết có camera không.
- `cx.ScanCode` quét mã QR hoặc mã vạch; hãy coi văn bản của nó là không tin cậy. Nó cần `NSCameraUsageDescription` và quyền `CAMERA` của Android.
- `cx.PickFiles` chọn tệp, `cx.PickDirectories` chọn thư mục, và `cx.SaveFile` hiện hộp thoại lưu. `SaveOptions.Accept` có thể từ chối một đích trước khi ghi.
- Với `Multiple`, `PickFiles`, `PickMedia` và `PickDirectories` trả về mọi thứ người dùng đã chọn, trừ khi bạn đặt `Limit`. `PickImages` giữ từng ảnh trong bộ nhớ nên dừng ở `core.MaxPicked` (100), trừ khi `Limit` quy định khác. Hầu hết hộp thoại hệ thống cho phép chọn nhiều hơn giới hạn: khi đó `OnOverLimit` cho biết họ đã chọn bao nhiêu, trước khi `done` nhận những mục đầu tiên. Bộ chọn của một số hệ thống có giới hạn riêng, như 500 trên HarmonyOS và 100 trong mini program.
- `PickDirectoriesOptions.Persist` giữ quyền truy cập thư mục qua các lần mở: lưu `Token` của nó, rồi mở lại bằng `cx.OpenDirectory`.
- `PickDirectoriesOptions.Write` cho phép ứng dụng ghi vào thư mục bằng `Create`, `Mkdir`, `Rename` và `Remove` của `Directory`, kể cả trên Android, nơi thư mục không có `Path`; ở đó, hãy gọi chúng ngoài goroutine của ứng dụng và chỉ đổi tên trong cùng một thư mục. Không có `Write` chúng thất bại với `fs.ErrPermission`, và web không thể ghi vào thư mục.
- Trên Android, thư mục có thể chứa những tệp mà nhà cung cấp không cho biết kích thước, như một số tệp trên đám mây: `Size()` của `fs.FileInfo` khi đó là -1, và chỉ là 0 với tệp rỗng. Hãy bỏ tệp như vậy ra khỏi tổng, hoặc hiện tiến độ của nó mà không có tổng.
- `cx.PickScreenColor` lấy màu ở bất kỳ đâu trên màn hình.

Kiểm thử trả lời bộ chọn thay cho giao diện hệ thống, qua `app.PickImages`, `app.PickFiles` và các hàm tương tự.

### Lưu ảnh

`mobile.SavePhoto` thêm ảnh vào thư viện ảnh trên iOS và Android. iOS cần `NSPhotoLibraryAddUsageDescription`. Trên máy tính, dùng `cx.SaveFile`.

### Tài nguyên đi kèm

Tệp trong `resources/` đi kèm ứng dụng. Đọc một tệp bằng `cx.ReadAsset("asset:maps/level.bin", done)`; tệp không tồn tại cho `core.ErrAssetNotFound`.

Tệp ẩn và tệp trông như thông tin xác thực, như `*.pem` hay `credentials.json`, bị từ chối khi đóng gói. Liệt kê rõ một tệp an toàn:

```yaml
build:
  allow_resources:
    - resources/.well-known/
    - resources/certs/public-ca.pem
```

## Lưu trữ

`cx.Storage()` giữ chuỗi theo khóa, trên thiết bị:

```go
store := cx.Storage()
if tab, ok := store.GetItem("tab"); ok {
	selected.Set(tab)
}
if err := store.SetItem("tab", "library"); err != nil {
	log.Printf("settings could not be saved: %v", err)
}
```

- Thao tác đọc theo thay đổi. `SetItem` lỗi khi một giá trị làm bộ nhớ tăng vượt hạn mức, mặc định 5 MiB.
- `cx.DataDir()` và `cx.CacheDir()` chứa tệp lớn hơn; `cx.LogsDir()` chứa log.
- Trên web, lưu trữ là `localStorage`; đặt [`web.storage: indexeddb`](web.md#lưu-trữ-web) để có nhiều hơn.
- Lưu trữ không được mã hóa: hãy giữ token trong [bí mật](#bí-mật).

### Thư mục của người dùng

`desktop.UserDir` trả về thư mục Documents, Downloads, Desktop, Pictures, Music hoặc Videos trên máy tính. Ở nơi khác nó lỗi, và ứng dụng hỏi bằng bộ chọn thay thế:

```go
dir, err := desktop.UserDir(cx, desktop.DownloadsDir)
if err != nil {
	dir = cx.DataDir()
}
```

### Báo cáo sự cố

Bản build phát hành giữ trace sự cố. `cx.CrashReports()` liệt kê chúng ở lần mở sau; `Open()` đọc một báo cáo và `Acknowledge()` xóa nó.

## Dung lượng đĩa

`cx.DiskSpace` báo dung lượng tổng và còn trống. Bản build Apple phải khai báo lý do trong `apple.privacy.accessed_apis` ([lý do của Apple](https://developer.apple.com/documentation/bundleresources/app-privacy-configuration/nsprivacyaccessedapitypes/nsprivacyaccessedapitype)).

## Lưu trữ đám mây

Package `cloud` đồng bộ các mục nhỏ và tệp giữa các thiết bị, với iCloud trên nền tảng Apple và Play Games Saved Games trên Android:

```go
if cx.Env().CanUseCloudStorage() {
	cloud.WriteFile(cx, "saves/slot1.sav", saveBytes, func(err error) {
		if err != nil {
			status.Set(err.Error())
		}
	})
}

cloud.WatchChanges(cx, func(ev cloud.ChangeEvent) {
	reload(ev.Keys, ev.Files)
})

cloud.OnConflict(cx, func(c cloud.Conflict) {
	_ = c.Resolve(mergeSaves(c.Local, c.Remote))
})
```

Bật iCloud trong `nsgo.yaml`; profile ký phải cho phép:

```yaml
cloud:
  kv_store: true
  containers:
    - iCloud.com.example.myapp
```

Không có backend, như trên Windows, Linux và web, lời gọi trả về `cloud.ErrUnavailable`. Trên Steam, Auto-Cloud đồng bộ `cx.DataDir()` mà không cần mã.

## Bí mật

`cx.Secrets()` giữ token và mật khẩu trong kho bảo mật của hệ thống. Lời gọi có thể phải chờ, nên hãy chạy chúng trên goroutine:

```go
secrets := cx.Secrets()
go func() {
	token, ok, err := secrets.Get("refresh-token")
	cx.Post(func() {
		if err == nil && ok {
			login(token)
		}
	})
}()
```

| Nền tảng | Nơi giữ bí mật |
| --- | --- |
| macOS | Một generic password của login keychain: `kSecAttrService` là service, `kSecAttrAccount` là account |
| iOS, tvOS, watchOS | Một generic password của keychain, theo cùng cách |
| Windows | Một generic credential của Credential Manager có target là `service/account`, tối đa 2560 byte |
| Linux | Một mục của Secret Service (GNOME Keyring, KWallet) với các thuộc tính `service` và `account`; không khả dụng ở nơi phiên làm việc không chạy dịch vụ nào hoặc dịch vụ không có chuỗi khóa mặc định |
| Android | Được mã hóa bằng một khóa AES của Android Keystore, trong các tệp riêng của ứng dụng, nằm ngoài bản sao lưu; việc đọc cũng lùi về các giá trị mà `expo-secure-store` đã mã hóa vào `SharedPreferences` `SecureStore` của nó |
| Mini program WeChat | Bộ lưu trữ được nền tảng mã hóa (`wx.setStorage` / `wx.getStorage` với `encrypt: true`, base library 2.21.3+); không khả dụng trên các base library cũ hơn |
| Web, các mini program khác | Không khả dụng (`core.ErrSecretsUnavailable`): trình duyệt không có kho bí mật phía client được hệ điều hành bảo vệ (hãy giữ phiên web trong cookie `HttpOnly` do máy chủ đặt), và các mini program QQ, Alipay và Douyin thiếu bộ lưu trữ mã hóa |

Chuyển từ framework khác sang? Đặt `Service`, và `AccessGroup` trên Apple, để đọc các mục nó đã ghi:

```go
s := cx.Secrets()
s.Service = "app:no-auth" // the service an earlier build used
s.Accessible = core.SecretAfterFirstUnlockThisDeviceOnly
err := s.Set("refresh-token", token)
```

Kiểm thử giữ bí mật trong bộ nhớ, ở `app.Secrets`.
