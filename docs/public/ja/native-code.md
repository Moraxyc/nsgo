---
title: ネイティブコード
description: 各プラットフォームでシステム API を呼び、ライブラリを同梱し、ネイティブのビューを表示する。
group: ツールチェーン
order: 58
---

プラットフォームのコードを書く前に、NSGo の[プラットフォームサービス](services.md)と純粋な Go のライブラリを探してください。残ったものはターゲットごとにビルドされるファイルに書きます。

| ターゲット | システム呼び出し | 独自のライブラリ | 独自のビュー（`core.Native`） |
| --- | --- | --- | --- |
| macOS、iOS、tvOS | purego とその `objc` パッケージ | [`nsgo-natives.yaml`](native-libraries.md) に宣言した dylib またはフレームワーク | `NSView` または `UIView` |
| Windows | `syscall`、COM | `nsgo-natives.yaml` に宣言した DLL | 子ウィンドウ |
| Linux | purego | `nsgo-natives.yaml` に宣言した `.so` | `GtkWidget` |
| Android | Java クラス経由 | [`android.classes`](building/configuration.md#android-ネイティブクラス) の Java | `View` クラス |
| Web | `syscall/js`、ページのホストモジュール | ホストモジュールが読み込む JavaScript | DOM 要素 |
| ターミナル | 純粋な Go | — | `core.TerminalRenderer` |
| HarmonyOS、watchOS、ミニプログラム | 純粋な Go のみ | — | — |

どれでもできないこと（特殊なマニフェストの項目など）は、アプリを[自分のネイティブプロジェクト](#アプリを包むネイティブプロジェクト)に入れます。

## 純粋な Go

純粋な Go のパッケージだけを使うライブラリはすべてのターゲットでビルドできるので、プロトコル、ファイル形式、コーデックには純粋な Go のライブラリを選んでください。プラットフォームの規則は残ります。iOS と macOS でのローカルネットワークには[権限](permissions.md#ローカルネットワーク)が、Android の Wi-Fi マルチキャストロックには Java クラスが必要です。

## プラットフォームのコード

各プラットフォームのコードは、`cast_darwin.go` や `cast_windows.go` のようにビルドタグで選ばれるファイルに置き、1 つの Go API の裏に隠します。アプリのコードは既定で cgo なしでビルドされます。C ライブラリやバインディングが必要なときは、`nsgo.yaml` の [`build.cgo`](building/configuration.md#フラグタグリンカフラグ) でターゲットごとに有効にします。

メインスレッド専用の API はネイティブコンポーネントに入れます。`nsgo.Run(root, nsgo.Component(name, factory))` で登録し、`core.Native` で表示します。`Props` は `SetProp` に、`Ref.Command` は `Command` に、`NativeContext.Emit` は `OnEvent` に届きます。ギャラリーの [`components_*.go`](https://github.com/nsgo-dev/nsgo/tree/main/examples/gallery) は各プラットフォームで同じスライダーを作っています。

```go
core.Native{
	Component: "cast",
	Ref:       ref, // ref.Command("search", nil)
	Props:     map[string]any{"renderer": url},
	OnEvent:   func(name string, data any) { /* "found", … */ },
	Style:     core.Style{Width: core.Pt(0), Height: core.Pt(0)},
}
```

テキストフィールドなど、独自のコントロールがキーボードフォーカスを受け取るコンポーネントは `core.NativeFocuser` を実装します。`Focusable` を設定すると Tab が要素に届き、`Focus` は `core.NativeFocusForward`、`NativeFocusBackward`、`NativeFocusProgrammatic` のいずれかを受け取り、自分のコントロールにフォーカスしたかを返します。フォーカスがコンポーネントのビューを離れるまで要素は `OnFocus` の状態を保ち、離れると `Blur` が呼ばれます。最初と最後のコントロールは `NativeContext.FocusNext` と `FocusPrevious` でフォーカスを渡します。macOS、Windows、Linux、iOS、Android、Web、ターミナルがこれに対応します。tvOS は Tab 順序ではなく UIKit のリモコン向けフォーカスエンジン（`UIFocusSystem`）がフォーカスを移動するため、`NativeFocuser` と `FocusNext`/`FocusPrevious` は動作しません。リモコンで要素自体にフォーカスを当てるには `Focusable` を設定し、コンポーネント自身の UIKit サブビューに直接フォーカスを当てたい場合は設定しないでください。HarmonyOS、watchOS、ミニプログラムはカスタムのネイティブコンポーネントをホストせず、`NativeFocuser` もルーティングしません。

### ウィンドウのハンドル

`desktop.NativeWindow(cx)` はウィンドウができるとそのシステムのハンドルを返します。macOS では `NSWindow` とウィンドウ番号、Windows では `HWND`、X11 では XID です。Wayland、スマートフォン、Web にはありません。

```go
cx.Effect(func() {
	h, ok := desktop.NativeWindow(cx) // or w.NativeHandle() for a window the app opened
	if !ok {
		return // not created yet, closed, or no handle on this platform
	}
	switch h.Kind {
	case desktop.NativeHandleAppKit:
		excluded = append(excluded, uint32(h.Handle)) // a CGWindowID for SCContentFilter
	case desktop.NativeHandleWin32:
		hwnd = h.Handle // for IGraphicsCaptureItemInterop.CreateForWindow
	case desktop.NativeHandleX11:
		parent = fmt.Sprintf("x11:%x", h.Handle) // an XDG portal's parent_window
	}
})
```

### macOS、iOS、tvOS

purego の `objc` パッケージで Objective-C を呼びます。

```go
//go:build darwin

import "github.com/ebitengine/purego/objc"

var sel = objc.RegisterName

func newLabel(cx *core.NativeContext) core.NativeComponent {
	view := objc.ID(objc.GetClass("UILabel")).Send(sel("new")) // NSTextField on macOS
	cx.SetSize(core.Size{Width: 220, Height: 28})
	return &label{view: view, cx: cx} // View returns view
}
```

`apple` パッケージが手助けします。

- `apple.NewBlock` は Objective-C のブロックを安全に作ります。`objc.NewBlock` ではなくこちらを使ってください。
- `apple.OnMain` はメインスレッドで関数を実行します。
- `apple.WithAutoreleasePool` はゴルーチンからの Objective-C 呼び出しを包みます。

```go
//go:build darwin

handler := apple.NewBlock(func(_ objc.Block, content, err objc.ID) { /* … */ })
objc.ID(objc.GetClass("SCShareableContent")).Send(sel("getShareableContentWithCompletionHandler:"), handler)
handler.Release() // the framework copied it
apple.OnMain(func() { /* present SCContentSharingPicker */ })
```

Swift でしか使えない API には、`@_cdecl` で C 関数を公開するフレームワークを作り、[`nsgo-natives.yaml`](native-libraries.md) で宣言し、`purego.Dlopen` で読み込みます。

### Windows

Win32 は `syscall.NewLazyDLL` で、COM は vtable で呼びます。ネイティブのビューは子ウィンドウです。

```go
//go:build windows

var (
	user32         = syscall.NewLazyDLL("user32.dll")
	createWindowEx = user32.NewProc("CreateWindowExW")
)
```

### Linux

`purego.Dlopen` でライブラリを読み込みます。ネイティブのビューは `GtkWidget` です。

```go
//go:build linux && !android

gtk, err := purego.Dlopen("libgtk-4.so.1", purego.RTLD_NOW|purego.RTLD_GLOBAL)
purego.RegisterLibFunc(&gtkScaleNewWithRange, gtk, "gtk_scale_new_with_range")
```

### Android

Go は Java を直接呼べません。`View` のサブクラスを書くと、ランタイムがそれを作り、Go のコンポーネントがクラス名を返します。

```java
package com.example.cast;

public final class CastView extends android.view.View {
	public interface OnFoundListener { void onFound(String location); }

	public CastView(android.content.Context context) { super(context); }

	public void setOnFoundListener(OnFoundListener l) { /* keep it, call it */ }
	public void setRenderer(String location) { /* a prop */ }
	public void search(double seconds) { /* a command */ }
}
```

```go
//go:build android

type castView struct{}

func (castView) View() any           { return "com.example.cast.CastView" }
func (castView) SetProp(string, any) {}
func (castView) Command(string, any) {}
func (castView) Close()              {}
```

- プロパティは対応する setter を呼びます：`renderer` は `setRenderer` を呼びます。
- `ref.Command("search", []any{5.0})` は `search` を呼びます。
- 各 `setOn…Listener` はコールバックを `OnEvent` に届けます。
- `Focusable` を設定すると、Go コンポーネントは `core.NativeFocuser` を実装して `NativeContext.FocusNext` / `FocusPrevious` を呼ぶことができ、Java ビュー自体も `dev.oneo.nsgo.NsgoFocusable` を実装できます。`focus(int)` は `View.FOCUS_FORWARD`、`FOCUS_BACKWARD` または 0 を受け取り、自分のコントロールがフォーカスを取ったかを返します。フォーカスがそのビューを離れると `blur()` が呼ばれ、最初と最後のコントロールは `NsgoView.focusPrevious(this)` と `NsgoView.focusNext(this)` でフォーカスを渡します。

クラスを D8 で `.dex` か DEX JAR にコンパイルし、`nsgo.yaml` に書きます。

```yaml
android:
  classes: [java/cast.jar]
```

[Android のネイティブの例](https://github.com/nsgo-dev/nsgo/tree/main/examples/android-native)を参照してください。

### Web

`syscall/js` でブラウザを呼び、ネイティブのビューは DOM 要素です。自分の JavaScript は `web.host` で指定するモジュールに書きます（[埋め込み](embedding.md#web)）。

```go
//go:build js && wasm && !nsgoharmony && !nsgominiprogram

el := js.Global().Get("document").Call("createElement", "input")
```

### ターミナル

`nsgotui` ビルドタグの下で `nsgo.Component` を使ってターミナルコンポーネントを登録します。コンポーネントに `core.TerminalRenderer` を実装する（または `View` から返す）と、`Set` と `Write` で `*core.TerminalGrid` にセルを描画できます。`nsgo/` 以下の名前は予約されています。`core.NativeFocuser` を実装して `Focusable` を設定すると、Tab フォーカスに参加し `NativeContext.FocusNext` と `FocusPrevious` でフォーカスを渡せます。

### HarmonyOS、watchOS、ミニプログラム

純粋な Go だけです。これらのターゲットはカスタムのネイティブコンポーネントやライブラリを受け付けないため、`core.NativeFocuser` と `NativeContext.FocusNext`/`FocusPrevious` は適用されません（ミニプログラムは `Native.OnError` で `errors.ErrUnsupported` を返し、HarmonyOS のビルド済み ArkTS ホストは組み込みの `core.TabBar` のみを描画します）。

## アプリを包むネイティブプロジェクト

スタンドアロンのビルドでは宣言できないものが必要なら、`-embed` でビルドし、Xcode、Gradle、Go のプロジェクトや Web ページに入れます。ホストとアプリは[ホストチャネル](embedding.md#ホストチャネル)、つまり `cx.CallHost`、`cx.PostHost`、`cx.OnHostEvent` でやり取りします。[埋め込み](embedding.md)を参照してください。
