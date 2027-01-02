---
title: ファイルとストレージ
description: ファイルと写真を選んで保存し、同梱のアセットを読み、データを保存し、クラウドで同期し、秘密を保管する。
group: プラットフォーム機能
order: 65
---

## 写真とファイル

`cx.PickImages` はシステムの写真ピッカーを表示します。

```go
cx.PickImages(core.PickOptions{Limit: 1, MaxDimension: 2048}, func(files []core.PickedFile) {
	if len(files) == 1 {
		avatar.Set(files[0].Data)
	}
})
```

- `cx.TakePhoto` はカメラを開き、`cx.Env().CanTakePhoto` でカメラの有無がわかります。
- `cx.ScanCode` は QR コードやバーコードを読み取ります。読んだテキストは信頼できない入力として扱ってください。`NSCameraUsageDescription` と Android の `CAMERA` 権限が必要です。
- `cx.PickFiles` はファイルを、`cx.PickDirectories` はフォルダを選び、`cx.SaveFile` は保存ダイアログを表示します。`SaveOptions.Accept` で書き込む前に保存先を拒否できます。
- `Multiple` を設定すると、`PickFiles`、`PickMedia`、`PickDirectories` は `Limit` を設定しない限り、ユーザーが選んだものをすべて返します。`PickImages` はすべての画像をメモリに保持するため、`Limit` で変えない限り `core.MaxPicked`（100）枚までです。多くのシステムダイアログでは上限より多く選べます。その場合は `done` が先頭の分を受け取る前に、`OnOverLimit` が選ばれた総数を知らせます。HarmonyOS の 500、ミニプログラムの 100 のように、独自の上限を持つシステムのピッカーもあります。
- `PickDirectoriesOptions.Persist` は起動をまたいでフォルダへのアクセスを保ちます。`Token` を保存し、あとで `cx.OpenDirectory` で開き直します。
- `PickDirectoriesOptions.Write` を付けると、`Directory` の `Create`、`Mkdir`、`Rename`、`Remove` でフォルダに書き込めます。フォルダに `Path` がない Android でも使えますが、アプリの goroutine の外で呼び、名前の変更は同じフォルダ内に限られます。`Write` がなければ `fs.ErrPermission` で失敗し、Web ではフォルダに書き込めません。
- Android では、クラウド上のファイルなど、提供元がサイズを示さないファイルがフォルダに含まれることがあります。その `fs.FileInfo` の `Size()` は -1 で、0 になるのは空のファイルだけです。そのようなファイルは合計に含めないか、合計なしで進捗を表示します。
- `cx.PickScreenColor` は画面のどこからでも色を取ります。

テストでは `app.PickImages`、`app.PickFiles` などがシステムの UI の代わりにピッカーに答えます。

### 写真の保存

`mobile.SavePhoto` は iOS と Android で画像を写真ライブラリに加えます。iOS には `NSPhotoLibraryAddUsageDescription` が必要です。デスクトップでは `cx.SaveFile` を使ってください。

### 同梱のアセット

`resources/` のファイルはアプリと一緒に出荷されます。`cx.ReadAsset("asset:maps/level.bin", done)` で読み、ファイルがなければ `core.ErrAssetNotFound` です。

ドットファイルや `*.pem`、`credentials.json` のような認証情報らしいファイルはパッケージ時に拒否されます。安全なものは明示的に並べます。

```yaml
build:
  allow_resources:
    - resources/.well-known/
    - resources/certs/public-ca.pem
```

## ストレージ

`cx.Storage()` は端末上にキーごとに文字列を保存します。

```go
store := cx.Storage()
if tab, ok := store.GetItem("tab"); ok {
	selected.Set(tab)
}
if err := store.SetItem("tab", "library"); err != nil {
	log.Printf("settings could not be saved: %v", err)
}
```

