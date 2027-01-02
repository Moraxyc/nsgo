---
title: 发布与更新
description: 在 GitHub 和 itch.io 上发布，并通过渠道和分阶段推送让应用自动更新。
group: 构建与发布
order: 86
---

## 发布到 GitHub

桌面构建会在 `dist/releases` 中写出 `install.sh` 和 `install.ps1`，它们从 `release.github` 指定的 GitHub 仓库（或 Git 远程 `origin`）安装。上传这次发布的文件：

```sh
gh release create v1.2.0 dist/releases/*.*
```

用户用一行命令安装或更新，构建时会打印出来：

```sh
curl -fsSL https://github.com/me/hello/releases/latest/download/install.sh | sh    # macOS 和 Linux
```

```powershell
irm https://github.com/me/hello/releases/latest/download/install.ps1 | iex         # Windows
```

脚本先校验校验和，再使用磁盘映像、Linux 包管理器或静默的 Windows 安装程序。`HELLO_VERSION=1.1.0`（你的应用名大写）指定版本。脚本覆盖 `build.targets` 中的所有桌面系统，所以多台机器用 `-target` 各构建一部分时，上传其中任意一台的脚本即可。

## 发布到 itch.io

```yaml
itch:
  project: example/my-game
  channels:
    macos_arm64: osx-arm64-beta
```

设置好 `BUTLER_API_KEY` 后，构建并上传：

```sh
nsgo build -channel none -installers=false -target web,macos_arm64
nsgo publish itch -target web,macos_arm64
```

