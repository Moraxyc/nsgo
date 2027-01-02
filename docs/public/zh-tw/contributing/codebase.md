---
title: 程式碼結構
description: NSGo 的各部分在哪裡，以及解釋原因的文件。
group: 參與貢獻
order: 111
---

NSGo 是一個 Go 模組。應用程式從上層匯入它的套件；每個平台的後端在最底層，把變化轉成原生檢視。

## 包

| 包 | 內容 |
| --- | --- |
| `nsgo`（根目錄） | `nsgo.Run` 和 `nsgo.NewView` |
| `core` | 應用程式的 API：元素、樣式、訊號 和服務；版面配置和文字 |
| `base` | 無樣式元件 |
| `ui` | 帶外觀的 `base` 元件 |
| `mobile`、`desktop` | 只有手機或只有桌面才有的功能 |
| `nsgotest` | 像使用者一樣操作的測試 |
| `internal/engine`、`internal/driver`、`internal/layout` | 引擎、掛載協議和版面配置 |
| `internal/platform/<target>` | 某個目標的後端 |
| `cmd/nsgo` | `nsgo` 工具 |
| `examples/` | 線上體驗應用程式和其他範例 |

包只向下匯入；`internal/moduletest/layering_test.go` 會檢查。

## 設計文件

[ARCHITECTURE.md](https://github.com/nsgo-dev/nsgo/blob/main/ARCHITECTURE.md) 描述了套件、執行緒和資料流，並列出 `docs/architecture/` 中的各個主題。高成本的已定技術決策和被拒方案記錄在 `docs/decisions/`。修改程式碼前，請先閱讀相關主題與決策筆記。

[AGENTS.md](https://github.com/nsgo-dev/nsgo/blob/main/AGENTS.md) 包含每個變更都要遵守的規則。主要的幾條：

- 每個 API 只有一個歸屬：`core`、`base`、`ui`、`mobile` 或 `desktop`。
- `base` 沒有外觀；`ui` 元件就是帶外觀的 `base` 形式。
- `core` 和 `base` 中不會自行按裝置改變任何東西。
- 使用原生檢視，在每個平台上一致：一個平台有的，其他平台模仿。
- 不手寫 C，建置只需要 macOS、Xcode 和 Go。

缺少的部分追蹤於 [GitHub issues](https://github.com/nsgo-dev/nsgo/issues)。
