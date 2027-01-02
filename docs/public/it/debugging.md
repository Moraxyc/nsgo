---
title: Esecuzione e debug
description: Esegui un'app ovunque con il ricaricamento a caldo, e ispeziona errori, aggiornamenti, layout e velocità.
group: Strumenti
order: 55
---

## Eseguire

```sh
nsgo dev
```

`dev` compila e apre l'app, e la ricompila e riavvia a ogni salvataggio. In una sessione, la finestra mantiene le dimensioni, lo schermo intero e, tranne su Wayland, la posizione, e le pile di navigazione le loro pagine; `core.DevKeep` conserva altro stato tra i riavvii.

Eseguila altrove con `-target`, e scegli un dispositivo con `-device`:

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

`-h` elenca tutte le opzioni. `-host 127.0.0.1` tiene il server di sviluppo fuori dalla rete. Gli argomenti dopo `--` vanno a un'app desktop o da terminale a ogni avvio, dopo le opzioni del motore: `nsgo dev -- notes.md --port 42`.

Per cicli più rapidi: una ricompilazione per il simulatore iOS sostituisce solo l'eseguibile, e `-target android -android-host` esegue Go sulla tua macchina mentre l'interfaccia gira sul telefono.

### Servizi

`dev.services` avvia processi accanto all'app, come un database e il tuo server, attende che ognuno sia pronto e li ferma quando `dev` termina:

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

- `watch` riavvia un servizio quando cambiano i suoi file.
- `dev.env` si aggiunge all'ambiente dell'app su questa macchina.
- `-services=false` li salta.

## Debugger Go

