---
title: Çalıştırma ve hata ayıklama
description: Bir uygulamayı her yerde anında yeniden yüklemeyle çalıştırın; hatalarını, güncellemelerini, yerleşimini ve hızını inceleyin.
group: Araç zinciri
order: 55
---

## Çalıştırmak

```sh
nsgo dev
```

`dev` uygulamayı derler ve açar; her kaydettiğinizde yeniden derler ve yeniden başlatır. Bir oturum içinde pencere boyutunu, tam ekranını ve Wayland dışında yerini, gezinme yığınları sayfalarını korur; `core.DevKeep` diğer durumları yeniden başlatmalar arasında korur.

`-target` ile başka yerde çalıştırın ve `-device` ile bir cihaz seçin:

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

`-h` her bayrağı listeler. `-host 127.0.0.1` geliştirme sunucusunu ağın dışında tutar. `--` sonrasındaki argümanlar, masaüstü veya terminal uygulamasına her başlatılışta motorun bayraklarından sonra verilir: `nsgo dev -- notes.md --port 42`.

Daha hızlı döngüler için: iOS simülatörü yeniden derlemesi yalnızca yürütülebilir dosyayı değiştirir ve `-target android -android-host`, arayüz telefonda çalışırken Go'yu makinenizde çalıştırır.

### Servisler

`dev.services`, veritabanı ve sunucunuz gibi süreçleri uygulamanın yanında başlatır, her birinin hazır olmasını bekler ve `dev` bittiğinde durdurur:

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

- `watch`, dosyaları değiştiğinde bir servisi yeniden başlatır.
- `dev.env`, bu makinede uygulamanın ortamına eklenir.
- `-services=false` onları atlar.

## Go hata ayıklayıcı

