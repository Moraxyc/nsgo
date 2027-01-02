---
title: Pencereler ve paneller
description: Masaüstü pencerelerini, panelleri ve tepsi simgelerini açın ve yerleştirin, genel kısayollar bağlayın ve ekranları okuyun.
group: Platform özellikleri
order: 63
---

## Pencerelerden oluşan bir uygulama

`nsgo.Run(Root)` tek bir pencere gösterir. Pencereleri, panelleri ve tepsi simgelerini kendiniz açmak için bunun yerine uygulamaya ait bir fonksiyon geçirin. Bir kez çalışır ve açtıkları onun sinyallerini paylaşır:

```go
func main() { nsgo.Run(App) }

func App(app *core.Scope) {
	nsgo.SetMainView(app, Root)
	desktop.NewTray(app, desktop.TrayOptions{Title: "Timer"})
}
```

`nsgo.Run(App, nsgo.StartHidden())`, tepsi uygulamaları için ana pencereyi gizli açar; `app.MainWindow().Show()` onu gösterir. Bu macOS, Windows ve Linux'ta çalışır.

## Boyut ve yerleşim

- `desktop.SetWindowConstraints` boyutu sınırlar ve yeniden boyutlandırmayı, simge durumuna küçültmeyi veya büyütmeyi kapatır.
- `desktop.SetWindowFrame` bir pencereyi taşır ve boyutlandırır; `desktop.Frame` onu okur. Wayland pencereleri kendisi yerleştirir, bu yüzden `desktop.CanPlaceWindows`'u kontrol edin.
- `desktop.SetMaximized` büyütür; `nsgo.WindowMaximized()` ana pencereyi bu şekilde açar.
- `desktop.SetWindowLevel` bir pencereyi diğerlerinin üstünde, `WindowLevelScreenSaver` ile ekran görüntüsü katmanının gerektirdiği gibi diğer uygulamaların açık menülerinin de üstünde yüzdürür; `desktop.SetWindowWorkspaces` onu, bir zamanlayıcıda olduğu gibi her çalışma alanında tutar.
- `WindowOptions.Parent`, üst penceresiyle birlikte kapanan bir alt pencere oluşturur.

Ana pencereyi kullanıcının bıraktığı yerde yeniden açmak için çerçevesini kaydedin ve pencere görünmeden önce geri yükleyin:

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

Yeniden boyutlandırma işleyicilerini hızlı tutun: bir yeniden boyutlandırma yerleşiminizi 16 ms'ye kadar bekler.

## Başlık çubukları

Varsayılan başlık çubuğu, içeriğinizin üst kenarındaki rengi alır; böylece kaynaşır. `desktop.TitleBarSystem` sistemin opak çubuğunu korur.

`desktop.TitleBarHidden`, bir oyunun veya sürükleyici bir uygulamanın istediği gibi başlık çubuğunu kaldırır; pencere denetimleri kalır. Pencerenin yine taşınabilmesi için kendi çubuğunuzu `Desktop.WindowDrag` ile işaretleyin:

```go
nsgo.Run(App, nsgo.WindowTitleBar(core.TitleBarHidden, 40))
```

`desktop.TitleBar` çubuğun yüksekliğini ve pencere denetimlerinin yerini okur. Menü çubuğu yoksa Windows ve Linux'ta Alt veya F10 uygulama menüsünü açar.

## Saydam pencereler

`desktop.WindowOptions{Transparent: true}` (veya `nsgo.WindowTransparent()`) arka plan çizmez; böylece uygulamanın hiçbir şey çizmediği yerde masaüstü görünür, bir masaüstü evcil hayvanında olduğu gibi. `NoShadow` gölgeyi kaldırır, `SkipTaskbar` onu görev çubuğunun dışında tutar. `desktop.CanMakeWindowsTransparent` sistemin bunu destekleyip desteklemediğini söyler.

## Tıklamaları geçiren pencereler

`desktop.SetWindowPointerEvents` işaretçiyi alttaki pencerelere geçirir: her yerde `WindowPointerNone`, bir HUD gibi; veya yalnızca hiçbir şeyin çizilmediği yerlerde `WindowPointerPainted`, bir masaüstü evcil hayvanının çevresi gibi:

```go
desktop.OpenPanel(cx, desktop.PanelOptions{Width: 600, Height: 400, PointerEvents: desktop.WindowPointerPainted}, Pet)
```

Bir `Image` veya denetimsiz `Video` için `HitTestAlpha`, macOS, Windows ve Linux'ta işaretçiyi saydam piksellerden ve sığdırılan görüntünün çevresindeki boşluktan geçirir. İşaretçi almayan bir pencere, kısayol veya tepsi simgesi gibi başka bir geri dönüş yoluna ihtiyaç duyar.

## Ekran yakalamalarının dışında kalmak

`WindowOptions` veya `PanelOptions` içindeki `ExcludeFromCapture: true`, bir pencereyi ekran görüntülerinin, kayıtların ve ekran paylaşımının dışında tutar; örneğin bir kaydedicinin denetimleri veya bir parola istemi için. `desktop.CanExcludeWindowsFromCapture` çalışıp çalışmadığını söyler: macOS ve Windows 10 2004 veya sonrasında.

## Paneller

