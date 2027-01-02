---
title: 构建
description: 为每个目标构建发布包，并找到要分发的文件。
group: 构建与发布
order: 80
---

## 构建

```sh
nsgo build
```

`build` 为 `nsgo.yaml` 的 `build.targets` 中的每个目标构建发布包。

- `-target` 选择其他目标；`all` 表示只需要 Go 和 Xcode 的所有目标。
- 试验性目标：`miniprogram` 和[小程序](mini-programs.md)、`minigame` 和[小游戏](mini-games.md)，以及[鸿蒙](harmonyos.md)的 `harmonyos`。`android_x64` 需要 Android NDK。
- `-run` 在本机启动构建结果，或安装到 `-device` 选择的设备上。

## 要分发的文件

所有文件都放在 `dist/releases`：

| `dist/releases` 中 | 内容 |
| --- | --- |
| `*.dmg`、`*-setup.exe`、`*.deb`、`*.pkg.tar.gz`、`*.AppImage` | macOS、Windows 和 Linux 的[安装程序](installers.md) |
| `*.AppImage.zsync` | AppImageUpdate 和兼容启动器使用的差量更新控制文件 |
| `*-windows-<arch>.exe` | 设置 `windows.portable` 时单独发布的 Windows 可执行文件，在用户放置的位置[自行更新](publishing.md#windows-上的副本) |
| `*-ios.ipa`、`*-tvos.ipa`、`*-watchos.ipa`、`*.apk` | iOS、tvOS、watchOS 和 Android 的包，用于商店或设备 |
| `*.pkg`、`*.msix`、`*.aab`、`*.flatpak`、`*.tar.gz` 和 `flatpak/` | `store` 构建的[商店包](stores.md) |
| `install.sh`、`install.ps1` | 从 [GitHub Releases](publishing.md#发布到-github) 安装应用的脚本 |
| `appcast-<目标>.xml` | 用 NSGo 0.6 构建的应用[自动更新](publishing.md#自动更新)时读取的更新源 |
| `nsgo-update.yaml` | 发布的签名[更新清单](publishing.md#自动更新)，覆盖所有目标 |
| `homebrew/<name>.rb`、`winget/` | direct 发布的 [Homebrew cask 与 winget 清单](publishing.md#渠道) |
| `*-web.zip` | 网站，解压后原样部署即可 |
| `miniprogram/<平台>/` | 各小程序的项目，用对应开发者工具上传 |
| `minigame/<平台>/` | 各小游戏的项目，用对应开发者工具上传 |

文件名是 `<name>-<version>-<system>-<arch>`，比如 `hello-1.2.0-windows-x64-setup.exe`，每个文件旁边有一个 `.sha256`。构建另一个版本时会先清空这个目录。

Web 构建包含预压缩的 `.wasm.br` 和 `.wasm.gz`；怎样提供它们见[发布 Web 应用](../web.md)。

## 固定的打包下载

有些预构建文件（例如 NSGo 终端的库、Android 运行时和 AppImage 的运行时）会在构建首次用到时由工具下载，按 NSGo 固定的校验和验证，并保存在用户缓存中。

`nsgo fetch -target linux_x64,macos_arm64,windows_x64` 列出这些目标可能用到的文件，以及它们的 URL 和校验和，即使应用没有用到终端，也会列出终端的库；加上 `-embed` 则列出 `build -embed` 所需的文件。离线 CI 中，把 `NSGO_DOWNLOADS_DIR` 设为一个目录并加上 `-download` 下载，构建时再设为同一目录。要从镜像下载，把 `NSGO_DOWNLOADS_URL` 设为镜像的 `https` 地址，镜像按列出的文件名提供各文件，校验和照样验证。这不包括 Go 模块和[库的原生文件](../libraries.md#go-包中的原生库)。

在 GitHub Actions 中，给 [setup-nsgo](https://github.com/nsgo-dev/setup-nsgo) 设置 `fetch: linux_x64,macos_arm64,windows_x64`，它会把这些文件下载到 `NSGO_DOWNLOADS_DIR`，校验固定的校验和并缓存。

go 命令不会下载这些文件。使用 `base/terminal` 或 `ui/terminal` 的应用仍能直接用 `go build` 和 `go run` 编译；此时在 macOS、Windows 和 Linux 上，终端需要在可执行文件旁边，或 `nsgo fetch -download` 下载到的目录中找到它的库，在 Linux 上也可以使用系统的 `libghostty-vt.so.1`。

## 终端

`nsgo dev -target tui` 在终端中运行应用，`nsgo build -target tui_macos_arm64`（或其他 `tui_` 目标）构建命令行可执行文件。一个字符格是 8×16 点。文本、边框、滚动、焦点、编辑、动画、提示框和右键菜单可用；画布用盲文点绘制，图片用半格方块绘制，视频、网页视图和原生组件保留位置并显示其无障碍标签。`dev` 占用终端时，日志写入 `.nsgo/tui.log`。见 `examples/tui`。

## 许可证声明

`build` 把 `THIRD_PARTY_NOTICES.txt` 放进安装包，包含应用链接的所有内容的许可证。`core.ThirdPartyNotices()` 返回它，可用于致谢界面。

未知许可证会让构建失败，copyleft 许可证会警告。可以修改规则，或放行你审查过的模块：

```yaml
licenses:
  unknown: error
  copyleft: warn
  allow: [example.org/reviewed-module]
```

## 嵌入其他应用

`-embed` 把应用打包给你自己的 iOS 或 Android 应用，生成 XCFramework 或 AAR。见[嵌入](../embedding.md)。
