---
title: 文件与存储
description: 选择和保存文件与照片，读取内置资源，存储数据，通过云端同步，保存机密。
group: 平台功能
order: 65
---

## 照片与文件

`cx.PickImages` 显示系统的照片选择器：

```go
cx.PickImages(core.PickOptions{Limit: 1, MaxDimension: 2048}, func(files []core.PickedFile) {
	if len(files) == 1 {
		avatar.Set(files[0].Data)
	}
})
```

- `cx.PickMedia` 打开基于磁盘文件的媒体选择器，支持选择图片、视频或两者混合（iOS 上使用 `PHPickerViewController`，Android 上使用系统照片选择器，桌面与 Web 使用按类型过滤的文件选择器），返回 `[]core.File` 句柄以避免将大视频读入内存，可直接传给 `core.Video` 播放。
- `cx.TakePhoto` 打开相机；`cx.Env().CanTakePhoto` 说明是否有相机。
- `cx.ScanCode` 扫描二维码或条形码（`ScannedCode.Text`，在 Web 以外还可通过 `ScannedCode.Bytes` 取得二维码的字节模式原始数据）；请把扫到的内容当作不可信输入。需要 `NSCameraUsageDescription` 和 Android 的 `CAMERA` 权限。
- `cx.PickFiles` 选择文件，`cx.PickDirectories` 选择文件夹，`cx.SaveFile` 显示保存对话框。`SaveOptions.SourceURI` 在 Android 上可直接从 `content://` URI（例如 `Directory.MediaURI` 返回的 URI）流式复制到目标位置而无需暂存缓存副本，在桌面端和 iOS 上也可解析本地 `file://` URL；`SaveOptions.Open` 在引擎 goroutine 之外按需打开 `io.ReadCloser` 并在写入结束后关闭。`SaveOptions.Accept` 可以在写入前拒绝某个位置，桌面端会让用户另选一个；`SaveOptions.Types` 和 `TypesName` 在 Windows 和 Linux 上设置保存对话框的文件类型筛选菜单（`Types` 为空时默认取 `Name` 的扩展名），在 macOS 上将 `Types` 中的具体 `UTType` 与 `Name` 的扩展名一同加入 `NSSavePanel` 允许的内容类型（仍允许其他文件类型，忽略 `TypesName`），在 iOS、Android 和 Web 上忽略这两个字段。`SaveOptions.Filters` 为该菜单提供多个选项，适用于可存为多种格式的文件；`Title` 和 `Button` 在 macOS、Windows 和 Linux 上设置对话框的标题和保存按钮的文字。
- 设置 `Multiple` 后，`PickFiles`、`PickMedia` 和 `PickDirectories` 会返回用户选中的全部内容，除非你设置了 `Limit`。`PickImages` 会把每张图片都放在内存里，因此默认最多 `core.MaxPicked`（100）张，可用 `Limit` 改变。多数系统对话框允许用户选得比上限更多：此时 `OnOverLimit` 会在 `done` 收到前若干项之前告诉你用户一共选了多少。有些系统的选择器有自己的上限，例如 HarmonyOS 为 500，小程序为 100。
- `cx.ChooseSaveDestination` 像 `cx.SaveFile` 一样显示保存对话框，但不写入文件，只回答用户选择的路径，适用于自行写入文件的应用（例如显示进度的下载）；macOS、Windows 和 Linux 会给出路径，其它平台返回不可用错误。
- `PickDirectoriesOptions.Persist` 在多次启动之间保留文件夹的访问权限：保存它的 `Token`，之后用 `cx.OpenDirectory` 重新打开。
- `PickDirectoriesOptions.Write` 让应用用 `Directory` 的 `Create`、`Mkdir`、`Rename` 和 `Remove` 写入文件夹，在文件夹没有 `Path` 的 Android 上也可以用；在 Android 上要在应用的 goroutine 之外调用，并且只能在同一文件夹内重命名。没有 `Write` 时它们返回 `fs.ErrPermission`，Web 不能写入文件夹。
- 在 Android 上，文件夹里可能有提供方不说明大小的文件，例如某些云端文件：它们的 `fs.FileInfo` 的 `Size()` 是 -1，只有空文件才是 0。不要把这样的文件计入总量，或者在显示它的进度时不带总量。
- `cx.PickScreenColor` 从屏幕任意位置取色。

