---
title: 실행과 디버깅
description: 핫 리로드로 어디서나 앱을 실행하고, 오류, 업데이트, 레이아웃, 속도를 살펴봅니다.
group: 툴체인
order: 55
---

## 실행

```sh
nsgo dev
```

`dev`는 앱을 빌드해 열고, 저장할 때마다 다시 빌드하고 재시작합니다. 한 세션 동안 창은 크기와 전체 화면, 그리고 Wayland를 제외하면 위치를 유지하고 내비게이션 스택은 페이지를 유지합니다. `core.DevKeep`으로 재시작 사이에 다른 상태도 유지할 수 있습니다.

`-target`으로 다른 곳에서 실행하고, `-device`로 기기를 고릅니다.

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

`-h`는 모든 플래그를 보여 줍니다. `-host 127.0.0.1`은 개발 서버를 네트워크에 열지 않습니다. `--` 뒤의 인수는 데스크톱 앱이나 터미널 앱이 시작될 때마다 엔진 플래그 뒤에 전달됩니다: `nsgo dev -- notes.md --port 42`.

더 빠른 반복: iOS 시뮬레이터는 다시 빌드할 때 실행 파일만 바꾸고, `-target android -android-host`는 UI는 휴대폰에 두고 Go는 여러분의 기기에서 실행합니다.

### 서비스

`dev.services`는 데이터베이스나 여러분의 서버 같은 프로세스를 앱 옆에서 시작하고, 각각 준비될 때까지 기다리며, `dev`가 끝나면 멈춥니다.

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

- `watch`는 파일이 바뀌면 서비스를 재시작합니다.
- `dev.env`는 이 기기에서 앱의 환경 변수에 더해집니다.
- `-services=false`로 건너뜁니다.

## Go 디버거

