---
title: Penerbitan dan pembaruan
description: Terbitkan di GitHub dan itch.io, dan biarkan aplikasi memperbarui diri lewat kanal dan rilis bertahap.
group: Build dan rilis
order: 86
---

## Menerbitkan di GitHub

Build desktop menulis `install.sh` dan `install.ps1` ke `dist/releases`, yang memasang dari repositori GitHub di `release.github`, atau remote Git `origin`. Unggah file rilisnya:

```sh
gh release create v1.2.0 dist/releases/*.*
```

Pengguna lalu memasang atau memperbarui dengan satu baris, yang dicetak build:

```sh
curl -fsSL https://github.com/me/hello/releases/latest/download/install.sh | sh    # macOS and Linux
```

```powershell
irm https://github.com/me/hello/releases/latest/download/install.ps1 | iex         # Windows
```

Skrip memeriksa checksum, lalu memakai disk image, pengelola paket Linux, atau installer Windows senyap. `HELLO_VERSION=1.1.0` (nama aplikasi Anda dalam huruf kapital) memilih rilis. Skrip ini mencakup setiap sistem desktop di `build.targets`, jadi bila beberapa mesin masing-masing membangun sebagian dengan `-target`, unggah skrip dari salah satunya saja.

## Menerbitkan di itch.io

```yaml
itch:
  project: example/my-game
  channels:
    macos_arm64: osx-arm64-beta
```

Dengan `BUTLER_API_KEY` terpasang, build dan unggah:

```sh
nsgo build -channel none -installers=false -target web,macos_arm64
nsgo publish itch -target web,macos_arm64
```

