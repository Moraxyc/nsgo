---
title: Menjalankan dan debugging
description: Jalankan aplikasi di mana saja dengan hot reload, dan periksa galat, pembaruan, tata letak, dan kecepatannya.
group: Perangkat bantu
order: 55
---

## Menjalankan

```sh
nsgo dev
```

`dev` mem-build dan membuka aplikasi, lalu mem-build ulang dan memulai ulang setiap kali Anda menyimpan. Dalam satu sesi, jendela mempertahankan ukuran, layar penuh, dan, kecuali di Wayland, tempatnya, dan tumpukan navigasi mempertahankan halamannya; `core.DevKeep` mempertahankan state lain di antara restart.

Jalankan di tempat lain dengan `-target`, dan pilih perangkat dengan `-device`:

```sh
nsgo dev -target tui                # terminal cells; diagnostics in .nsgo/tui.log
nsgo dev -target web                # in the browser, at the address it prints, on -port (8080 by default)
nsgo dev -target ios_simulator      # in the iOS simulator
nsgo dev -target ios                # on the connected iPhone, signed by Xcode
nsgo dev -target tvos_simulator     # in the Apple TV simulator
nsgo dev -target watchos_simulator  # in the Apple Watch simulator
nsgo dev -target android            # on a connected device or emulator, over adb
nsgo dev -target miniprogram_wechat # in WeChat DevTools (also _qq, _alipay, _douyin)
```

`-h` mendaftar semua flag. `-host 127.0.0.1` menjaga server dev di luar jaringan. Argumen setelah `--` diteruskan ke aplikasi desktop atau terminal setiap kali dimulai, setelah flag engine: `nsgo dev -- notes.md --port 42`.

Untuk siklus lebih cepat: build ulang simulator iOS hanya mengganti executable, dan `-target android -android-host` menjalankan Go di mesin Anda sementara antarmuka berjalan di ponsel.

### Layanan

`dev.services` memulai proses di samping aplikasi, seperti database dan server Anda, menunggu sampai masing-masing siap, dan menghentikannya saat `dev` berakhir:

```yaml
dev:
  services:
    - name: db
      run: docker compose up db              # sh -c, or cmd /C on Windows, in the project's directory
      ready: 127.0.0.1:5432                  # a host:port that accepts TCP, or an http(s) URL answering below 400
    - name: server
      run: go run ./cmd/server
      ready: http://127.0.0.1:8080/healthz
      watch: [api, server, cmd/server]       # restarts this service alone when their Go or YAML files change
  env:
    SERVER_URL: http://localhost:8080
```

- `watch` memulai ulang layanan saat file-nya berubah.
- `dev.env` ditambahkan ke lingkungan aplikasi di mesin ini.
- `-services=false` melewatinya.

## Debugger Go

