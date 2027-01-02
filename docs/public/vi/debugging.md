---
title: Chạy và gỡ lỗi
description: Chạy ứng dụng ở mọi nơi với hot reload, và xem lỗi, cập nhật, bố cục và tốc độ của nó.
group: Bộ công cụ
order: 55
---

## Chạy

```sh
nsgo dev
```

`dev` build và mở ứng dụng, rồi build lại và khởi động lại mỗi lần bạn lưu. Trong một phiên, cửa sổ giữ nguyên kích thước, chế độ toàn màn hình và, trừ trên Wayland, vị trí, còn ngăn xếp điều hướng giữ các trang; `core.DevKeep` giữ trạng thái khác qua các lần khởi động lại.

Chạy ở nơi khác bằng `-target`, và chọn thiết bị bằng `-device`:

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

`-h` liệt kê mọi cờ. `-host 127.0.0.1` giữ dev server ngoài mạng. Các đối số sau `--` được chuyển cho ứng dụng desktop hoặc terminal mỗi lần khởi động, sau các cờ của engine: `nsgo dev -- notes.md --port 42`.

Để vòng lặp nhanh hơn: build lại cho trình giả lập iOS chỉ thay tệp thực thi, và `-target android -android-host` chạy Go trên máy bạn trong khi giao diện chạy trên điện thoại.

### Dịch vụ

`dev.services` khởi động các tiến trình cạnh ứng dụng, như cơ sở dữ liệu và server của bạn, chờ từng cái sẵn sàng, và dừng chúng khi `dev` kết thúc:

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

- `watch` khởi động lại dịch vụ khi tệp của nó đổi.
- `dev.env` được thêm vào môi trường của ứng dụng trên máy này.
- `-services=false` bỏ qua chúng.

## Trình gỡ lỗi Go

