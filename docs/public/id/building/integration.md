---
title: Integrasi sistem
description: Mulai saat login, buka dokumen dan tautan, terima kiriman berbagi, pratinjau file di QuickLook, dan kirim App Clip.
group: Build dan rilis
order: 82
---

## Mulai saat login

`desktop.SetLaunchAtLogin(cx, on)` memulai aplikasi saat login, dan `desktop.LaunchAtLogin(cx, done)` membaca pengaturannya. `desktop.LaunchedAtLogin(cx)` memberi tahu apakah peluncuran ini berasal dari login, untuk mulai tersembunyi. Flatpak bertanya kepada pengguna lewat portal. Snap mendeklarasikan file autostart sendiri:

```yaml
apps:
  app:
    command: bin/app
    autostart: app.desktop
```

Secara bawaan Flatpak tidak bisa membaca pengaturan ini: `desktop.LaunchAtLogin` mengembalikan jawaban terakhir portal selama aplikasi berjalan kali ini, dan false setelah dimulai ulang sampai aplikasi mengaturnya lagi. Untuk membaca keadaan di sistem, termasuk setelah perubahan di luar aplikasi, tambahkan folder autostart ke `finish-args` di salinan `flatpak/<id>.yml` Anda, karena setiap build menulis ulang file itu:

```yaml
finish-args:
  - --filesystem=xdg-config/autostart:ro
```

`.flatpak` yang ditulis `nsgo build` tidak punya izin ini. Penggunanya bisa memberikannya dengan `flatpak override --user --filesystem=xdg-config/autostart:ro <id>`.

## Jenis file

`file_types` mendaftarkan dokumen yang dibuka aplikasi, di macOS, Windows, Linux, iOS, Android, dan HarmonyOS:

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

Aplikasi menerimanya dengan `desktop.OnOpenFiles`, juga saat sudah berjalan:

```go
desktop.OnOpenFiles(cx, func(paths []string) { open(paths[0]) })
```

- Di Windows dan Linux, path file di antara argumen peluncuran akan dibuka; `nsgo.LaunchFiles(parse)` memungkinkan aplikasi baris perintah menentukan argumen mana yang berupa file.
- iOS, Android, dan HarmonyOS menyalin dokumen ke file sementara; pindahkan ke `cx.DataDir()` untuk menyimpannya.
- Android memilih aplikasi menurut tipe media, bukan ekstensi: dengan ekstensi sendiri, aplikasi ditawarkan untuk setiap file bertipe tak dikenal. Cantumkan `platforms` tanpa `android` untuk menghindarinya.
- `desktop.AddRecentFile` menambahkan ke Buka Terbaru dan Jump List.
- `desktop.SetDockMenu` mengatur aksi pada ikon aplikasi di Dock atau taskbar.
- `desktop.SetAppIcon` mengganti ikon aplikasi yang berjalan di Dock atau di tombol taskbar jendelanya, dan `nil` mengembalikan ikon paket; perubahan bertahan sampai aplikasi keluar, jadi atur lagi saat mulai, dan di Linux `desktop.CanSetAppIcon` bernilai false.

## Tautan

`url_schemes` memberi aplikasi tautan seperti `myapp://settings`:

```yaml
url_schemes: [myapp]
# app_links: [links.example.com]  # HTTPS hosts for the full app
```

```go
desktop.OnOpenLinks(cx, func(links []string) { show(links[0]) })
```

