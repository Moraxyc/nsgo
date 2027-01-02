---
title: Запуск и отладка
description: Запускайте приложение где угодно с горячей перезагрузкой и изучайте его ошибки, обновления, раскладку и скорость.
group: Инструменты
order: 55
---

## Запуск

```sh
nsgo dev
```

`dev` собирает и открывает приложение, а при каждом сохранении пересобирает и перезапускает его. В пределах сессии окно сохраняет размер, полноэкранный режим и, кроме Wayland, своё место, а стеки навигации — свои страницы; `core.DevKeep` сохраняет другое состояние между перезапусками.

Запускайте в другом месте с `-target` и выбирайте устройство с `-device`:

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

`-h` перечисляет все флаги. `-host 127.0.0.1` закрывает сервер разработки от сети. Аргументы после `--` получает настольное или терминальное приложение при каждом запуске, после флагов движка: `nsgo dev -- notes.md --port 42`.

Для более быстрого цикла: пересборка для симулятора iOS заменяет только исполняемый файл, а `-target android -android-host` запускает Go на вашей машине, пока интерфейс работает на телефоне.

### Сервисы

`dev.services` запускает процессы рядом с приложением, например базу данных и ваш сервер, ждёт готовности каждого и останавливает их, когда `dev` завершается:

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

- `watch` перезапускает сервис, когда меняются его файлы.
- `dev.env` добавляется к окружению приложения на этой машине.
- `-services=false` их пропускает.

## Отладчик Go