测试通过 `app.PickImages`、`app.PickMedia`、`app.PickFiles` 等代替系统界面应答选择器。

### 保存照片

`mobile.SavePhoto` 在 iOS 和 Android 上把图片加入相册。iOS 需要 `NSPhotoLibraryAddUsageDescription`。桌面上请用 `cx.SaveFile`。

### 保存视频

`mobile.SaveVideo` 在 iOS 上把视频（如 MP4 或 MOV）加入相册，在 Android 上写入 `MediaStore.Video`（`Movies` 目录）。可以通过 `Path` 传入本地文件、在 Android 上通过 `SourceURI` 传入 `content://` URI（例如来自 `Directory.MediaURI`）以流式写入避免二次拷贝，或通过 `Data` 传入编码字节。iOS 需要 `NSPhotoLibraryAddUsageDescription`；Android 28 需要 `WRITE_EXTERNAL_STORAGE`，Android 29+ 无需存储权限。桌面上请用 `cx.SaveFile`。

### 内置资源

`resources/` 下的文件随应用发布。用 `cx.ReadAsset("asset:maps/level.bin", done)` 读取；文件不存在时返回 `core.ErrAssetNotFound`。

大文件（例如由应用自己解码的音乐）可用 `cx.OpenAsset` 分段读取。它返回的 `core.AssetFile` 可读取、可寻址，并能通过 `Size` 给出大小，内存中只保留一小块数据：

```go
open := func(ctx context.Context) (io.ReadSeekCloser, error) {
	return cx.OpenAsset(ctx, "asset:music/level1.wav")
}
source, err := sequence.WAV(ctx, open, 48000)
```

- 打开和读取都可能阻塞，请在引擎 goroutine 之外进行；任何 goroutine 都可以调用。
- 取消上下文或关闭文件会结束正在进行的读取。
- 失败时与 `cx.ReadAsset` 一致，文件不存在时返回 `core.ErrAssetNotFound`。
- 在 Android 上，音频和视频文件打包时不压缩；其他类型会压缩，因此向前回退时会从头重新解压。
- 在 Web 上通过 HTTP Range 读取。服务器不支持时会把整个文件读入内存，HarmonyOS 和小程序始终如此。

打包时会拒绝点文件和看起来像凭据的文件，比如 `*.pem` 或 `credentials.json`。安全的文件可以明确列出：

```yaml
build:
  allow_resources:
    - resources/.well-known/
    - resources/certs/public-ca.pem
```

并列的多个项目可以共用文件。在 `nsgo.yaml` 的 `resources` 下列出要打包的目录，路径相对于该文件：

```yaml
resources:
  - resources
  - ../shared/resources
```

- 这个列表取代默认值，所以项目自己也有文件时，要把 `resources` 一起列上。
- 文件的 `asset:` 路径是它在所列目录内的路径：`../shared/resources/sounds/chime.wav` 就是 `asset:sounds/chime.wav`。以 `resources/` 下路径为值的设置，例如 `mobile.exclude_resources`，对共用文件也按这个路径匹配。
- 两个目录里有同一个文件时会报错，并指出这两个文件。
- `build.allow_resources` 只对项目内的路径有效，所以共用目录里不能有例外；符号链接一律拒绝。
- App Clip 打包它自己的包目录下的 `resources/`。

## 存储

`cx.Storage()` 在设备上按键保存字符串：

```go
store := cx.Storage()
if tab, ok := store.GetItem("tab"); ok {
	selected.Set(tab)
}
if err := store.SetItem("tab", "library"); err != nil {
	log.Printf("settings could not be saved: %v", err)
}
```

