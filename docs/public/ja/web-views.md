---
title: Web ビュー、動画、カメラ
description: アプリ内で Web ページを表示し、動画を再生し、カメラをプレビューする。
group: コアコンセプト
order: 25
---

## Web ビュー

`core.WebView` は Web ページか HTML を表示します。

```go
core.WebView{Source: core.WebSource{Src: "https://nsgo.dev"}, Style: core.Style{FlexGrow: 1}}
```

- `core.Ref` を付けると `Load`、`Reload`、`GoBack`、`GoForward`、`Evaluate` を呼べます。
- `OnNavigationStateChange` は URL、タイトル、履歴を報告します。
- `UserAgent` はユーザーエージェントを置き換え、`UserAgentSuffix` は末尾に追加します。
- `InjectedJavaScriptBeforeContent` はページ自身のスクリプトより先にスクリプトを実行します。
- 最初のフレームから `DisplayNone` の下にあるビューは作られず、初めて表示されるまで何も読み込みません。開かれないタブが Web プロセスを消費しないためです。先に読み込むには、その `Ref` の `Reload` を呼びます。後から隠したビューは動き続けます。Linux ではページは必ず表示されるまで待ちます。
- `RunInBackground` は、非表示のウィンドウの中など、ビューが見えていない間もページを動かし続けます（macOS 14、iOS 17 以降）。設定しないと WebKit は、最後に表示されてから数分後、一度も表示されていなければ読み込みの数秒後に、タイマーも含めてページを停止します。設定してもタイマーはブラウザのバックグラウンドタブのように遅くなり、iOS はバックグラウンドのアプリ全体を停止します。Windows、Linux、Android、Web は、見えていないことを理由にページを停止しません。

tvOS とミニプログラムには Web ビューがありません。そこでは `cx.Env().HasWebView()` が false で、ビューは `OnError` でエラーを報告します。それらのターゲットでは別のものを表示してください。

### 権限と制限

- **カメラとマイク**：`Media` を `core.WebCamera`、`core.WebMicrophone` またはその両方にし、`nsgo.yaml` で権限を宣言します（[権限](permissions.md)）。Web では別サイトのページだけが取り込めます。HTML はオリジンなしで読み込まれるため取り込めません。
- **ポインターロック**：macOS、Windows、Linux、Web では、ゲームや 3D ビューアのために、ページがブラウザと同じようにクリック後にポインターをロックでき、Escape で解除されます。Mac App Store 向けビルド（`nsgo build -channel store`）と iOS は拒否します。WebKit では非公開 API でしか許可できず、App Review で却下されることがあるためです。Android の Web ビューも拒否します。
- **ページが読み込めるもの**：`Subresources` はスクリプト、画像、リクエストを制限します。自分で書いていない HTML には `&core.WebSubresources{Schemes: []string{"data"}}` など。
- **ページが移動できる先**：`AllowNavigation` は 1 つのビューを `[]string{"example.com", "*.example.com"}` のようなホストに制限します。対象はソース、`Ref.Load`、トップレベルで移動するページです。`Access` のあるスコープでは、スコープが許可するホストを狭めるだけで広げることはありません。空のリストはすべての Web ページを拒否します。リストにないベース URL は HTML から外れ、`WebViewCapabilities().FilterNavigation` が false のターゲット（Web）では、リストが `"*"` でない限り URL ソースは `core.ErrWebRestrictionUnsupported` で安全側に失敗します。
- **ポップアップ**：`OnOpenWindow` が新しいウィンドウの要求を受け取ります。URL を自分で開くか無視します。
- **全画面**：ページと `allow="fullscreen"` を持つフレームは、ブラウザと同じように要素を全画面にでき、`OnFullScreenChange` が開始と終了をアプリに伝えます。macOS と iOS は要素を専用のウィンドウに表示します。Windows と Linux ではアプリのウィンドウが全画面になりますが、要素はビューの中だけを埋めるので、終了するまでビューをウィンドウ全体に広げてください。Android では要素がアクティビティのウィンドウを覆い、システムバーは隠れます。戻る操作かビューを非表示にすると終了します。埋め込む側のアプリにコードは不要です。
- **ダウンロード**：`OnDownload` はアプリのデータフォルダにファイルを保存します。なければダウンロードは取り消されます。
- **音**：`Muted` はページを消音します。
- **スマートフォン表示**：`Mobile` はデスクトップでページをスマートフォンのように表示します。
- **開発者ツール**：`nsgo build` のリリースビルド以外では、エンジンの開発者ツールでページを開けます。macOS 13.3 と iOS 16.4 以降は Safari の「開発」メニュー、Windows と Linux はページの右クリックメニューの「検証」、Android は `chrome://inspect` です。テスター向けなど、リリースビルドでも許可するには `Inspectable` を設定します。

## 動画

`core.Video` はプラットフォームのプレーヤーでファイルや URL を再生します。

```go
core.Video{Source: "https://video.example/clip.mp4", Controls: true}
```

- `Paused`、`Rate`、`Muted` で再生を制御し、`Func` 形はシグナルに従います。`OnPlay` と `OnPause` は組み込みコントロールの操作を報告するので、状態を同期させてください。
- `OnLoad` は再生速度を変えられるかなどの `VideoInfo` を返します。
- `Headers` は Android、Apple プラットフォーム、Linux で `Referer` などの HTTP ヘッダーを送ります。
- `AudioSource` は Apple プラットフォームで別ファイルの音声を再生します。
- 透過動画：Apple プラットフォームではアルファ付き HEVC、Linux と対応ブラウザではアルファ付き VP9 WebM。アルファを保てないときは `OnError` に `core.MediaErrorAlphaUnsupported` の `*core.MediaError` が届きます。

Linux では動画に GStreamer のプラグインが必要で、速度変更には `scaletempo`、HTTP には `souphttpsrc` が必要です。

## カメラのプレビュー

`core.CameraPreview` は macOS でカメラのライブ映像をレイアウトの中に表示します。

```go
core.CameraPreview{
    Mirrored: true,
    Style:    core.Style{Width: core.Pt(160), Height: core.Pt(160), CornerRadius: 80},
    OnError:  func(err error) { log.Print(err) },
}
```

- `Device` は `cx.Env().Cameras()` から 1 台を選び、空なら既定のカメラです。
- 初回表示時にカメラの権限を求めるので、`apple.info` に `NSCameraUsageDescription` が必要です。拒否されると `OnError` に `core.CodeDenied` が届きます。
- `cx.Env().CanPreviewCamera()` でプラットフォームが対応しているかわかります。
