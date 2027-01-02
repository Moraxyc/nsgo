---
title: 実行とデバッグ
description: ホットリロードでどこでもアプリを動かし、エラー、更新、レイアウト、速度を調べる。
group: ツールチェーン
order: 55
---

## 実行

```sh
nsgo dev
```

`dev` はアプリをビルドして開き、保存のたびに再ビルドして再起動します。同じセッションのあいだ、ウィンドウはサイズとフルスクリーン、そして Wayland 以外では位置を保ち、ナビゲーションスタックはページを保ちます。`core.DevKeep` で再起動をまたいでほかの状態も保てます。

`-target` で別の場所で動かし、`-device` でデバイスを選びます。

```sh
nsgo dev -target tui                # terminal cells; diagnostics in .nsgo/tui.log
nsgo dev -target web                # in the browser, at the address it prints, on -port (8080 by default)
nsgo dev -target ios_simulator      # in the iOS simulator
nsgo dev -target ios                # on the connected iPhone, signed by Xcode
nsgo dev -target tvos_simulator     # in the Apple TV simulator
nsgo dev -target watchos_simulator  # in the Apple Watch simulator
nsgo dev -target android            # on a connected device or emulator, over adb
nsgo dev -target miniprogram_wechat # in WeChat DevTools (also _qq, _alipay, _douyin)
```

`-h` ですべてのフラグを表示します。`-host 127.0.0.1` で開発サーバーをネットワークに公開しません。`--` の後の引数は、デスクトップアプリや端末アプリが起動するたびにエンジンのフラグの後に渡されます：`nsgo dev -- notes.md --port 42`。

より速いループ：iOS シミュレータの再ビルドは実行ファイルだけを置き換え、`-target android -android-host` は UI をスマートフォンに表示したまま Go を手元のマシンで動かします。

### サービス

`dev.services` はデータベースや自分のサーバーなどのプロセスをアプリの横で起動し、準備できるまで待ち、`dev` の終了時に止めます。

```yaml
dev:
  services:
    - name: db
      run: docker compose up db              # sh -c, or cmd /C on Windows, in the project's directory
      ready: 127.0.0.1:5432                  # a host:port that accepts TCP, or an http(s) URL answering below 400
    - name: server
      run: go run ./cmd/server
      ready: http://127.0.0.1:8080/healthz
      watch: [api, server, cmd/server]       # restarts this service alone when their Go or YAML files change
  env:
    SERVER_URL: http://localhost:8080
```

- `watch` はファイルが変わるとサービスを再起動します。
- `dev.env` はこのマシン上のアプリの環境変数に加わります。
- `-services=false` で省きます。

## Go デバッガー

