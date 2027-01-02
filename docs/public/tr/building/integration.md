---
title: Sistem tümleştirmesi
description: Oturum açılışında başlatın, belge ve bağlantı açın, paylaşım alın, dosyaları QuickLook'ta önizleyin ve App Clip yayınlayın.
group: Derleme ve yayınlama
order: 82
---

## Oturum açılışında başlatmak

`desktop.SetLaunchAtLogin(cx, on)` uygulamayı oturum açılışında başlatır, `desktop.LaunchAtLogin(cx, done)` ayarı okur. `desktop.LaunchedAtLogin(cx)`, gizli başlamak için bu açılışın oturum açılışından gelip gelmediğini söyler. Flatpak kullanıcıya bir portal üzerinden sorar. Bir Snap otomatik başlatma dosyasını kendisi bildirir:

```yaml
apps:
  app:
    command: bin/app
    autostart: app.desktop
```

Bir Flatpak varsayılan olarak ayarı okuyamaz: `desktop.LaunchAtLogin` portalın bu çalıştırmadaki son yanıtını, yeniden başlatmadan sonra ise uygulama ayarı yeniden yapana kadar false döndürür. Uygulama dışındaki değişiklikler dahil sistemdeki durumu okumak için otomatik başlatma klasörünü kendi `flatpak/<id>.yml` kopyanızdaki `finish-args` listesine ekleyin; her derleme bu dosyayı yeniden yazar:

```yaml
finish-args:
  - --filesystem=xdg-config/autostart:ro
```

`nsgo build` komutunun yazdığı `.flatpak` bu izne sahip değildir. Kullanıcısı izni `flatpak override --user --filesystem=xdg-config/autostart:ro <id>` ile verebilir.

## Dosya türleri

`file_types`, uygulamanın açtığı belgeleri macOS, Windows, Linux, iOS, Android ve HarmonyOS'ta kaydeder:

```yaml
file_types:
  - name: Flow File
    extensions: [flow]
    # id: dev.example.hello.flow   # <id>.<first extension> by default; another's ID imports its type
    # icon: assets/Flow.icns       # macOS document icon; or a square PNG
    # role: viewer                 # editor by default
    # conforms: [public.json]      # public.data by default
    # mime: [application/json]     # existing MIME types; otherwise inferred on Linux
```

Uygulama onları, zaten çalışırken de `desktop.OnOpenFiles` ile alır:

```go
desktop.OnOpenFiles(cx, func(paths []string) { open(paths[0]) })
```

- Windows ve Linux'ta açılış argümanları arasındaki dosya yolları açılır; `nsgo.LaunchFiles(parse)` bir komut satırı uygulamasının hangi argümanların dosya olduğuna karar vermesini sağlar.
- iOS, Android ve HarmonyOS belgeleri geçici dosyalara kopyalar; saklamak için onları `cx.DataDir()`'a taşıyın.
- Android uygulamaları uzantıya göre değil medya türüne göre seçer: kendi uzantısını kaydeden uygulama, türü bilinmeyen her dosya için önerilir. Bunu önlemek için `platforms` listesini `android` olmadan yazın.
- `desktop.AddRecentFile`, Son Kullanılanlar'a ve Jump List'e ekler.
- `desktop.SetDockMenu`, uygulamanın Dock veya görev çubuğu simgesinde eylemler ayarlar.
- `desktop.SetAppIcon`, çalışan uygulamanın Dock'taki veya pencerelerinin görev çubuğu düğmelerindeki simgesini değiştirir, `nil` paketteki simgeyi geri getirir; değişiklik uygulama kapanana kadar sürer, bu yüzden açılışta yeniden ayarlayın; Linux'ta `desktop.CanSetAppIcon` false'tur.

## Bağlantılar

`url_schemes`, uygulamaya `myapp://settings` gibi bağlantılar verir:

```yaml
url_schemes: [myapp]
# app_links: [links.example.com]  # HTTPS hosts for the full app
```

```go
desktop.OnOpenLinks(cx, func(links []string) { show(links[0]) })
```

