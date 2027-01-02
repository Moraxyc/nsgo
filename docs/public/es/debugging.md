---
title: Ejecución y depuración
description: Ejecuta una app en cualquier sitio con recarga en caliente, e inspecciona sus errores, actualizaciones, diseño y velocidad.
group: Herramientas
order: 55
---

## Ejecutar

```sh
nsgo dev
```

`dev` compila y abre la app, y la recompila y reinicia cada vez que guardas. Dentro de una sesión, la ventana conserva su tamaño, la pantalla completa y, salvo en Wayland, su sitio, y las pilas de navegación sus páginas; `core.DevKeep` conserva otro estado entre reinicios.

Ejecútala en otro sitio con `-target` y elige un dispositivo con `-device`:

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

`-h` lista todas las opciones. `-host 127.0.0.1` mantiene el servidor de desarrollo fuera de la red. Los argumentos tras `--` llegan a una app de escritorio o de terminal en cada arranque, tras las opciones del motor: `nsgo dev -- notes.md --port 42`.

Para ciclos más rápidos: una recompilación en el simulador de iOS solo sustituye el ejecutable, y `-target android -android-host` ejecuta Go en tu máquina mientras la interfaz corre en el teléfono.

### Servicios

`dev.services` arranca procesos junto a la app, como una base de datos y tu servidor, espera a que cada uno esté listo y los detiene al terminar `dev`:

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

- `watch` reinicia un servicio cuando cambian sus archivos.
- `dev.env` se añade al entorno de la app en esta máquina.
- `-services=false` los omite.

## Depurador de Go