[Delve](https://github.com/go-delve/delve/blob/master/Documentation/installation/README.md) を `dlv` として `PATH` に置き、次を実行します。

```sh
nsgo dev -target native -debug
```

Delve が表示したポートにエディタを接続します。VS Code では次のとおりです。

```json
{
  "name": "Attach to NSGo",
  "type": "go",
  "request": "attach",
  "mode": "remote",
  "debugAdapter": "dlv-dap",
  "host": "127.0.0.1",
  "port": 40000
}
```

GoLand では **Go Remote** 構成を使います。再ビルドのたびに接続し直してください。デスクトップで使えます。

## コンポーネントのプレビュー

`nsgopreview` ビルドタグの下に `PreviewXxx` 関数を書きます。

```go
//go:build nsgopreview

package components

import "github.com/nsgo-dev/nsgo/core"

func PreviewEmpty(cx *core.Scope) core.Node {
    return core.Text{Content: "No items"}
}
```

```sh
nsgo dev -preview ./components
nsgo dev -target web -preview ./components
```

表示するプレビュー、言語、ライトかダーク、サイズ、向きを選びます。保存しても選択は保たれます。このタグでプレビューはリリースビルドに入りません。

## エラー

ビルドの失敗やレンダリング中のパニックはアプリの上に表示され、コピーと再ビルドのボタンが出ます。Command+R（ほかでは Control+R）でいつでも再ビルドします。`log.Print` の出力はターミナルに出ます。

`nsgo check` はアプリを検査し、カタログを確認し、不明な静的 Tailwind クラスを警告し、`nsgo.yaml` で宣言された（または `-target` で指定された）ターゲットで未対応または一部対応とされている NSGo API をガードなしで使用している場合にも警告します。意図的な使用には Go のビルドタグ、実行時チェック（`cx.Env().HasWebView()`、`desktop.IsAvailable(cx)`、`cx.Env().OS()`、`runtime.GOOS`、`core.Show` など）、または `// nsgo:allow-capability` コメントでガードしてください。フラグの前に複数のパス（ディレクトリまたは `dir/...` ツリー）を指定すると、同じモジュールに属するものはまとめて、それ以外は順番に検査されます。`-target all` は Mac からすべてのプラットフォームを検査し、`-format json` は進捗行を stderr に残したまま、すべてのエラーと警告を 1 つの JSON ドキュメント（`version`、`ok`、`root`、`errors`、`warnings`、`diagnostics`）として stdout に出力します。

### Apple のパッケージのログ

Apple プラットフォームでは Go のロガーは統合ログに書きます。コンソールでバンドル ID で絞り込むか、次を使います。

```sh
log show --last 10m --predicate 'subsystem == "dev.example.hello"'
```

ログは公開されるので、秘密情報を書かないでください。

### Linux の Web ビュー

Ubuntu 24.04 以降では AppArmor が WebKitGTK のサンドボックスを止めることがあり、Web ビューにプレースホルダーが出ます。ディストリビューションの bubblewrap プロファイル（`bwrap-userns-restrict` など）を使うか、管理者に読み込んでもらいます（[例](https://github.com/nsgo-dev/nsgo/blob/main/.github/workflows/test.yml)）。信頼できるページでのローカル開発に限り、`WEBKIT_DISABLE_SANDBOX_THIS_IS_DANGEROUS=1` でサンドボックスを切れます。

## DevTools

```sh
nsgo dev -devtools
```

DevTools はスマートフォンを含むどのターゲットでもブラウザで開きます。

- **Elements**：ビューのツリー。各ビューのコンポーネント、ソース行、テストのセレクタ、スタイル、ボックスを表示します。**Pick** は押してビューを見つけます。
- **State**：シグナルとその値。編集できます。
- **Profiler**：更新ごとの時間と、それを起こしたコード行。
- **Causal**：どの書き込みがどの計算を実行したか。
- **Recorder**：操作を `nsgotest` のテストにします。
- **Highlight updates** と **Layout**：下の `-highlight` と `-layout` と同じです。

DevTools には `nsgo dev` が表示するアドレスのトークンが必要なので、ネットワーク上のほかの人はアクセスできません。

## 更新

```sh
nsgo dev -highlight
```

`-highlight` は更新が変えたビューを枠で囲み、広すぎる再描画を見つけやすくします。

```sh
nsgo dev -trace
```

`-trace` は更新ごとに、変えたビューと原因になったコード行を表示します。

```text
── commit 12: 40 items, commit 1.65 ms
   after app/market.go:473 ×4, app/market.go:487 ×4, app/market.go:384
   ran 118 bindings, 18 effects, 5 memos
```

1 行が何度も書き込むなら `cx.Batch` でまとめます。`nsgo test -trace` はテストで同じ情報を表示します。

## ランタイムプロファイル

実行中のアプリから CPU、ヒープ、実行トレースを取得します。

```sh
nsgo dev -target android -profile cpu -profile-duration 10s
go tool pprof -top .nsgo/profiles/cpu.pprof
```

`-profile heap` と `-profile trace` も同じで、`go tool pprof` か `go tool trace` で開きます。

## レイアウト

```sh
nsgo dev -layout
nsgo dev -layout=bounds,grid=4
```

`-layout` は各ビューのボーダー、パディング、マージンを描き、`grid` でグリッドを描きます。表示部にウィンドウのサイズが出て、定規で 2 点間を測れます。`Cmd+Option+Shift+L`（`Ctrl+Alt+Shift+L`）で切り替えます。

## 速度

```sh
nsgo dev -fps
nsgo dev -release -fps
```

`-fps` はフレームと更新の時間を表示します。`nsgo build` と同じビルドになる `-release` で測ってください。

起動時間は、最初のフレームが出た時刻から `core.ProcessStart()` を引いて測ります。

## 言語と外観

```sh
nsgo dev -lang zh-Hans
nsgo dev -lang en-XA   # accented and longer, to find untranslated and cut text
nsgo dev -lang ar-XB   # right to left
```

[ローカライズ](localization.md)を参照してください。

## エージェント

```sh
nsgo dev -automation
nsgo dev -target android -automation
nsgo dev -target web -automation
```

`-automation` は AI エージェントが実行中のアプリを人と同じように使えるようにします。ウィンドウの一覧、表示内容の読み取り、押す、入力、スクロール、ドラッグ、スクリーンショットです。エージェントは `nsgo mcp` で MCP 接続します。

```sh
claude mcp add nsgo -- nsgo mcp
```

ビューは[テストのセレクタ](testing.md#テスト)で指定します。`.nsgo/automation.yaml` のトークンを持つこのマシン上のツールだけが接続できます。

### テストを記録する

エージェントは行った操作をテストにできます。最初の画面で `record` し、操作し、`export` で `_test.go` ファイルに書き出します。`nsgo test` はエージェントなしで再生します。

```go
func TestRecorded(t *testing.T) {
	app := nsgotest.StartApp(t, App, nsgotest.Size(1280, 800), nsgotest.PendingAlerts())
	app.Press("id:add")
	app.Type("id:name", "Ada")
	app.WaitFor(`text:"Hello, Ada"`, 5*time.Second)
}
```

### アプリ定義の MCP ツール

`automation.Register` はアプリ独自のツールをエージェントに提供します。

```go
import (
    "context"
    "encoding/json"

    "github.com/nsgo-dev/nsgo/automation"
    "github.com/nsgo-dev/nsgo/core"
)

func registerSceneTool(cx *core.Scope, sceneID *core.Signal[string]) error {
    return automation.Register(cx, automation.Tool{
        Name:        "current_scene",
        Description: "Read the ID of the active scene",
        InputSchema: json.RawMessage(`{"type":"object"}`),
        Handler: func(_ context.Context, _ json.RawMessage) (any, error) {
            return map[string]string{"id": sceneID.Get()}, nil
        },
    })
}
```

結果があとで出る場合は `Start` を使い、`reply` を一度呼びます。

```go
Start: func(ctx context.Context, _ json.RawMessage, reply func(any, error)) {
    cx.Post(func() {
        if ctx.Err() == nil {
            reply(map[string]string{"id": sceneID.Get()}, nil)
        }
    })
},
```

ツールは `dev -automation` とテストにだけ存在します。テストでは `automation.Call` で呼びます。

## すべてのビルドのフラグ

パッケージを含むすべてのビルドは次のフラグを受け付けます。

| フラグ | 効果 |
| --- | --- |
| `--nsgo-fps` | パフォーマンスモニターを表示 |
| `--nsgo-lang=zh-Hans` | 指定した言語で起動 |
| `--nsgo-appearance=dark` | `light`、`dark`、`system` で起動 |
| `--nsgo-os=ios` | Web ビルドを別のプラットフォームとして動かし、そのレイアウトをプレビュー |

```sh
./Hello --nsgo-fps                                   # Windows and Linux
open Hello.app --args --nsgo-fps                     # macOS
xcrun simctl launch booted dev.example.hello --nsgo-fps
adb shell am start -n dev.example.hello/dev.oneo.nsgo.NsgoActivity --ez nsgo-fps true --es nsgo-lang de
```

Web ではクエリに入れます：`?nsgo-fps&nsgo-lang=de`。
