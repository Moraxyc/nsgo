---
title: 公開とアップデート
description: GitHub と itch.io で公開し、チャンネルと段階的配信でアプリを自動更新する。
group: ビルドとリリース
order: 86
---

## GitHub での公開

デスクトップのビルドは `dist/releases` に `install.sh` と `install.ps1` を書きます。これらは `release.github` の GitHub リポジトリ（または Git のリモート `origin`）からインストールします。リリースのファイルをアップロードします。

```sh
gh release create v1.2.0 dist/releases/*.*
```

ユーザーは 1 行でインストール・更新でき、ビルドがその行を表示します。

```sh
curl -fsSL https://github.com/me/hello/releases/latest/download/install.sh | sh    # macOS and Linux
```

```powershell
irm https://github.com/me/hello/releases/latest/download/install.ps1 | iex         # Windows
```

スクリプトはチェックサムを確かめてから、ディスクイメージ、Linux のパッケージマネージャ、サイレントな Windows インストーラを使います。`HELLO_VERSION=1.1.0`（アプリ名の大文字）でリリースを選べます。スクリプトは `build.targets` のすべてのデスクトップシステムに対応するので、複数のマシンが `-target` で分担してビルドするときは、どれか 1 台のスクリプトをアップロードします。

## itch.io での公開

```yaml
itch:
  project: example/my-game
  channels:
    macos_arm64: osx-arm64-beta
```

`BUTLER_API_KEY` を設定したら、ビルドしてアップロードします。

```sh
nsgo build -channel none -installers=false -target web,macos_arm64
nsgo publish itch -target web,macos_arm64
```

