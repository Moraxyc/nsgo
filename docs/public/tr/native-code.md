---
title: Yerel kod
description: Her platformda sistem API'lerini çağırın, kitaplık dağıtın ve yerel görünümler gösterin.
group: Araç zinciri
order: 58
---

Platform kodu yazmadan önce NSGo'nun [platform servislerine](services.md) bakın ve saf Go bir kitaplık arayın. Geriye kalan, her hedef için derlenen dosyalara gider:

| Hedef | Sistem çağrıları | Kendi kitaplığınız | Kendi görünümünüz (`core.Native`) |
| --- | --- | --- | --- |
| macOS, iOS, tvOS | purego ve `objc` paketi | [`nsgo-natives.yaml`](native-libraries.md) içinde bir dylib veya framework | Bir `NSView` veya `UIView` |
| Windows | `syscall`, COM | `nsgo-natives.yaml` içinde bir DLL | Bir alt pencere |
| Linux | purego | `nsgo-natives.yaml` içinde bir `.so` | Bir `GtkWidget` |
| Android | Bir Java sınıfı aracılığıyla | [`android.classes`](building/configuration.md#android-yerel-sınıfları) içinde Java | Bir `View` sınıfı |
| Web | `syscall/js`; sayfanın ana makine modülü | Ana makine modülünün içe aktardığı JavaScript | Bir DOM öğesi |
| Terminal | Saf Go | — | Bir `core.TerminalRenderer` |
| HarmonyOS, watchOS, mini programlar | Yalnızca saf Go | — | — |

Bunların hiçbirinin yapamadığı şeyler için, örneğin olağandışı bir manifest girdisi, uygulamayı [kendi yerel projenize](#uygulamanın-etrafında-yerel-bir-proje) koyun.

## Saf Go

Yalnızca saf Go paketleri kullanan bir Go kitaplığı her hedef için derlenir; bu yüzden protokoller, dosya biçimleri ve codec'ler için böyle bir kitaplığı tercih edin. Platform kuralları yine geçerlidir: yerel ağ erişimi iOS ve macOS'ta [izin](permissions.md#yerel-ağ) gerektirir; Android ise Wi-Fi çoklu yayın kilidi için bir Java sınıfı gerektirir.

## Platform kodu

Her platformun kodunu, derleme etiketlerinin seçtiği `cast_darwin.go` ve `cast_windows.go` gibi dosyalara, tek bir Go API'sinin arkasına koyun. Uygulama kodu varsayılan olarak cgo olmadan derlenir; bir C kitaplığı ya da bağlaması gerektiriyorsa `nsgo.yaml` içindeki [`build.cgo`](building/configuration.md#bayraklar-etiketler-ve-bağlayıcı-bayrakları) ile hedef başına açın.

Yalnızca ana iş parçacığına ait API'ler yerel bir bileşene gider: onu `nsgo.Run(root, nsgo.Component(name, factory))` ile kaydedin ve `core.Native` ile gösterin. `Props` `SetProp`'a, `Ref.Command` `Command`'a ve `NativeContext.Emit` `OnEvent`'e ulaşır. Galerinin [`components_*.go`](https://github.com/nsgo-dev/nsgo/tree/main/examples/gallery) dosyaları her platformda bir kaydırıcı oluşturur.

```go
core.Native{
	Component: "cast",
	Ref:       ref, // ref.Command("search", nil)
	Props:     map[string]any{"renderer": url},
	OnEvent:   func(name string, data any) { /* "found", … */ },
	Style:     core.Style{Width: core.Pt(0), Height: core.Pt(0)},
}
```

Metin alanı gibi kendi denetimleri klavye odağını alan bir bileşen `core.NativeFocuser` uygular. `Focusable` ayarlandığında Tab öğeye ulaşır; `Focus`, `core.NativeFocusForward`, `NativeFocusBackward` veya `NativeFocusProgrammatic` alır ve kendi denetimlerinden birine odak verip vermediğini bildirir. Odak bileşenin görünümlerinden çıkana kadar öğe `OnFocus` durumunu korur, çıkınca `Blur` çalışır; ilk ve son denetimler odağı `NativeContext.FocusNext` ve `FocusPrevious` ile devreder. macOS, Windows, Linux, iOS, Android, web ve terminaller bunu yönlendirir. tvOS odak hareketini bir Tab sırası yerine UIKit'in kumanda odak motoruna (`UIFocusSystem`) bırakır; bu yüzden `NativeFocuser` ile `FocusNext`/`FocusPrevious` orada çalışmaz: kumandanın öğenin kendisine odaklanması için `Focusable` ayarlayın, bileşenin kendi UIKit alt görünümlerinin doğrudan kumanda odağını alması gerekiyorsa ayarlamayın. HarmonyOS, watchOS ve mini programlar özel yerel bileşen barındırmaz ve `NativeFocuser` yönlendirmez.

### Bir pencerenin tanıtıcısı

`desktop.NativeWindow(cx)`, pencere var olduğunda onun sistem tanıtıcısını verir: macOS'ta bir `NSWindow` ve pencere numarası, Windows'ta bir `HWND`, X11'de bir XID. Wayland, telefonlar ve web'de yoktur.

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

### macOS, iOS ve tvOS

Objective-C'ye purego'nun `objc` paketiyle ulaşın:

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

`apple` paketi yardımcı olur:

- `apple.NewBlock`, Objective-C bloklarını güvenle oluşturur; `objc.NewBlock` yerine bunu kullanın.
- `apple.OnMain` bir fonksiyonu ana iş parçacığında çalıştırır.
- `apple.WithAutoreleasePool`, bir goroutine'den gelen Objective-C çağrılarını sarar.

```go
//go:build darwin

handler := apple.NewBlock(func(_ objc.Block, content, err objc.ID) { /* … */ })
objc.ID(objc.GetClass("SCShareableContent")).Send(sel("getShareableContentWithCompletionHandler:"), handler)
handler.Release() // the framework copied it
apple.OnMain(func() { /* present SCContentSharingPicker */ })
```

Yalnızca Swift'te olan API'ler için `@_cdecl` ile C fonksiyonları dışa aktaran bir framework derleyin, onu [`nsgo-natives.yaml`](native-libraries.md) içinde bildirin ve `purego.Dlopen` ile yükleyin.

### Windows

Win32'yi `syscall.NewLazyDLL` ile, COM'u vtable'larla çağırın. Yerel bir görünüm bir alt penceredir.

```go
//go:build windows

var (
	user32         = syscall.NewLazyDLL("user32.dll")
	createWindowEx = user32.NewProc("CreateWindowExW")
)
```

### Linux

Kitaplıkları `purego.Dlopen` ile yükleyin. Yerel bir görünüm bir `GtkWidget`'tır.

```go
//go:build linux && !android

gtk, err := purego.Dlopen("libgtk-4.so.1", purego.RTLD_NOW|purego.RTLD_GLOBAL)
purego.RegisterLibFunc(&gtkScaleNewWithRange, gtk, "gtk_scale_new_with_range")
```

### Android

Go doğrudan Java çağıramaz. Bir `View` alt sınıfı yazın; çalışma zamanı onu oluşturur, Go bileşeni de adını verir:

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

- Bir özellik eşleşen setter'ı çağırır: `renderer`, `setRenderer`'ı çağırır.
- `ref.Command("search", []any{5.0})`, `search`'ü çağırır.
- Her `setOn…Listener` geri çağrılarını `OnEvent`'e iletir.
- `Focusable` ayarlıyken Go bileşeni `core.NativeFocuser` uygulayıp `NativeContext.FocusNext` / `FocusPrevious` çağırabilir ya da Java view'ın kendisi `dev.oneo.nsgo.NsgoFocusable` uygulayabilir: `focus(int)` `View.FOCUS_FORWARD`, `FOCUS_BACKWARD` veya 0 alır ve odağı kendi denetimlerinden birinin alıp almadığını döndürür, odak view'larından ayrılınca `blur()` çalışır, ilk ve son denetimleri odağı `NsgoView.focusPrevious(this)` ve `NsgoView.focusNext(this)` ile devreder.

Sınıfı D8 ile bir `.dex` veya DEX JAR olarak derleyin ve `nsgo.yaml`'da listeleyin:

```yaml
android:
  classes: [java/cast.jar]
```

[Android yerel örneğine](https://github.com/nsgo-dev/nsgo/tree/main/examples/android-native) bakın.

### Web

`syscall/js` tarayıcıya ulaşır ve yerel bir görünüm bir DOM öğesidir. Kendi JavaScript'iniz `web.host`'un adlandırdığı modüle gider ([Gömme](embedding.md#web)).

```go
//go:build js && wasm && !nsgoharmony && !nsgominiprogram

el := js.Global().Get("document").Call("createElement", "input")
```

### Terminal

`nsgotui` derleme etiketi altında `nsgo.Component` ile bir terminal bileşeni kaydedin. `*core.TerminalGrid` içine `Set` ve `Write` ile hücre çizmek için bileşende `core.TerminalRenderer` uygulayın (veya `View` içinden döndürün); `nsgo/` altındaki adlar ayrılmıştır. Tab odağına katılmak ve `NativeContext.FocusNext` ile `FocusPrevious` kullanarak odağı devretmek için `core.NativeFocuser` uygulayın ve `Focusable` ayarlayın.

### HarmonyOS, watchOS ve mini programlar

Yalnızca saf Go: bu hedefler özel yerel bileşen veya kitaplık almaz, bu nedenle `core.NativeFocuser` ile `NativeContext.FocusNext`/`FocusPrevious` geçerli değildir (mini programlar `Native.OnError` üzerinden `errors.ErrUnsupported` bildirir, HarmonyOS'un önceden derlenmiş ArkTS ana makinesi ise yalnızca yerleşik `core.TabBar` bileşenini çizer).

## Uygulamanın etrafında yerel bir proje

Uygulama, bağımsız bir derlemenin bildiremeyeceği bir şeye ihtiyaç duyduğunda onu `-embed` ile derleyin ve bir Xcode, Gradle veya Go projesine ya da bir web sayfasına koyun. Ana makine ve uygulama [ana makine kanalı](embedding.md#ana-makine-kanalı) üzerinden konuşur: `cx.CallHost`, `cx.PostHost` ve `cx.OnHostEvent`. [Gömme](embedding.md) bölümüne bakın.