Đặt [Delve](https://github.com/go-delve/delve/blob/master/Documentation/installation/README.md) vào `PATH` với tên `dlv`, rồi:

```sh
nsgo dev -target native -debug
```

Kết nối trình soạn thảo với cổng mà Delve in ra. Trong VS Code:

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

Trong GoLand, dùng cấu hình **Go Remote**. Sau mỗi lần build lại, hãy kết nối lại. Dùng được trên máy tính.

## Xem trước thành phần

Viết các hàm `PreviewXxx` sau build tag `nsgopreview`:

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

Chọn dữ liệu mẫu, ngôn ngữ, sáng hoặc tối, kích thước và hướng. Lưu lại giữ nguyên lựa chọn. Tag này giữ phần xem trước ngoài bản build phát hành.

## Lỗi

Build lỗi hoặc panic khi render hiện đè lên ứng dụng, kèm nút sao chép và build lại. Command+R (Control+R ở nơi khác) build lại bất cứ lúc nào. Đầu ra của `log.Print` hiện trong terminal.

`nsgo check` kiểm tra ứng dụng, kiểm tra danh mục bản địa hóa, cảnh báo về các lớp Tailwind tĩnh không hợp lệ và cảnh báo khi mã gọi API NSGo không được bảo vệ vốn bị đánh dấu là không hỗ trợ hoặc chỉ hỗ trợ một phần trên nền tảng đích khai báo trong `nsgo.yaml` (hoặc truyền qua `-target`); hãy bảo vệ các cách dùng có chủ đích bằng build tag của Go, kiểm tra lúc chạy (như `cx.Env().HasWebView()`, `desktop.IsAvailable(cx)`, `cx.Env().OS()`, `runtime.GOOS` hoặc `core.Show`) hoặc chú thích `// nsgo:allow-capability`. Nhiều đường dẫn đặt trước các cờ (mỗi đường dẫn là một thư mục hoặc cây `dir/...`) sẽ được kiểm tra cùng nhau khi chung một module, và lần lượt trong trường hợp khác. `-target all` kiểm tra mọi nền tảng từ một máy Mac, còn `-format json` in mọi lỗi và cảnh báo thành một tài liệu JSON duy nhất ra stdout (`version`, `ok`, `root`, `errors`, `warnings`, `diagnostics`) trong khi giữ các dòng tiến trình ở stderr.

### Log của ứng dụng Apple đã đóng gói

Trên nền tảng Apple, logger của Go ghi vào log hợp nhất. Trong Console, lọc theo bundle ID, hoặc:

```sh
log show --last 10m --predicate 'subsystem == "dev.example.hello"'
```

Đừng để bí mật trong log: log là công khai.

### Web view trên Linux

Trên Ubuntu 24.04 trở lên, AppArmor có thể chặn sandbox của WebKitGTK, và web view hiện placeholder. Dùng profile bubblewrap của bản phân phối, như `bwrap-userns-restrict`, hoặc nhờ quản trị viên nạp một profile ([ví dụ](https://github.com/nsgo-dev/nsgo/blob/main/.github/workflows/test.yml)). Khi phát triển cục bộ chỉ với trang tin cậy, `WEBKIT_DISABLE_SANDBOX_THIS_IS_DANGEROUS=1` tắt sandbox.

## DevTools

```sh
nsgo dev -devtools
```

DevTools mở trong trình duyệt, cho mọi target, kể cả điện thoại:

- **Elements**: cây view, kèm thành phần, dòng mã nguồn, selector kiểm thử, kiểu dáng và hộp của từng view. **Pick** tìm view bằng cách nhấn vào nó.
- **State**: các signal và giá trị của chúng, sửa được.
- **Profiler**: thời gian của từng lần cập nhật, và các dòng gây ra nó.
- **Causal**: lần ghi nào đã chạy phép tính nào.
- **Recorder**: biến thao tác của bạn thành bài kiểm thử `nsgotest`.
- **Highlight updates** và **Layout**: như `-highlight` và `-layout` bên dưới.

DevTools cần token trong địa chỉ mà `nsgo dev` in ra, để người khác trong mạng không truy cập được.

## Cập nhật

```sh
nsgo dev -highlight
```

`-highlight` viền mỗi view mà một lần cập nhật thay đổi, để thấy rõ các lần vẽ lại quá rộng.

```sh
nsgo dev -trace
```

`-trace` in từng lần cập nhật: các view đã đổi, và các dòng mã của bạn gây ra nó.

```text
── commit 12: 40 items, commit 1.65 ms
   after app/market.go:473 ×4, app/market.go:487 ×4, app/market.go:384
   ran 118 bindings, 18 effects, 5 memos
```

Nhiều lần ghi từ một dòng? Gộp chúng bằng `cx.Batch`. `nsgo test -trace` in điều tương tự trong kiểm thử.

## Hồ sơ khi chạy

Thu CPU, heap hoặc trace thực thi từ ứng dụng đang chạy:

```sh
nsgo dev -target android -profile cpu -profile-duration 10s
go tool pprof -top .nsgo/profiles/cpu.pprof
```

`-profile heap` và `-profile trace` hoạt động tương tự; mở tệp bằng `go tool pprof` hoặc `go tool trace`.

## Bố cục

```sh
nsgo dev -layout
nsgo dev -layout=bounds,grid=4
```

`-layout` viền border, padding và margin của mỗi view, và `grid` vẽ lưới. Một bảng hiện kích thước cửa sổ, và thước của nó đo giữa hai điểm. `Cmd+Option+Shift+L` (`Ctrl+Alt+Shift+L`) bật tắt nó.

## Tốc độ

```sh
nsgo dev -fps
nsgo dev -release -fps
```

`-fps` hiện thời gian khung hình và cập nhật. Đo với `-release`, vốn build giống `nsgo build`.

Với thời gian khởi động, lấy thời điểm khung hình đầu tiên hiện ra trừ đi `core.ProcessStart()`.

## Ngôn ngữ và chế độ hiển thị

```sh
nsgo dev -lang zh-Hans
nsgo dev -lang en-XA   # accented and longer, to find untranslated and cut text
nsgo dev -lang ar-XB   # right to left
```

Xem [Bản địa hóa](localization.md).

## Agent

```sh
nsgo dev -automation
nsgo dev -target android -automation
nsgo dev -target web -automation
```

`-automation` cho AI agent dùng ứng dụng đang chạy như một người: liệt kê cửa sổ, đọc những gì hiển thị, nhấn, gõ, cuộn, kéo và chụp màn hình. Agent kết nối qua MCP bằng `nsgo mcp`:

```sh
claude mcp add nsgo -- nsgo mcp
```

View được đặt tên bằng [selector kiểm thử](testing.md#một-bài-kiểm-thử). Chỉ công cụ trên máy này có token trong `.nsgo/automation.yaml` mới kết nối được.

### Ghi một bài kiểm thử

Agent có thể biến những gì nó đã làm thành bài kiểm thử: `record` ở màn hình đầu, thực hiện các bước, rồi `export` ra tệp `_test.go`. `nsgo test` phát lại nó mà không cần agent:

```go
func TestRecorded(t *testing.T) {
	app := nsgotest.StartApp(t, App, nsgotest.Size(1280, 800), nsgotest.PendingAlerts())
	app.Press("id:add")
	app.Type("id:name", "Ada")
	app.WaitFor(`text:"Hello, Ada"`, 5*time.Second)
}
```

### Công cụ MCP do ứng dụng định nghĩa

`automation.Register` cho agent một công cụ của ứng dụng:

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

Với kết quả đến sau, dùng `Start` và gọi `reply` một lần:

```go
Start: func(ctx context.Context, _ json.RawMessage, reply func(any, error)) {
    cx.Post(func() {
        if ctx.Err() == nil {
            reply(map[string]string{"id": sceneID.Get()}, nil)
        }
    })
},
```

Công cụ chỉ tồn tại trong `dev -automation` và kiểm thử. Trong kiểm thử, gọi chúng bằng `automation.Call`.

## Cờ của mọi bản build

Mọi bản build, kể cả bản đã đóng gói, đều nhận các cờ này:

| Cờ | Tác dụng |
| --- | --- |
| `--nsgo-fps` | Hiện trình theo dõi hiệu năng |
| `--nsgo-lang=zh-Hans` | Khởi động với một ngôn ngữ |
| `--nsgo-appearance=dark` | Khởi động ở `light`, `dark` hoặc `system` |
| `--nsgo-os=ios` | Chạy bản build web như nền tảng khác, để xem trước bố cục |

```sh
./Hello --nsgo-fps                                   # Windows and Linux
open Hello.app --args --nsgo-fps                     # macOS
xcrun simctl launch booted dev.example.hello --nsgo-fps
adb shell am start -n dev.example.hello/dev.oneo.nsgo.NsgoActivity --ez nsgo-fps true --es nsgo-lang de
```

Trên web, đặt chúng vào query: `?nsgo-fps&nsgo-lang=de`.
