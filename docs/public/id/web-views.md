---
title: Tampilan web, video, dan kamera
description: Tampilkan halaman web, putar video, dan pratinjau kamera di dalam aplikasi.
group: Konsep inti
order: 25
---

## Tampilan web

`core.WebView` menampilkan halaman web atau HTML.

```go
core.WebView{Source: core.WebSource{Src: "https://nsgo.dev"}, Style: core.Style{FlexGrow: 1}}
```

- Pasang `core.Ref` untuk memanggil `Load`, `Reload`, `GoBack`, `GoForward`, dan `Evaluate`.
- `OnNavigationStateChange` melaporkan URL, judul, dan riwayat.
- `UserAgent` mengganti user agent; `UserAgentSuffix` menambahkan ke belakangnya.
- `InjectedJavaScriptBeforeContent` menjalankan skrip sebelum skrip halaman.
- View yang berada di bawah `DisplayNone` sejak frame pertama tidak dibuat dan tidak memuat apa pun sampai pertama kali tampil, sehingga tab yang tidak pernah dibuka tidak memakan proses web; panggil `Reload` pada `Ref`-nya untuk memuat halaman lebih awal. Jika disembunyikan belakangan, ia tetap berjalan. Di Linux halaman selalu menunggu ditampilkan.
- `RunInBackground` menjaga halaman tetap berjalan saat view-nya tidak terlihat, misalnya di jendela yang disembunyikan, di macOS 14 dan iOS 17 atau lebih baru. Jika tidak, WebKit menangguhkan halaman beserta timer-nya beberapa menit setelah terakhir tampil, atau beberapa detik setelah dimuat bila belum pernah tampil. Timer-nya tetap melambat, seperti di tab latar belakang browser, dan iOS tetap menangguhkan seluruh aplikasi di latar belakang. Windows, Linux, Android dan web tidak menangguhkan halaman hanya karena tidak terlihat.

tvOS dan mini program tidak punya tampilan web: di sana `cx.Env().HasWebView()` bernilai false, dan view melaporkan galat lewat `OnError`. Tampilkan hal lain di target tersebut.

### Izin dan batasan

- **Kamera dan mikrofon**: atur `Media` ke `core.WebCamera`, `core.WebMicrophone`, atau keduanya, lalu deklarasikan izinnya di `nsgo.yaml` ([izin](permissions.md)). Di web hanya halaman dari situs lain yang dapat merekam, bukan HTML, yang dimuat tanpa origin.
- **Kunci penunjuk**: di macOS, Windows, Linux, dan web, halaman dapat mengunci penunjuk setelah klik seperti di browser, untuk game atau penampil 3D, dan Escape melepaskannya. Build Mac App Store (`nsgo build -channel store`) dan iOS menolaknya: WebKit hanya mengizinkannya lewat API privat, yang dapat ditolak App Review. Tampilan web Android juga menolaknya.
- **Apa yang boleh dimuat halaman**: `Subresources` membatasi skrip, gambar, dan permintaan, seperti `&core.WebSubresources{Schemes: []string{"data"}}` untuk HTML yang tidak Anda tulis.
- **Ke mana halaman boleh pergi**: `AllowNavigation` membatasi satu tampilan pada host seperti `[]string{"example.com", "*.example.com"}`: sumbernya, `Ref.Load`, dan halaman yang dituju navigasi tingkat atasnya. Dalam cakupan dengan `Access`, ia mempersempit host yang diberikan cakupan dan tidak pernah memperluasnya; daftar kosong menolak setiap halaman web. HTML kehilangan URL dasar yang tidak ada di daftar, dan di target dengan `WebViewCapabilities().FilterNavigation` bernilai false (web), sumber URL gagal tertutup dengan `core.ErrWebRestrictionUnsupported` kecuali daftarnya `"*"`.
- **Popup**: `OnOpenWindow` menerima permintaan jendela baru; buka URL sendiri atau abaikan.
- **Layar penuh**: halaman, atau frame dengan `allow="fullscreen"`, dapat menampilkan elemen dalam layar penuh seperti di browser, dan `OnFullScreenChange` memberi tahu aplikasi saat mulai dan berakhir. macOS dan iOS menampilkan elemen di jendela tersendiri. Di Windows dan Linux jendela aplikasi menjadi layar penuh, tetapi elemen hanya memenuhi view, jadi buat view memenuhi jendela sampai selesai. Di Android elemen menutupi jendela activity dengan bilah sistem disembunyikan, dan tombol Kembali atau menyembunyikan view mengakhirinya; aplikasi yang menyematkan aplikasi Anda tidak memerlukan kode untuk ini.
- **Unduhan**: `OnDownload` menyimpan file ke folder data aplikasi; tanpanya, unduhan dibatalkan.
- **Suara**: `Muted` membisukan halaman.
- **Tata letak ponsel**: `Mobile` menampilkan halaman seperti di ponsel, di desktop.
- **Alat pengembang**: kecuali pada build rilis `nsgo build`, alat pengembang mesin dapat membuka halaman: menu Develop Safari untuk macOS 13.3 dan iOS 16.4 atau lebih baru, Inspect di menu konteks halaman pada Windows dan Linux, dan `chrome://inspect` untuk Android. Setel `Inspectable` untuk mengizinkannya juga pada build rilis, misalnya untuk penguji.

## Video

`core.Video` memutar file atau URL di pemutar platform.

```go
core.Video{Source: "https://video.example/clip.mp4", Controls: true}
```

- `Paused`, `Rate`, dan `Muted` mengendalikan pemutaran; bentuk `Func`-nya mengikuti sinyal. `OnPlay` dan `OnPause` melaporkan kontrol bawaan, jadi jaga state Anda tetap sinkron.
- `OnLoad` memberi `VideoInfo`, seperti apakah kecepatan bisa diubah.
- `Headers` mengirim header HTTP, seperti `Referer`, di Android, platform Apple, dan Linux.
- `AudioSource` memutar suara dari file terpisah di platform Apple.
- Video transparan berfungsi dengan HEVC alpha di platform Apple, WebM VP9 alpha di Linux dan browser yang mendukung. Bila alpha tidak bisa dipertahankan, `OnError` menerima `*core.MediaError` dengan `core.MediaErrorAlphaUnsupported`.

Di Linux, video butuh plug-in GStreamer, termasuk `scaletempo` untuk mengubah kecepatan dan `souphttpsrc` untuk HTTP.

## Pratinjau kamera

`core.CameraPreview` menampilkan kamera langsung di dalam tata letak Anda, di macOS.

```go
core.CameraPreview{
    Mirrored: true,
    Style:    core.Style{Width: core.Pt(160), Height: core.Pt(160), CornerRadius: 80},
    OnError:  func(err error) { log.Print(err) },
}
```

- `Device` memilih salah satu dari `cx.Env().Cameras()`; kosong berarti kamera bawaan.
- Ia meminta izin kamera pertama kali, yang butuh `NSCameraUsageDescription` di `apple.info`. Penolakan sampai ke `OnError` dengan `core.CodeDenied`.
- `cx.Env().CanPreviewCamera()` memberi tahu apakah platform mendukungnya.