Setelah unggahan web pertama, atur jenis game ke HTML di itch.io ([Butler](https://itch.io/docs/butler/pushing.html)).

## Pembaruan

`updates` membuat aplikasi memperbarui dirinya sendiri, dengan cara setiap platform:

```yaml
updates:
  key: zE0hx2FZwwHy6X7LbEP3GjTTE3KWfCAp5gsaBysC+vg=  # the public key nsgo keygen prints
  # channel: store                    # direct, store, steam or none; direct by default with a key, none without
  # feed: https://example.com/hello/  # where the release manifest and installers are; by default the latest GitHub release
  # mirrors: [https://mirror.example/]  # tried before the feed on Linux, Windows, macOS and Android
  # automatic: false                  # check only when asked; true by default
  # automatic_downloads: true          # download updates on their own; false by default
  # legacy_appcasts: false            # stop writing the appcasts apps built with NSGo 0.6 update through; true by default
```

1. Jalankan `nsgo keygen` (atau `nsgo keygen -hybrid` untuk pasangan kunci pascakuantum ML-DSA-65 dan Ed25519). Commit kunci publik sebagai `updates.key`; simpan kunci rahasia di `NSGO_UPDATES_KEY` di tempat rilis di-build, seperti secret CI.
2. Dengan `NSGO_UPDATES_KEY`, setiap build langsung menandatangani installer-nya dan menulis `nsgo-update.yaml`, satu manifes bertanda tangan berisi paket semua target, yang dibaca Linux, Windows, macOS, dan Android. Build itu juga menulis `appcast-<target>.xml`, feed yang dipakai salinan hasil build NSGo 0.6 untuk memperbarui diri; setel `legacy_appcasts: false` setelah pengguna Anda beralih. Unggah bersama installer. Mengganti installer atau APK akan menghapus feed lama dan checksum-nya untuk target tersebut. Karena semua kanal Windows memakai berkas installer yang sama, gunakan direktori keluaran terpisah untuk tiap kanal.
3. `-release-notes notes.md` menambahkan [catatan rilis](#catatan-rilis), yang ditampilkan permintaan pembaruan.

| Platform | Cara memperbarui |
| --- | --- |
| macOS | Aplikasi mengunduh dan memverifikasi disk image baru, memastikan aplikasi di dalamnya ditandatangani tim yang sama, lalu menggantikan dirinya saat keluar; menu aplikasi mendapat Periksa Pembaruan…. Aplikasi yang tidak bisa diganti, misalnya di folder yang tidak dapat ditulis pengguna, membuka halaman rilis |
| Windows | Aplikasi mengunduh dan memverifikasi setup baru, lalu menjalankannya secara senyap saat dimulai ulang; salinan portabel mengganti executable-nya |
| Linux, Android | Aplikasi mengunduh dan memverifikasi paket, lalu memasangnya dengan persetujuan pengguna |
| iOS | App Store yang memperbarui |
| Web | `updater.Check` menawarkan memuat ulang versi baru |

### Memeriksa rilis langsung

Sebelum menggabungkan umpan atau mengunggah berkas, periksa satu rilis `direct` secara luring. Perintah ini memverifikasi tanda tangan penginstal dengan `updates.key` serta memeriksa URL dan checksum SHA-256. Perintah ini juga memverifikasi tanda tangan `nsgo-update.yaml` dan ukuran setiap paket. Pemeriksaan gagal jika ada berkas atau tanda tangan yang hilang.

Dengan `-json`, opsi atau pengaturan proyek yang tidak valid pun menghasilkan laporan di stdout dengan `passed: false` dan `errors`.

```sh
nsgo publish preflight updates -target macos_universal,windows_x64 -channel direct -installers \
  -version 1.2.0 -build-number 12 -previous-build 11 -json
```

Gunakan nilai yang sama dengan `nsgo build`, termasuk `-name`, `-id`, `-output`, dan `-release-channel` jika ditetapkan. Secara default, perintah memeriksa target di `build.targets` yang menghasilkan appcast. Setiap target yang disebutkan di `-target` wajib diperiksa kecuali jika sistemnya dikecualikan dengan `-skip-installers` pada perintah yang sama. `skipped` mencantumkan target yang dilewati. Pemeriksaan gagal jika tidak ada target tersisa. Gunakan `-previous-build` untuk mewajibkan nomor build yang lebih tinggi atau versi yang lebih baru jika build tidak bernomor.

Gunakan nilai `-phased-rollout` yang sama dengan build untuk memeriksa interval. `-phased-rollout 0` mengharuskan rilis langsung untuk semua pengguna. `-manifest feed/nsgo-update.yaml` memeriksa rilis di dalam sebuah [feed](#feed-untuk-beberapa-kanal-rilis), bukan di manifesnya sendiri.

### Menandatangani paket yang di-build di tempat lain

`nsgo sign updates` menulis dan menandatangani `nsgo-update.yaml` untuk paket yang tidak dibuat oleh `nsgo build`, seperti hasil build Nix, dengan kunci di `NSGO_UPDATES_KEY`:

```sh
nsgo sign updates -o dist/nsgo-update.yaml -version 1.2.0 -build-number 12 \
  linux_x64=dist/hello.deb windows_x64:exe=dist/hello.exe
```

- Simpan paket di folder manifes: manifes mencantumkannya dengan path relatif, sehingga mirror folder itu menyajikan semuanya.
- Nama berkas menentukan jenis tiap paket; jika tidak, tulis jenisnya setelah target: `dmg`, `zip`, `setup`, `exe`, `deb`, `pacman`, `appimage` atau `apk`.
- Manifes yang sudah ada di `-o` menjadi dasar: target yang dicantumkan mengganti paketnya, dan manifes lain yang diberikan sebagai argumen menambahkan targetnya, seperti yang dibutuhkan mesin yang mem-build target berbeda.
- `-patch-from previous/nsgo-update.yaml` menunjuk manifes rilis sebelumnya, di samping paketnya: untuk setiap AppImage, executable portabel, dan APK, ia menulis patch dari paket rilis itu di samping paket yang baru (`PAKET.from-VERSI.patch`) dan mencantumkannya. Unggah patch bersama paketnya: salinan yang dipasang dari paket itu hanya mengunduh patch, salinan lain mengunduh paket utuh.
- `NSGO_UPDATES_KEY` boleh berisi beberapa kunci rahasia yang dipisahkan spasi, dan masing-masing menandatangani. Menjalankan perintah lagi dengan kunci lain menambahkan tanda tangannya, untuk mengganti kunci atau beralih ke kunci hibrida.

### Feed untuk beberapa kanal rilis

Kanal rilis adalah bahan penyusun: NSGo tidak menamai kanal apa pun selain aliran bawaan dan tidak menentukan tempat kanal di-hosting. `nsgo sign feed` menggabungkan manifes rilis menjadi satu feed bertanda tangan yang mencantumkan rilis terbaru tiap kanal, sehingga Anda bisa menyimpan satu feed untuk semua kanal, atau satu per kanal, di host mana pun:

```sh
nsgo sign feed -o feed/nsgo-update.yaml \
  dist/releases/nsgo-update.yaml=https://example.com/downloads/1.3.0-beta.1/nsgo-update.yaml
```

- Rilis dengan kanal dan nomor build yang sama menggantikan rilis di feed. Setiap kanal menyimpan rilis terbarunya, atau `-keep N`, dan membuang yang lebih lama. Pengguna hanya ditawari rilis terbaru.
- Feed yang sudah ada di `-o` menjadi dasarnya. Setiap manifes harus ditandatangani oleh kunci di `NSGO_UPDATES_KEY`, yang juga menandatangani hasilnya.
- `MANIFEST=URL` menyatakan tempat manifes itu disajikan, sehingga paketnya diunduh dari sana bila tidak berada di samping feed.

Linux, Windows, macOS, dan Android membaca feed `nsgo-update.yaml` di bawah `updates.feed` dan mengambil rilis terbaru dari kanal pengguna atau aliran bawaan. Kanal apa saja yang ada dan kanal mana mencakup kanal mana [diatur](#mengatur-saat-berjalan) oleh aplikasi.

Salah satu tata letak di GitHub, sebagai contoh: simpan feed di samping rilis stabil terbaru, yang disajikan `releases/latest/download/`, dan rujuk paket prarilis dengan URL absolut.

```sh
# Beta yang diterbitkan sebagai prarilis: tambahkan ke feed rilis stabil terbaru.
gh release download v1.2.0 -p nsgo-update.yaml -D feed
nsgo sign feed -o feed/nsgo-update.yaml \
  dist/releases/nsgo-update.yaml=https://github.com/OWNER/REPO/releases/download/v1.3.0-beta.1/nsgo-update.yaml
gh release upload v1.2.0 feed/nsgo-update.yaml --clobber

# Rilis stabil: bawa feed sebelumnya ke manifes rilis baru sebelum mengunggahnya.
gh release download v1.2.0 -p nsgo-update.yaml -D previous
nsgo sign feed -o dist/releases/nsgo-update.yaml \
  previous/nsgo-update.yaml=https://github.com/OWNER/REPO/releases/download/v1.2.0/nsgo-update.yaml
```

### Catatan rilis

Catatan rilis berupa Markdown. Berikan catatan bawaan, yang ditampilkan setiap bahasa tanpa catatannya sendiri, lalu setiap terjemahan dengan [tag bahasanya](../localization.md), seperti `zh-Hans`:

```sh
nsgo build -release-notes notes.md -release-notes zh-Hans=notes.zh-Hans.md -release-notes ja=notes.ja.md
```

- Catatan hingga 4 KB tetap di `nsgo-update.yaml`. Yang lebih panjang masuk ke `nsgo-update-notes-<versi>.<bahasa>.md` di sebelahnya, yang dipatok manifes bertanda tangan: unggah bersamanya. Catatan tiap bahasa boleh hingga 64 KB.
- `nsgo sign updates` menerima `-release-notes` yang sama.
- Feed yang menyimpan rilis sebelumnya (`nsgo sign feed -keep N`) menyimpan catatannya, sehingga pengguna yang tertinggal beberapa rilis melihat apa yang berubah di masing-masing.
- Permintaan pembaruan menampilkan catatan setiap rilis sejak versi pengguna, sebagai teks biasa, dalam bahasa yang ditampilkan aplikasi.

### Kanal rilis dan rilis bertahap

- `-release-channel beta` menawarkan rilis hanya kepada pengguna yang ikut dengan `updater.SetChannel(cx, "beta")`. Pelihara `feed` yang menggabungkan item dari semua kanal.
- `-phased-rollout 24h` menjangkau sepertujuh pengguna lagi setiap hari; pemeriksaan manual langsung mendapatkannya.

### Mirror

Linux, Windows, macOS, dan Android membaca `nsgo-update.yaml` beserta paketnya lebih dulu melalui `updates.mirrors`, masing-masing prefiks https yang diletakkan di depan URL lengkap, seperti `https://mirror.example/https://github.com/OWNER/REPO/releases/latest/download/nsgo-update.yaml`, lalu dari feed itu sendiri.

- Sumber yang berhasil terakhir kali dicoba lebih dulu. Satu pemeriksaan membagi waktunya ke tiap sumber, dan unduhan yang berhenti di satu sumber dilanjutkan dari sumber berikutnya.
- Tanda tangan manifes dan SHA-256 tiap paket menentukan apa yang dipasang, jadi mirror bisa gagal tetapi tidak bisa mengubah pembaruan. Manifes yang lebih lama daripada yang sudah diterima aplikasi ditolak.
- `updater.SetMirrors(cx, list)` mengganti daftar itu, misalnya dengan sumber pilihan pengguna; `nil` memulihkan daftar dari `nsgo.yaml`. `updater.Mirrors(cx)` melaporkannya.
- `updatehttp.Use(client)`, dari `github.com/nsgo-dev/nsgo/updater/updatehttp`, mengirim permintaan ini lewat `*http.Client` milik aplikasi, misalnya yang memakai proxy pengguna. Hanya dengan itu aplikasi menautkan `net/http`.

### Kanal

Kanal menentukan siapa yang memperbarui aplikasi. `-channel` menimpa `updates.channel`:

| Kanal | Untuk | Pembaruan |
| --- | --- | --- |
| `direct` | GitHub, situs web Anda, Homebrew, dan winget | Aplikasi memperbarui sendiri |
| `store` | Toko aplikasi dan Flathub | Toko yang mengurus ([paket toko](stores.md)) |
| `steam` | Steam | Steam yang mengurus ([depot](stores.md#depot-steam)) |
| `none` | Distribusi Linux dan pengemas ulang | Tidak ada |

Jangan pernah mengunggah build langsung ke toko. Rilis langsung juga menulis cask Homebrew dan manifest winget ke `dist/releases`. Aplikasi yang dipasang toko, Flatpak, Nix, Scoop, atau TestFlight menyerahkan pembaruan kepada mereka.

### Salinan di Linux

Di Linux, aplikasi memeriksa saat mulai dari mana salinannya berasal, dan secara bawaan hanya memperbarui yang dirilis NSGo:

| Salinan | Bawaan |
| --- | --- |
| AppImage di folder yang dapat ditulisi pengguna | Mengganti dirinya sendiri |
| Paket `.deb` atau Arch yang dibuat `nsgo build` untuk `direct` | Memasang versi berikutnya lewat apt (jika tidak ada, dpkg) atau pacman, atau menawarkan halamannya bila tak ada agen polkit yang bisa meminta kata sandi |
| Berkas eksekusi yang tidak dipasang apa pun, atau AppImage hanya-baca | Menawarkan halaman rilis |
| Paket lainnya: milik distribusi, PPA, atau AUR, rpm, Nix, Guix, Homebrew, Flatpak, atau Snap | Menyerahkannya ke pengelola paketnya |

`nsgo build` menandai paket direct-nya di metadatanya (`NSGo-Channel: direct`, `xdata = nsgo-channel=direct`), yang tidak dibawa paket yang dibangun ulang dari berkas rilis, jadi pemaket tidak perlu mengubah apa pun. Untuk memutuskan sendiri, atur kebijakan sebelum `nsgo.Run`:

```go
updater.Configure(updater.Config{Policy: func(o updater.Origin) updater.Action {
	if o.Manager == "pacman" {
		return updater.ActionPackage // perbarui juga build AUR
	}
	return updater.DefaultPolicy(o)
}})
```

Kebijakan mengembalikan `ActionPackage`, `ActionReplace`, `ActionPage`, atau `ActionNone`: memasang paket, mengganti AppImage, menawarkan halaman, atau membiarkan salinan.

### Salinan di Windows

Di Windows, salinan di folder tempat setup memasangnya menjalankan setup rilis berikutnya, yang memasang secara senyap dan membuka aplikasi lagi setelah handler `OnQuitRequest` aplikasi mengizinkannya keluar; jika salah satunya membatalkan, aplikasi tetap berjalan dan setup memasang saat aplikasi ditutup berikutnya. `windows.portable: true` juga merilis executable-nya saja, `<name>-<version>-windows-<arch>.exe`, untuk pengguna yang menjalankannya di tempat mereka menaruhnya:

| Salinan | Bawaan |
| --- | --- |
| Dipasang oleh setup, yang dijalankan pengguna atau winget | Menjalankan setup berikutnya |
| Executable portabel, di folder yang bisa ditulisi pengguna | Mengganti dirinya sendiri, menyimpan yang lama sebagai `<name>.exe.old` sampai peluncuran berikutnya |
| Keduanya, di folder yang tidak bisa ditulisi pengguna | Menawarkan halaman rilis |
| Dipasang oleh Scoop atau paket MSIX, atau oleh winget sebagai paket portabel | Menyerahkan pembaruan kepada mereka |

Executable portabel membawa pemberitahuan lisensinya di dalamnya, jadi paketnya tidak boleh berisi apa pun lagi: tanpa resource, library, perintah, atau `windows.command_line`. `updater.Origin` melaporkan setup sebagai `Manager: "setup"` dan salinan portabel sebagai `OriginPortable`, dan `Policy` yang sama yang memutuskan. `Manager` bernilai `"winget"` jika manifest yang ditulis NSGo menjalankan setup atau winget memasang paket portabel, dan `"Scoop"` atau `"MSIX"` untuk salinan mereka. Di macOS, aplikasi yang dipasang cask Homebrew adalah `OriginBundle` dengan `Manager: "Homebrew"`, yang mengganti dirinya sendiri seperti yang lain, karena cask menyatakan `auto_updates true`.

### Memeriksa dari aplikasi

- `updater.Check(cx)` memeriksa sekarang, seperti item menu; `updater.CheckInBackground(cx)` hanya bersuara bila ada yang baru; `updater.CheckDaily(cx)` paling banyak sekali sehari.
- `updater.Status(cx)` mengikuti state, termasuk kemajuan unduhan di Linux, Windows, macOS, dan Android.
- `updater.SetAutomaticChecks`, `updater.SetAutomaticDownloads` dan `updater.SetChannel` menyimpan pilihan pengguna.
- Dengan unduhan otomatis, `updates.automatic_downloads`, pemeriksaan di latar belakang mengunduh versi baru tanpa bertanya: Linux, Windows, dan macOS memasangnya saat aplikasi ditutup, dan Android menawarkannya setelah terunduh.
- `updater.CapabilityOf(cx)` memberi tahu cara salinan ini diperbarui, dan di Linux, Windows, dan macOS dari mana asalnya (`Origin`), tanpa permintaan jaringan.

Build pengembangan tidak pernah diperbarui.

### Antarmuka pembaruan sendiri

`updater.Check` menampilkan peringatan NSGo. Untuk menampilkan milik Anda, pakai langkah yang sama:

```go
updater.Find(cx, false, func(u updater.Update) {
	if !u.Found() {
		return
	}
	// Tampilkan u.Version dan catatan u.Releases: setiap rilis sejak yang sedang berjalan.
	if u.Size == 0 {
		cx.OpenURL(u.Page, nil) // salinan ini tidak bisa memasangnya sendiri
		return
	}
	updater.Download(cx, u, func(err error) {
		if err == nil {
			updater.InstallOnQuit(cx) // atau updater.Install(cx, nil) untuk memulai ulang sekarang
		}
	})
})
```

- `true` pada `Find` memeriksa seperti pemeriksaan otomatis, termasuk peluncuran bertahap. Ini juga menemukan versi yang dilewati pengguna di jendela NSGo: jangan beri tahu tentang `updater.Status(cx).Skipped`.
- `Notes` setiap rilis berupa Markdown dalam bahasa yang ditampilkan aplikasi, atau catatan bawaan. Catatan yang disimpan dalam file di sebelah manifes memiliki `Markdown` kosong sampai `updater.LoadNotes(cx, r.Notes, func(markdown string, err error) {…})` membacanya. Tampilkan dengan `ui.TextView{Markdown: markdown}`.
- `updater.Status(cx)` mengikuti unduhan (`Phase`, `Loaded`, `Total`) sampai pembaruan siap (`PhaseReady`).
- `Install` memasang sekarang dan memulai ulang. `InstallOnQuit` memasang saat aplikasi ditutup, di Linux, Windows, dan macOS; installer Android bertanya kepada pengguna, jadi pakai `Install` di sana.

### Mengatur saat berjalan

`updater.Configure`, sebelum `nsgo.Run`, menggantikan yang diambil `nsgo build` dari `updates` di `nsgo.yaml`, untuk aplikasi yang dibangun dengan cara lain, seperti `go build` atau Nix, atau yang memutuskan saat mulai:

```go
updater.Configure(updater.Config{
	Version:  version, // seperti yang diatur build Anda
	Feed:     "https://example.com/downloads/nsgo-update.yaml",
	Keys:     []string{"mldsa65-ed25519:…"}, // updates.key
	Feeds:    map[string]string{"nightly": "https://example.com/nightly/nsgo-update.yaml"},
	Channels: map[string][]string{"nightly": {"beta", ""}},
	Schedule: &updater.Schedule{Checks: true, Downloads: true},
})
nsgo.Run(app)
```

- Setiap bidang yang diisi menggantikan milik `nsgo.yaml`; bidang kosong mempertahankannya. Ada juga `Mirrors`, `Target` dan `Policy`.
- Build yang tidak dibuat `nsgo build` memperbarui dirinya sendiri begitu menyebut feed; `nsgo dev` tidak pernah memeriksa.
- `Feeds` memberi kanal manifesnya sendiri, dan `Channels` menyatakan kanal mana yang juga diambil sebuah kanal. Kanal yang tidak disebut mengambil miliknya sendiri dan aliran bawaan.
- Linux, Windows, macOS, dan Android membacanya.