- Telefonlarda `mobile.OnOpenLinks` kullanın.
- Böyle bir bağlantıyı herkes yazabilir: denetleyin ve bir şeyi değiştirmeden önce sorun.
- `xcrun simctl openurl booted myapp://settings` veya `adb shell am start -a android.intent.action.VIEW -d myapp://settings` ile ya da bir testte `app.OpenLinks` ile deneyin.
- `app_links`, iOS evrensel bağlantıları için HTTPS ana makinelerini listeler. Her ana makine, uygulamayı adlandıran bir `apple-app-site-association` dosyası sunmalıdır ([Apple'ın kılavuzu](https://developer.apple.com/documentation/xcode/supporting-associated-domains)).
- `mobile.OpenedURL(cx)` uygulamayı açan bağlantıyı okur.

## Android App Links

Aynı `app_links`, HTTPS bağlantılarını Android uygulamasında açar:

```yaml
app_links: [example.com, shop.example.com]
```

Yolu olan bir girdi yalnızca o yolu, sonunda `*` varsa öyle başlayan her yolu alır: `example.com/invite`, `example.com/orders/*`. iOS'ta yolları ana makinenin `apple-app-site-association` dosyası belirler.

Her ana makine, uygulamanın kimliği ve sertifika parmak iziyle `/.well-known/assetlinks.json` sunar ([Android'in kılavuzu](https://developer.android.com/training/app-links/verify-applinks)).

## Android'de gelen paylaşımlar

Uygulamanın paylaşım sayfasından kabul ettiği türleri listeleyin, sonra onları [`mobile.OnShared`](../services.md#bağlantı-ve-dosya-açmak) ile alın:

```yaml
android:
  share_types: [text/plain, 'image/*', application/pdf]
```

## iOS'ta gelen paylaşımlar

`build`, paylaşılanı kaydeden bir paylaşım uzantısı ekler; uygulama onu bir sonraki açılışta `mobile.OnShared` ile alır:

```yaml
apple:
  share_types: [public.url, public.plain-text, public.image, com.adobe.pdf]
  # app_group: group.com.example.app  # defaults to group.<id>
sign:
  # share_profile: assets/Share.mobileprovision
```

- Bir IPA için profillerinde `<id>` ve `<id>.share`'e aynı App Group'u verin.
- iOS bir paylaşım uzantısının uygulamasını açmasına izin vermez. `share_open_app: true` bunu yine de, App Review'un reddedebileceği belgelenmemiş bir yolla yapar.
- Uzantının sözcükleri [çevrilebilir](../localization.md#nsgonun-kendi-sözcükleri).

## QuickLook önizlemeleri

macOS'ta Finder, uygulamanın belgelerini NSGo görünümleriyle önizleyebilir ve küçük resimlerini oluşturabilir:

```yaml
quicklook:
  main: ./cmd/quicklook      # Go main package calling nsgo.RunQuickLook
  # id: dev.example.app.quicklook  # <id>.quicklook by default
  # types: [dev.example.app.doc]   # defaults to all UTIs declared in file_types
quicklook_thumbnail:
  main: ./cmd/thumbnail      # Go main package calling nsgo.RunQuickLookThumbnail
  # id: dev.example.app.thumbnail  # <id>.thumbnail by default
  # types: [dev.example.app.doc]   # defaults to all UTIs declared in file_types
```

Önizleme paketi dosyanın yolunu alan `nsgo.RunQuickLook(Preview)`'u, küçük resim paketi ise yolu ve boyutu alan `nsgo.RunQuickLookThumbnail(Thumbnail)`'u çağırır. İkisi de yalnızca o dosyaya okuma erişimiyle korumalı alanda çalışır. Küçük resimler GPU görünümleri, video veya web sayfası çizemez.

## App Clip'ler

App Clip, bir iOS uygulamasının kurulum gerektirmeden bir bağlantıdan, koddan veya NFC etiketinden çalışan küçük bir parçasıdır:

```yaml
app_clip:
  main: ./clip              # the clip's main package, the app's own by default
  domains: [example.com]    # whose links open it
  # name: Hello Clip        # "<name> Clip" by default
  # id: dev.example.hello.Clip  # <id>.Clip by default
  # minimum: "17.0"         # 16.0 by default; 17.0 allows 100 MB when only links open it
  # notifications: true     # ask for notifications for a day
  # location: true          # let the clip confirm where it was opened
```

- `mobile.OpenedURL` onu açan bağlantıyı okur; `mobile.IsAppClip` kodun clip olarak çalışıp çalışmadığını söyler.
- Clip 15 MB'a kadar olabilir (yalnızca bağlantılar açıyorsa iOS 17'den itibaren 100 MB); `ui` içeren bir clip yaklaşık 11 MB'tır.
- `nsgo dev -target ios_simulator -clip https://example.com/order?table=12` onu tek başına çalıştırır.
- App Clip'ler ücretli bir Apple Developer ekibi gerektirir. App Store için clip'i `sign.clip_profile` ile imzalayın.
- `mobile.ShowAppClipOverlay` tam uygulamayı önerir.

Tam uygulamaya veri aktarmak için bir App Group paylaşın; ikisi de aynı `cx.DataDir()` ve `cx.Storage()`'ı kullanır:

```yaml
apple:
  app_group: group.dev.example.hello
```

`examples/appclip` bölümüne bakın.

## Widget'lar ve Live Activity'ler

`build` ve `dev`, widget uzantısını Xcode'un Swift derleyicisiyle derler. Bir IPA için `<id>` ve `<id>.widgets`'a aynı App Group'u verin ve uzantıyı `sign.widgets_profile` ile imzalayın. Android başka bir şey gerektirmez. [Widget'lar](../widgets.md) ve [Live Activity'ler](../live-activities.md) bölümlerine bakın.