[Delve](https://github.com/go-delve/delve/blob/master/Documentation/installation/README.md)'yi `PATH` içine `dlv` olarak koyun, sonra:

```sh
nsgo dev -target native -debug
```

Düzenleyicinizi Delve'nin yazdırdığı porta bağlayın. VS Code'da:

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

GoLand'de bir **Go Remote** yapılandırması kullanın. Her yeniden derlemeden sonra yeniden bağlanın. Masaüstünde çalışır.

## Bileşen önizlemeleri

`nsgopreview` derleme etiketinin arkasına `PreviewXxx` fonksiyonları yazın:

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

Örnek veri, dil, açık veya koyu, boyut ve yön seçin. Kaydetmek seçimlerinizi korur. Etiket önizlemeleri yayın derlemelerinin dışında tutar.

## Hatalar

Başarısız bir derleme veya çizim sırasındaki bir panic, kopyalama ve yeniden derleme düğmeleriyle uygulamanın üzerinde gösterilir. Command+R (başka yerlerde Control+R) her an yeniden derler. `log.Print` çıktısı terminalde görünür.

`nsgo check` uygulamayı denetler, katalogları kontrol eder, bilinmeyen statik Tailwind sınıfları için uyarı verir ve kod `nsgo.yaml` içinde bildirilen (veya `-target` ile verilen) bir hedefte desteklenmiyor ya da kısmen destekleniyor olarak işaretlenmiş bir NSGo API'sini korumasız kullandığında uyarır; kasıtlı kullanımları Go derleme etiketleri, çalışma zamanı kontrolleri (`cx.Env().HasWebView()`, `desktop.IsAvailable(cx)`, `cx.Env().OS()`, `runtime.GOOS` veya `core.Show` gibi) ya da `// nsgo:allow-capability` yorumu ile koruyun. Bayraklarından önceki birden fazla yol (her biri bir dizin veya `dir/...` ağacı) aynı modülü paylaşıyorsa birlikte, aksi hâlde sırayla denetlenir. `-target all` bir Mac'ten her platformu denetler; `-format json` ise ilerleme satırlarını stderr'de tutarken tüm hata ve uyarıları stdout'a tek bir JSON belgesi (`version`, `ok`, `root`, `errors`, `warnings`, `diagnostics`) olarak yazar.

### Paketlenmiş Apple uygulamalarının günlükleri

Apple platformlarında Go günlükçüsü birleşik günlüğe yazar. Console'da paket kimliğine göre süzün veya:

```sh
log show --last 10m --predicate 'subsystem == "dev.example.hello"'
```

Gizli bilgileri günlüklerden uzak tutun: günlükler herkese açıktır.

### Linux'ta web görünümleri

Ubuntu 24.04 ve sonrasında AppArmor, WebKitGTK'nın korumalı alanını durdurabilir ve web görünümleri yer tutucu gösterir. Dağıtımınızın `bwrap-userns-restrict` gibi bubblewrap profilini kullanın veya bir yöneticiye yükletin ([bir örnek](https://github.com/nsgo-dev/nsgo/blob/main/.github/workflows/test.yml)). Yalnızca güvenilir sayfalarla yerel geliştirme için `WEBKIT_DISABLE_SANDBOX_THIS_IS_DANGEROUS=1` korumalı alanı kapatır.

## DevTools

```sh
nsgo dev -devtools
```

DevTools, telefonlar dahil her hedef için tarayıcıda açılır:

- **Elements**: her görünümün bileşeni, kaynak satırı, test seçicisi, stili ve kutusuyla görünüm ağacı. **Pick** bir görünümü ona basarak bulur.
- **State**: sinyalleriniz ve değerleri, düzenlenebilir.
- **Profiler**: her güncellemenin süresi ve ona neden olan satırlar.
- **Causal**: hangi yazmaların hangi hesaplamaları çalıştırdığı.
- **Recorder**: yaptıklarınızı bir `nsgotest` testine dönüştürür.
- **Highlight updates** ve **Layout**: aşağıdaki `-highlight` ve `-layout` gibi.

DevTools, `nsgo dev`'in yazdırdığı adresteki belirteci gerektirir; böylece ağınızdaki başkaları erişemez.

## Güncellemeler

```sh
nsgo dev -highlight
```

`-highlight` bir güncellemenin değiştirdiği her görünümün çevresini çizer; böylece fazla geniş yeniden çizimler fark edilir.

```sh
nsgo dev -trace
```

`-trace` her güncellemeyi yazdırır: değiştirdiği görünümleri ve ona neden olan kod satırlarınızı.

```text
── commit 12: 40 items, commit 1.65 ms
   after app/market.go:473 ×4, app/market.go:487 ×4, app/market.go:384
   ran 118 bindings, 18 effects, 5 memos
```

Tek satırdan çok sayıda yazma mı var? Onları `cx.Batch` ile toplayın. `nsgo test -trace` testlerde aynısını yazdırır.

## Çalışma zamanı profilleri

Çalışan uygulamadan CPU, heap veya yürütme izi yakalayın:

```sh
nsgo dev -target android -profile cpu -profile-duration 10s
go tool pprof -top .nsgo/profiles/cpu.pprof
```

`-profile heap` ve `-profile trace` aynı şekilde çalışır; dosyaları `go tool pprof` veya `go tool trace` ile açın.

## Yerleşim

```sh
nsgo dev -layout
nsgo dev -layout=bounds,grid=4
```

`-layout` her görünümün kenarlığını, iç ve dış boşluğunu çizer; `grid` bir ızgara çizer. Bir gösterge pencerenin boyutunu gösterir ve cetveli iki nokta arasını ölçer. `Cmd+Option+Shift+L` (`Ctrl+Alt+Shift+L`) onu açıp kapatır.

## Hız

```sh
nsgo dev -fps
nsgo dev -release -fps
```

`-fps` kare ve güncelleme sürelerini gösterir. `nsgo build` gibi derleyen `-release` ile ölçün.

Açılış süresi için ilk karenizin göründüğü andan `core.ProcessStart()`'ı çıkarın.

## Diller ve görünüm

```sh
nsgo dev -lang zh-Hans
nsgo dev -lang en-XA   # accented and longer, to find untranslated and cut text
nsgo dev -lang ar-XB   # right to left
```

[Yerelleştirme](localization.md) bölümüne bakın.

## Ajanlar

```sh
nsgo dev -automation
nsgo dev -target android -automation
nsgo dev -target web -automation
```

`-automation`, bir yapay zekâ ajanının çalışan uygulamayı bir insan gibi kullanmasını sağlar: pencereleri listelemek, görüneni okumak, basmak, yazmak, kaydırmak, sürüklemek ve ekran görüntüsü almak. Ajanlar `nsgo mcp` ile MCP üzerinden bağlanır:

```sh
claude mcp add nsgo -- nsgo mcp
```

Görünümler [test seçicileriyle](testing.md#bir-test) adlandırılır. Yalnızca bu makinedeki, `.nsgo/automation.yaml` içindeki belirteci olan araçlar bağlanabilir.

### Test kaydetmek

Bir ajan yaptıklarını bir teste dönüştürebilir: ilk ekranda `record`, adımları uygulamak, ardından bir `_test.go` dosyasına `export`. `nsgo test` onu ajan olmadan yeniden oynatır:

```go
func TestRecorded(t *testing.T) {
	app := nsgotest.StartApp(t, App, nsgotest.Size(1280, 800), nsgotest.PendingAlerts())
	app.Press("id:add")
	app.Type("id:name", "Ada")
	app.WaitFor(`text:"Hello, Ada"`, 5*time.Second)
}
```

### Uygulama tanımlı MCP araçları

`automation.Register`, ajanlara uygulamanıza ait bir araç verir:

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

Sonradan gelen bir sonuç için `Start` kullanın ve `reply`'ı bir kez çağırın:

```go
Start: func(ctx context.Context, _ json.RawMessage, reply func(any, error)) {
    cx.Post(func() {
        if ctx.Err() == nil {
            reply(map[string]string{"id": sceneID.Get()}, nil)
        }
    })
},
```

Araçlar yalnızca `dev -automation` ve testlerde vardır. Testlerde onları `automation.Call` ile çağırın.

## Her derlemenin bayrakları

Paketlenmişler dahil her derleme şu bayrakları alır:

| Bayrak | Etkisi |
| --- | --- |
| `--nsgo-fps` | Performans izleyicisini gösterir |
| `--nsgo-lang=zh-Hans` | Bir dilde başlatır |
| `--nsgo-appearance=dark` | `light`, `dark` veya `system` olarak başlatır |
| `--nsgo-os=ios` | Bir web derlemesini, yerleşimini önizlemek için başka bir platform gibi çalıştırır |

```sh
./Hello --nsgo-fps                                   # Windows and Linux
open Hello.app --args --nsgo-fps                     # macOS
xcrun simctl launch booted dev.example.hello --nsgo-fps
adb shell am start -n dev.example.hello/dev.oneo.nsgo.NsgoActivity --ez nsgo-fps true --es nsgo-lang de
```

Web'de bunları sorguya koyun: `?nsgo-fps&nsgo-lang=de`.