- 読み取りは変化に従います。値によってストレージが割り当て（既定 5 MiB）を超えて増える場合、`SetItem` は失敗します。
- `cx.DataDir()` と `cx.CacheDir()` には大きなファイルを、`cx.LogsDir()` にはログを置きます。
- Web のストレージは `localStorage` です。もっと保存するには [`web.storage: indexeddb`](web.md#web-ストレージ) を設定します。
- ストレージは暗号化されません。トークンは[秘密](#秘密)に入れてください。

### ユーザーのフォルダ

`desktop.UserDir` はデスクトップで書類、ダウンロード、デスクトップ、ピクチャ、ミュージック、ビデオのフォルダを返します。ほかでは失敗するので、ピッカーで尋ねてください。

```go
dir, err := desktop.UserDir(cx, desktop.DownloadsDir)
if err != nil {
	dir = cx.DataDir()
}
```

### クラッシュレポート

リリースビルドはクラッシュの記録を残します。`cx.CrashReports()` は次回起動時にそれを一覧し、`Open()` で読み、`Acknowledge()` で消します。

## ディスクの空き容量

`cx.DiskSpace` は全体と空きの容量を報告します。Apple のビルドでは `apple.privacy.accessed_apis` に理由を宣言する必要があります（[Apple の承認済みの理由](https://developer.apple.com/documentation/bundleresources/app-privacy-configuration/nsprivacyaccessedapitypes/nsprivacyaccessedapitype)）。

## クラウドストレージ

`cloud` パッケージは、Apple プラットフォームでは iCloud、Android では Play ゲームの保存済みゲームで、小さな項目とファイルをデバイス間で同期します。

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

`nsgo.yaml` で iCloud を有効にします。署名のプロファイルが許可している必要があります。

```yaml
cloud:
  kv_store: true
  containers:
    - iCloud.com.example.myapp
```

Windows、Linux、Web のようにバックエンドがなければ、呼び出しは `cloud.ErrUnavailable` を返します。Steam では Auto-Cloud がコードなしで `cx.DataDir()` を同期します。

## 秘密

`cx.Secrets()` はトークンやパスワードをシステムの安全な保存場所に保管します。待たされることがあるので、ゴルーチンで呼んでください。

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

| プラットフォーム | シークレットの保存場所 |
| --- | --- |
| macOS | ログインキーチェーンの汎用パスワード。`kSecAttrService` がサービス、`kSecAttrAccount` がアカウント |
| iOS、tvOS、watchOS | キーチェーンの汎用パスワード。方式は同じ |
| Windows | 資格情報マネージャーの汎用資格情報で、ターゲットは `service/account`、最大 2560 バイト |
| Linux | `service` と `account` 属性を持つ Secret Service（GNOME Keyring、KWallet）のアイテム。セッションで何も動いていない場合や既定のキーリングがない場合は利用不可 |
| Android | Android Keystore の AES キーで暗号化し、アプリのプライベートファイル内、バックアップ対象外に保存。読み取りでは、`expo-secure-store` が `SecureStore` の `SharedPreferences` に暗号化して保存した値にもフォールバック |
| WeChat ミニプログラム | プラットフォームによる暗号化ストレージ（`encrypt: true` を付けた `wx.setStorage` / `wx.getStorage`、基礎ライブラリ 2.21.3 以上）。それより古い基礎ライブラリでは利用不可 |
| Web、その他のミニプログラム | 利用不可（`core.ErrSecretsUnavailable`）。ブラウザーには OS が保護するクライアント側のシークレットストアがなく（Web のセッションはサーバーが設定する `HttpOnly` Cookie に保持してください）、QQ、Alipay、Douyin のミニプログラムには暗号化ストレージがありません |

ほかのフレームワークから移行する場合は、`Service` と（Apple では）`AccessGroup` を設定すると、それが書いた項目を読めます。

```go
s := cx.Secrets()
s.Service = "app:no-auth" // the service an earlier build used
s.Accessible = core.SecretAfterFirstUnlockThisDeviceOnly
err := s.Set("refresh-token", token)
```

テストは秘密をメモリの `app.Secrets` に保持します。
