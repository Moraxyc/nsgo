---
title: ウィンドウとパネル
description: デスクトップのウィンドウ、パネル、トレイアイコンを開いて配置し、グローバルショートカットを割り当て、ディスプレイを読む。
group: プラットフォーム機能
order: 63
---

## ウィンドウのアプリ

`nsgo.Run(Root)` は 1 つのウィンドウを表示します。ウィンドウ、パネル、トレイアイコンを自分で開くには、代わりにアプリの関数を渡します。それは一度だけ実行され、開いたものはそのシグナルを共有します。

```go
func main() { nsgo.Run(App) }

func App(app *core.Scope) {
	nsgo.SetMainView(app, Root)
	desktop.NewTray(app, desktop.TrayOptions{Title: "Timer"})
}
```

`nsgo.Run(App, nsgo.StartHidden())` はトレイアプリ向けにメインウィンドウを隠して開き、`app.MainWindow().Show()` で表示します。macOS、Windows、Linux で動きます。

## サイズと配置

- `desktop.SetWindowConstraints` はサイズを制限し、サイズ変更、最小化、最大化を止められます。
- `desktop.SetWindowFrame` はウィンドウを移動・サイズ変更し、`desktop.Frame` で読みます。Wayland は自分で配置するので `desktop.CanPlaceWindows` を確かめてください。
- `desktop.SetMaximized` で最大化し、`nsgo.WindowMaximized()` でメインウィンドウを最大化して開きます。
- `desktop.SetWindowLevel` はウィンドウを最前面に浮かせ（`WindowLevelScreenSaver` ならスクリーンショット用オーバーレイのように他のアプリが開いたメニューよりも上に）、`desktop.SetWindowWorkspaces` はタイマーのようにすべてのワークスペースに出します。
- `WindowOptions.Parent` は親と一緒に閉じる子ウィンドウを作ります。

メインウィンドウをユーザーが離れた位置で開き直すには、フレームを保存し、ウィンドウが出る前に戻します。

```go
func App(app *core.Scope) {
	frame := core.NewPersisted(app, "window.frame", core.WindowFrame{}, core.PersistOptions{})
	desktop.SetMainWindowFrame(app, core.Untracked(app, frame.Get))
	nsgo.SetMainView(app, func(cx *core.Scope) core.Node {
		cx.Effect(func() {
			if f := desktop.Frame(cx); f.Width > 0 {
				_ = frame.Set(f)
			}
		})
		return Root(cx)
	})
}
```

サイズ変更はレイアウトを最大 16 ミリ秒待つので、その処理は短くしてください。

## タイトルバー

既定のタイトルバーは内容の上端の色を取り、なじみます。`desktop.TitleBarSystem` はシステムの不透明なバーを保ちます。

`desktop.TitleBarHidden` はゲームや没入型アプリのためにタイトルバーを消し、ウィンドウのボタンは残します。自分のバーに `Desktop.WindowDrag` を付ければウィンドウを動かせます。

```go
nsgo.Run(App, nsgo.WindowTitleBar(core.TitleBarHidden, 40))
```

`desktop.TitleBar` はバーの高さとウィンドウのボタンの位置を読みます。メニューバーがなければ、Windows と Linux では Alt か F10 でアプリケーションメニューが開きます。

## 透明なウィンドウ

`desktop.WindowOptions{Transparent: true}`（または `nsgo.WindowTransparent()`）は背景を描かず、アプリが何も描かないところにデスクトップが見えます。デスクトップペット向けです。`NoShadow` で影を消し、`SkipTaskbar` でタスクバーに出しません。`desktop.CanMakeWindowsTransparent` で対応状況がわかります。

## クリックを通すウィンドウ

`desktop.SetWindowPointerEvents` はポインタを下のウィンドウに通します。HUD のようにすべて通す `WindowPointerNone` と、デスクトップペットの周りのように何も描いていないところだけ通す `WindowPointerPainted` です。

```go
desktop.OpenPanel(cx, desktop.PanelOptions{Width: 600, Height: 400, PointerEvents: desktop.WindowPointerPainted}, Pet)
```

`Image` とコントロールのない `Video` の `HitTestAlpha` は、macOS、Windows、Linux で透明なピクセルと、収めた画像の周りの余白にポインタを通します。ポインタを受け取らないウィンドウには、ショートカットやトレイアイコンなど戻る手段を用意してください。

## 画面収録から外す

`WindowOptions` か `PanelOptions` の `ExcludeFromCapture: true` は、録画の操作部やパスワード入力のように、ウィンドウをスクリーンショット、録画、画面共有から外します。`desktop.CanExcludeWindowsFromCapture` で対応状況がわかります（macOS と Windows 10 2004 以降）。

## パネル

`desktop.OpenPanel` はほかのウィンドウの上に枠なしのウィンドウを開き、ショートカットやトレイアイコンから表示します。

