---
title: 安装程序
description: 磁盘映像、Windows 安装程序和 Linux 软件包，以及随应用发布的命令行程序。
group: 构建与发布
order: 83
---

## build 生成什么

对于桌面目标，`build` 把安装程序写入 `dist/releases`：

| 系统 | 安装程序 |
| --- | --- |
| macOS | 一个 `.dmg`，把应用拖进"应用程序"，已签名并[公证](signing.md#公证) |
| Windows | 一个 `-setup.exe`，为当前用户安装，带开始菜单快捷方式和卸载程序，配置后会[签名](signing.md#为-windows-包签名) |
| Linux | 安装到 `/opt/<slug>` 的 `.deb` 和 Arch `.pkg.tar.gz`，以及在任何发行版上都能运行的 `.AppImage` |

- `build.installers: false`（或 `-installers=false`）跳过安装程序；`build.skip_installers: [macos]` 跳过某个系统。
- macOS 磁盘映像和 Windows 安装程序只用 Go 就能构建，无需挂载或 Xcode。Windows 安装程序支持应用的语言，接受 `/S` 静默安装和 `/D=<folder>` 指定目录。设置 `SOURCE_DATE_EPOCH` 时，相同输入生成完全一致的安装程序。
- Windows 安装程序既不检查也不安装 WebView2 Runtime；网页视图需要它，Windows 11 自带。没有它时应用仍能启动，[网页视图会报告 `core.ErrWebEngineMissing`](../web-views.md#网页视图)。
- `nsgo package -from DIR [dir]` 可以直接从其他方式（例如 Nix 或 `go build`）产出的目录打包 macOS `.dmg` 或 Windows `-setup.exe`，无需重新编译：`-target` 支持 `macos_arm64`、`macos_x64`、`macos_universal`、`windows_x64` 或 `windows_arm64`（默认跟随 `GOOS` 和 `GOARCH`），`-o` 指定输出路径。打包 macOS 目标时，`-from` 指向已有的 `.app` 包，可在 macOS、Linux 和 Windows 上运行，保留原 `.app` 及其代码签名不变，并应用与 `nsgo build` 相同的 Finder 窗口布局、`macos.dmg_background` 和 `macos.dmg_icon`。打包 Windows 目标时，`-exe` 指定可执行文件名（默认为 `<name>.exe`），配置[签名](signing.md#为-windows-包签名)后会在副本中签名而不改动 `DIR`。
- `nsgo package -target android_arm64 -from DIR [dir]` 为同样方式构建的 Android 应用（或 `android_x64`）写出 APK：`DIR` 仅放可执行文件（默认为 `<name>`，或用 `-exe` 指定）、它加载的 `lib*.so` 库以及 `nsgo licenses -target android_arm64` 写出的 `THIRD_PARTY_NOTICES.txt`；应用的资源来自项目目录。用 `GOOS=android` 构建可执行文件，用到 Go 的 `net` 包时加上 `nsgo build` 会自动附加的 `-tags nsgo_android_dns`。`-build-number` 用作 `versionCode`。设置 `sign.keystore` 时为 APK [签名](signing.md)，未设置时保留未签名以便在别处用 `apksigner` 签名；相同输入生成一致的未签名 APK。
- AppImage 需要 FUSE，并内嵌供 AppImageUpdate 使用的更新定位信息；请把它的 `.zsync` 一并上传。`linux.appimage_update` 可以指向别处。
- `linux.desktop` 给每种 Linux 软件包的桌面入口添加键。设了 `DBusActivatable: "true"` 时，桌面通过 D-Bus 服务启动应用；`linux.share` 里有 `dbus-1/services/<id>.service` 时，`.deb` 和 Arch 软件包会安装这个服务。没有什么会为 AppImage 安装服务，所以它的桌面入口不写 `DBusActivatable` 和 `Implements`，菜单用 `Exec` 启动它，`nsgo build` 也会说明这一点。商店构建的 Flatpak 会导出 `Exec` 启动 `/usr/bin/<slug>` 的服务，在沙盒里用同样的参数运行应用；否则同样不写这两个键。

## 图片与元数据

```yaml
macos:
  dmg_background: assets/DMGBackground.png  # 磁盘映像窗口的背景，窗口按它的点尺寸设定大小
  dmg_icon: assets/DMGIcon.png              # 磁盘映像的图标：.icns 或正方形 PNG
windows:
  installer_icon: assets/Setup.png          # 安装程序的图标：.ico 或正方形 PNG
  uninstaller_icon: assets/Uninstall.png    # 卸载程序的图标
```

- 背景图配一张 `@2x` 版本，在 Retina 屏上保持清晰。左边四分之一处放应用图标，右边四分之一处放"应用程序"，请留出位置。
- Linux 软件包会根据 `linux.summary` 和 `linux.license` 写出 AppStream 元数据，让软件中心列出应用。`linux.share` 中的文件会安装到 `/usr/share` 下，比如 shell 补全。会[验证用户身份](../accounts.md#生物识别)的应用，它的 `.deb` 和 Arch 软件包还会安装一个 polkit 策略文件。

## 在 Windows 上退出与卸载

安装程序和卸载程序会像注销时那样请正在运行的应用退出，让它的 `OnQuit` 和 `Cleanup` 函数运行；几秒后仍未退出的应用会被强制结束。会改动系统的应用，比如隐藏任务栏的，还可以写明卸载程序用哪些参数运行它来恢复原状：

```yaml
windows:
  before_uninstall: [--restore]  # 卸载程序在删除应用之前运行 <name>.exe --restore
  remove_on_uninstall: [cache/pages, session.json]
```

- 命令在应用退出之后运行，应用没在运行和使用 `/S` 时也会运行。请在 `main` 里 `nsgo.Run` 之前处理这个参数，然后退出。
- 命令失败时卸载照常继续；超过 10 秒会结束命令，再继续卸载。
- 卸载会删除 `desktop.SetLaunchAtLogin` 写的登录启动项；安装新版本时会保留。
- 卸载默认保留应用数据。要删除特定文件或整个目录，请在 `windows.remove_on_uninstall` 中列出相对于 `%APPDATA%\<id>` 的路径。请使用正斜杠，不能包含通配符、盘符或 `..`。已注册的卸载程序会在 `before_uninstall` 之后删除这些条目，使用 `/S` 时也会删除。升级以及留在旧安装目录中的卸载程序不会动这些条目。

Windows 构建和 `nsgo dev` 会嵌入一个清单，用于 Common Controls 6 和 PerMonitorV2 DPI 感知。如果你的应用在 `.syso` 中提供 Windows 资源表，请自行把清单加入该表。

## 命令

随应用发布命令行程序，每个来自一个 Go main 包：

```yaml
commands:
  - name: hello-cli             # the file's name, hello-cli.exe on Windows
    package: ./cmd/hello-cli    # a main package, built for each desktop target with CGO_ENABLED=0 and build.tags
    ldflags: [-X main.channel=beta]  # its own linker flags, after build.ldflags
windows:
  path: true                    # the installer puts the app's folder on the user's Path
```

| 系统 | 位置 |
| --- | --- |
| macOS | 在 `Contents/MacOS` 中并签名；Homebrew cask 会把它们链接到 `PATH` |
| Windows | 在 `.exe` 旁边；`windows.path` 把目录加入用户的 `Path` |
| Linux | 在 `/opt/<slug>` 中，`.deb` 和 Arch 包从 `/usr/bin` 链接过去 |

`core.App()` 给命令提供应用的名称和版本。更新会和应用一起替换它们。商店包不包含命令。
