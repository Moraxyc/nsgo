---
title: Terminal
description: Bir terminalde program çalıştırın veya uzak bir oturum gösterin.
group: Temel kavramlar
order: 35
---

## Bir oturum

`base/terminal` bir terminal oturumu çalıştırır ve gösterir; `ui/terminal`, `ui` görünümünü, bir bağlam menüsünü ve dokunmatik tuş çubuğunu ekler. Oturumu uygulama oluşturur ve kapatır.

```go
t, err := terminal.New(terminal.Options{CursorBlink: true})
if err != nil {
	return core.Text{Content: err.Error()}
}
cx.Cleanup(func() { t.Close() })
return terminal.View{
	Terminal: t, AutoFocus: true,
	MinimumContrast: 4.5, PaddingColor: terminal.PaddingExtend,
	Style: core.Style{FlexGrow: 1},
}
```

- Masaüstünde yerel bir program çalışır; seçmek için `Command`'ı ayarlayın.
- Telefonlar ve tarayıcılar, WebSocket bağdaştırıcısı gibi bir `io.ReadWriteCloser` olan `Options.Conn` üzerinden uzak bir programa bağlanır.
- Tarayıcı derlemesi libghostty-vt'yi WebAssembly olarak gömer; kurulacak bir şey yoktur.

## Görünüm

- `Font`, `Theme` ve `DarkTheme` yazı tipini ve renkleri ayarlar.
- `MinimumContrast: 4.5` metni her arka planda okunur tutar.
- `Padding` ve `PaddingColor` ızgaranın çevresindeki boşluğu ayarlar.
- `Options.Cursor` ve `CursorBlink` imleci ayarlar.

## Arama

`Search(text)` eşleşmeleri vurgular, `SearchNext` ve `SearchPrevious` aralarında gezinir, `EndSearch` onları temizler.

## Tuşlar ve yakınlaştırma

`Keybinds` kısayolları değiştirir. Varsayılan olarak `mod+=` ve `mod+-` yakınlaştırır, `mod+0` sıfırlar.

```go
ref := &terminal.Ref{}
view := terminal.View{
	Terminal: session, Ref: ref,
	Keybinds: []terminal.Keybind{
		{Key: "ctrl+shift+k", Action: terminal.ClearScreen},
		{Key: "mod+=", Action: terminal.IncreaseFontSize, Amount: 2},
	},
}
```

`Ref.SetFontSize` ve `Ref.Perform`, uygulamanın kendi denetimlerinden eylem çalıştırır.

## Fare ve menüler

- Fareyi isteyen programlar tıklamaları ve sürüklemeleri alır; Program Shift'i istemedikçe Shift yine seçim yapar; bunu `MouseShiftCapture` değiştirir. false döndüren bir `MouseReporting` fareyi seçim için tutar.
- `ReadOnly: true` programın çıktısını gösterir ama ona tuşları, yapıştırmaları, fareyi ve odağı göndermez; seçme, kopyalama, arama ve kaydırma çalışmaya devam eder.
- Sağ tıklama Kopyala, Yapıştır, Tümünü Seç ve Temizle'yi açar. `RightClickAction` bunu değiştirir.
- Programlar Kitty protokolüyle görsel gösterebilir; `Options.ImageLimit` belleklerini sınırlar.

## Bağlantılar ve pano

- Command-tık (Windows ve Linux'ta Control-tık) URL'leri ve yerel dosya yollarını açar.
- Programlar, `AllowClipboardRead` ve `AllowClipboardWrite` izin vermedikçe panoyu okuyamaz veya yazamaz.
