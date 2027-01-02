---
title: 檔案與儲存
description: 選擇和儲存檔案與照片，讀取內建資源，儲存資料，透過雲端同步，儲存機密。
group: 平台功能
order: 65
---

## 照片與檔案

`cx.PickImages` 顯示系統的照片選擇器：

```go
cx.PickImages(core.PickOptions{Limit: 1, MaxDimension: 2048}, func(files []core.PickedFile) {
	if len(files) == 1 {
		avatar.Set(files[0].Data)
	}
})
```

- `cx.TakePhoto` 開啟相機；`cx.Env().CanTakePhoto` 說明是否有相機。
- `cx.ScanCode` 掃描二維碼或條形碼；請把掃到的文字當作不可信輸入。需要 `NSCameraUsageDescription` 和 Android 的 `CAMERA` 權限。
- `cx.PickFiles` 選擇檔案，`cx.PickDirectories` 選擇資料夾，`cx.SaveFile` 顯示儲存對話框。`SaveOptions.Accept` 可以在寫入前拒絕某個位置。
- 設定 `Multiple` 後，`PickFiles`、`PickMedia` 和 `PickDirectories` 會回傳使用者選取的全部內容，除非你設定了 `Limit`。`PickImages` 會把每張圖片都放在記憶體裡，因此預設最多 `core.MaxPicked`（100）張，可用 `Limit` 改變。多數系統對話框允許使用者選得比上限更多：此時 `OnOverLimit` 會在 `done` 收到前幾項之前告訴你使用者一共選了多少。有些系統的選擇器有自己的上限，例如 HarmonyOS 為 500，小程式為 100。
- `PickDirectoriesOptions.Persist` 在多次啟動之間保留資料夾的訪問權限：儲存它的 `Token`，之後用 `cx.OpenDirectory` 重新開啟。
- `PickDirectoriesOptions.Write` 讓應用用 `Directory` 的 `Create`、`Mkdir`、`Rename` 和 `Remove` 寫入資料夾，在資料夾沒有 `Path` 的 Android 上也可以用；在 Android 上要在應用的 goroutine 之外呼叫，並且只能在同一資料夾內重新命名。沒有 `Write` 時它們回傳 `fs.ErrPermission`，Web 無法寫入資料夾。
- 在 Android 上，資料夾裡可能有提供方不說明大小的檔案，例如某些雲端檔案：它們的 `fs.FileInfo` 的 `Size()` 是 -1，只有空檔案才是 0。不要把這樣的檔案計入總量，或者在顯示它的進度時不帶總量。
- `cx.PickScreenColor` 從螢幕任意位置取色。

測試透過 `app.PickImages`、`app.PickFiles` 等代替系統介面應答選擇器。

### 儲存照片

`mobile.SavePhoto` 在 iOS 和 Android 上把圖片加入相簿。iOS 需要 `NSPhotoLibraryAddUsageDescription`。桌面上請用 `cx.SaveFile`。

### 內建資源

`resources/` 下的檔案隨應用程式發佈。用 `cx.ReadAsset("asset:maps/level.bin", done)` 讀取；檔案不存在時返回 `core.ErrAssetNotFound`。

打包時會拒絕點檔案和看起來像憑據的檔案，比如 `*.pem` 或 `credentials.json`。安全的檔案可以明確列出：

```yaml
build:
  allow_resources:
    - resources/.well-known/
    - resources/certs/public-ca.pem
```

## 儲存

`cx.Storage()` 在裝置上按鍵儲存字串：

```go
store := cx.Storage()
if tab, ok := store.GetItem("tab"); ok {
	selected.Set(tab)
}
if err := store.SetItem("tab", "library"); err != nil {
	log.Printf("settings could not be saved: %v", err)
}
```

- 讀取會跟隨變化。值會讓儲存超出配額（預設 5 MiB）時 `SetItem` 失敗。
- `cx.DataDir()` 和 `cx.CacheDir()` 存放較大的檔案；`cx.LogsDir()` 存放日誌。
- 在 Web 上儲存使用 `localStorage`；設定 [`web.storage: indexeddb`](web.md#web-儲存) 可以存更多。
- 儲存不加密：令牌請放進[機密](#機密)。

### 使用者的資料夾

`desktop.UserDir` 在桌面上返回文稿、下載、桌面、圖片、音樂或影片資料夾。其他平台會失敗，應用程式改為用選擇器詢問：

```go
dir, err := desktop.UserDir(cx, desktop.DownloadsDir)
if err != nil {
	dir = cx.DataDir()
}
```

### 崩潰報告

發佈建置會保留崩潰記錄。`cx.CrashReports()` 在下次啟動時列出它們；`Open()` 讀取，`Acknowledge()` 刪除。

## 磁碟空間

`cx.DiskSpace` 報告總空間和可用空間。Apple 建置必須在 `apple.privacy.accessed_apis` 中宣告原因（[Apple 認可的原因](https://developer.apple.com/documentation/bundleresources/app-privacy-configuration/nsprivacyaccessedapitypes/nsprivacyaccessedapitype)）。

## 雲端儲存

`cloud` 包在裝置之間同步少量條目和檔案，Apple 平台用 iCloud，Android 用 Play 遊戲的遊戲存檔：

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

在 `nsgo.yaml` 中啟用 iCloud；簽署描述檔案必須允許它：

```yaml
cloud:
  kv_store: true
  containers:
    - iCloud.com.example.myapp
```

沒有後端時（比如 Windows、Linux 和 Web），呼叫返回 `cloud.ErrUnavailable`。在 Steam 上，Auto-Cloud 無需程式碼就能同步 `cx.DataDir()`。

## 機密

`cx.Secrets()` 把令牌和密碼儲存在系統的安全儲存中。呼叫可能需要等待，所以請在 goroutine 中執行：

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

| 平台 | 機密儲存在 |
| --- | --- |
| macOS | 登入鑰匙串中的通用密碼：`kSecAttrService` 為服務，`kSecAttrAccount` 為賬戶 |
| iOS、tvOS、watchOS | 鑰匙串中的通用密碼，方式相同 |
| Windows | 憑據管理器中目標為 `service/account` 的普通憑據，最多 2560 位元組 |
| Linux | Secret Service（GNOME Keyring、KWallet）中帶 `service` 和 `account` 屬性的條目；會話中沒有執行 Secret Service 或沒有預設鑰匙圈時不可用 |
| Android | 用 Android Keystore 中的 AES 金鑰加密，儲存在應用程式的私有檔案中，不進入備份；讀取時也會回退讀取 `expo-secure-store` 加密儲存在 `SecureStore` `SharedPreferences` 中的值 |
| 微信小程式 | 平台加密儲存（`wx.setStorage` / `wx.getStorage` 的 `encrypt: true`，需基礎函式庫 2.21.3+）；舊版基礎函式庫不可用 |
| Web、其他小程式 | 不可用（`core.ErrSecretsUnavailable`）：瀏覽器沒有受作業系統保護的客戶端機密儲存（Web 會話應儲存在服務端下發的 `HttpOnly` Cookie 中），QQ、支付寶和抖音小程式也沒有加密儲存 |

從其他框架遷移？設定 `Service`，在 Apple 平台上還有 `AccessGroup`，就能讀取它寫入的條目：

```go
s := cx.Secrets()
s.Service = "app:no-auth" // 早先版本使用的服務
s.Accessible = core.SecretAfterFirstUnlockThisDeviceOnly
err := s.Set("refresh-token", token)
```

測試把機密儲存在記憶體中，即 `app.Secrets`。
