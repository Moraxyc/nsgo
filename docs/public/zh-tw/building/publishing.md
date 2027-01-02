---
title: 發佈與更新
description: 在 GitHub 和 itch.io 上發佈，並透過渠道和分階段推送讓應用程式自動更新。
group: 建置與發佈
order: 86
---

## 發佈到 GitHub

桌面建置會在 `dist/releases` 中寫出 `install.sh` 和 `install.ps1`，它們從 `release.github` 指定的 GitHub 儲存庫（或 Git 遠端 `origin`）安裝。上傳這次發佈的檔案：

```sh
gh release create v1.2.0 dist/releases/*.*
```

使用者用一行命令安裝或更新，建置時會列印出來：

```sh
curl -fsSL https://github.com/me/hello/releases/latest/download/install.sh | sh    # macOS 和 Linux
```

```powershell
irm https://github.com/me/hello/releases/latest/download/install.ps1 | iex         # Windows
```

指令碼先校驗校驗和，再使用磁碟映像、Linux 包管理器或靜默的 Windows 安裝程式。`HELLO_VERSION=1.1.0`（你的應用程式名大寫）指定版本。指令碼涵蓋 `build.targets` 中的所有桌面系統，所以多台機器用 `-target` 各建置一部分時，上傳其中任意一台的指令碼即可。

## 發佈到 itch.io

```yaml
itch:
  project: example/my-game
  channels:
    macos_arm64: osx-arm64-beta
```

設定好 `BUTLER_API_KEY` 後，建置並上傳：

```sh
nsgo build -channel none -installers=false -target web,macos_arm64
nsgo publish itch -target web,macos_arm64
```

