---
title: 代码结构
description: NSGo 的各部分在哪里，以及解释原因的文档。
group: 参与项目
order: 111
---

NSGo 是一个 Go 模块。应用从上层导入它的包；每个平台的后端在最底层，把变化转成原生视图。

## 包

| 包 | 内容 |
| --- | --- |
| `nsgo`（根目录） | `nsgo.Run` 和 `nsgo.NewView` |
| `core` | 应用的 API：元素、样式、signal 和服务；布局和文本 |
| `base` | 无样式组件 |
| `ui` | 带外观的 `base` 组件 |
| `mobile`、`desktop` | 只有手机或只有桌面才有的功能 |
| `nsgotest` | 像用户一样操作的测试 |
| `internal/engine`、`internal/driver`、`internal/layout` | 引擎、挂载协议和布局 |
| `internal/platform/<target>` | 某个目标的后端 |
| `cmd/nsgo` | `nsgo` 工具 |
| `examples/` | 在线体验应用和其他示例 |

包只向下导入；`internal/moduletest/layering_test.go` 会检查。

## 设计文档

[ARCHITECTURE.md](https://github.com/nsgo-dev/nsgo/blob/main/ARCHITECTURE.md) 描述了包、线程和数据流，并列出 `docs/architecture/` 中的各个主题。高成本的已定技术决策和被拒方案记录在 `docs/decisions/`。修改代码前，请先阅读相关主题与决策笔记。

[AGENTS.md](https://github.com/nsgo-dev/nsgo/blob/main/AGENTS.md) 包含每个改动都要遵守的规则。主要的几条：

- 每个 API 只有一个归属：`core`、`base`、`ui`、`mobile` 或 `desktop`。
- `base` 没有外观；`ui` 组件就是带外观的 `base` 形式。
- `core` 和 `base` 中不会自行按设备改变任何东西。
- 使用原生视图，在每个平台上一致：一个平台有的，其他平台模仿。
- 不手写 C，构建只需要 macOS、Xcode 和 Go。

缺少的部分追踪于 [GitHub issues](https://github.com/nsgo-dev/nsgo/issues)。