[Delve](https://github.com/go-delve/delve/blob/master/Documentation/installation/README.md)를 `dlv`로 `PATH`에 두고 다음을 실행합니다.

```sh
nsgo dev -target native -debug
```

Delve가 출력한 포트에 편집기를 연결합니다. VS Code에서는 다음과 같습니다.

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

GoLand에서는 **Go Remote** 구성을 씁니다. 다시 빌드할 때마다 다시 연결하세요. 데스크톱에서 동작합니다.

## 컴포넌트 미리보기

`nsgopreview` 빌드 태그 아래에 `PreviewXxx` 함수를 씁니다.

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

보여 줄 미리보기, 언어, 라이트나 다크, 크기, 방향을 고릅니다. 저장해도 선택은 유지됩니다. 이 태그 덕분에 미리보기는 릴리스 빌드에 들어가지 않습니다.

## 오류

빌드 실패나 렌더링 중 패닉은 앱 위에 표시되고, 복사와 다시 빌드 버튼이 있습니다. Command+R(다른 곳에서는 Control+R)로 언제든 다시 빌드합니다. `log.Print` 출력은 터미널에 나옵니다.

`nsgo check`는 앱을 검사하고 카탈로그를 확인하며, 알 수 없는 정적 Tailwind 클래스를 경고하고, `nsgo.yaml`에 선언되거나 `-target`으로 전달된 대상에서 미지원 또는 부분 지원으로 표시된 NSGo API를 가드 없이 사용할 때도 경고합니다. 의도적인 사용은 Go 빌드 태그, 런타임 검사(`cx.Env().HasWebView()`, `desktop.IsAvailable(cx)`, `cx.Env().OS()`, `runtime.GOOS`, `core.Show` 등) 또는 `// nsgo:allow-capability` 주석으로 보호하세요. 플래그 앞에 여러 경로(각각 디렉터리 또는 `dir/...` 트리)를 지정하면 같은 모듈에 속한 경우 함께 검사하고 그렇지 않으면 차례로 검사합니다. `-target all`은 Mac에서 모든 플랫폼을 검사하고, `-format json`은 진행 표시 줄을 stderr에 유지한 채 모든 오류와 경고를 하나의 JSON 문서(`version`, `ok`, `root`, `errors`, `warnings`, `diagnostics`)로 stdout에 출력합니다.

### Apple 패키지의 로그

Apple 플랫폼에서 Go 로거는 통합 로그에 씁니다. 콘솔에서 번들 ID로 거르거나 다음을 씁니다.

```sh
log show --last 10m --predicate 'subsystem == "dev.example.hello"'
```

로그는 공개되므로 비밀 정보를 쓰지 마세요.

### Linux 웹 뷰

Ubuntu 24.04 이상에서는 AppArmor가 WebKitGTK의 샌드박스를 막아 웹 뷰에 자리표시자가 보일 수 있습니다. 배포판의 bubblewrap 프로필(`bwrap-userns-restrict` 등)을 쓰거나 관리자에게 로드를 요청하세요([예시](https://github.com/nsgo-dev/nsgo/blob/main/.github/workflows/test.yml)). 신뢰할 수 있는 페이지로 로컬 개발할 때만 `WEBKIT_DISABLE_SANDBOX_THIS_IS_DANGEROUS=1`로 샌드박스를 끌 수 있습니다.

## DevTools

```sh
nsgo dev -devtools
```

DevTools는 휴대폰을 포함한 모든 타깃에 대해 브라우저에서 열립니다.

- **Elements**: 뷰 트리. 각 뷰의 컴포넌트, 소스 줄, 테스트 선택자, 스타일, 박스를 보여 줍니다. **Pick**은 눌러서 뷰를 찾습니다.
- **State**: 시그널과 그 값. 편집할 수 있습니다.
- **Profiler**: 업데이트마다 걸린 시간과 원인이 된 코드 줄.
- **Causal**: 어떤 쓰기가 어떤 계산을 실행했는지.
- **Recorder**: 동작을 `nsgotest` 테스트로 바꿉니다.
- **Highlight updates**와 **Layout**: 아래의 `-highlight`, `-layout`과 같습니다.

DevTools에는 `nsgo dev`가 출력하는 주소의 토큰이 필요하므로 네트워크의 다른 사람은 접근할 수 없습니다.

## 업데이트

```sh
nsgo dev -highlight
```

`-highlight`는 업데이트가 바꾼 뷰를 테두리로 표시해, 너무 넓은 다시 그리기를 드러냅니다.

```sh
nsgo dev -trace
```

`-trace`는 업데이트마다 바뀐 뷰와 원인이 된 코드 줄을 출력합니다.

```text
── commit 12: 40 items, commit 1.65 ms
   after app/market.go:473 ×4, app/market.go:487 ×4, app/market.go:384
   ran 118 bindings, 18 effects, 5 memos
```

한 줄이 여러 번 쓰나요? `cx.Batch`로 묶으세요. `nsgo test -trace`는 테스트에서 같은 내용을 출력합니다.

## 런타임 프로파일

실행 중인 앱에서 CPU, 힙, 실행 추적을 수집합니다.

```sh
nsgo dev -target android -profile cpu -profile-duration 10s
go tool pprof -top .nsgo/profiles/cpu.pprof
```

`-profile heap`과 `-profile trace`도 같으며, `go tool pprof`나 `go tool trace`로 엽니다.

## 레이아웃

```sh
nsgo dev -layout
nsgo dev -layout=bounds,grid=4
```

`-layout`은 모든 뷰의 테두리, 패딩, 마진을 그리고, `grid`는 격자를 그립니다. 표시판에 창 크기가 나오고, 자로 두 점 사이를 잴 수 있습니다. `Cmd+Option+Shift+L`(`Ctrl+Alt+Shift+L`)로 전환합니다.

## 속도

```sh
nsgo dev -fps
nsgo dev -release -fps
```

`-fps`는 프레임과 업데이트 시간을 보여 줍니다. `nsgo build`와 같은 방식으로 빌드하는 `-release`로 측정하세요.

시작 시간은 첫 프레임이 나온 시각에서 `core.ProcessStart()`를 빼서 잽니다.

## 언어와 외형

```sh
nsgo dev -lang zh-Hans
nsgo dev -lang en-XA   # accented and longer, to find untranslated and cut text
nsgo dev -lang ar-XB   # right to left
```

[지역화](localization.md)를 보세요.

## 에이전트

```sh
nsgo dev -automation
nsgo dev -target android -automation
nsgo dev -target web -automation
```

`-automation`은 AI 에이전트가 실행 중인 앱을 사람처럼 쓰게 합니다. 창 나열, 보이는 내용 읽기, 누르기, 입력, 스크롤, 드래그, 스크린샷입니다. 에이전트는 `nsgo mcp`로 MCP 연결합니다.

```sh
claude mcp add nsgo -- nsgo mcp
```

뷰는 [테스트 선택자](testing.md#테스트)로 지정합니다. `.nsgo/automation.yaml`의 토큰을 가진 이 기기의 도구만 연결할 수 있습니다.

### 테스트 기록

에이전트는 자기 동작을 테스트로 만들 수 있습니다. 첫 화면에서 `record`하고, 단계를 밟고, `export`로 `_test.go` 파일에 씁니다. `nsgo test`는 에이전트 없이 다시 실행합니다.

```go
func TestRecorded(t *testing.T) {
	app := nsgotest.StartApp(t, App, nsgotest.Size(1280, 800), nsgotest.PendingAlerts())
	app.Press("id:add")
	app.Type("id:name", "Ada")
	app.WaitFor(`text:"Hello, Ada"`, 5*time.Second)
}
```

### 앱 정의 MCP 도구

`automation.Register`는 앱 자체의 도구를 에이전트에게 제공합니다.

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

결과가 나중에 나오면 `Start`를 쓰고 `reply`를 한 번 호출합니다.

```go
Start: func(ctx context.Context, _ json.RawMessage, reply func(any, error)) {
    cx.Post(func() {
        if ctx.Err() == nil {
            reply(map[string]string{"id": sceneID.Get()}, nil)
        }
    })
},
```

도구는 `dev -automation`과 테스트에만 존재합니다. 테스트에서는 `automation.Call`로 호출합니다.

## 모든 빌드의 플래그

패키지를 포함한 모든 빌드가 다음 플래그를 받습니다.

| 플래그 | 효과 |
| --- | --- |
| `--nsgo-fps` | 성능 모니터 표시 |
| `--nsgo-lang=zh-Hans` | 지정한 언어로 시작 |
| `--nsgo-appearance=dark` | `light`, `dark`, `system`으로 시작 |
| `--nsgo-os=ios` | 웹 빌드를 다른 플랫폼으로 실행해 레이아웃 미리보기 |

```sh
./Hello --nsgo-fps                                   # Windows and Linux
open Hello.app --args --nsgo-fps                     # macOS
xcrun simctl launch booted dev.example.hello --nsgo-fps
adb shell am start -n dev.example.hello/dev.oneo.nsgo.NsgoActivity --ez nsgo-fps true --es nsgo-lang de
```

웹에서는 쿼리에 넣습니다: `?nsgo-fps&nsgo-lang=de`.