Pon [Delve](https://github.com/go-delve/delve/blob/master/Documentation/installation/README.md) en el `PATH` como `dlv` y después:

```sh
nsgo dev -target native -debug
```

Conecta tu editor al puerto que imprime Delve. En VS Code:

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

En GoLand, usa una configuración **Go Remote**. Tras cada recompilación, vuelve a conectar. Funciona en escritorio.

## Vistas previas de componentes

Escribe funciones `PreviewXxx` tras la etiqueta de compilación `nsgopreview`:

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

Elige vistas previas, un idioma, claro u oscuro, un tamaño y una dirección. Guardar conserva tus elecciones. La etiqueta deja las vistas previas fuera de las compilaciones de publicación.

## Errores

Un error de compilación o un pánico al renderizar aparece sobre la app, con botones para copiarlo y recompilar. Comando+R (Control+R en otros sitios) recompila en cualquier momento. La salida de `log.Print` aparece en la terminal.

`nsgo check` revisa la app, comprueba los catálogos, avisa sobre clases estáticas de Tailwind desconocidas y advierte cuando el código usa una API de NSGo sin proteger marcada como no compatible o parcialmente compatible en un destino declarado en `nsgo.yaml` (o pasado con `-target`); protege los usos intencionados con etiquetas de compilación de Go, comprobaciones en tiempo de ejecución (como `cx.Env().HasWebView()`, `desktop.IsAvailable(cx)`, `cx.Env().OS()`, `runtime.GOOS` o `core.Show`) o un comentario `// nsgo:allow-capability`. Varias rutas antes de sus indicadores (cada una un directorio o un árbol `dir/...`) se revisan juntas cuando comparten un módulo y por turnos en caso contrario. `-target all` revisa todas las plataformas desde un Mac, y `-format json` imprime todos los errores y advertencias como un único documento JSON en stdout (`version`, `ok`, `root`, `errors`, `warnings`, `diagnostics`) manteniendo las líneas de progreso en stderr.

### Registros de apps empaquetadas de Apple

En plataformas Apple, el logger de Go escribe en el registro unificado. En Consola, filtra por el ID del paquete, o:

```sh
log show --last 10m --predicate 'subsystem == "dev.example.hello"'
```

No pongas secretos en los registros: son públicos.

### Vistas web en Linux

En Ubuntu 24.04 y posteriores, AppArmor puede bloquear el sandbox de WebKitGTK y las vistas web muestran un marcador. Usa el perfil de bubblewrap de tu distribución, como `bwrap-userns-restrict`, o pide a un administrador que cargue uno ([un ejemplo](https://github.com/nsgo-dev/nsgo/blob/main/.github/workflows/test.yml)). Solo para desarrollo local con páginas de confianza, `WEBKIT_DISABLE_SANDBOX_THIS_IS_DANGEROUS=1` desactiva el sandbox.

## DevTools

```sh
nsgo dev -devtools
```

DevTools se abre en el navegador, para cualquier objetivo, teléfonos incluidos:

- **Elements**: el árbol de vistas, con el componente, la línea de código, el selector de prueba, el estilo y la caja de cada vista. **Pick** encuentra una vista al pulsarla.
- **State**: tus señales y sus valores, editables.
- **Profiler**: el tiempo de cada actualización y las líneas que la causaron.
- **Causal**: qué escrituras ejecutaron qué cálculos.
- **Recorder**: convierte lo que haces en una prueba `nsgotest`.
- **Highlight updates** y **Layout**: como `-highlight` y `-layout` más abajo.

DevTools necesita el token de la dirección que imprime `nsgo dev`, así que nadie más de tu red puede acceder.

## Actualizaciones

```sh
nsgo dev -highlight
```

`-highlight` enmarca cada vista que cambia una actualización, para descubrir redibujados demasiado amplios.

```sh
nsgo dev -trace
```

`-trace` imprime cada actualización: las vistas que cambió y las líneas de tu código que la causaron.

```text
── commit 12: 40 items, commit 1.65 ms
   after app/market.go:473 ×4, app/market.go:487 ×4, app/market.go:384
   ran 118 bindings, 18 effects, 5 memos
```

¿Muchas escrituras desde una línea? Agrúpalas con `cx.Batch`. `nsgo test -trace` imprime lo mismo en las pruebas.

## Perfiles en tiempo de ejecución

Captura CPU, heap o una traza de ejecución de la app en marcha:

```sh
nsgo dev -target android -profile cpu -profile-duration 10s
go tool pprof -top .nsgo/profiles/cpu.pprof
```

`-profile heap` y `-profile trace` funcionan igual; abre los archivos con `go tool pprof` o `go tool trace`.

## Diseño

```sh
nsgo dev -layout
nsgo dev -layout=bounds,grid=4
```

`-layout` dibuja el borde, el padding y el margen de cada vista, y `grid` dibuja una cuadrícula. Un indicador muestra el tamaño de la ventana y su regla mide entre dos puntos. `Cmd+Option+Shift+L` (`Ctrl+Alt+Shift+L`) lo alterna.

## Velocidad

```sh
nsgo dev -fps
nsgo dev -release -fps
```

`-fps` muestra los tiempos de fotogramas y actualizaciones. Mide con `-release`, que compila como `nsgo build`.

Para el tiempo de arranque, resta `core.ProcessStart()` del momento en que aparece tu primer fotograma.

## Idiomas y apariencia

```sh
nsgo dev -lang zh-Hans
nsgo dev -lang en-XA   # accented and longer, to find untranslated and cut text
nsgo dev -lang ar-XB   # right to left
```

Consulta [Localización](localization.md).

## Agentes

```sh
nsgo dev -automation
nsgo dev -target android -automation
nsgo dev -target web -automation
```

`-automation` permite que un agente de IA use la app en marcha como una persona: listar ventanas, leer lo que se muestra, pulsar, escribir, desplazar, arrastrar y hacer capturas. Los agentes se conectan por MCP con `nsgo mcp`:

```sh
claude mcp add nsgo -- nsgo mcp
```

Las vistas se nombran con [selectores de prueba](testing.md#una-prueba). Solo las herramientas de esta máquina con el token de `.nsgo/automation.yaml` pueden conectarse.

### Grabar una prueba

Un agente puede convertir lo que hizo en una prueba: `record` en la primera pantalla, da los pasos y luego `export` a un archivo `_test.go`. `nsgo test` la reproduce sin el agente:

```go
func TestRecorded(t *testing.T) {
	app := nsgotest.StartApp(t, App, nsgotest.Size(1280, 800), nsgotest.PendingAlerts())
	app.Press("id:add")
	app.Type("id:name", "Ada")
	app.WaitFor(`text:"Hello, Ada"`, 5*time.Second)
}
```

### Herramientas MCP definidas por la app

`automation.Register` ofrece a los agentes una herramienta propia de tu app:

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

Para un resultado que llega más tarde, usa `Start` y llama a `reply` una vez:

```go
Start: func(ctx context.Context, _ json.RawMessage, reply func(any, error)) {
    cx.Post(func() {
        if ctx.Err() == nil {
            reply(map[string]string{"id": sceneID.Get()}, nil)
        }
    })
},
```

Las herramientas solo existen en `dev -automation` y en las pruebas. En las pruebas, llámalas con `automation.Call`.

## Opciones de cualquier compilación

Cualquier compilación, incluidas las empaquetadas, acepta estas opciones:

| Opción | Efecto |
| --- | --- |
| `--nsgo-fps` | Muestra el monitor de rendimiento |
| `--nsgo-lang=zh-Hans` | Arranca en un idioma |
| `--nsgo-appearance=dark` | Arranca en `light`, `dark` o `system` |
| `--nsgo-os=ios` | Ejecuta una compilación web como otra plataforma, para previsualizar su diseño |

```sh
./Hello --nsgo-fps                                   # Windows and Linux
open Hello.app --args --nsgo-fps                     # macOS
xcrun simctl launch booted dev.example.hello --nsgo-fps
adb shell am start -n dev.example.hello/dev.oneo.nsgo.NsgoActivity --ez nsgo-fps true --es nsgo-lang de
```

En la web, ponlas en la consulta: `?nsgo-fps&nsgo-lang=de`.