- Di ponsel, gunakan `mobile.OnOpenLinks`.
- Siapa pun bisa menulis tautan seperti itu: periksa dan tanyakan sebelum ia mengubah sesuatu.
- Coba dengan `xcrun simctl openurl booted myapp://settings` atau `adb shell am start -a android.intent.action.VIEW -d myapp://settings`, atau `app.OpenLinks` dalam tes.
- `app_links` mendaftar host HTTPS untuk universal link iOS. Setiap host harus menyajikan file `apple-app-site-association` yang menyebut aplikasi ([panduan Apple](https://developer.apple.com/documentation/xcode/supporting-associated-domains)).
- `mobile.OpenedURL(cx)` membaca tautan yang membuka aplikasi.

## Android App Links

`app_links` yang sama membuka tautan HTTPS di aplikasi Android:

```yaml
app_links: [example.com, shop.example.com]
```

Entri dengan path hanya mengambil path itu, atau dengan `*` di akhir semua path yang diawali demikian: `example.com/invite`, `example.com/orders/*`. Di iOS, file `apple-app-site-association` milik host yang menentukan path.

Setiap host menyajikan `/.well-known/assetlinks.json` dengan ID aplikasi dan sidik jari sertifikat ([panduan Android](https://developer.android.com/training/app-links/verify-applinks)).

## Berbagi masuk di Android

Daftarkan jenis yang diterima aplikasi dari share sheet, lalu terima dengan [`mobile.OnShared`](../services.md#membuka-tautan-dan-file):

```yaml
android:
  share_types: [text/plain, 'image/*', application/pdf]
```

## Berbagi masuk di iOS

`build` menambahkan ekstensi berbagi yang menyimpan apa yang dibagikan, agar aplikasi menerimanya dengan `mobile.OnShared` saat dibuka berikutnya:

```yaml
apple:
  share_types: [public.url, public.plain-text, public.image, com.adobe.pdf]
  # app_group: group.com.example.app  # defaults to group.<id>
sign:
  # share_profile: assets/Share.mobileprovision
```

- Untuk IPA, beri `<id>` dan `<id>.share` App Group yang sama di profilnya.
- iOS tidak mengizinkan ekstensi berbagi membuka aplikasinya. `share_open_app: true` tetap melakukannya, lewat jalur tak terdokumentasi yang bisa ditolak App Review.
- Kata-kata ekstensi bisa [diterjemahkan](../localization.md#kata-kata-nsgo).

## Pratinjau QuickLook

Di macOS, Finder bisa mempratinjau dan membuat thumbnail dokumen aplikasi dengan view NSGo:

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

Paket pratinjau memanggil `nsgo.RunQuickLook(Preview)`, yang menerima path file; paket thumbnail memanggil `nsgo.RunQuickLookThumbnail(Thumbnail)`, yang menerima path dan ukuran. Keduanya berjalan dalam sandbox, dengan akses baca ke file itu saja. Thumbnail tidak bisa menggambar view GPU, video, atau halaman web.

## App Clip

App Clip adalah bagian kecil aplikasi iOS yang berjalan dari tautan, kode, atau tag NFC tanpa dipasang:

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

- `mobile.OpenedURL` membaca tautan yang membukanya; `mobile.IsAppClip` memberi tahu apakah kode berjalan sebagai clip.
- Clip boleh hingga 15 MB (100 MB sejak iOS 17 bila hanya tautan yang membukanya); clip dengan `ui` sekitar 11 MB.
- `nsgo dev -target ios_simulator -clip https://example.com/order?table=12` menjalankannya sendiri.
- App Clip butuh tim Apple Developer berbayar. Untuk App Store, tandatangani clip dengan `sign.clip_profile`.
- `mobile.ShowAppClipOverlay` merekomendasikan aplikasi lengkap.

Untuk mengoper data ke aplikasi lengkap, bagikan App Group; keduanya lalu memakai `cx.DataDir()` dan `cx.Storage()` yang sama:

```yaml
apple:
  app_group: group.dev.example.hello
```

Lihat `examples/appclip`.

## Widget dan Live Activity

`build` dan `dev` mengompilasi ekstensi widget dengan compiler Swift dari Xcode. Untuk IPA, beri `<id>` dan `<id>.widgets` App Group yang sama dan tandatangani ekstensi dengan `sign.widgets_profile`. Android tidak butuh apa-apa lagi. Lihat [Widget](../widgets.md) dan [Live Activity](../live-activities.md).