`desktop.OpenPanel`, bir kısayoldan veya tepsi simgesinden gösterilen, diğerlerinin üstünde kenarlıksız bir pencere açar:

```go
lookup := desktop.OpenPanel(cx, desktop.PanelOptions{Width: 380, Height: 520, Transparent: true, FitContent: true, HideOnBlur: true}, Card)
desktop.RegisterHotKey(cx, "alt+space", lookup.Toggle)
```

- `Transparent` paneller yalnızca çizdiğinizi gösterir; böylece yalnızca bir kartın yuvarlak köşeleri ve gölgesi görünür. `FitContent` paneli içeriğine göre boyutlandırır.
- `HideOnBlur` odağı kaybedince onu gizler; `NoActivate` klavyeyi olduğu yerde bırakır.
- macOS'ta bir arka plan malzemesi, saydam bir panelin arkasındaki masaüstünü buzlu gösterir:

```go
desktop.OpenPanel(cx, desktop.PanelOptions{Width: 320, Height: 64, Transparent: true}, func(cx *core.Scope) core.Node {
	return core.View{
		Style: core.Style{CornerRadius: 16, BackdropFilters: []core.Filter{core.Blur(30)}},
		IOS:   core.IOSViewProps{BackdropMaterial: core.BackdropThin},
	}
})
```

- `Dock`, bir giriş yönteminin adayları için olduğu gibi bir paneli ekran kenarında tutar:

```go
panel := desktop.OpenPanel(cx, desktop.PanelOptions{
	Width: 320, Height: 80, NoActivate: true,
	Dock: desktop.PanelDock{Edge: core.PlaceBottom, Margin: 12},
}, Candidates)
panel.OnPlacementError(cx, func(err error) { /* offer another presentation */ })
panel.Show()
```

Bir pencere, panel veya tepsi geçirdiğiniz kapsama aittir; bu yüzden uygulamanın kapsamını geçirmek, onu açan düğme gittikten sonra da canlı tutar.

## Tepsi simgeleri

`desktop.NewTray`, bir `Menu`, `OnClick` veya `Panel` ile menü çubuğuna ya da bildirim alanına bir simge ekler. `TrayOptions.View` canlı bir simge çizer; `Title` macOS'ta yanında metin gösterir.

macOS yer olmayan simgeleri gizler. `tray.Visible()` kullanıcının onu görüp göremediğini söyler; böylece bir uygulama bunun yerine kendi denetimini gösterebilir:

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

## Genel kısayollar

`desktop.RegisterHotKey`, hangi uygulama önde olursa olsun çalışan bir kısayol bağlar. `State` sistemin onu alıp almadığını söyler; böylece bir kısayol ayarı başka birini isteyebilir:

```go
shortcut := desktop.RegisterHotKey(cx, "alt+space", launcher.Toggle)
warning := core.Text{ContentFunc: func() string {
	if shortcut.State() == desktop.HotKeyTaken {
		return "Another app uses Alt+Space"
	}
	return ""
}}
```

## İşaretçi ve boşta kalma süresi

- `desktop.CursorPoint`, uygulamanın dışında bile işaretçinin konumunu okur.
- `desktop.IdleTime`, kullanıcının klavyeye veya fareye en son ne zaman dokunduğunu söyler; `desktop.WatchIdle`, bir sohbet uygulamasının uzakta durumu gibi, boşta kaldıklarında ve döndüklerinde haber verir.

İkisi de telefonlarda ve web'de çalışmaz. Çoğu Wayland bileşimcisinde yalnızca `desktop.WatchIdle` çalışır: `desktop.CanWatchIdle` ve `desktop.CanReadIdleTime` değerlerini kontrol edin.

## Tam ekran

`desktop.SetFullScreen(cx, true, displayID)` bir ekranı doldurur; `false` tam ekrandan çıkar. Web'de onu bir basıştan çağırın. `cx.Env().FullScreen()` durumu izler.

## Ekranlar

`cx.Env().Display()` pencerenin ekranını tanımlar ve `cx.Env().Displays()` hepsini yenileme hızları ve HDR desteğiyle listeler.

Bir GPU görünümü `gpu.ViewProps.ColorSpace` ile HDR yüzeyi isteyebilir. `gpu.ColorSpaceExtendedLinearSRGB` içinde 1.0, Apple platformlarında SDR beyazıdır, HDR modundaki bir Windows ekranında ise 80 nittir. Bu yüzden arayüz renkleri gibi 1.0 değeri SDR beyazı olan doğrusal renkleri `SurfaceSDRWhiteScale` ile çarpın:

```go
OnFrame: func(f *gpu.Frame) {
	// The fragment shader multiplies its linear output by this uniform.
	uniforms.SDRWhite = f.Device().SurfaceSDRWhiteScale()
	draw(f, uniforms)
},
```

Değer, SDR parlaklık ayarını, HDR'nin açılıp kapanmasını ve pencerenin başka ekrana taşınmasını izler. `OnDemand` kullanan görünüm o zaman bir kare çizer; `OnFrame` olmadan çizen görünüm `OnSDRWhiteScaleChange` içinde yeniden çizer. Diğer tüm renk uzaylarında 1'dir; HDR yokken kullanılan sRGB de buna dahildir (`Device.SurfaceColorSpace`).