Metti [Delve](https://github.com/go-delve/delve/blob/master/Documentation/installation/README.md) nel `PATH` come `dlv`, poi:

```sh
nsgo dev -target native -debug
```

Collega l'editor alla porta che stampa Delve. In VS Code:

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

In GoLand, usa una configurazione **Go Remote**. Dopo ogni ricompilazione, ricollegati. Funziona su desktop.

## Anteprime dei componenti

Scrivi funzioni `PreviewXxx` dietro il build tag `nsgopreview`:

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

Scegli dati di esempio, una lingua, chiaro o scuro, una dimensione e una direzione. Salvare conserva le tue scelte. Il tag tiene le anteprime fuori dalle build di rilascio.

## Errori

Una compilazione fallita o un panic durante il rendering compare sopra l'app, con pulsanti per copiarlo e ricompilare. Cmd+R (Ctrl+R altrove) ricompila in qualsiasi momento. L'output di `log.Print` compare nel terminale.

`nsgo check` verifica l'app, controlla i cataloghi, segnala le classi Tailwind statiche sconosciute e avvisa quando il codice utilizza un'API NSGo non protetta contrassegnata come non supportata o parzialmente supportata su una destinazione dichiarata in `nsgo.yaml` (o passata a `-target`); proteggi gli usi intenzionali con build tag Go, controlli a runtime (come `cx.Env().HasWebView()`, `desktop.IsAvailable(cx)`, `cx.Env().OS()`, `runtime.GOOS` o `core.Show`) oppure un commento `// nsgo:allow-capability`. Più percorsi prima dei flag (ciascuno una directory o un albero `dir/...`) vengono controllati insieme quando condividono un modulo, e uno alla volta altrimenti. `-target all` verifica tutte le piattaforme da un Mac, e `-format json` stampa ogni errore e avviso come un unico documento JSON su stdout (`version`, `ok`, `root`, `errors`, `warnings`, `diagnostics`) mantenendo le righe di avanzamento su stderr.

### Log delle app Apple impacchettate

Sulle piattaforme Apple, il logger di Go scrive nel log unificato. In Console, filtra per bundle ID, oppure:

```sh
log show --last 10m --predicate 'subsystem == "dev.example.hello"'
```

Tieni i segreti fuori dai log: sono pubblici.

### Viste web su Linux

Su Ubuntu 24.04 e successivi, AppArmor può bloccare la sandbox di WebKitGTK, e le viste web mostrano un segnaposto. Usa il profilo bubblewrap della tua distribuzione, come `bwrap-userns-restrict`, o fanne caricare uno a un amministratore ([un esempio](https://github.com/nsgo-dev/nsgo/blob/main/.github/workflows/test.yml)). Per lo sviluppo locale solo con pagine fidate, `WEBKIT_DISABLE_SANDBOX_THIS_IS_DANGEROUS=1` disattiva la sandbox.

## DevTools

```sh
nsgo dev -devtools
```

I DevTools si aprono nel browser, per qualsiasi target, telefoni compresi:

- **Elements**: l'albero delle viste, con componente, riga di codice, selettore di test, stile e riquadro di ciascuna. **Pick** trova una vista premendola.
- **State**: i tuoi segnali e i loro valori, modificabili.
- **Profiler**: il tempo di ogni aggiornamento e le righe che lo hanno causato.
- **Causal**: quali scritture hanno eseguito quali calcoli.
- **Recorder**: trasforma ciò che fai in un test `nsgotest`.
- **Highlight updates** e **Layout**: come `-highlight` e `-layout` qui sotto.

I DevTools richiedono il token nell'indirizzo che stampa `nsgo dev`, così gli altri sulla tua rete non vi accedono.

## Aggiornamenti

```sh
nsgo dev -highlight
```

`-highlight` contorna ogni vista che un aggiornamento cambia, così i ridisegni troppo ampi saltano all'occhio.

```sh
nsgo dev -trace
```

`-trace` stampa ogni aggiornamento: le viste cambiate e le righe del tuo codice che lo hanno causato.

```text
── commit 12: 40 items, commit 1.65 ms
   after app/market.go:473 ×4, app/market.go:487 ×4, app/market.go:384
   ran 118 bindings, 18 effects, 5 memos
```

Molte scritture da una riga? Raggruppale con `cx.Batch`. `nsgo test -trace` stampa lo stesso nei test.

## Profili in esecuzione

Cattura CPU, heap o una traccia di esecuzione dall'app in esecuzione:

```sh
nsgo dev -target android -profile cpu -profile-duration 10s
go tool pprof -top .nsgo/profiles/cpu.pprof
```

`-profile heap` e `-profile trace` funzionano allo stesso modo; apri i file con `go tool pprof` o `go tool trace`.

## Layout

```sh
nsgo dev -layout
nsgo dev -layout=bounds,grid=4
```

`-layout` contorna bordo, spaziatura interna e margine di ogni vista, e `grid` disegna una griglia. Un indicatore mostra la dimensione della finestra, e il suo righello misura tra due punti. `Cmd+Option+Shift+L` (`Ctrl+Alt+Shift+L`) lo attiva e disattiva.

## Velocità

```sh
nsgo dev -fps
nsgo dev -release -fps
```

`-fps` mostra i tempi di frame e aggiornamento. Misura con `-release`, che compila come `nsgo build`.

Per il tempo di avvio, sottrai `core.ProcessStart()` dal momento in cui compare il primo frame.

## Lingue e aspetto

```sh
nsgo dev -lang zh-Hans
nsgo dev -lang en-XA   # accented and longer, to find untranslated and cut text
nsgo dev -lang ar-XB   # right to left
```

Vedi [Localizzazione](localization.md).

## Agenti

```sh
nsgo dev -automation
nsgo dev -target android -automation
nsgo dev -target web -automation
```

`-automation` permette a un agente IA di usare l'app in esecuzione come una persona: elencare finestre, leggere ciò che compare, premere, scrivere, scorrere, trascinare e fare screenshot. Gli agenti si collegano via MCP con `nsgo mcp`:

```sh
claude mcp add nsgo -- nsgo mcp
```

Le viste si nominano con i [selettori di test](testing.md#un-test). Solo gli strumenti su questa macchina con il token in `.nsgo/automation.yaml` possono collegarsi.

### Registrare un test

Un agente può trasformare ciò che ha fatto in un test: `record` sulla prima schermata, poi i passi, poi `export` in un file `_test.go`. `nsgo test` lo riproduce senza l'agente:

```go
func TestRecorded(t *testing.T) {
	app := nsgotest.StartApp(t, App, nsgotest.Size(1280, 800), nsgotest.PendingAlerts())
	app.Press("id:add")
	app.Type("id:name", "Ada")
	app.WaitFor(`text:"Hello, Ada"`, 5*time.Second)
}
```

### Strumenti MCP definiti dall'app

`automation.Register` dà agli agenti uno strumento della tua app:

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

Per un risultato che arriva dopo, usa `Start` e chiama `reply` una sola volta:

```go
Start: func(ctx context.Context, _ json.RawMessage, reply func(any, error)) {
    cx.Post(func() {
        if ctx.Err() == nil {
            reply(map[string]string{"id": sceneID.Get()}, nil)
        }
    })
},
```

Gli strumenti esistono solo in `dev -automation` e nei test. Nei test, chiamali con `automation.Call`.

## Opzioni di ogni build

Ogni build, comprese quelle impacchettate, accetta queste opzioni:

| Opzione | Effetto |
| --- | --- |
| `--nsgo-fps` | Mostra il monitor delle prestazioni |
| `--nsgo-lang=zh-Hans` | Avvia in una lingua |
| `--nsgo-appearance=dark` | Avvia in `light`, `dark` o `system` |
| `--nsgo-os=ios` | Esegue una build web come un'altra piattaforma, per vederne il layout |

```sh
./Hello --nsgo-fps                                   # Windows and Linux
open Hello.app --args --nsgo-fps                     # macOS
xcrun simctl launch booted dev.example.hello --nsgo-fps
adb shell am start -n dev.example.hello/dev.oneo.nsgo.NsgoActivity --ez nsgo-fps true --es nsgo-lang de
```

Sul web, mettile nella query: `?nsgo-fps&nsgo-lang=de`.