最初の Web のアップロードのあと、itch.io でゲームの種類を HTML にします（[Butler](https://itch.io/docs/butler/pushing.html)）。

## アップデート

`updates` で、アプリを各プラットフォームのやり方で自動更新させます。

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

1. `nsgo keygen`（耐量子の ML-DSA-65 と Ed25519 の鍵ペアには `nsgo keygen -hybrid`）を実行します。公開鍵は `updates.key` としてコミットし、秘密鍵は CI のシークレットなど、リリースをビルドする場所の `NSGO_UPDATES_KEY` に置きます。
2. `NSGO_UPDATES_KEY` がある場合、直接配布のビルドはインストーラに署名し、全ターゲットのパッケージをまとめて署名したマニフェスト `nsgo-update.yaml` を書き出します。Linux、Windows、macOS、Android はこのファイルを読みます。さらに、NSGo 0.6 でビルドしたコピーが更新に使うフィード `appcast-<target>.xml` も書きます。ユーザーの移行が済んだら `legacy_appcasts: false` にしてください。インストーラと一緒にアップロードしてください。インストーラや APK を置き換えると、そのターゲットの古いフィードとチェックサムが削除されます。Windows の各チャネルは同名のインストーラを使うため、別々の出力先でビルドしてください。
3. `-release-notes notes.md` で[リリースノート](#リリースノート)を加えます。更新の案内に表示されます。

| プラットフォーム | 更新の仕方 |
| --- | --- |
| macOS | アプリが新しいディスクイメージをダウンロードして検証し、中のアプリが同じチームの署名であることを確かめ、終了時に自分自身を置き換えます。アプリのメニューに「アップデートを確認…」が付きます。ユーザーが書き込めないフォルダにあるなど置き換えられないアプリは、リリースのページを開きます |
| Windows | アプリが新しいセットアップをダウンロードして検証し、再起動時にサイレントで実行します。ポータブル版は実行ファイルを置き換えます |
| Linux、Android | アプリがパッケージをダウンロードして検証し、ユーザーの同意のうえインストールします |
| iOS | App Store が更新します |
| Web | `updater.Check` が新しいバージョンへの再読み込みを勧めます |

### 直接配布するリリースの確認

フィードの統合やファイルのアップロードの前に、`direct` リリースを 1 件ずつオフラインで確認します。`updates.key` でインストーラーの署名を検証し、URL と SHA-256 チェックサムを照合します。`nsgo-update.yaml` の署名と各パッケージのサイズも検証します。ファイルまたは署名が欠けていると失敗します。

`-json` を指定すると、フラグやプロジェクト設定が無効な場合も、`passed: false` と `errors` を含むレポートが標準出力に書き込まれます。

```sh
nsgo publish preflight updates -target macos_universal,windows_x64 -channel direct -installers \
  -version 1.2.0 -build-number 12 -previous-build 11 -json
```

`nsgo build` で上書きした値を使います。`-name`、`-id`、`-output`、`-release-channel` も指定した場合は同じ値にします。既定では `build.targets` のうち appcast を生成するターゲットを確認します。`-target` で明示したターゲットは、同じコマンドの `-skip-installers` で対象 OS を除外しない限り必須です。除外されたターゲットは `skipped` に表示されます。確認対象がなければ失敗します。`-previous-build` を指定すると、ビルド番号（未設定の場合はバージョン）が上がっていることも確認します。

ビルド時と同じ `-phased-rollout` を渡すと配信間隔を確認できます。全員への即時配信を必須にするには `-phased-rollout 0` を指定します。`-manifest feed/nsgo-update.yaml` を指定すると、リリース自身のマニフェストではなく[フィード](#複数のリリースチャンネルのフィード)内のリリースを確認します。

### 他の場所でビルドしたパッケージに署名する

`nsgo sign updates` は、Nix でのビルドなど `nsgo build` 以外で作ったパッケージ用に `nsgo-update.yaml` を書き出し、`NSGO_UPDATES_KEY` の鍵で署名します。

```sh
nsgo sign updates -o dist/nsgo-update.yaml -version 1.2.0 -build-number 12 \
  linux_x64=dist/hello.deb windows_x64:exe=dist/hello.exe
```

- パッケージはマニフェストと同じフォルダーに置きます。相対パスで記載されるため、フォルダーのミラーがすべてを配信できます。
- 各パッケージの種類はファイル名から決まります。決まらない場合はターゲットの後に指定します: `dmg`、`zip`、`setup`、`exe`、`deb`、`pacman`、`appimage`、`apk`。
- `-o` に既にあるマニフェストが土台になります。指定したターゲットはそのパッケージを置き換え、引数に渡した別のマニフェストはそのターゲットを追加します。別々のマシンで異なるターゲットをビルドした場合に使います。
- `-patch-from previous/nsgo-update.yaml` は、パッケージと同じ場所にある以前のリリースのマニフェストを指定します。AppImage、ポータブル実行ファイル、APK ごとに、そのリリースのパッケージからのパッチを新しいパッケージの横に書き出し（`PACKAGE.from-VERSION.patch`）、マニフェストに載せます。パッチもパッケージと一緒にアップロードしてください。そのパッケージからインストールしたコピーはパッチだけを、ほかのコピーはパッケージ全体をダウンロードします。
- `NSGO_UPDATES_KEY` には空白で区切って複数の秘密鍵を入れられ、それぞれが署名します。別の鍵でもう一度実行するとその署名が加わり、鍵の交換やハイブリッド鍵への移行に使えます。

### 複数のリリースチャンネルのフィード

リリースチャンネルは組み合わせて使う部品です。NSGo は既定のストリーム以外のチャンネルを決めず、ホストする場所も決めません。`nsgo sign feed` はリリースのマニフェストを、各チャンネルの最新リリースを並べた 1 つの署名付きフィードにまとめます。全チャンネル共通のフィードでも、チャンネルごとのフィードでも、どのホストにも置けます。

```sh
nsgo sign feed -o feed/nsgo-update.yaml \
  dist/releases/nsgo-update.yaml=https://example.com/downloads/1.3.0-beta.1/nsgo-update.yaml
```

- 同じチャンネルで同じビルド番号のリリースは、フィード内のものを置き換えます。各チャンネルは最新のリリース（`-keep N` なら N 件）を残し、古いものを外します。ユーザーに提示されるのは常に最新のものだけです。
- `-o` にすでにあるフィードが土台になります。どのマニフェストも `NSGO_UPDATES_KEY` の鍵で署名されている必要があり、結果もその鍵で署名されます。
- `MANIFEST=URL` はそのマニフェストの配信先を示します。パッケージがフィードの隣にない場合は、そこからダウンロードされます。

Linux、Windows、macOS、Android は `updates.feed` の下の `nsgo-update.yaml` を読み、ユーザーのチャンネル、または既定のストリームの最新リリースを選びます。どのチャンネルがあり、どれがどれを含むかは、アプリが[設定します](#実行時に設定する)。

GitHub での配置例です（一例であり決まりではありません）。フィードは `releases/latest/download/` が配信する最新の安定版リリースの隣に置き、プレリリースのパッケージは絶対 URL で指します。

```sh
# プレリリースとして公開したベータ：最新の安定版リリースのフィードに追加する。
gh release download v1.2.0 -p nsgo-update.yaml -D feed
nsgo sign feed -o feed/nsgo-update.yaml \
  dist/releases/nsgo-update.yaml=https://github.com/OWNER/REPO/releases/download/v1.3.0-beta.1/nsgo-update.yaml
gh release upload v1.2.0 feed/nsgo-update.yaml --clobber

# 安定版リリース：アップロード前に、前のフィードを新しいリリースのマニフェストへ引き継ぐ。
gh release download v1.2.0 -p nsgo-update.yaml -D previous
nsgo sign feed -o dist/releases/nsgo-update.yaml \
  previous/nsgo-update.yaml=https://github.com/OWNER/REPO/releases/download/v1.2.0/nsgo-update.yaml
```

### リリースノート

リリースノートは Markdown です。独自のノートがない言語すべてに表示する既定のノートを渡し、続けて各翻訳を[言語タグ](../localization.md)（`zh-Hans` など）付きで渡します:

```sh
nsgo build -release-notes notes.md -release-notes zh-Hans=notes.zh-Hans.md -release-notes ja=notes.ja.md
```

- 4 KB までのノートは `nsgo-update.yaml` の中に置かれます。それより長いものは隣の `nsgo-update-notes-<バージョン>.<言語>.md` に入り、署名済みマニフェストがそれを固定します。マニフェストと一緒にアップロードしてください。各言語のノートは 64 KB までです。
- `nsgo sign updates` も同じ `-release-notes` を受け付けます。
- 以前のリリースを残すフィード（`nsgo sign feed -keep N`）はそのノートも残すので、数リリース遅れているユーザーにも各リリースの変更点が表示されます。
- 更新の案内は、ユーザーのバージョン以降の各リリースのノートを、アプリが表示している言語のプレーンテキストで表示します。

### リリースチャンネルと段階的配信

- `-release-channel beta` は `updater.SetChannel(cx, "beta")` で参加したユーザーにだけリリースを届けます。チャンネルの項目をまとめた `feed` を管理してください。
- `-phased-rollout 24h` は毎日ユーザーの 7 分の 1 ずつ広げ、手動の確認ではすぐに届きます。

### ミラー

Linux、Windows、macOS、Android は `nsgo-update.yaml` とそのパッケージを、まず `updates.mirrors` から読み、最後にフィード自体から読みます。各ミラーは完全な URL の前に付ける https のプレフィックスで、たとえば `https://mirror.example/https://github.com/OWNER/REPO/releases/latest/download/nsgo-update.yaml` のようになります。

- 前回うまくいったソースを最初に試します。1 回の確認はその時間を各ソースに分け、あるソースで止まったダウンロードは次のソースから再開します。
- 何をインストールするかはマニフェストの署名と各パッケージの SHA-256 が決めるので、ミラーは失敗することはあっても更新を書き換えることはできません。アプリがすでに受け入れたものより古いマニフェストは拒否されます。
- `updater.SetMirrors(cx, list)` はリストを置き換えます（ユーザーが選んだソースなど）。`nil` で `nsgo.yaml` のリストに戻ります。`updater.Mirrors(cx)` は現在のリストを返します。
- `github.com/nsgo-dev/nsgo/updater/updatehttp` の `updatehttp.Use(client)` は、これらのリクエストをアプリ自身の `*http.Client`（ユーザーのプロキシを使うものなど）で送ります。アプリが `net/http` をリンクするのはこのときだけです。

### チャンネル

チャンネルは誰がアプリを更新するかを決めます。`-channel` は `updates.channel` を上書きします。

| チャンネル | 用途 | 更新 |
| --- | --- | --- |
| `direct` | GitHub、自分のサイト、Homebrew、winget | アプリが自分で更新 |
| `store` | アプリストアと Flathub | ストアが更新（[ストア用パッケージ](stores.md)） |
| `steam` | Steam | Steam が更新（[デポ](stores.md#steam-デポ)） |
| `none` | Linux ディストリビューションと再パッケージ化する人 | 何もしない |

直接配布のビルドをストアにアップロードしないでください。直接配布のリリースは `dist/releases` に Homebrew の cask と winget のマニフェストも書きます。ストア、Flatpak、Nix、Scoop、TestFlight がインストールしたアプリは、更新をそれらに任せます。

### Linux のコピー

Linux では、アプリは起動時に自分のコピーがどこから来たかを調べ、既定では NSGo が配布したものだけを更新します。

| コピー | 既定 |
| --- | --- |
| ユーザーが書き込めるフォルダーにある AppImage | 自分自身を置き換える |
| `nsgo build` が `direct` 向けに作った `.deb` または Arch パッケージ | apt（なければ dpkg）または pacman で次のバージョンをインストールする。パスワードを尋ねる polkit エージェントがなければページを案内する |
| どのパッケージマネージャーもインストールしていない実行ファイル、または読み取り専用の AppImage | リリースページを案内する |
| それ以外のパッケージ（ディストリビューション、PPA、AUR がビルドしたもの、rpm、Nix、Guix、Homebrew、Flatpak、Snap） | そのパッケージマネージャーに任せる |

`nsgo build` は direct のパッケージのメタデータに印を付けます（`NSGo-Channel: direct`、`xdata = nsgo-channel=direct`）。リリースのファイルから作り直したパッケージには付かないため、パッケージャーは何も変える必要がありません。自分で決めるには、`nsgo.Run` の前にポリシーを設定します。

```go
updater.Configure(updater.Config{Policy: func(o updater.Origin) updater.Action {
	if o.Manager == "pacman" {
		return updater.ActionPackage // AUR のビルドも更新する
	}
	return updater.DefaultPolicy(o)
}})
```

`ActionPackage`、`ActionReplace`、`ActionPage`、`ActionNone` を返し、それぞれパッケージのインストール、AppImage の置き換え、リリースページの案内、何もしないことを表します。

### Windows のコピー

Windows では、セットアップがインストールしたフォルダーにあるコピーは、次のリリースのセットアップを実行します。セットアップはアプリの `OnQuitRequest` ハンドラーが終了を許すとサイレントでインストールし、アプリを再び起動します。ハンドラーが取り消すとアプリは動き続け、セットアップは次にアプリが終了するときにインストールします。`windows.portable: true` を指定すると、ユーザーが置いた場所で実行するための実行ファイル単体 `<name>-<version>-windows-<arch>.exe` もリリースします。

| コピー | 既定の動作 |
| --- | --- |
| ユーザーまたは winget が実行したセットアップでインストールしたもの | 次のセットアップを実行します |
| ユーザーが書き込めるフォルダーのポータブル実行ファイル | 自身を置き換え、古いものを次の起動まで `<name>.exe.old` として残します |
| いずれかが、ユーザーが書き込めないフォルダーにあるもの | リリースのページを案内します |
| Scoop や MSIX パッケージでインストールしたもの、winget がポータブルパッケージとしてインストールしたもの | 更新をそれらに任せます |

ポータブル実行ファイルはライセンス表示を内部に持つので、そのパッケージには他に何も含められません。リソース、ライブラリ、コマンド、`windows.command_line` は使えません。`updater.Origin` はセットアップを `Manager: "setup"`、ポータブル版を `OriginPortable` として報告し、同じ `Policy` で決めます。NSGo が書くマニフェストからセットアップが実行された場合と、winget がポータブルパッケージをインストールした場合、`Manager` は `"winget"` です。Scoop と MSIX では `"Scoop"` と `"MSIX"` になります。macOS では、Homebrew の cask がインストールしたアプリは `Manager: "Homebrew"` の `OriginBundle` で、cask が `auto_updates true` を宣言しているため、ほかのアプリと同じく自身を置き換えます。

### アプリから確認する

- `updater.Check(cx)` はメニュー項目と同じく今すぐ確認し、`updater.CheckInBackground(cx)` は新しいものがあるときだけ知らせ、`updater.CheckDaily(cx)` は 1 日 1 回までです。
- `updater.Status(cx)` は Linux、Windows、macOS、Android でのダウンロードの進み具合を含めて状態を追います。
- `updater.SetAutomaticChecks`、`updater.SetAutomaticDownloads`、`updater.SetChannel` はユーザーの選択を保存します。
- 自動ダウンロード（`updates.automatic_downloads`）が有効なら、バックグラウンドの確認は新しいバージョンを確認なしでダウンロードします。Linux、Windows、macOS はアプリの終了時にインストールし、Android はダウンロード後に提示します。
- `updater.CapabilityOf(cx)` は、ネットワークに問い合わせずにこのコピーの更新方法を返し、Linux、Windows、macOS ではどこから来たか（`Origin`）も返します。

開発ビルドは更新されません。

### 独自の更新 UI

`updater.Check` は NSGo のアラートを表示します。独自の表示にするには、同じ手順を使います。

```go
updater.Find(cx, false, func(u updater.Update) {
	if !u.Found() {
		return
	}
	// u.Version と、実行中のバージョン以降の全リリースである u.Releases のノートを表示する
	if u.Size == 0 {
		cx.OpenURL(u.Page, nil) // このコピーは自分でインストールできない
		return
	}
	updater.Download(cx, u, func(err error) {
		if err == nil {
			updater.InstallOnQuit(cx) // すぐ再起動するなら updater.Install(cx, nil)
		}
	})
})
```

- `Find` に `true` を渡すと、段階的配信も含め自動確認と同じように確認します。ユーザーが NSGo のウィンドウでスキップしたバージョンも見つかるので、`updater.Status(cx).Skipped` は知らせないでください。
- 各リリースの `Notes` は、アプリが表示している言語の Markdown で、なければ既定のノートです。マニフェストの隣のファイルにあるノートは、`updater.LoadNotes(cx, r.Notes, func(markdown string, err error) {…})` が読むまで `Markdown` が空です。`ui.TextView{Markdown: markdown}` で表示できます。
- `updater.Status(cx)` は更新の準備ができる（`PhaseReady`）までダウンロード（`Phase`、`Loaded`、`Total`）を追います。
- `Install` はすぐにインストールして再起動します。`InstallOnQuit` は Linux、Windows、macOS でアプリの終了時にインストールします。Android ではインストーラがユーザーに確認するため `Install` を使います。

### 実行時に設定する

`nsgo.Run` の前に呼ぶ `updater.Configure` は、`nsgo build` が `nsgo.yaml` の `updates` から取る値を置き換えます。`go build` や Nix など別の方法でビルドするアプリや、起動時に決めるアプリのためのものです。

```go
updater.Configure(updater.Config{
	Version:  version, // ビルドで設定した値
	Feed:     "https://example.com/downloads/nsgo-update.yaml",
	Keys:     []string{"mldsa65-ed25519:…"}, // updates.key
	Feeds:    map[string]string{"nightly": "https://example.com/nightly/nsgo-update.yaml"},
	Channels: map[string][]string{"nightly": {"beta", ""}},
	Schedule: &updater.Schedule{Checks: true, Downloads: true},
})
nsgo.Run(app)
```

- 設定したフィールドは `nsgo.yaml` の値を置き換え、ゼロ値なら元の値を保ちます。`Mirrors`、`Target`、`Policy` もあります。
- `nsgo build` 以外で作ったビルドは、フィードを指定すれば自分で更新します。`nsgo dev` は確認しません。
- `Feeds` はチャンネルに専用のマニフェストを与え、`Channels` はあるチャンネルがほかにどのチャンネルを含むかを指定します。指定しないチャンネルは自分のリリースと既定のストリームのリリースを含みます。
- Linux、Windows、macOS、Android が読みます。