Taruh [Delve](https://github.com/go-delve/delve/blob/master/Documentation/installation/README.md) di `PATH` sebagai `dlv`, lalu:

```sh
nsgo dev -target native -debug
```

Hubungkan editor Anda ke port yang dicetak Delve. Di VS Code:

```json
{
  "name": "Attach to NSGo",
  "type": "go",
  "request": "attach",
  "mode": "remote",
  "debugAdapter": "dlv-dap",
  "host": "127.0.0.1",
  "port": 40000
}
```

Di GoLand, gunakan konfigurasi **Go Remote**. Setelah setiap build ulang, hubungkan lagi. Berfungsi di desktop.

## Pratinjau komponen

Tulis fungsi `PreviewXxx` di balik build tag `nsgopreview`:

```go
//go:build nsgopreview

package components

import "github.com/nsgo-dev/nsgo/core"

func PreviewEmpty(cx *core.Scope) core.Node {
    return core.Text{Content: "No items"}
}
```

```sh
nsgo dev -preview ./components
nsgo dev -target web -preview ./components
```

Pilih data contoh, bahasa, terang atau gelap, ukuran, dan arah. Menyimpan mempertahankan pilihan Anda. Tag ini menjaga pratinjau di luar build rilis.

## Galat

Build yang gagal atau panic saat render tampil di atas aplikasi, dengan tombol untuk menyalinnya dan build lagi. Command+R (Control+R di tempat lain) mem-build ulang kapan saja. Keluaran `log.Print` tampil di terminal.

`nsgo check` memeriksa aplikasi, memeriksa katalog, memperingatkan kelas Tailwind statis yang tidak dikenal, dan memperingatkan ketika kode menggunakan API NSGo tanpa pelindung yang ditandai tidak didukung atau didukung sebagian pada target yang dideklarasikan di `nsgo.yaml` (atau diteruskan ke `-target`); lindungi penggunaan yang disengaja dengan build tag Go, pemeriksaan runtime (seperti `cx.Env().HasWebView()`, `desktop.IsAvailable(cx)`, `cx.Env().OS()`, `runtime.GOOS`, atau `core.Show`), atau komentar `// nsgo:allow-capability`. Beberapa jalur sebelum flag-nya (masing-masing berupa direktori atau pohon `dir/...`) diperiksa bersama jika berbagi modul yang sama, dan secara bergiliran jika tidak. `-target all` memeriksa setiap platform dari Mac, dan `-format json` mencetak setiap galat dan peringatan sebagai satu dokumen JSON di stdout (`version`, `ok`, `root`, `errors`, `warnings`, `diagnostics`) sambil tetap menampilkan baris progres di stderr.

### Log aplikasi Apple yang dikemas

Di platform Apple, logger Go menulis ke log terpadu. Di Console, filter berdasarkan bundle ID, atau:

```sh
log show --last 10m --predicate 'subsystem == "dev.example.hello"'
```

Jauhkan rahasia dari log: log bersifat publik.

### Tampilan web di Linux

Di Ubuntu 24.04 dan setelahnya, AppArmor bisa menghentikan sandbox WebKitGTK, dan tampilan web menampilkan placeholder. Gunakan profil bubblewrap distribusi Anda, seperti `bwrap-userns-restrict`, atau minta administrator memuatnya ([contoh](https://github.com/nsgo-dev/nsgo/blob/main/.github/workflows/test.yml)). Untuk pengembangan lokal dengan halaman tepercaya saja, `WEBKIT_DISABLE_SANDBOX_THIS_IS_DANGEROUS=1` mematikan sandbox.

## DevTools

```sh
nsgo dev -devtools
```

DevTools terbuka di browser, untuk target apa pun, termasuk ponsel:

- **Elements**: pohon view, dengan komponen, baris sumber, selektor tes, gaya, dan kotak setiap view. **Pick** menemukan view dengan menekannya.
- **State**: sinyal Anda dan nilainya, bisa diedit.
- **Profiler**: waktu setiap pembaruan, dan baris yang menyebabkannya.
- **Causal**: penulisan mana yang menjalankan komputasi mana.
- **Recorder**: mengubah tindakan Anda menjadi tes `nsgotest`.
- **Highlight updates** dan **Layout**: seperti `-highlight` dan `-layout` di bawah.

DevTools membutuhkan token di alamat yang dicetak `nsgo dev`, sehingga orang lain di jaringan Anda tidak bisa mengaksesnya.

## Pembaruan

```sh
nsgo dev -highlight
```

`-highlight` menggarisi setiap view yang diubah pembaruan, sehingga penggambaran ulang yang terlalu luas terlihat.

```sh
nsgo dev -trace
```

`-trace` mencetak setiap pembaruan: view yang diubahnya, dan baris kode Anda yang menyebabkannya.

```text
── commit 12: 40 items, commit 1.65 ms
   after app/market.go:473 ×4, app/market.go:487 ×4, app/market.go:384
   ran 118 bindings, 18 effects, 5 memos
```

Banyak penulisan dari satu baris? Gabungkan dengan `cx.Batch`. `nsgo test -trace` mencetak hal yang sama dalam tes.

## Profil saat berjalan

Rekam CPU, heap, atau trace eksekusi dari aplikasi yang berjalan:

```sh
nsgo dev -target android -profile cpu -profile-duration 10s
go tool pprof -top .nsgo/profiles/cpu.pprof
```

`-profile heap` dan `-profile trace` bekerja dengan cara yang sama; buka file-nya dengan `go tool pprof` atau `go tool trace`.

## Tata letak

```sh
nsgo dev -layout
nsgo dev -layout=bounds,grid=4
```

`-layout` menggarisi border, padding, dan margin setiap view, dan `grid` menggambar grid. Sebuah panel menampilkan ukuran jendela, dan penggarisnya mengukur jarak antara dua titik. `Cmd+Option+Shift+L` (`Ctrl+Alt+Shift+L`) mengaktifkan dan menonaktifkannya.

## Kecepatan

```sh
nsgo dev -fps
nsgo dev -release -fps
```

`-fps` menampilkan waktu frame dan pembaruan. Ukur dengan `-release`, yang mem-build seperti `nsgo build`.

Untuk waktu mulai, kurangi saat frame pertama tampil dengan `core.ProcessStart()`.

## Bahasa dan mode tampilan

```sh
nsgo dev -lang zh-Hans
nsgo dev -lang en-XA   # accented and longer, to find untranslated and cut text
nsgo dev -lang ar-XB   # right to left
```

Lihat [Lokalisasi](localization.md).

## Agen

```sh
nsgo dev -automation
nsgo dev -target android -automation
nsgo dev -target web -automation
```

`-automation` memungkinkan agen AI memakai aplikasi yang berjalan seperti manusia: mendaftar jendela, membaca yang tampil, menekan, mengetik, menggulir, menyeret, dan mengambil tangkapan layar. Agen terhubung lewat MCP dengan `nsgo mcp`:

```sh
claude mcp add nsgo -- nsgo mcp
```

View dinamai dengan [selektor tes](testing.md#sebuah-tes). Hanya alat di mesin ini dengan token di `.nsgo/automation.yaml` yang bisa terhubung.

### Merekam tes

Agen bisa mengubah tindakannya menjadi tes: `record` di layar pertama, jalankan langkah-langkahnya, lalu `export` ke file `_test.go`. `nsgo test` memutarnya ulang tanpa agen:

```go
func TestRecorded(t *testing.T) {
	app := nsgotest.StartApp(t, App, nsgotest.Size(1280, 800), nsgotest.PendingAlerts())
	app.Press("id:add")
	app.Type("id:name", "Ada")
	app.WaitFor(`text:"Hello, Ada"`, 5*time.Second)
}
```

### Alat MCP yang didefinisikan aplikasi

`automation.Register` memberi agen sebuah alat dari aplikasi Anda:

```go
import (
    "context"
    "encoding/json"

    "github.com/nsgo-dev/nsgo/automation"
    "github.com/nsgo-dev/nsgo/core"
)

func registerSceneTool(cx *core.Scope, sceneID *core.Signal[string]) error {
    return automation.Register(cx, automation.Tool{
        Name:        "current_scene",
        Description: "Read the ID of the active scene",
        InputSchema: json.RawMessage(`{"type":"object"}`),
        Handler: func(_ context.Context, _ json.RawMessage) (any, error) {
            return map[string]string{"id": sceneID.Get()}, nil
        },
    })
}
```

Untuk hasil yang datang belakangan, gunakan `Start` dan panggil `reply` sekali:

```go
Start: func(ctx context.Context, _ json.RawMessage, reply func(any, error)) {
    cx.Post(func() {
        if ctx.Err() == nil {
            reply(map[string]string{"id": sceneID.Get()}, nil)
        }
    })
},
```

Alat hanya ada di `dev -automation` dan dalam tes. Dalam tes, panggil dengan `automation.Call`.

## Flag setiap build

Setiap build, termasuk yang dikemas, menerima flag berikut:

| Flag | Efek |
| --- | --- |
| `--nsgo-fps` | Menampilkan monitor kinerja |
| `--nsgo-lang=zh-Hans` | Mulai dalam suatu bahasa |
| `--nsgo-appearance=dark` | Mulai dalam `light`, `dark`, atau `system` |
| `--nsgo-os=ios` | Menjalankan build web sebagai platform lain, untuk melihat tata letaknya |

```sh
./Hello --nsgo-fps                                   # Windows and Linux
open Hello.app --args --nsgo-fps                     # macOS
xcrun simctl launch booted dev.example.hello --nsgo-fps
adb shell am start -n dev.example.hello/dev.oneo.nsgo.NsgoActivity --ez nsgo-fps true --es nsgo-lang de
```

Di web, taruh di query: `?nsgo-fps&nsgo-lang=de`.