- 读取会跟随变化。值会让存储超出配额（默认 5 MiB）时 `SetItem` 失败。
- `cx.DataDir()` 和 `cx.CacheDir()` 存放较大的文件；`cx.LogsDir()` 存放日志；`cx.ConfigDir()` 存放设置，在 Linux 上位于 `$XDG_CONFIG_HOME`，在其他平台上即数据目录。
- 在调用 `nsgo.Run` 之前（例如 CLI 子命令），`core.AppDirs(id)` 无需 `Scope` 即可返回这些标准的各平台目录（`Data`、`Cache`、`Logs`、`Config`）。它只读取系统环境变量，不会反映 `nsgo.DataDir`、iOS App Group 或 `nsgotest` 隔离目录等运行时覆盖；在运行中的应用内应优先使用 `Scope.*Dir()`。
- 在 Web 上存储使用 `localStorage`；设置 [`web.storage: indexeddb`](web.md#web-存储) 可以存更多。
- 在 Web 上，应用的各个标签页共用存储，读取会在其他标签页写入后不久跟随变化。读取、合并再保存在标签页之间不是原子操作：仍在途中的改动会被覆盖。如果一条都不能丢，让每个标签页把新增内容写到自己的键下。
- 存储不加密：令牌请放进[机密](#机密)。

### 用户的文件夹

`desktop.UserDir` 在桌面上返回文稿、下载、桌面、图片、音乐或视频文件夹。其他平台会失败，应用改为用选择器询问：

```go
dir, err := desktop.UserDir(cx, desktop.DownloadsDir)
if err != nil {
	dir = cx.DataDir()
}
```

### 崩溃报告

发布构建会保留崩溃记录。`cx.CrashReports()` 在下次启动时列出它们；`Open()` 读取，`Acknowledge()` 删除。

## 磁盘空间

`cx.DiskSpace` 报告总空间和可用空间。Apple 构建必须在 `apple.privacy.accessed_apis` 中声明原因（[Apple 认可的原因](https://developer.apple.com/documentation/bundleresources/app-privacy-configuration/nsprivacyaccessedapitypes/nsprivacyaccessedapitype)）。

## 云存储

`cloud` 包在设备之间同步少量条目和文件，Apple 平台用 iCloud，Android 用 Play 游戏的游戏存档：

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

在 `nsgo.yaml` 中启用 iCloud；签名描述文件必须允许它：

```yaml
cloud:
  kv_store: true
  containers:
    - iCloud.com.example.myapp
```

没有后端时（比如 Windows、Linux 和 Web），调用返回 `cloud.ErrUnavailable`。在 Steam 上，Auto-Cloud 无需代码就能同步 `cx.DataDir()`。

## 机密

`cx.Secrets()` 把令牌和密码保存在系统的安全存储中。调用可能需要等待，所以请在 goroutine 中运行：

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

| 平台 | 机密保存在 |
| --- | --- |
| macOS | 登录钥匙串中的通用密码：`kSecAttrService` 为服务，`kSecAttrAccount` 为账户 |
| iOS、tvOS、watchOS | 钥匙串中的通用密码，方式相同 |
| Windows | 凭据管理器中目标为 `service/account` 的普通凭据，最多 2560 字节 |
| Linux | 在 Flatpak 或 Snap 沙盒内（或会话没有可用 Secret Service 密钥环时），通过 `org.freedesktop.portal.Secret` 派生应用密钥并以 AES-256-GCM 加密保存在应用配置目录中；在有密钥环的非沙盒会话中，为 Secret Service（GNOME Keyring、KDE KWallet、KeePassXC、oo7）中带 `service` 和 `account` 属性的条目 |
| Android | 用 Android Keystore 中的 AES 密钥加密，保存在应用的私有文件中，不进入备份；读取时也会回退读取 `expo-secure-store` 加密保存在 `SecureStore` `SharedPreferences` 中的值 |
| 微信小程序 | 平台加密存储（`wx.setStorage` / `wx.getStorage` 的 `encrypt: true`，需基础库 2.21.3+）；旧版基础库不可用 |
| Web、其他小程序 | 不可用（`core.ErrSecretsUnavailable`）：浏览器没有受操作系统保护的客户端机密存储（Web 会话应保存在服务端下发的 `HttpOnly` Cookie 中），QQ、支付宝和抖音小程序也没有加密存储 |

`secrets.Backend()` 返回 `core.SecretBackend`（`Kind`、`Name`、`Detail`、`Available`），在不读取机密或弹窗提示用户的前提下说明当前使用的平台安全存储后端。

从其他框架迁移？设置 `Service`，在 Apple 平台上还有 `AccessGroup`，就能读取它写入的条目：

```go
s := cx.Secrets()
s.Service = "app:no-auth" // 早先版本使用的服务
s.Accessible = core.SecretAfterFirstUnlockThisDeviceOnly
err := s.Set("refresh-token", token)
```

测试把机密保存在内存中，即 `app.Secrets`。要测试应用在缺少安全存储时的表现，可调用 `app.Secrets.Fail(core.ErrSecretsUnavailable)`；调用 `Fail(nil)` 恢复存储。