Положите [Delve](https://github.com/go-delve/delve/blob/master/Documentation/installation/README.md) в `PATH` под именем `dlv`, затем:

```sh
nsgo dev -target native -debug
```

Подключите редактор к порту, который выводит Delve. В VS Code:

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

В GoLand используйте конфигурацию **Go Remote**. После каждой пересборки подключайтесь снова. Работает на компьютерах.

## Предпросмотр компонентов

Пишите функции `PreviewXxx` за тегом сборки `nsgopreview`:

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

Выбирайте тестовые данные, язык, светлый или тёмный вид, размер и направление. Сохранение запоминает выбор. Тег не пускает предпросмотры в выпускные сборки.

## Ошибки

Ошибка сборки или panic при отрисовке показывается поверх приложения, с кнопками, чтобы скопировать её и собрать снова. Command+R (Control+R в других системах) пересобирает в любой момент. Вывод `log.Print` появляется в терминале.

`nsgo check` проверяет приложение, проверяет каталоги, предупреждает о неизвестных статических классах Tailwind и предупреждает, когда код использует незащищённый API NSGo, отмеченный как неподдерживаемый или частично поддерживаемый для целевой платформы, объявленной в `nsgo.yaml` (или переданной в `-target`); защищайте намеренное использование с помощью тегов сборки Go, проверок во время выполнения (например, `cx.Env().HasWebView()`, `desktop.IsAvailable(cx)`, `cx.Env().OS()`, `runtime.GOOS` или `core.Show`) или комментария `// nsgo:allow-capability`. Несколько путей перед флагами (каждый — каталог или дерево `dir/...`) проверяются вместе, если они относятся к одному модулю, и по очереди в противном случае. `-target all` проверяет все платформы с Mac, а `-format json` выводит все ошибки и предупреждения единым JSON-документом в stdout (`version`, `ok`, `root`, `errors`, `warnings`, `diagnostics`), оставляя строки прогресса в stderr.

### Логи упакованных приложений Apple

На платформах Apple логгер Go пишет в единый журнал. В приложении «Консоль» фильтруйте по bundle ID или:

```sh
log show --last 10m --predicate 'subsystem == "dev.example.hello"'
```

Не пишите секреты в логи: они общедоступны.

### Веб-представления в Linux

В Ubuntu 24.04 и новее AppArmor может блокировать песочницу WebKitGTK, и веб-представления показывают заглушку. Используйте профиль bubblewrap вашего дистрибутива, например `bwrap-userns-restrict`, или попросите администратора загрузить его ([пример](https://github.com/nsgo-dev/nsgo/blob/main/.github/workflows/test.yml)). Для локальной разработки только с доверенными страницами `WEBKIT_DISABLE_SANDBOX_THIS_IS_DANGEROUS=1` отключает песочницу.

## DevTools

```sh
nsgo dev -devtools
```

DevTools открываются в браузере для любой цели, включая телефоны:

- **Elements**: дерево представлений с компонентом, строкой исходника, тестовым селектором, стилем и блоком каждого. **Pick** находит представление по нажатию.
- **State**: ваши сигналы и их значения, с возможностью правки.
- **Profiler**: время каждого обновления и строки, которые его вызвали.
- **Causal**: какие записи запустили какие вычисления.
- **Recorder**: превращает ваши действия в тест `nsgotest`.
- **Highlight updates** и **Layout**: как `-highlight` и `-layout` ниже.

DevTools требуют токен из адреса, который выводит `nsgo dev`, чтобы другие в вашей сети не могли до них добраться.

## Обновления

```sh
nsgo dev -highlight
```

`-highlight` обводит каждое представление, которое меняет обновление, чтобы были видны слишком широкие перерисовки.

```sh
nsgo dev -trace
```

`-trace` выводит каждое обновление: изменённые представления и строки вашего кода, которые его вызвали.

```text
── commit 12: 40 items, commit 1.65 ms
   after app/market.go:473 ×4, app/market.go:487 ×4, app/market.go:384
   ran 118 bindings, 18 effects, 5 memos
```

Много записей из одной строки? Объедините их через `cx.Batch`. `nsgo test -trace` выводит то же в тестах.

## Профили во время работы

Снимайте CPU, кучу или трассировку выполнения у работающего приложения:

```sh
nsgo dev -target android -profile cpu -profile-duration 10s
go tool pprof -top .nsgo/profiles/cpu.pprof
```

`-profile heap` и `-profile trace` работают так же; открывайте файлы через `go tool pprof` или `go tool trace`.

## Раскладка

```sh
nsgo dev -layout
nsgo dev -layout=bounds,grid=4
```

`-layout` обводит рамку, внутренние и внешние отступы каждого представления, а `grid` рисует сетку. Индикатор показывает размер окна, а его линейка измеряет расстояние между двумя точками. `Cmd+Option+Shift+L` (`Ctrl+Alt+Shift+L`) переключает режим.

## Скорость

```sh
nsgo dev -fps
nsgo dev -release -fps
```

`-fps` показывает время кадров и обновлений. Измеряйте с `-release`, который собирает как `nsgo build`.

Для времени запуска вычтите `core.ProcessStart()` из момента появления первого кадра.

## Языки и вид

```sh
nsgo dev -lang zh-Hans
nsgo dev -lang en-XA   # accented and longer, to find untranslated and cut text
nsgo dev -lang ar-XB   # right to left
```

См. [Локализация](localization.md).

## Агенты

```sh
nsgo dev -automation
nsgo dev -target android -automation
nsgo dev -target web -automation
```

`-automation` позволяет ИИ-агенту пользоваться запущенным приложением как человек: перечислять окна, читать показанное, нажимать, печатать, прокручивать, перетаскивать и делать снимки экрана. Агенты подключаются по MCP через `nsgo mcp`:

```sh
claude mcp add nsgo -- nsgo mcp
```

Представления именуются [тестовыми селекторами](testing.md#тест). Подключиться могут только инструменты на этой машине с токеном из `.nsgo/automation.yaml`.

### Записать тест

Агент может превратить свои действия в тест: `record` на первом экране, затем шаги, затем `export` в файл `_test.go`. `nsgo test` воспроизводит его без агента:

```go
func TestRecorded(t *testing.T) {
	app := nsgotest.StartApp(t, App, nsgotest.Size(1280, 800), nsgotest.PendingAlerts())
	app.Press("id:add")
	app.Type("id:name", "Ada")
	app.WaitFor(`text:"Hello, Ada"`, 5*time.Second)
}
```

### MCP-инструменты, заданные приложением

`automation.Register` даёт агентам инструмент вашего приложения:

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

Для результата, который придёт позже, используйте `Start` и вызовите `reply` один раз:

```go
Start: func(ctx context.Context, _ json.RawMessage, reply func(any, error)) {
    cx.Post(func() {
        if ctx.Err() == nil {
            reply(map[string]string{"id": sceneID.Get()}, nil)
        }
    })
},
```

Инструменты существуют только в `dev -automation` и в тестах. В тестах вызывайте их через `automation.Call`.

## Флаги любой сборки

Любая сборка, включая упакованные, принимает эти флаги:

| Флаг | Действие |
| --- | --- |
| `--nsgo-fps` | Показывает монитор производительности |
| `--nsgo-lang=zh-Hans` | Запускает на заданном языке |
| `--nsgo-appearance=dark` | Запускает в виде `light`, `dark` или `system` |
| `--nsgo-os=ios` | Запускает веб-сборку как другую платформу, чтобы посмотреть её раскладку |

```sh
./Hello --nsgo-fps                                   # Windows and Linux
open Hello.app --args --nsgo-fps                     # macOS
xcrun simctl launch booted dev.example.hello --nsgo-fps
adb shell am start -n dev.example.hello/dev.oneo.nsgo.NsgoActivity --ez nsgo-fps true --es nsgo-lang de
```

В вебе передавайте их в запросе: `?nsgo-fps&nsgo-lang=de`.
