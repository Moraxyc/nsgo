---
title: 執行與除錯
description: 帶熱過載在任何目標上執行應用程式，並檢查它的錯誤、更新、版面配置和效能。
group: 工具鏈
order: 55
---

## 執行

```sh
nsgo dev
```

`dev` 建置並開啟應用程式，每次儲存後重新建置並重啟。同一次會話中，視窗保持大小、全螢幕狀態和位置（Wayland 上位置除外），導覽棧保留頁面；`core.DevKeep` 可以在重啟之間保留其他狀態。

用 `-target` 在別處執行，用 `-device` 選擇裝置：

```sh
nsgo dev -target tui                # terminal cells; diagnostics in .nsgo/tui.log
nsgo dev -target web                # 在瀏覽器中，開啟它列印的地址，埠為 -port（預設 8080）
nsgo dev -target ios_simulator      # 在 iOS 模擬器中
nsgo dev -target ios                # 在連線的 iPhone 上，由 Xcode 簽名
nsgo dev -target tvos_simulator     # 在 Apple TV 模擬器中
nsgo dev -target watchos_simulator  # 在 Apple Watch 模擬器中
nsgo dev -target android            # 透過 adb 在連線的裝置或模擬器上
nsgo dev -target miniprogram_wechat # 在微信開發者工具中（也支援 _qq、_alipay、_douyin）
```

`-h` 列出所有參數。`-host 127.0.0.1` 讓開發伺服器不對網路開放。`--` 之後的參數會在桌面或終端應用程式每次啟動時傳給它，排在引擎參數之後：`nsgo dev -- notes.md --port 42`。

更快的迭代：iOS 模擬器重新建置時只替換可執行檔案；`-target android -android-host` 讓 Go 在你的電腦上執行，介面在手機上顯示。

### 服務

`dev.services` 在應用程式旁啟動程序，比如資料庫和你的伺服器，等每個都就緒，`dev` 結束時停止它們：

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

- `watch` 在檔案變化時重啟服務。
- `dev.env` 加入本機上應用程式的環境變數。
- `-services=false` 跳過它們。

## Go 偵錯程式