第一次上传 Web 版后，在 itch.io 上把游戏类型设为 HTML（[Butler](https://itch.io/docs/butler/pushing.html)）。

## 自动更新

`updates` 让应用按各平台的方式自己更新：

```yaml
updates:
  key: zE0hx2FZwwHy6X7LbEP3GjTTE3KWfCAp5gsaBysC+vg=  # nsgo keygen 打印的公钥
  # channel: store                    # direct、store、steam 或 none；有 key 时默认 direct，没有时为 none
  # feed: https://example.com/hello/  # 发布清单和安装程序所在的地址；默认为 GitHub 上最新的 Release
  # mirrors: [https://mirror.example/]  # 在 Linux、Windows、macOS 和 Android 上先于更新源尝试
  # automatic: false                  # 只在要求时检查；默认为 true
  # automatic_downloads: true          # 自动下载更新；默认为 false
  # interval: 6h                      # 自动检查的间隔，至少 5 分钟；默认为一天
  # legacy_appcasts: false            # 不再写出 NSGo 0.6 构建的应用更新所用的 appcast；默认为 true
```

1. 运行 `nsgo keygen`（要抗量子的 ML-DSA-65 与 Ed25519 混合密钥对，运行 `nsgo keygen -hybrid`）。把公钥作为 `updates.key` 提交；私钥放在构建发布的地方的 `NSGO_UPDATES_KEY` 中，比如 CI 的机密。
2. 提供 `NSGO_UPDATES_KEY` 后，直接分发的构建会为安装程序签名，并写出 `nsgo-update.yaml`：一份整体签名、列出所有目标安装包的清单，供 Linux、Windows、macOS 和 Android 读取。构建还会写出 `appcast-<target>.xml`，用 NSGo 0.6 构建的副本靠它更新；用户都升级后，可设 `legacy_appcasts: false` 停止写出。请把它们和安装程序一起上传。替换安装包或 APK 时会移除该目标的旧更新清单及其校验文件。Windows 各版本流共用同名安装包，请用不同的输出目录分别构建。
3. `-release-notes notes.md` 加入[更新说明](#更新说明)，更新提示会显示它。

| 平台 | 更新方式 |
| --- | --- |
| macOS | 应用下载并校验新的磁盘映像，确认其中的应用由同一团队签名，并在退出时替换自己；应用菜单中有"检查更新…"。无法替换的应用（比如位于用户无权写入的文件夹中）会打开版本页面 |
| Windows | 应用下载并校验新的安装程序，在重启时静默运行它；便携版替换自身的可执行文件 |
| Linux、Android | 应用下载并校验安装包，经用户同意后安装 |
| iOS | 由 App Store 更新 |
| Web | `updater.Check` 提示重新加载新版本 |

### 检查直发版本

合并更新源或上传文件前，可离线检查一次 `direct` 构建。工具用 `updates.key` 验证安装包签名，核对下载地址和 SHA-256 校验和。同时验证 `nsgo-update.yaml` 的签名和每个安装包的大小。缺少更新文件或签名时，命令以非零状态退出。

使用 `-json` 时，即使参数或项目配置有误，标准输出也会给出包含 `passed: false` 和 `errors` 的报告。

```sh
nsgo publish preflight updates -target macos_universal,windows_x64 -channel direct -installers \
  -version 1.2.0 -build-number 12 -previous-build 11 -json
```

沿用 `nsgo build` 的覆盖参数，包括构建时指定的 `-name`、`-id`、`-output` 和 `-release-channel`。默认检查 `build.targets` 中会生成 appcast 的目标。显式指定 `-target` 时，每个目标都必须通过检查，除非本次命令用 `-skip-installers` 排除了对应系统。`skipped` 列出跳过的目标。没有可检查的目标时，命令会失败。传入 `-previous-build` 可要求构建号递增，未设置构建号时比较版本号。

传入与构建时相同的 `-phased-rollout` 可核对分批间隔。指定 `-phased-rollout 0` 可要求立即向所有用户发布。`-manifest feed/nsgo-update.yaml` 检查[更新源](#多个发布渠道的更新源)中的这个版本，而不是它自己的清单。

### 为别处构建的安装包签名

`nsgo sign updates` 为不是 `nsgo build` 构建的安装包（比如 Nix 构建的）写出 `nsgo-update.yaml`，并用 `NSGO_UPDATES_KEY` 中的密钥签名：

```sh
nsgo sign updates -o dist/nsgo-update.yaml -version 1.2.0 -build-number 12 \
  linux_x64=dist/hello.deb windows_x64:exe=dist/hello.exe
```

- 安装包放在清单所在的文件夹里：清单用相对路径列出它们，镜像这个文件夹就能提供全部文件。
- 安装包的类型由文件名判断；判断不出时写在目标后面：`dmg`、`zip`、`setup`、`exe`、`deb`、`pacman`、`appimage` 或 `apk`。
- `-o` 处已有的清单作为基础：列出的目标替换它的安装包，作为参数传入的其他清单加入它们的目标，供分别构建不同目标的多台机器合并。
- `-patch-from previous/nsgo-update.yaml` 指定一个早先版本的清单（与其安装包放在一起）：对每个 AppImage、便携可执行文件和 APK，它在新安装包旁写一个从那个版本的安装包生成的补丁（`安装包.from-版本.patch`）并列入清单。补丁要和安装包一起上传：由那个安装包装上的副本只下载补丁，其他副本下载整个安装包。
- `NSGO_UPDATES_KEY` 可以放多个以空格分隔的私钥，每个都会签名。换一个密钥再运行一次会加上它的签名，用于轮换密钥或迁移到混合密钥。

### 多个发布渠道的更新源

发布渠道是可组合的构件：除了默认渠道，NSGo 不规定任何渠道，也不决定托管在哪里。`nsgo sign feed` 把多个版本清单合并成一个签名的更新源，列出每个渠道的最新版本，你可以在任意托管处为所有渠道维护一个更新源，或每个渠道各一个：

```sh
nsgo sign feed -o feed/nsgo-update.yaml \
  dist/releases/nsgo-update.yaml=https://example.com/downloads/1.3.0-beta.1/nsgo-update.yaml
```

- 渠道和构建号都相同的版本会替换更新源里的那个。每个渠道保留最新的一个版本（`-keep N` 则保留 N 个），丢弃更旧的。用户只会收到最新的那个。
- `-o` 处已有的更新源作为基础。每个清单都必须由 `NSGO_UPDATES_KEY` 中的密钥签名，合并结果也用这些密钥签名。
- `MANIFEST=URL` 指明该清单的发布地址；安装包不在更新源旁边时，就从那里下载。

Linux、Windows、macOS 和 Android 读取 `updates.feed` 下的 `nsgo-update.yaml`，选取用户所在渠道或默认版本流的最新版本。有哪些渠道、哪个渠道包含哪个，由应用[配置](#运行时配置)。

GitHub 上的一种布局，仅作示例：把更新源放在 `releases/latest/download/` 指向的最新稳定版旁边，预发布版本的安装包用绝对 URL 引用。

```sh
# 以预发布版本发布的 beta：加入最新稳定版的更新源。
gh release download v1.2.0 -p nsgo-update.yaml -D feed
nsgo sign feed -o feed/nsgo-update.yaml \
  dist/releases/nsgo-update.yaml=https://github.com/OWNER/REPO/releases/download/v1.3.0-beta.1/nsgo-update.yaml
gh release upload v1.2.0 feed/nsgo-update.yaml --clobber

# 稳定版：上传前把上一个更新源并入新版本的清单。
gh release download v1.2.0 -p nsgo-update.yaml -D previous
nsgo sign feed -o dist/releases/nsgo-update.yaml \
  previous/nsgo-update.yaml=https://github.com/OWNER/REPO/releases/download/v1.2.0/nsgo-update.yaml
```

### 更新说明

更新说明是 Markdown。先给出默认说明，没有自己说明的语言都显示它，再给出各个译本及其[语言标签](../localization.md)，如 `zh-Hans`：

```sh
nsgo build -release-notes notes.md -release-notes zh-Hans=notes.zh-Hans.md -release-notes ja=notes.ja.md
```

- 不超过 4 KB 的说明留在 `nsgo-update.yaml` 里；更长的写到它旁边的 `nsgo-update-notes-<版本>.<语言>.md`，由签名的清单固定，和清单一起上传。每种语言的说明最多 64 KB。
- `nsgo sign updates` 接受同样的 `-release-notes`。
- 保留早先版本的源（`nsgo sign feed -keep N`）也保留它们的说明，落后几个版本的用户能看到每个版本改了什么。
- 更新窗口以可滚动的 Markdown、用 App 显示的语言列出用户所用版本之后每个版本的说明（无法打开窗口时回退为纯文本提示框）。

### 发布渠道与分阶段推送

- `-release-channel beta` 只向用 `updater.SetChannel(cx, "beta")` 加入的用户提供这个版本。请维护一个合并各渠道条目的 `feed`。
- `-phased-rollout 24h` 每天多覆盖七分之一的用户；手动检查会立即获得。

### 镜像

Linux、Windows、macOS 和 Android 先通过 `updates.mirrors` 读取 `nsgo-update.yaml` 及其安装包，再从更新源本身读取。每个镜像是加在完整 URL 前面的 https 前缀，比如 `https://mirror.example/https://github.com/OWNER/REPO/releases/latest/download/nsgo-update.yaml`。

- 上次成功的来源排在最前。一次检查把时间分给各个来源，在某个来源中断的下载会从下一个来源续传。
- 安装什么由清单的签名和每个安装包的 SHA-256 决定，所以镜像可能失败，却无法篡改更新。比应用已接受的清单更旧的清单会被拒绝。
- `updater.SetMirrors(cx, list)` 替换列表，比如换成用户选择的来源；传 `nil` 恢复 `nsgo.yaml` 中的列表。`updater.Mirrors(cx)` 返回当前列表。
- `github.com/nsgo-dev/nsgo/updater/updatehttp` 的 `updatehttp.Use(client)` 让这些请求走应用自己的 `*http.Client`，比如使用用户代理的客户端。只有这样应用才会链接 `net/http`。

### 渠道

渠道决定由谁更新应用。`-channel` 覆盖 `updates.channel`：

| 渠道 | 用于 | 更新 |
| --- | --- | --- |
| `direct` | GitHub、你的网站、Homebrew 和 winget | 应用自己更新 |
| `store` | 应用商店和 Flathub | 由商店更新（[商店包](stores.md)） |
| `steam` | Steam | 由 Steam 更新（[depot](stores.md#steam-depot)） |
| `none` | Linux 发行版和重新打包者 | 不检查更新 |

不要把直接分发的构建上传到商店。直接发布还会在 `dist/releases` 中写出 Homebrew cask 和 winget 清单。由商店、Flatpak、Nix、Scoop 或 TestFlight 安装的应用会把更新交给它们。

### Linux 上的副本

在 Linux 上，应用启动时会查看这份副本从何而来，默认只更新 NSGo 自己发布的副本：

| 副本 | 默认 |
| --- | --- |
| 位于用户可写目录中的 AppImage | 替换自身 |
| `nsgo build` 为 `direct` 构建的 `.deb` 或 Arch 包 | 通过 apt（没有时用 dpkg）或 pacman 安装新版本；没有 polkit 代理询问密码时改为提供页面 |
| 不由任何包管理器安装的可执行文件，或只读的 AppImage | 提供发布页面 |
| 其他任何包：发行版、PPA 或 AUR 构建的包，rpm、Nix、Guix、Homebrew、Flatpak 或 Snap | 交给它的包管理器 |

`nsgo build` 在直接分发的包的元数据中写入标记（`NSGo-Channel: direct`、`xdata = nsgo-channel=direct`），用发布文件重新打包的包不会带上它，因此打包者无需改动。要自己决定，在 `nsgo.Run` 之前设置策略：

```go
updater.Configure(updater.Config{Policy: func(o updater.Origin) updater.Action {
	if o.Manager == "pacman" {
		return updater.ActionPackage // AUR 构建也自己更新
	}
	return updater.DefaultPolicy(o)
}})
```

它返回 `ActionPackage`、`ActionReplace`、`ActionPage` 或 `ActionNone`：安装包、替换 AppImage、提供发布页面，或不处理这份副本。

### Windows 上的副本

在 Windows 上，位于安装程序所装目录中的副本会运行下一版本的安装程序：应用的 `OnQuitRequest` 处理函数允许退出后，安装程序静默安装并重新打开应用；若有处理函数取消，应用继续运行，安装程序在应用下次退出时安装。`windows.portable: true` 还会单独发布可执行文件 `<name>-<version>-windows-<arch>.exe`，供用户放在任意位置直接运行：

| 副本 | 默认 |
| --- | --- |
| 由安装程序安装，不论是用户还是 winget 运行它 | 运行下一版本的安装程序 |
| 位于用户可写目录中的便携可执行文件 | 替换自身，旧文件保留为 `<name>.exe.old`，下次启动时删除 |
| 二者位于用户不可写的目录中 | 提供版本页面 |
| 由 Scoop 或 MSIX 包安装，或由 winget 作为便携包安装 | 交给它们更新 |

便携可执行文件把许可声明放在自身内部，因此它的包里不能有其他文件：不能有资源、库、命令，也不能设置 `windows.command_line`。`updater.Origin` 把安装程序报告为 `Manager: "setup"`，把便携副本报告为 `OriginPortable`，由同一个 `Policy` 决定。由 NSGo 写出的清单运行安装程序，或由 winget 安装便携包时，`Manager` 为 `"winget"`；Scoop 和 MSIX 的副本则为 `"Scoop"` 和 `"MSIX"`。在 macOS 上，Homebrew cask 安装的应用是 `OriginBundle`，`Manager` 为 `"Homebrew"`，并像其他应用包一样替换自身，因为 cask 声明了 `auto_updates true`。

### 在应用中检查

- `updater.Check(cx)` 立即检查，与菜单项相同；`updater.CheckInBackground(cx)` 只在有新版本时提示；`updater.CheckDaily(cx)` 每天最多一次。
- `updater.Status(cx)` 跟踪状态，包括 Linux、Windows、macOS 和 Android 上的下载进度。检查进行时 `Checking` 为 true，按钮可以据此显示：`ui.Button{Busy: func() bool { return updater.Status(cx).Checking }}`。
- `updater.SetAutomaticChecks`、`updater.SetAutomaticDownloads` 和 `updater.SetChannel` 保存用户的选择。
- 开启自动下载（`updates.automatic_downloads`）后，后台检查会不经询问下载新版本：Linux、Windows 和 macOS 在应用退出时安装，Android 在下载完成后提示安装。退出前关闭自动下载会保留已下载的更新但不自动安装。
- `updater.CapabilityOf(cx)` 说明这份副本如何更新，在 Linux、Windows 和 macOS 上还说明它从何而来（`Origin`），不需要网络请求。

开发构建永远不会更新。

### 自己的更新界面

`updater.Check` 显示 NSGo 的更新窗口（无法打开窗口时回退为提示框）。要显示自己的界面，用它所用的同样步骤：

```go
updater.Find(cx, false, func(u updater.Update) {
	if !u.Found() {
		return
	}
	// 显示 u.Version，以及 u.Releases 中自运行版本以来每个版本的说明
	if u.Size == 0 {
		cx.OpenURL(u.Page, nil) // 这份副本无法自己安装
		return
	}
	updater.Download(cx, u, func(err error) {
		if err == nil {
			updater.InstallOnQuit(cx) // 或用 updater.Install(cx, nil) 立即重启
		}
	})
})
```

- `Find` 传 `true` 时像自动检查一样检查，包括分阶段推送。它也会找到用户在 NSGo 窗口里跳过的版本：不要再提示 `updater.Status(cx).Skipped`。
- 每个版本的 `Notes` 是 App 显示的语言的 Markdown，没有则是默认说明。放在清单旁文件里的说明，在 `updater.LoadNotes(cx, r.Notes, func(markdown string, err error) {…})` 读取前 `Markdown` 为空。可以用 `ui.TextView{Markdown: markdown}` 显示。
- `updater.Status(cx)` 跟踪下载（`Phase`、`Loaded`、`Total`），直到更新就绪（`PhaseReady`）。所有源都返回 404 或 410 时（如新版本已替换该安装包），`Download` 以 `updater.ErrGone` 失败，此时重新调用 `Find`。
- `Install` 立即安装并重启。`InstallOnQuit` 在 Linux、Windows 和 macOS 上于应用退出时安装；Android 的安装器会询问用户，所以在 Android 上用 `Install`。

### 运行时配置

在 `nsgo.Run` 之前调用 `updater.Configure`，取代 `nsgo build` 从 `nsgo.yaml` 的 `updates` 中取得的值，供用其他方式构建（如 `go build` 或 Nix）或在启动时才决定的应用使用：

```go
updater.Configure(updater.Config{
	Version:  version, // 由你的构建设置
	Feed:     "https://example.com/downloads/nsgo-update.yaml",
	Keys:     []string{"mldsa65-ed25519:…"}, // updates.key
	Feeds:    map[string]string{"nightly": "https://example.com/nightly/nsgo-update.yaml"},
	Channels: map[string][]string{"nightly": {"beta", ""}},
	Schedule: &updater.Schedule{Checks: true, Downloads: true},
})
nsgo.Run(app)
```

- 设置的字段取代 `nsgo.yaml` 的值；零值则保留它。另有 `Mirrors`、`Target` 和 `Policy`。
- 不是 `nsgo build` 构建的应用，只要指定了更新源就会自己更新；`nsgo dev` 从不检查。
- `Feeds` 为渠道指定自己的清单，`Channels` 说明一个渠道还包含哪些渠道。未列出的渠道包含它自己和默认版本流的版本。
- Linux、Windows、macOS 和 Android 读取它。
