---
title: Kode native
description: Panggil API sistem, kirim pustaka, dan tampilkan view native di setiap platform.
group: Perangkat bantu
order: 58
---

Sebelum menulis kode platform, periksa [layanan platform](services.md) NSGo dan cari pustaka Go murni. Sisanya masuk ke file yang di-build untuk setiap target:

| Target | Panggilan sistem | Pustaka Anda sendiri | View Anda sendiri (`core.Native`) |
| --- | --- | --- | --- |
| macOS, iOS, tvOS | purego dan paket `objc`-nya | dylib atau framework di [`nsgo-natives.yaml`](native-libraries.md) | `NSView` atau `UIView` |
| Windows | `syscall`, COM | DLL di `nsgo-natives.yaml` | Jendela anak |
| Linux | purego | `.so` di `nsgo-natives.yaml` | `GtkWidget` |
| Android | Lewat kelas Java | Java di [`android.classes`](building/configuration.md#kelas-native-android) | Kelas `View` |
| Web | `syscall/js`; modul host halaman | JavaScript yang diimpor modul host | Elemen DOM |
| Terminal | Go murni | — | `core.TerminalRenderer` |
| HarmonyOS, watchOS, mini program | Hanya Go murni | — | — |

Untuk hal yang tidak bisa dilakukan semua cara di atas, seperti entri manifest yang tidak biasa, taruh aplikasi di [proyek native milik Anda](#proyek-native-di-sekitar-aplikasi).

## Go murni

Pustaka Go yang hanya memakai paket Go murni bisa di-build untuk setiap target, jadi utamakan itu untuk protokol, format file, dan codec. Aturan platform tetap berlaku: akses jaringan lokal butuh [izin](permissions.md#jaringan-lokal) di iOS dan macOS, dan Android butuh kelas Java untuk kunci multicast Wi-Fi.

## Kode platform

Taruh kode setiap platform di file yang dipilih build tag-nya, seperti `cast_darwin.go` dan `cast_windows.go`, di balik satu API Go. Kode aplikasi di-build tanpa cgo secara bawaan; bila library atau binding C membutuhkannya, aktifkan per target dengan [`build.cgo`](building/configuration.md#flag-tag-dan-flag-linker) di `nsgo.yaml`.

API khusus thread utama masuk ke komponen native: daftarkan dengan `nsgo.Run(root, nsgo.Component(name, factory))` dan tampilkan dengan `core.Native`. `Props` sampai ke `SetProp`, `Ref.Command` sampai ke `Command`, dan `NativeContext.Emit` sampai ke `OnEvent`. File [`components_*.go`](https://github.com/nsgo-dev/nsgo/tree/main/examples/gallery) di galeri membangun slider di setiap platform.

```go
core.Native{
	Component: "cast",
	Ref:       ref, // ref.Command("search", nil)
	Props:     map[string]any{"renderer": url},
	OnEvent:   func(name string, data any) { /* "found", … */ },
	Style:     core.Style{Width: core.Pt(0), Height: core.Pt(0)},
}
```

Komponen yang kontrolnya sendiri mengambil fokus keyboard, seperti kolom teks, mengimplementasikan `core.NativeFocuser`. Dengan `Focusable`, Tab mencapai elemen, dan `Focus` menerima `core.NativeFocusForward`, `NativeFocusBackward`, atau `NativeFocusProgrammatic` serta melaporkan apakah ia memfokuskan kontrolnya sendiri. Elemen tetap memegang `OnFocus` sampai fokus meninggalkan view komponen, saat `Blur` berjalan; kontrol pertama dan terakhirnya meneruskan fokus dengan `NativeContext.FocusNext` dan `FocusPrevious`. macOS, Windows, Linux, iOS, Android, web, dan terminal merutekannya. tvOS menyerahkan perpindahan fokus ke mesin fokus remote UIKit (`UIFocusSystem`) alih-alih urutan Tab, sehingga `NativeFocuser` dan `FocusNext`/`FocusPrevious` tidak berjalan di sana: setel `Focusable` agar remote memfokuskan elemen itu sendiri, atau biarkan tidak disetel bila subview UIKit milik komponen harus menerima fokus remote secara langsung. HarmonyOS, watchOS, dan mini program tidak menghosting komponen native kustom dan tidak merutekan `NativeFocuser`.

### Handle jendela

`desktop.NativeWindow(cx)` memberi handle sistem jendela begitu ada: `NSWindow` dan nomor jendelanya di macOS, `HWND` di Windows, XID di X11. Wayland, ponsel, dan web tidak punya.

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

### macOS, iOS, dan tvOS

Jangkau Objective-C dengan paket `objc` dari purego:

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

Paket `apple` membantu:

- `apple.NewBlock` membuat blok Objective-C dengan aman; gunakan ini, bukan `objc.NewBlock`.
- `apple.OnMain` menjalankan fungsi di thread utama.
- `apple.WithAutoreleasePool` membungkus panggilan Objective-C dari goroutine.

```go
//go:build darwin

handler := apple.NewBlock(func(_ objc.Block, content, err objc.ID) { /* … */ })
objc.ID(objc.GetClass("SCShareableContent")).Send(sel("getShareableContentWithCompletionHandler:"), handler)
handler.Release() // the framework copied it
apple.OnMain(func() { /* present SCContentSharingPicker */ })
```

Untuk API khusus Swift, build framework yang mengekspor fungsi C dengan `@_cdecl`, deklarasikan di [`nsgo-natives.yaml`](native-libraries.md), dan muat dengan `purego.Dlopen`.

### Windows

Panggil Win32 lewat `syscall.NewLazyDLL`, dan COM lewat vtable. View native adalah jendela anak.

```go
//go:build windows

var (
	user32         = syscall.NewLazyDLL("user32.dll")
	createWindowEx = user32.NewProc("CreateWindowExW")
)
```

### Linux

Muat pustaka dengan `purego.Dlopen`. View native adalah `GtkWidget`.

```go
//go:build linux && !android

gtk, err := purego.Dlopen("libgtk-4.so.1", purego.RTLD_NOW|purego.RTLD_GLOBAL)
purego.RegisterLibFunc(&gtkScaleNewWithRange, gtk, "gtk_scale_new_with_range")
```

### Android

Go tidak bisa memanggil Java secara langsung. Tulis subkelas `View`; runtime membangunnya dan komponen Go menamainya:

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

- Prop memanggil setter yang sesuai: `renderer` memanggil `setRenderer`.
- `ref.Command("search", []any{5.0})` memanggil `search`.
- Setiap `setOn…Listener` mengirim callback-nya ke `OnEvent`.
- Dengan `Focusable` diatur, komponen Go dapat mengimplementasikan `core.NativeFocuser` dan memanggil `NativeContext.FocusNext` / `FocusPrevious`, atau view Java itu sendiri dapat mengimplementasikan `dev.oneo.nsgo.NsgoFocusable`: `focus(int)` menerima `View.FOCUS_FORWARD`, `FOCUS_BACKWARD` atau 0 dan mengembalikan apakah kontrolnya sendiri mengambil fokus, `blur()` berjalan saat fokus meninggalkan view-nya, dan kontrol pertama serta terakhirnya meneruskan fokus dengan `NsgoView.focusPrevious(this)` dan `NsgoView.focusNext(this)`.

Kompilasi kelas menjadi `.dex` atau JAR DEX dengan D8 dan daftarkan di `nsgo.yaml`:

```yaml
android:
  classes: [java/cast.jar]
```

Lihat [contoh native Android](https://github.com/nsgo-dev/nsgo/tree/main/examples/android-native).

### Web

`syscall/js` menjangkau browser, dan view native adalah elemen DOM. JavaScript Anda sendiri masuk ke modul yang dinamai `web.host` ([Penyematan](embedding.md#web)).

```go
//go:build js && wasm && !nsgoharmony && !nsgominiprogram

el := js.Global().Get("document").Call("createElement", "input")
```

### Terminal

Daftarkan komponen terminal dengan `nsgo.Component` di bawah build tag `nsgotui`. Implementasikan `core.TerminalRenderer` pada komponen (atau kembalikan dari `View`) untuk menggambar sel ke `*core.TerminalGrid` dengan `Set` dan `Write`; nama di bawah `nsgo/` dicadangkan. Implementasikan `core.NativeFocuser` dan setel `Focusable` untuk ikut dalam fokus Tab dan meneruskan fokus dengan `NativeContext.FocusNext` dan `FocusPrevious`.

### HarmonyOS, watchOS, dan mini program

Hanya Go murni: target ini tidak menerima komponen native kustom atau pustaka, sehingga `core.NativeFocuser` dan `NativeContext.FocusNext`/`FocusPrevious` tidak berlaku (mini program melaporkan `errors.ErrUnsupported` lewat `Native.OnError`, dan host ArkTS bawaan HarmonyOS hanya merender `core.TabBar` bawaan).

## Proyek native di sekitar aplikasi

Saat aplikasi butuh sesuatu yang tidak bisa dideklarasikan build mandiri, build dengan `-embed` dan taruh di proyek Xcode, Gradle, atau Go, atau di halaman web. Host dan aplikasi berkomunikasi lewat [kanal host](embedding.md#kanal-host): `cx.CallHost`, `cx.PostHost`, dan `cx.OnHostEvent`. Lihat [Penyematan](embedding.md).
