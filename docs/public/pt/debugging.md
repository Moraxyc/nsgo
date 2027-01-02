---
title: Executar e depurar
description: Execute um app em qualquer lugar com hot reload e inspecione seus erros, atualizações, layout e velocidade.
group: Ferramentas
order: 55
---

## Executar

```sh
nsgo dev
```

`dev` compila e abre o app, e o recompila e reinicia a cada vez que você salva. Dentro de uma sessão, a janela mantém o tamanho, a tela cheia e, exceto no Wayland, seu lugar, e as pilhas de navegação mantêm suas páginas; `core.DevKeep` mantém outros estados entre reinícios.

Execute em outro lugar com `-target`, e escolha um dispositivo com `-device`:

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

`-h` lista todas as flags. `-host 127.0.0.1` mantém o servidor de desenvolvimento fora da rede. Os argumentos após `--` vão para um app de desktop ou de terminal a cada início, depois das flags do motor: `nsgo dev -- notes.md --port 42`.

Para ciclos mais rápidos: uma recompilação para o simulador iOS substitui só o executável, e `-target android -android-host` roda o Go na sua máquina enquanto a interface roda no celular.

### Serviços

`dev.services` inicia processos ao lado do app, como um banco de dados e seu servidor, espera até cada um estar pronto e os para quando o `dev` termina:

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

- `watch` reinicia um serviço quando seus arquivos mudam.
- `dev.env` é adicionado ao ambiente do app nesta máquina.
- `-services=false` os ignora.

## Depurador Go

