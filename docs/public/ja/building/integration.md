---
title: システム統合
description: ログイン時の起動、書類とリンクを開く、共有の受け取り、QuickLook のプレビュー、App Clips。
group: ビルドとリリース
order: 82
---

## ログイン時の起動

`desktop.SetLaunchAtLogin(cx, on)` はログイン時にアプリを起動し、`desktop.LaunchAtLogin(cx, done)` で設定を読みます。`desktop.LaunchedAtLogin(cx)` は今回の起動がログインからかを返すので、隠して起動できます。Flatpak はポータルでユーザーに尋ねます。Snap は自動起動のファイルを自分で宣言します。

```yaml
apps:
  app:
    command: bin/app
    autostart: app.desktop
```

Flatpak は既定では設定を読めません。`desktop.LaunchAtLogin` は今回の起動中にポータルが最後に返した答えを返し、再起動後はアプリが設定し直すまで false を返します。アプリの外での変更も含めてシステムの状態を読むには、自分用にコピーした `flatpak/<id>.yml` の `finish-args` に自動起動のフォルダを加えます。元のファイルはビルドのたびに書き直されます。

```yaml
finish-args:
  - --filesystem=xdg-config/autostart:ro
```

`nsgo build` が書き出す `.flatpak` にはこの権限がありません。ユーザーは `flatpak override --user --filesystem=xdg-config/autostart:ro <id>` で許可できます。

## ファイルの種類

`file_types` は、macOS、Windows、Linux、iOS、Android、HarmonyOS でアプリが開ける書類を登録します。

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

アプリはすでに動いているときも含めて `desktop.OnOpenFiles` で受け取ります。

```go
desktop.OnOpenFiles(cx, func(paths []string) { open(paths[0]) })
```

- Windows と Linux では、起動引数のファイルパスが開かれます。`nsgo.LaunchFiles(parse)` で、コマンドラインアプリはどの引数がファイルかを自分で決められます。
- iOS、Android、HarmonyOS は書類を一時ファイルにコピーします。残すには `cx.DataDir()` に移してください。
- Android は拡張子ではなくメディアタイプでアプリを選ぶため、独自の拡張子を登録したアプリは、種類が不明なすべてのファイルで候補に表示されます。避けるには `platforms` を `android` なしで指定してください。
- `desktop.AddRecentFile` は「最近使った項目」とジャンプリストに加えます。
- `desktop.SetDockMenu` は Dock かタスクバーのアイコンに操作を設定します。
- `desktop.SetAppIcon` は実行中のアプリのアイコンを Dock やウィンドウのタスクバーボタンで差し替え、`nil` でパッケージのアイコンに戻します。アプリの終了までしか続かないので起動時に設定し直してください。Linux では `desktop.CanSetAppIcon` が false です。

## リンク

`url_schemes` は `myapp://settings` のようなアプリのリンクを与えます。

```yaml
url_schemes: [myapp]
# app_links: [links.example.com]  # HTTPS hosts for the full app
```

```go
desktop.OnOpenLinks(cx, func(links []string) { show(links[0]) })
```

- スマートフォンでは `mobile.OnOpenLinks` を使います。
- こうしたリンクは誰でも書けます。確かめ、何かを変える前にユーザーに尋ねてください。
- `xcrun simctl openurl booted myapp://settings` や `adb shell am start -a android.intent.action.VIEW -d myapp://settings`、テストでは `app.OpenLinks` で試せます。
- `app_links` は iOS のユニバーサルリンクの HTTPS ホストを並べます。各ホストはアプリを示す `apple-app-site-association` ファイルを配信する必要があります（[Apple のガイド](https://developer.apple.com/documentation/xcode/supporting-associated-domains)）。
- `mobile.OpenedURL(cx)` はアプリを開いたリンクを読みます。

## Android App Links

同じ `app_links` で HTTPS のリンクを Android アプリで開きます。

```yaml
app_links: [example.com, shop.example.com]
```

パスを付けた項目はそのパスだけを、末尾に `*` を付けるとそれで始まるすべてのパスを受け取ります：`example.com/invite`、`example.com/orders/*`。iOS ではホストの `apple-app-site-association` ファイルがパスを決めます。

各ホストは、アプリの ID と証明書のフィンガープリントを書いた `/.well-known/assetlinks.json` を配信します（[Android のガイド](https://developer.android.com/training/app-links/verify-applinks)）。

## Android での共有の受け取り

共有シートから受け付ける種類を並べ、[`mobile.OnShared`](../services.md#リンクとファイルを開く) で受け取ります。

```yaml
android:
  share_types: [text/plain, 'image/*', application/pdf]
```

## iOS での共有の受け取り

`build` は共有された内容を保存する共有拡張を加え、アプリは次に開いたとき `mobile.OnShared` で受け取ります。

```yaml
apple:
  share_types: [public.url, public.plain-text, public.image, com.adobe.pdf]
  # app_group: group.com.example.app  # defaults to group.<id>
sign:
  # share_profile: assets/Share.mobileprovision
```

- IPA では、プロファイルで `<id>` と `<id>.share` に同じ App Group を与えます。
- iOS は共有拡張がアプリを開くことを許しません。`share_open_app: true` は非公開の方法でそれを行い、App Review で却下されることがあります。
- 拡張の文言は[翻訳](../localization.md#nsgo-自身の文言)できます。

## QuickLook のプレビュー

macOS では、Finder がアプリの書類を NSGo のビューでプレビューし、サムネイルを作れます。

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

プレビューのパッケージは `nsgo.RunQuickLook(Preview)` を呼んでファイルのパスを受け取り、サムネイルのパッケージは `nsgo.RunQuickLookThumbnail(Thumbnail)` を呼んでパスとサイズを受け取ります。どちらもサンドボックスで動き、そのファイルだけを読めます。サムネイルは GPU のビュー、動画、Web ページを描けません。

## App Clips

App Clip は iOS アプリの小さな一部で、インストールなしでリンク、コード、NFC タグから動きます。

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

- `mobile.OpenedURL` は開いたリンクを読み、`mobile.IsAppClip` はコードが App Clip として動いているかを返します。
- App Clip は最大 15 MB（iOS 17 以降でリンクからだけ開くなら 100 MB）で、`ui` を使うと約 11 MB です。
- `nsgo dev -target ios_simulator -clip https://example.com/order?table=12` で単独で動かします。
- App Clips には有料の Apple Developer チームが必要です。App Store には `sign.clip_profile` で署名します。
- `mobile.ShowAppClipOverlay` で完全なアプリを勧めます。

完全なアプリにデータを渡すには App Group を共有します。両者は同じ `cx.DataDir()` と `cx.Storage()` を使います。

```yaml
apple:
  app_group: group.dev.example.hello
```

`examples/appclip` を参照してください。

## ウィジェットとライブアクティビティ

`build` と `dev` は Xcode の Swift コンパイラでウィジェット拡張をコンパイルします。IPA では `<id>` と `<id>.widgets` に同じ App Group を与え、拡張に `sign.widgets_profile` で署名します。Android では追加の手順は不要です。[ウィジェット](../widgets.md)と[ライブアクティビティ](../live-activities.md)を参照してください。