第一次上傳 Web 版後，在 itch.io 上把遊戲型別設為 HTML（[Butler](https://itch.io/docs/butler/pushing.html)）。

## 自動更新

`updates` 讓應用程式按各平台的方式自己更新：

```yaml
updates:
  key: zE0hx2FZwwHy6X7LbEP3GjTTE3KWfCAp5gsaBysC+vg=  # nsgo keygen 列印的公鑰
  # channel: store                    # direct、store、steam 或 none；有 key 時預設 direct，沒有時為 none
  # feed: https://example.com/hello/  # 發布清單和安裝程式所在的地址；預設為 GitHub 上最新的 Release
  # mirrors: [https://mirror.example/]  # 在 Linux、Windows、macOS 和 Android 上先於更新來源嘗試
  # automatic: false                  # 只在要求時檢查；預設為 true
  # automatic_downloads: true          # 自動下載更新；預設為 false
  # interval: 6h                      # 自動檢查的間隔，至少 5 分鐘；預設為一天
  # legacy_appcasts: false            # 不再寫出 NSGo 0.6 建置的應用程式更新所用的 appcast；預設為 true
```

1. 執行 `nsgo keygen`（要抗量子的 ML-DSA-65 與 Ed25519 混合金鑰對，執行 `nsgo keygen -hybrid`）。把公鑰作為 `updates.key` 提交；私鑰放在建置發佈的地方的 `NSGO_UPDATES_KEY` 中，比如 CI 的機密。
2. 提供 `NSGO_UPDATES_KEY` 後，直接分發的建置會為安裝程式簽署，並寫出 `nsgo-update.yaml`：一份整體簽署、列出所有目標安裝套件的清單，供 Linux、Windows、macOS 和 Android 讀取。建置還會寫出 `appcast-<target>.xml`，以 NSGo 0.6 建置的副本靠它更新；使用者都升級後，可設 `legacy_appcasts: false` 停止寫出。請把它們和安裝程式一起上傳。替換安裝程式或 APK 時會移除該目標的舊更新清單及其校驗檔。Windows 各版本流共用同名安裝程式，請使用不同的輸出目錄分別建置。
3. `-release-notes notes.md` 加入[更新說明](#更新說明)，更新提示會顯示它。

| 平台 | 更新方式 |
| --- | --- |
| macOS | 應用程式下載並校驗新的磁碟映像，確認其中的應用程式由同一團隊簽署，並在結束時替換自己；應用程式選單中有"檢查更新…"。無法替換的應用程式（例如位於使用者無權寫入的資料夾中）會開啟版本頁面 |
| Windows | 應用程式下載並驗證新的安裝程式，在重新啟動時靜默執行它；可攜版取代自身的執行檔 |
| Linux、Android | 應用程式下載並校驗安裝套件，經使用者同意後安裝 |
| iOS | 由 App Store 更新 |
| Web | `updater.Check` 提示重新載入新版本 |

### 檢查直接發佈的版本

合併更新來源或上傳檔案前，可離線檢查一次 `direct` 建置。工具用 `updates.key` 驗證安裝套件簽章，核對下載網址和 SHA-256 檢查碼。同時驗證 `nsgo-update.yaml` 的簽章和每個安裝套件的大小。缺少更新檔案或簽章時，指令會傳回非零狀態碼。

使用 `-json` 時，即使參數或專案設定有誤，標準輸出也會提供含有 `passed: false` 和 `errors` 的報告。

```sh
nsgo publish preflight updates -target macos_universal,windows_x64 -channel direct -installers \
  -version 1.2.0 -build-number 12 -previous-build 11 -json
```

沿用 `nsgo build` 的覆寫參數，包括建置時指定的 `-name`、`-id`、`-output` 和 `-release-channel`。預設檢查 `build.targets` 中會產生 appcast 的目標。明確指定 `-target` 時，每個目標都必須通過檢查，除非本次指令用 `-skip-installers` 排除了對應系統。`skipped` 列出略過的目標。沒有可檢查的目標時，指令會失敗。傳入 `-previous-build` 可要求建置編號遞增，未設定建置編號時會比較版本號。

傳入與建置時相同的 `-phased-rollout` 可核對分批間隔。指定 `-phased-rollout 0` 可要求立即向所有使用者發布。`-manifest feed/nsgo-update.yaml` 檢查[更新來源](#多個發佈渠道的更新來源)中的這個版本，而不是它自己的清單。

### 為他處建置的安裝套件簽署

`nsgo sign updates` 為不是 `nsgo build` 建置的安裝套件（例如 Nix 建置的）寫出 `nsgo-update.yaml`，並用 `NSGO_UPDATES_KEY` 中的金鑰簽署：

```sh
nsgo sign updates -o dist/nsgo-update.yaml -version 1.2.0 -build-number 12 \
  linux_x64=dist/hello.deb windows_x64:exe=dist/hello.exe
```

- 安裝套件放在清單所在的資料夾裡：清單用相對路徑列出它們，鏡像這個資料夾就能提供全部檔案。
- 安裝套件的類型由檔名判斷；判斷不出時寫在目標後面：`dmg`、`zip`、`setup`、`exe`、`deb`、`pacman`、`appimage` 或 `apk`。
- `-o` 處已有的清單作為基礎：列出的目標取代它的安裝套件，作為參數傳入的其他清單加入它們的目標，供分別建置不同目標的多台機器合併。
- `-patch-from previous/nsgo-update.yaml` 指定一個早先版本的清單（與其安裝套件放在一起）：對每個 AppImage、可攜式執行檔和 APK，它在新安裝套件旁寫一個從那個版本的安裝套件產生的修補檔（`安裝套件.from-版本.patch`）並列入清單。修補檔要和安裝套件一起上傳：由那個安裝套件安裝的副本只下載修補檔，其他副本下載整個安裝套件。
- `NSGO_UPDATES_KEY` 可以放多個以空格分隔的私鑰，每個都會簽署。換一個金鑰再執行一次會加上它的簽章，用於輪換金鑰或遷移到混合金鑰。

### 多個發佈渠道的更新來源

發佈渠道是可組合的構件：除了預設渠道，NSGo 不規定任何渠道，也不決定託管在哪裡。`nsgo sign feed` 把多個版本清單合併成一個已簽署的更新來源，列出每個渠道的最新版本，你可以在任何託管處為所有渠道維護一個更新來源，或每個渠道各一個：

```sh
nsgo sign feed -o feed/nsgo-update.yaml \
  dist/releases/nsgo-update.yaml=https://example.com/downloads/1.3.0-beta.1/nsgo-update.yaml
```

- 渠道和建置編號都相同的版本會取代更新來源裡的那個。每個渠道保留最新的一個版本（`-keep N` 則保留 N 個），捨棄更舊的。使用者只會收到最新的那個。
- `-o` 處已有的更新來源作為基礎。每個清單都必須由 `NSGO_UPDATES_KEY` 中的金鑰簽署，合併結果也以這些金鑰簽署。
- `MANIFEST=URL` 指明該清單的發布位址；安裝包不在更新來源旁邊時，就從那裡下載。

Linux、Windows、macOS 和 Android 讀取 `updates.feed` 下的 `nsgo-update.yaml`，選取使用者所在渠道或預設版本流的最新版本。有哪些渠道、哪個渠道包含哪個，由應用程式[設定](#執行時設定)。

GitHub 上的一種配置，僅作範例：把更新來源放在 `releases/latest/download/` 指向的最新穩定版旁邊，預先發布版本的安裝包以絕對 URL 參照。

```sh
# 以預先發布版本發布的 beta：加入最新穩定版的更新來源。
gh release download v1.2.0 -p nsgo-update.yaml -D feed
nsgo sign feed -o feed/nsgo-update.yaml \
  dist/releases/nsgo-update.yaml=https://github.com/OWNER/REPO/releases/download/v1.3.0-beta.1/nsgo-update.yaml
gh release upload v1.2.0 feed/nsgo-update.yaml --clobber

# 穩定版：上傳前把上一個更新來源併入新版本的清單。
gh release download v1.2.0 -p nsgo-update.yaml -D previous
nsgo sign feed -o dist/releases/nsgo-update.yaml \
  previous/nsgo-update.yaml=https://github.com/OWNER/REPO/releases/download/v1.2.0/nsgo-update.yaml
```

### 更新說明

更新說明是 Markdown。先給出預設說明，沒有自己說明的語言都顯示它，再給出各個譯本及其[語言標籤](../localization.md)，如 `zh-Hans`：

```sh
nsgo build -release-notes notes.md -release-notes zh-Hans=notes.zh-Hans.md -release-notes ja=notes.ja.md
```

- 不超過 4 KB 的說明留在 `nsgo-update.yaml` 裡；更長的寫到它旁邊的 `nsgo-update-notes-<版本>.<語言>.md`，由簽署的清單固定，和清單一起上傳。每種語言的說明最多 64 KB。
- `nsgo sign updates` 接受同樣的 `-release-notes`。
- 保留早先版本的來源（`nsgo sign feed -keep N`）也保留它們的說明，落後幾個版本的使用者能看到每個版本改了什麼。
- 更新提示以純文字、用 App 顯示的語言列出使用者所用版本之後每個版本的說明。

### 發佈渠道與分階段推送

- `-release-channel beta` 只向用 `updater.SetChannel(cx, "beta")` 加入的使用者提供這個版本。請維護一個合併各渠道條目的 `feed`。
- `-phased-rollout 24h` 每天多覆蓋七分之一的使用者；手動檢查會立即獲得。

### 鏡像

Linux、Windows、macOS 和 Android 先透過 `updates.mirrors` 讀取 `nsgo-update.yaml` 及其安裝套件，再從更新來源本身讀取。每個鏡像是加在完整 URL 前面的 https 前綴，例如 `https://mirror.example/https://github.com/OWNER/REPO/releases/latest/download/nsgo-update.yaml`。

- 上次成功的來源排在最前。一次檢查把時間分給各個來源，在某個來源中斷的下載會從下一個來源續傳。
- 安裝什麼由清單的簽署和每個安裝套件的 SHA-256 決定，所以鏡像可能失敗，卻無法竄改更新。比應用程式已接受的清單更舊的清單會被拒絕。
- `updater.SetMirrors(cx, list)` 替換清單，例如換成使用者選擇的來源；傳 `nil` 恢復 `nsgo.yaml` 中的清單。`updater.Mirrors(cx)` 回傳目前的清單。
- `github.com/nsgo-dev/nsgo/updater/updatehttp` 的 `updatehttp.Use(client)` 讓這些請求走應用程式自己的 `*http.Client`，例如使用使用者代理伺服器的用戶端。只有這樣應用程式才會連結 `net/http`。

### 渠道

渠道決定由誰更新應用程式。`-channel` 覆蓋 `updates.channel`：

| 渠道 | 用於 | 更新 |
| --- | --- | --- |
| `direct` | GitHub、你的網站、Homebrew 和 winget | 應用程式自己更新 |
| `store` | 應用程式商店和 Flathub | 由商店更新（[商店套件](stores.md)） |
| `steam` | Steam | 由 Steam 更新（[depot](stores.md#steam-depot)） |
| `none` | Linux 發行版和重新打包者 | 不檢查更新 |

不要把直接分發的建置上傳到商店。直接發佈還會在 `dist/releases` 中寫出 Homebrew cask 和 winget 清單。由商店、Flatpak、Nix、Scoop 或 TestFlight 安裝的應用程式會把更新交給它們。

### Linux 上的副本

在 Linux 上，應用程式啟動時會查看這份副本從何而來，預設只更新 NSGo 自己發佈的副本：

| 副本 | 預設 |
| --- | --- |
| 位於使用者可寫入資料夾中的 AppImage | 取代自身 |
| `nsgo build` 為 `direct` 建置的 `.deb` 或 Arch 套件 | 透過 apt（沒有時用 dpkg）或 pacman 安裝新版本；沒有 polkit 代理程式詢問密碼時改為提供頁面 |
| 不由任何套件管理員安裝的執行檔，或唯讀的 AppImage | 提供發佈頁面 |
| 其他任何套件：發行版、PPA 或 AUR 建置的套件，rpm、Nix、Guix、Homebrew、Flatpak 或 Snap | 交給它的套件管理員 |

`nsgo build` 在直接發佈的套件的中繼資料中寫入標記（`NSGo-Channel: direct`、`xdata = nsgo-channel=direct`），用發佈檔案重新打包的套件不會帶上它，因此打包者無需更動。要自己決定，在 `nsgo.Run` 之前設定策略：

```go
updater.Configure(updater.Config{Policy: func(o updater.Origin) updater.Action {
	if o.Manager == "pacman" {
		return updater.ActionPackage // AUR 建置也自己更新
	}
	return updater.DefaultPolicy(o)
}})
```

它回傳 `ActionPackage`、`ActionReplace`、`ActionPage` 或 `ActionNone`：安裝套件、取代 AppImage、提供發佈頁面，或不處理這份副本。

### Windows 上的副本

在 Windows 上，位於安裝程式所裝資料夾中的副本會執行下一版本的安裝程式：應用程式的 `OnQuitRequest` 處理函式允許結束後，安裝程式靜默安裝並重新開啟應用程式；若有處理函式取消，應用程式繼續執行，安裝程式在應用程式下次結束時安裝。`windows.portable: true` 還會單獨發佈執行檔 `<name>-<version>-windows-<arch>.exe`，供使用者放在任意位置直接執行：

| 副本 | 預設 |
| --- | --- |
| 由安裝程式安裝，不論是使用者還是 winget 執行它 | 執行下一版本的安裝程式 |
| 位於使用者可寫入資料夾中的可攜執行檔 | 取代自身，舊檔保留為 `<name>.exe.old`，下次啟動時刪除 |
| 二者位於使用者無法寫入的資料夾中 | 提供版本頁面 |
| 由 Scoop 或 MSIX 套件安裝，或由 winget 作為可攜套件安裝 | 交給它們更新 |

可攜執行檔把授權聲明放在自身內部，因此它的套件裡不能有其他檔案：不能有資源、程式庫、指令，也不能設定 `windows.command_line`。`updater.Origin` 把安裝程式回報為 `Manager: "setup"`，把可攜副本回報為 `OriginPortable`，由同一個 `Policy` 決定。由 NSGo 寫出的清單執行安裝程式，或由 winget 安裝可攜套件時，`Manager` 為 `"winget"`；Scoop 和 MSIX 的副本則為 `"Scoop"` 和 `"MSIX"`。在 macOS 上，Homebrew cask 安裝的應用程式是 `OriginBundle`，`Manager` 為 `"Homebrew"`，並像其他應用程式套件一樣取代自身，因為 cask 宣告了 `auto_updates true`。

### 在應用程式中檢查

- `updater.Check(cx)` 立即檢查，與選單項相同；`updater.CheckInBackground(cx)` 只在有新版本時提示；`updater.CheckDaily(cx)` 每天最多一次。
- `updater.Status(cx)` 跟蹤狀態，包括 Linux、Windows、macOS 和 Android 上的下載進度。
- `updater.SetAutomaticChecks`、`updater.SetAutomaticDownloads` 和 `updater.SetChannel` 儲存使用者的選擇。
- 開啟自動下載（`updates.automatic_downloads`）後，背景檢查會不經詢問下載新版本：Linux、Windows 和 macOS 在應用程式結束時安裝，Android 在下載完成後提示安裝。
- `updater.CapabilityOf(cx)` 說明這份副本如何更新，在 Linux、Windows 和 macOS 上還說明它從何而來（`Origin`），不需要網路請求。

開發建置永遠不會更新。

### 自己的更新介面

`updater.Check` 顯示 NSGo 的提示。要顯示自己的介面，用它所用的同樣步驟：

```go
updater.Find(cx, false, func(u updater.Update) {
	if !u.Found() {
		return
	}
	// 顯示 u.Version，以及 u.Releases 中自執行版本以來每個版本的說明
	if u.Size == 0 {
		cx.OpenURL(u.Page, nil) // 這份副本無法自己安裝
		return
	}
	updater.Download(cx, u, func(err error) {
		if err == nil {
			updater.InstallOnQuit(cx) // 或用 updater.Install(cx, nil) 立即重新啟動
		}
	})
})
```

- `Find` 傳 `true` 時像自動檢查一樣檢查，包括分階段推送。它也會找到使用者在 NSGo 視窗裡略過的版本：不要再提示 `updater.Status(cx).Skipped`。
- 每個版本的 `Notes` 是 App 顯示的語言的 Markdown，沒有則是預設說明。放在清單旁檔案裡的說明，在 `updater.LoadNotes(cx, r.Notes, func(markdown string, err error) {…})` 讀取前 `Markdown` 為空。可以用 `ui.TextView{Markdown: markdown}` 顯示。
- `updater.Status(cx)` 追蹤下載（`Phase`、`Loaded`、`Total`），直到更新就緒（`PhaseReady`）。
- `Install` 立即安裝並重新啟動。`InstallOnQuit` 在 Linux、Windows 和 macOS 上於應用程式結束時安裝；Android 的安裝程式會詢問使用者，所以在 Android 上用 `Install`。

### 執行時設定

在 `nsgo.Run` 之前呼叫 `updater.Configure`，取代 `nsgo build` 從 `nsgo.yaml` 的 `updates` 中取得的值，供以其他方式建置（如 `go build` 或 Nix）或在啟動時才決定的應用程式使用：

```go
updater.Configure(updater.Config{
	Version:  version, // 由你的建置設定
	Feed:     "https://example.com/downloads/nsgo-update.yaml",
	Keys:     []string{"mldsa65-ed25519:…"}, // updates.key
	Feeds:    map[string]string{"nightly": "https://example.com/nightly/nsgo-update.yaml"},
	Channels: map[string][]string{"nightly": {"beta", ""}},
	Schedule: &updater.Schedule{Checks: true, Downloads: true},
})
nsgo.Run(app)
```

- 設定的欄位取代 `nsgo.yaml` 的值；零值則保留它。另有 `Mirrors`、`Target` 和 `Policy`。
- 不是 `nsgo build` 建置的應用程式，只要指定了更新來源就會自己更新；`nsgo dev` 從不檢查。
- `Feeds` 為渠道指定自己的清單，`Channels` 說明一個渠道還包含哪些渠道。未列出的渠道包含它自己和預設版本流的版本。
- Linux、Windows、macOS 和 Android 讀取它。
