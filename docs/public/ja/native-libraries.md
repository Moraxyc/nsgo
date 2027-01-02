---
title: ネイティブライブラリ
description: ビルド済みの共有ライブラリと Apple のフレームワークを Go パッケージと一緒に配布する。
group: ツールチェーン
order: 59
---

purego でネイティブライブラリを読み込む Go パッケージは、ディレクトリに `nsgo-natives.yaml` を置いてそれを同梱します。アプリがパッケージをインポートすると、NSGo がファイルを検証、署名、パッケージ化します。アプリ作者は何もする必要がありません。

macOS、Windows、Linux、Android arm64 向けのビルドでは cgo が既定で無効です。cgo が無効なターゲットでは、`nsgo build` と `nsgo check` は、アプリのモジュールからインポートするパッケージも含め、アプリのパッケージでの cgo の使用を拒否し、依存パッケージが cgo ファイルなしでビルドされる場合は警告し、動作しないことがわかっているスタブは拒否します。`nsgo add` も追加予定のパッケージとその依存パッケージを同様に検査します。cgo なしで SQLite を使うなら、`github.com/mattn/go-sqlite3` の代わりに `github.com/ncruces/go-sqlite3` を、GORM にはその `gormlite` ダイアレクターを使います。アプリが本当に cgo を必要とする場合（SQLCipher や C/Objective-C のバインディングなど）は、`nsgo.yaml` の [`build.cgo`](building/configuration.md#フラグタグリンカフラグ) でターゲットごとに有効にします。cgo ビルドがリンクする C の共有ライブラリを NSGo が自動でパッケージに入れることはなく、未宣言の非システム共有ライブラリをバイナリがリンクしている場合は `nsgo build` と `nsgo package` がエラーで停止します。静的にリンクするか `nsgo-natives.yaml` で宣言し、Linux パッケージは `linux` に書きます。

## ライブラリの宣言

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

- パッケージがビルドされるすべてのターゲットを並べ、`[]` は何も不要という意味です。
- 各ライブラリは `name`、パッケージ内の `path` か https の `url`、`sha256`、そしてアプリの告知に載る `licenses` を持ちます。
- `macos_universal` は 2 つの macOS の項目を `lipo` で結合します。
- Android、HarmonyOS、watchOS、Web、ミニプログラムはこのファイルから何もパッケージしません。

## パッケージと読み込み

| ターゲット | ライブラリの場所 |
| --- | --- |
| macOS | `<app>.app/Contents/Frameworks` |
| Windows、Linux、ターミナル | 実行ファイルの横 |
| iOS と tvOS | `<app>.app/Frameworks/<Name>.framework/<Name>` |

ライブラリは実行ファイルからの相対でそのフォルダから読み込みます。依存する他のライブラリも宣言してください。

## iOS と tvOS のフレームワーク

フレームワークは対象プラットフォーム向けの arm64 の動的ライブラリで、最低 OS がアプリのもの以下、インストール名が `@rpath/<Name>.framework/<Name>` である必要があります。NSGo が `Info.plist` を書き、アプリと一緒に署名します。`nsgo build -embed` はまだフレームワークを運べません。

## Linux のパッケージ

`linux` はアプリの `.deb` と Arch のパッケージが依存・推奨するシステムのパッケージを指定します。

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

## vendor 時にファイルを残す

マニフェストとライセンスを埋め込み、`go mod vendor` に残させます。

```go
import "embed"

//go:embed nsgo-natives.yaml licenses/*
var _ embed.FS
```