```go
lookup := desktop.OpenPanel(cx, desktop.PanelOptions{Width: 380, Height: 520, Transparent: true, FitContent: true, HideOnBlur: true}, Card)
desktop.RegisterHotKey(cx, "alt+space", lookup.Toggle)
```

- `Transparent` のパネルは描いたものだけを表示するので、カードの角丸と影だけが見えます。`FitContent` はパネルを内容の大きさにします。
- `HideOnBlur` はフォーカスを失うと隠し、`NoActivate` はキーボードを元の場所に残します。
- macOS では、背景のマテリアルが透明なパネルの後ろのデスクトップをすりガラスにします。

```go
desktop.OpenPanel(cx, desktop.PanelOptions{Width: 320, Height: 64, Transparent: true}, func(cx *core.Scope) core.Node {
	return core.View{
		Style: core.Style{CornerRadius: 16, BackdropFilters: []core.Filter{core.Blur(30)}},
		IOS:   core.IOSViewProps{BackdropMaterial: core.BackdropThin},
	}
})
```

- `Dock` は入力メソッドの候補のようにパネルを画面の端に置きます。

```go
panel := desktop.OpenPanel(cx, desktop.PanelOptions{
	Width: 320, Height: 80, NoActivate: true,
	Dock: desktop.PanelDock{Edge: core.PlaceBottom, Margin: 12},
}, Candidates)
panel.OnPlacementError(cx, func(err error) { /* offer another presentation */ })
panel.Show()
```

ウィンドウ、パネル、トレイは渡したスコープに属するので、アプリのスコープを渡せば、開いたボタンが消えても残ります。

## トレイアイコン

`desktop.NewTray` はメニューバーか通知領域に、`Menu`、`OnClick`、`Panel` を持つアイコンを加えます。`TrayOptions.View` は動くアイコンを描き、`Title` は macOS で横に文字を表示します。

macOS は入りきらないアイコンを隠します。`tray.Visible()` で見えるかどうかがわかるので、アプリは代わりに自分の操作部を表示できます。

```go
tray := desktop.NewTray(app, desktop.TrayOptions{Title: "0:42"})
controls := desktop.OpenPanel(app, desktop.PanelOptions{Width: 160, Height: 44, NoActivate: true}, recordingControls)
app.Effect(func() {
	if tray.Visible() {
		controls.Hide()
	} else {
		controls.Show()
	}
})
```

## グローバルショートカット

`desktop.RegisterHotKey` はどのアプリが前面にあっても効くショートカットを割り当てます。`State` でシステムが受け付けたかがわかるので、ショートカットの設定で別のものを求められます。

```go
shortcut := desktop.RegisterHotKey(cx, "alt+space", launcher.Toggle)
warning := core.Text{ContentFunc: func() string {
	if shortcut.State() == desktop.HotKeyTaken {
		return "Another app uses Alt+Space"
	}
	return ""
}}
```

## ポインタとアイドル時間

- `desktop.CursorPoint` はアプリの外でもポインタの位置を読みます。
- `desktop.IdleTime` はユーザーが最後にキーボードやマウスに触れてからの時間を返し、`desktop.WatchIdle` はチャットアプリの離席状態のように、離れたときと戻ったときに呼ばれます。

スマートフォンと Web では使えません。ほとんどの Wayland コンポジタでは `desktop.WatchIdle` だけが使えるので、`desktop.CanWatchIdle` と `desktop.CanReadIdleTime` を確かめてください。

## フルスクリーン

`desktop.SetFullScreen(cx, true, displayID)` はディスプレイを埋め、`false` で抜けます。Web では押下時に呼んでください。`cx.Env().FullScreen()` で状態を追います。

## ディスプレイ

`cx.Env().Display()` はウィンドウのあるディスプレイを、`cx.Env().Displays()` はすべてのディスプレイを、リフレッシュレートと HDR 対応とともに返します。

GPU ビューは `gpu.ViewProps.ColorSpace` で HDR サーフェスを要求できます。`gpu.ColorSpaceExtendedLinearSRGB` の 1.0 は、Apple プラットフォームでは SDR の白ですが、HDR モードの Windows ディスプレイでは 80 ニトです。そのため、UI の色のように 1.0 を SDR の白とするリニア色には `SurfaceSDRWhiteScale` を掛けます。

```go
OnFrame: func(f *gpu.Frame) {
	// The fragment shader multiplies its linear output by this uniform.
	uniforms.SDRWhite = f.Device().SurfaceSDRWhiteScale()
	draw(f, uniforms)
},
```

この値は SDR の明るさ設定、HDR の切り替え、ディスプレイ間のウィンドウ移動に追従します。そのとき `OnDemand` のビューは 1 フレームを描画します。`OnFrame` を使わずに描画するビューは `OnSDRWhiteScaleChange` で描き直します。ほかの色空間では常に 1 で、HDR が使えないときに戻る sRGB も同じです（`Device.SurfaceColorSpace`）。