把 [Delve](https://github.com/go-delve/delve/blob/master/Documentation/installation/README.md) 以 `dlv` 放到 `PATH` 上，然後：

```sh
nsgo dev -target native -debug
```

讓編輯器連線 Delve 列印的埠。VS Code 中：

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

GoLand 中使用 **Go Remote** 配置。每次重新建置後重新連線。適用於桌面。

## 元件預覽

在 `nsgopreview` 建置標籤下編寫 `PreviewXxx` 函式：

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

選擇要顯示的預覽、語言、淺色或深色、尺寸和方向。儲存時保留你的選擇。這個標籤讓預覽不進入發佈建置。

## 錯誤

建置失敗或渲染時 panic 會顯示在應用程式上方，帶複製和重新建置按鈕。Command+R（其他平台是 Control+R）隨時重新建置。`log.Print` 的輸出顯示在終端機中。

`nsgo check` 檢查應用程式、驗證語系目錄、針對未知的靜態 Tailwind 類別發出警告，並在程式碼未加保護就使用 `nsgo.yaml` 宣告（或透過 `-target` 指定）的目標上標示為不支援或部分支援的 NSGo API 時發出警告；若為刻意使用，請以 Go 建置標籤、執行期檢查（例如 `cx.Env().HasWebView()`、`desktop.IsAvailable(cx)`、`cx.Env().OS()`、`runtime.GOOS` 或 `core.Show`）或 `// nsgo:allow-capability` 註解加以保護。在旗標前傳入多個路徑（各自為目錄或 `dir/...` 目錄樹）時，同屬一個模組的會一併檢查，否則依序檢查。`-target all` 在 Mac 上檢查所有平台，`-format json` 則會將所有錯誤與警告以單一 JSON 文件輸出到 stdout（`version`、`ok`、`root`、`errors`、`warnings`、`diagnostics`），同時把進度行保留在 stderr。

### Apple 應用程式包的日誌

在 Apple 平台上，Go 日誌寫入統一日誌。在"控制檯"中按 bundle ID 篩選，或：

```sh
log show --last 10m --predicate 'subsystem == "dev.example.hello"'
```

不要在日誌中寫入機密：日誌是公開的。

### Linux 網頁檢視

在 Ubuntu 24.04 及更新版本上，AppArmor 可能阻止 WebKitGTK 的沙盒，網頁檢視顯示佔位。請使用發行版提供的 bubblewrap 配置（比如 `bwrap-userns-restrict`），或由管理員載入一個（[範例](https://github.com/nsgo-dev/nsgo/blob/main/.github/workflows/test.yml)）。僅在本地開發且頁面可信時，可以用 `WEBKIT_DISABLE_SANDBOX_THIS_IS_DANGEROUS=1` 關閉沙盒。

## DevTools

```sh
nsgo dev -devtools
```

DevTools 在瀏覽器中開啟，適用於任何目標，包括手機：

- **Elements**：檢視樹，顯示每個檢視的元件、原始碼行、測試選擇器、樣式和盒子。**Pick** 透過點按找到檢視。
- **State**：你的 訊號 和它們的值，可以編輯。
- **Profiler**：每次更新的耗時，以及引起更新的程式碼行。
- **Causal**：哪些寫入執行了哪些計算。
- **Recorder**：把你的操作變成 `nsgotest` 測試。
- **Highlight updates** 和 **Layout**：與下面的 `-highlight` 和 `-layout` 相同。

DevTools 需要 `nsgo dev` 列印的地址中的令牌，所以網路上的其他人無法訪問。

## 更新

```sh
nsgo dev -highlight
```

`-highlight` 給每次更新變更的檢視畫框，讓範圍過大的重繪一目瞭然。

```sh
nsgo dev -trace
```

`-trace` 列印每次更新：變更了哪些檢視，以及引起更新的程式碼行。

```text
── commit 12: 40 items, commit 1.65 ms
   after app/market.go:473 ×4, app/market.go:487 ×4, app/market.go:384
   ran 118 bindings, 18 effects, 5 memos
```

一行程式碼寫入多次？用 `cx.Batch` 合併。`nsgo test -trace` 在測試中列印同樣的資訊。

## 執行時效能分析

從執行中的應用程式採集 CPU、堆或執行跟蹤：

```sh
nsgo dev -target android -profile cpu -profile-duration 10s
go tool pprof -top .nsgo/profiles/cpu.pprof
```

`-profile heap` 和 `-profile trace` 用法相同；用 `go tool pprof` 或 `go tool trace` 開啟檔案。

## 版面配置

```sh
nsgo dev -layout
nsgo dev -layout=bounds,grid=4
```

`-layout` 畫出每個檢視的邊框、內邊距和外邊距，`grid` 畫網格。讀數顯示視窗尺寸，標尺測量兩點間距離。`Cmd+Option+Shift+L`（`Ctrl+Alt+Shift+L`）切換顯示。

## 效能

```sh
nsgo dev -fps
nsgo dev -release -fps
```

`-fps` 顯示幀和更新的耗時。請用 `-release` 測量，它與 `nsgo build` 的建置方式相同。

測量啟動時間：用首幀顯示的時刻減去 `core.ProcessStart()`。

## 語言與外觀

```sh
nsgo dev -lang zh-Hans
nsgo dev -lang en-XA   # 加重音並拉長，找出未翻譯和被截斷的文字
nsgo dev -lang ar-XB   # 從右到左
```

見[在地化](localization.md)。

## 智慧體

```sh
nsgo dev -automation
nsgo dev -target android -automation
nsgo dev -target web -automation
```

`-automation` 讓 AI 智慧體像人一樣使用執行中的應用程式：列出視窗、讀取顯示的內容、按下、輸入、捲動、拖動和截圖。智慧體透過 `nsgo mcp` 以 MCP 連線：

```sh
claude mcp add nsgo -- nsgo mcp
```

檢視用[測試選擇器](testing.md#一個測試)命名。只有本機上持有 `.nsgo/automation.yaml` 中令牌的工具才能連線。

### 錄製測試

智慧體可以把它的操作變成測試：在第一個介面 `record`，執行步驟，然後 `export` 到 `_test.go` 檔案。`nsgo test` 不需要智慧體就能重放：

```go
func TestRecorded(t *testing.T) {
	app := nsgotest.StartApp(t, App, nsgotest.Size(1280, 800), nsgotest.PendingAlerts())
	app.Press("id:add")
	app.Type("id:name", "Ada")
	app.WaitFor(`text:"Hello, Ada"`, 5*time.Second)
}
```

### 應用程式定義的 MCP 工具

`automation.Register` 給智慧體提供應用程式自己的工具：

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

結果稍後才有時，用 `Start` 並呼叫一次 `reply`：

```go
Start: func(ctx context.Context, _ json.RawMessage, reply func(any, error)) {
    cx.Post(func() {
        if ctx.Err() == nil {
            reply(map[string]string{"id": sceneID.Get()}, nil)
        }
    })
},
```

工具只在 `dev -automation` 和測試中存在。測試中用 `automation.Call` 呼叫。

## 所有建置都接受的參數

每個建置（包括打包後的應用程式）都接受這些參數：

| 參數 | 作用 |
| --- | --- |
| `--nsgo-fps` | 顯示效能監視器 |
| `--nsgo-lang=zh-Hans` | 以某種語言啟動 |
| `--nsgo-appearance=dark` | 以 `light`、`dark` 或 `system` 啟動 |
| `--nsgo-os=ios` | 讓 Web 建置以另一個平台執行，預覽它的版面配置 |

```sh
./Hello --nsgo-fps                                   # Windows 和 Linux
open Hello.app --args --nsgo-fps                     # macOS
xcrun simctl launch booted dev.example.hello --nsgo-fps
adb shell am start -n dev.example.hello/dev.oneo.nsgo.NsgoActivity --ez nsgo-fps true --es nsgo-lang de
```

在 Web 上把它們放在查詢參數中：`?nsgo-fps&nsgo-lang=de`。