Coloque o [Delve](https://github.com/go-delve/delve/blob/master/Documentation/installation/README.md) no `PATH` como `dlv`, e então:

```sh
nsgo dev -target native -debug
```

Conecte seu editor à porta que o Delve mostra. No VS Code:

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

No GoLand, use uma configuração **Go Remote**. Depois de cada recompilação, conecte de novo. Funciona em desktops.

## Pré-visualizações de componentes

Escreva funções `PreviewXxx` atrás da build tag `nsgopreview`:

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

Escolha dados de exemplo, um idioma, claro ou escuro, um tamanho e uma direção. Salvar mantém suas escolhas. A tag mantém as pré-visualizações fora dos builds de release.

## Erros

Uma compilação com falha ou um panic ao renderizar aparece sobre o app, com botões para copiá-lo e compilar de novo. Command+R (Control+R nos demais) recompila a qualquer momento. A saída de `log.Print` aparece no terminal.

`nsgo check` verifica o app, confere os catálogos, avisa sobre classes estáticas do Tailwind desconhecidas e alerta quando o código usa uma API do NSGo sem proteção marcada como não suportada ou parcialmente suportada em um destino declarado em `nsgo.yaml` (ou passado via `-target`); proteja usos intencionais com build tags do Go, verificações em tempo de execução (como `cx.Env().HasWebView()`, `desktop.IsAvailable(cx)`, `cx.Env().OS()`, `runtime.GOOS` ou `core.Show`) ou um comentário `// nsgo:allow-capability`. Vários caminhos antes de suas flags (cada um um diretório ou uma árvore `dir/...`) são verificados juntos quando compartilham um módulo, e em sequência caso contrário. `-target all` verifica todas as plataformas a partir de um Mac, e `-format json` imprime todos os erros e avisos como um único documento JSON em stdout (`version`, `ok`, `root`, `errors`, `warnings`, `diagnostics`) mantendo as linhas de progresso em stderr.

### Logs de apps Apple empacotados

Nas plataformas Apple, o logger do Go escreve no log unificado. No Console, filtre pelo bundle ID, ou:

```sh
log show --last 10m --predicate 'subsystem == "dev.example.hello"'
```

Mantenha segredos fora dos logs: eles são públicos.

### Visualizações web no Linux

No Ubuntu 24.04 e posteriores, o AppArmor pode bloquear o sandbox do WebKitGTK, e as visualizações web mostram um espaço reservado. Use o perfil bubblewrap da sua distribuição, como `bwrap-userns-restrict`, ou peça a um administrador para carregar um ([um exemplo](https://github.com/nsgo-dev/nsgo/blob/main/.github/workflows/test.yml)). Para desenvolvimento local só com páginas confiáveis, `WEBKIT_DISABLE_SANDBOX_THIS_IS_DANGEROUS=1` desativa o sandbox.

## DevTools

```sh
nsgo dev -devtools
```

As DevTools abrem no navegador, para qualquer alvo, celulares incluídos:

- **Elements**: a árvore de views, com o componente, a linha de código, o seletor de teste, o estilo e a caixa de cada view. **Pick** encontra uma view ao tocá-la.
- **State**: seus sinais e valores, editáveis.
- **Profiler**: o tempo de cada atualização, e as linhas que a causaram.
- **Causal**: quais escritas executaram quais cálculos.
- **Recorder**: transforma o que você faz em um teste `nsgotest`.
- **Highlight updates** e **Layout**: como `-highlight` e `-layout` abaixo.

As DevTools precisam do token no endereço que o `nsgo dev` mostra, para outros na sua rede não as alcançarem.

## Atualizações

```sh
nsgo dev -highlight
```

`-highlight` contorna cada view que uma atualização muda, para redesenhos amplos demais aparecerem.

```sh
nsgo dev -trace
```

`-trace` mostra cada atualização: as views que ela mudou e as linhas do seu código que a causaram.

```text
── commit 12: 40 items, commit 1.65 ms
   after app/market.go:473 ×4, app/market.go:487 ×4, app/market.go:384
   ran 118 bindings, 18 effects, 5 memos
```

Muitas escritas de uma linha? Agrupe-as com `cx.Batch`. `nsgo test -trace` mostra o mesmo nos testes.

## Perfis em execução

Capture CPU, heap ou um trace de execução do app em execução:

```sh
nsgo dev -target android -profile cpu -profile-duration 10s
go tool pprof -top .nsgo/profiles/cpu.pprof
```

`-profile heap` e `-profile trace` funcionam do mesmo jeito; abra os arquivos com `go tool pprof` ou `go tool trace`.

## Layout

```sh
nsgo dev -layout
nsgo dev -layout=bounds,grid=4
```

`-layout` contorna a borda, o espaçamento interno e a margem de cada view, e `grid` desenha uma grade. Um painel mostra o tamanho da janela, e sua régua mede entre dois pontos. `Cmd+Option+Shift+L` (`Ctrl+Alt+Shift+L`) o alterna.

## Velocidade

```sh
nsgo dev -fps
nsgo dev -release -fps
```

`-fps` mostra tempos de quadro e de atualização. Meça com `-release`, que compila como o `nsgo build`.

Para o tempo de inicialização, subtraia `core.ProcessStart()` do momento em que seu primeiro quadro aparece.

## Idiomas e aparência

```sh
nsgo dev -lang zh-Hans
nsgo dev -lang en-XA   # accented and longer, to find untranslated and cut text
nsgo dev -lang ar-XB   # right to left
```

Veja [Localização](localization.md).

## Agentes

```sh
nsgo dev -automation
nsgo dev -target android -automation
nsgo dev -target web -automation
```

`-automation` deixa um agente de IA usar o app em execução como uma pessoa: listar janelas, ler o que aparece, tocar, digitar, rolar, arrastar e tirar capturas de tela. Agentes se conectam por MCP com `nsgo mcp`:

```sh
claude mcp add nsgo -- nsgo mcp
```

As views são nomeadas com [seletores de teste](testing.md#um-teste). Só ferramentas desta máquina com o token em `.nsgo/automation.yaml` podem se conectar.

### Gravar um teste

Um agente pode transformar o que fez em um teste: `record` na primeira tela, executar os passos, depois `export` para um arquivo `_test.go`. O `nsgo test` o reproduz sem o agente:

```go
func TestRecorded(t *testing.T) {
	app := nsgotest.StartApp(t, App, nsgotest.Size(1280, 800), nsgotest.PendingAlerts())
	app.Press("id:add")
	app.Type("id:name", "Ada")
	app.WaitFor(`text:"Hello, Ada"`, 5*time.Second)
}
```

### Ferramentas MCP definidas pelo app

`automation.Register` dá aos agentes uma ferramenta do seu app:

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

Para um resultado que chega depois, use `Start` e chame `reply` uma vez:

```go
Start: func(ctx context.Context, _ json.RawMessage, reply func(any, error)) {
    cx.Post(func() {
        if ctx.Err() == nil {
            reply(map[string]string{"id": sceneID.Get()}, nil)
        }
    })
},
```

As ferramentas só existem em `dev -automation` e nos testes. Nos testes, chame-as com `automation.Call`.

## Flags de qualquer build

Todo build, inclusive os empacotados, aceita estas flags:

| Flag | Efeito |
| --- | --- |
| `--nsgo-fps` | Mostra o monitor de desempenho |
| `--nsgo-lang=zh-Hans` | Inicia em um idioma |
| `--nsgo-appearance=dark` | Inicia em `light`, `dark` ou `system` |
| `--nsgo-os=ios` | Executa um build web como outra plataforma, para pré-visualizar seu layout |

```sh
./Hello --nsgo-fps                                   # Windows and Linux
open Hello.app --args --nsgo-fps                     # macOS
xcrun simctl launch booted dev.example.hello --nsgo-fps
adb shell am start -n dev.example.hello/dev.oneo.nsgo.NsgoActivity --ez nsgo-fps true --es nsgo-lang de
```

Na web, coloque-as na query: `?nsgo-fps&nsgo-lang=de`.
