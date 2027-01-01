---
title: 签名与公证
description: 为每个平台的包签名，为 Windows 下载签名，以及公证 Mac 应用。
group: 构建与发布
order: 84
---

## 签名

在 `nsgo.yaml` 中指定签名文件：

```yaml
sign:
  identity: "Apple Development: you@example.com (ABCDE12345)"  # 为 macOS 应用签名，省略时为临时签名
  profile: assets/AppStore.mobileprovision  # 为 iOS、tvOS 或 watchOS 壳 IPA 签名
  keystore: assets/release.p12              # 与 key_alias 一起为 APK 签名
  certificate: assets/codesign.pfx          # 为 Windows 应用及其安装包签名
  # watch_profile: assets/Watch.mobileprovision      # 为独立手表 IPA 中的 <id>.watchkitapp 签名（通配符描述文件时可省略）
  # widgets_profile: assets/Widgets.mobileprovision  # iOS 扩展的描述文件；Mac App Store 构建使用 macOS 描述文件
  # share_profile: assets/Share.mobileprovision      # 为 IPA 中的分享扩展签名
  # clip_profile: assets/Clip.mobileprovision        # 为 IPA 中的轻 App 签名
```

- 密码来自环境变量：`NSGO_KEYSTORE_PASSWORD`、`NSGO_KEY_PASSWORD` 和 `NSGO_CERTIFICATE_PASSWORD`。
- `-team` 为 iPhone 构建签名；`-profile`、`-macos-profile` 等 `-…-profile` 参数覆盖描述文件。
- Apple Watch 应用构建为仅限手表的 IPA；用 `sign.watch_profile` 给手表应用单独的描述文件，或使用通配描述文件。

## 为 Windows 包签名

`sign.certificate`（一个 `.pfx`）为可执行文件、它的库、安装程序和 MSIX 签名。签名在 Go 中完成，所以 Mac 不需要 Windows SDK 就能为 Windows 构建签名：

```yaml
sign:
  certificate: assets/codesign.pfx
  timestamp_url: http://timestamp.digicert.com  # 为签名加时间戳的 RFC 3161 服务器
```

硬件令牌或云服务中的证书通过你自己的命令签名，其中 `%1` 是要签名的文件：

```yaml
sign:
  sign_command: "signtool sign /fd sha256 /tr http://timestamp.digicert.com /td sha256 /a %1"
```

签名证明发布者；[SmartScreen 信誉](https://learn.microsoft.com/windows/apps/package-and-deploy/smartscreen-reputation)另外积累。

## 公证

经过公证的 Mac 应用打开时不会出现 Gatekeeper 警告。先保存一次凭据：

```sh
xcrun notarytool store-credentials hello --apple-id you@example.com --team-id ABCDE12345
```

然后用 Developer ID 签名并指定凭据：

```yaml
sign:
  identity: "Developer ID Application: Example Inc (ABCDE12345)"
  notarize: hello   # 上面的钥匙串配置；也可用 -notarize hello
```

`build` 用强化运行时签名，提交磁盘映像（不打包 DMG 时提交压缩后的应用），等待几分钟后装订票据，并在生成发布签名前验证最终产物。对于 DMG 构建，`build` 采用 Apple 的单阶段分发流程：票据装订在外层 `.dmg` 以及构建输出目录中并列的独立 `.app` 上，`.dmg` 内部只读的 `.app` 副本不单独携带装订票据；`build` 会验证外层 `.dmg` 的票据，将其只读挂载，并校验挂载出的 `.app` 副本的代码签名（不打包 DMG 时则直接验证独立 `.app` 的票据与代码签名）。在 CI 中改为设置 App Store Connect API 密钥的 `NSGO_NOTARY_KEY`、`NSGO_NOTARY_KEY_ID` 和 `NSGO_NOTARY_ISSUER`。不含 macOS 目标的构建会忽略这些凭据，也不需要 `sign.identity`。`apple.info` 中的使用说明（比如麦克风的）会添加强化运行时需要的权限。

## macOS 授权

在 `nsgo.yaml` 的 `macos.entitlements` 下声明额外的 macOS 授权，例如 `com.apple.security.hypervisor` 或强化运行时例外：

```yaml
macos:
  entitlements:
    com.apple.security.hypervisor: true
```

| 构建方式 | 签名方式 | 应用的授权 |
| --- | --- | --- |
| `nsgo dev`、`nsgo test -target macos` | 临时签名 | `macos.entitlements`（热重载期间保持生效） |
| 未设置 `sign.identity`（或 `-sign -`）的 `nsgo build` | 临时签名 | `macos.entitlements` |
| 设置了 `sign.identity`（Developer ID / Apple Development）的 `nsgo build` | 指定身份 | `macos.entitlements`（含 `keychain-access-groups`），公证时合并到来自 `apple.info` 的强化运行时授权之上 |
| `nsgo build -channel store` | Mac App Store（`sign.macos_profile`，否则临时签名） | 应用沙盒、网络、用户选择的文件、`apple.info` 权限以及 `macos.entitlements` |

- macOS 仅在嵌入描述文件时才允许的受限授权（如 `com.apple.developer.*`、`aps-environment`、`application-identifier`、`com.apple.application-identifier`、`com.apple.vm.networking`、`com.apple.vm.device-access`、`inter-app-audio`、`com.apple.external-accessory.wireless-configuration` 与 `com.apple.private.*`）在非商店构建（无 `sign.macos_profile`）中会被跳过并发出警告，避免启动时被 AMFI 终止。
- `keychain-access-groups` 需要签名身份（`sign.identity`）或描述文件；临时签名构建会跳过它并发出警告。
