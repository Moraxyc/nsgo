---
title: 게시와 업데이트
description: GitHub와 itch.io에 게시하고, 채널과 단계적 배포로 앱을 스스로 업데이트하게 합니다.
group: 빌드와 배포
order: 86
---

## GitHub에 게시

데스크톱 빌드는 `dist/releases`에 `install.sh`와 `install.ps1`을 씁니다. 이것들은 `release.github`의 GitHub 저장소(또는 Git 원격 `origin`)에서 설치합니다. 릴리스 파일을 올립니다.

```sh
gh release create v1.2.0 dist/releases/*.*
```

사용자는 한 줄로 설치하고 업데이트하며, 빌드가 그 줄을 출력합니다.

```sh
curl -fsSL https://github.com/me/hello/releases/latest/download/install.sh | sh    # macOS and Linux
```

```powershell
irm https://github.com/me/hello/releases/latest/download/install.ps1 | iex         # Windows
```

스크립트는 체크섬을 확인한 뒤 디스크 이미지, Linux 패키지 관리자, 조용한 Windows 설치 프로그램을 씁니다. `HELLO_VERSION=1.1.0`(앱 이름을 대문자로)으로 릴리스를 고릅니다. 스크립트는 `build.targets`의 모든 데스크톱 시스템을 지원하므로, 여러 머신이 `-target`으로 나누어 빌드할 때는 그중 한 대의 스크립트만 올리면 됩니다.

## itch.io에 게시

```yaml
itch:
  project: example/my-game
  channels:
    macos_arm64: osx-arm64-beta
```

`BUTLER_API_KEY`를 설정하고 빌드해 올립니다.

```sh
nsgo build -channel none -installers=false -target web,macos_arm64
nsgo publish itch -target web,macos_arm64
```

웹을 처음 올린 뒤 itch.io에서 게임 종류를 HTML로 정하세요([Butler](https://itch.io/docs/butler/pushing.html)).

## 업데이트

`updates`는 앱을 각 플랫폼의 방식으로 스스로 업데이트하게 합니다.

```yaml
updates:
  key: zE0hx2FZwwHy6X7LbEP3GjTTE3KWfCAp5gsaBysC+vg=  # the public key nsgo keygen prints
  # channel: store                    # direct, store, steam or none; direct by default with a key, none without
  # feed: https://example.com/hello/  # where the release manifest and installers are; by default the latest GitHub release
  # mirrors: [https://mirror.example/]  # tried before the feed on Linux, Windows, macOS and Android
  # automatic: false                  # check only when asked; true by default
  # automatic_downloads: true          # download updates on their own; false by default
  # legacy_appcasts: false            # stop writing the appcasts apps built with NSGo 0.6 update through; true by default
```

1. `nsgo keygen`(양자 내성 ML-DSA-65와 Ed25519 키 쌍은 `nsgo keygen -hybrid`)을 실행합니다. 공개 키는 `updates.key`로 커밋하고, 비밀 키는 CI 시크릿처럼 릴리스를 빌드하는 곳의 `NSGO_UPDATES_KEY`에 둡니다.
2. `NSGO_UPDATES_KEY`가 있으면 직접 배포 빌드에서 설치 프로그램에 서명하고 모든 대상의 패키지를 담아 통째로 서명한 매니페스트 `nsgo-update.yaml`을 씁니다. Linux, Windows, macOS, Android가 이 파일을 읽습니다. 또한 NSGo 0.6으로 빌드한 사본이 업데이트에 쓰는 피드 `appcast-<target>.xml`도 씁니다. 사용자가 모두 옮겨 오면 `legacy_appcasts: false`로 설정하세요. 설치 프로그램과 함께 올리세요. 설치 프로그램이나 APK를 교체하면 해당 대상의 이전 피드와 체크섬이 삭제됩니다. Windows 채널은 같은 이름의 설치 파일을 사용하므로 채널마다 별도 출력 디렉터리에 빌드하세요.
3. `-release-notes notes.md`는 업데이트 안내에 표시되는 [릴리스 노트](#릴리스-노트)를 넣습니다.

| 플랫폼 | 업데이트 방식 |
| --- | --- |
| macOS | 앱이 새 디스크 이미지를 내려받아 확인하고, 그 안의 앱이 같은 팀의 서명인지 확인한 뒤 종료할 때 자신을 교체하며, 앱 메뉴에 "업데이트 확인…"이 생깁니다. 사용자가 쓸 수 없는 폴더에 있는 앱처럼 교체할 수 없는 앱은 릴리스 페이지를 엽니다 |
| Windows | 앱이 새 설치 프로그램을 내려받아 검증하고, 다시 시작할 때 조용히 실행합니다. 포터블 사본은 실행 파일을 교체합니다 |
| Linux, Android | 앱이 패키지를 내려받아 확인하고, 사용자 동의를 받아 설치합니다 |
| iOS | App Store가 업데이트합니다 |
| 웹 | `updater.Check`가 새 버전으로 다시 불러오기를 권합니다 |

### 직접 배포할 릴리스 확인

피드를 병합하거나 파일을 업로드하기 전에 `direct` 릴리스 하나를 오프라인으로 확인합니다. `updates.key`로 설치 프로그램의 서명을 검증하고 URL과 SHA-256 체크섬을 확인합니다. `nsgo-update.yaml`의 서명과 각 패키지의 크기도 검증합니다. 파일이나 서명이 누락되면 검사에 실패합니다.

`-json`을 사용하면 플래그나 프로젝트 설정이 잘못된 경우에도 `passed: false`와 `errors`가 포함된 보고서를 표준 출력으로 보냅니다.

```sh
nsgo publish preflight updates -target macos_universal,windows_x64 -channel direct -installers \
  -version 1.2.0 -build-number 12 -previous-build 11 -json
```

`nsgo build`에서 재정의한 값을 그대로 사용하세요. `-name`, `-id`, `-output`, `-release-channel`을 지정했다면 같은 값을 전달합니다. 기본적으로 `build.targets`에서 appcast를 생성하는 대상을 검사합니다. `-target`에 지정한 대상은 같은 명령의 `-skip-installers`로 해당 시스템을 제외한 경우에만 건너뜁니다. 건너뛴 대상은 `skipped`에 표시됩니다. 검사 대상이 없으면 실패합니다. `-previous-build`를 지정하면 빌드 번호가 이전보다 커야 합니다. 번호가 없으면 버전을 비교합니다.

빌드와 같은 `-phased-rollout` 값을 지정해 배포 간격을 확인합니다. `-phased-rollout 0`은 모든 사용자에게 즉시 배포하도록 요구합니다. `-manifest feed/nsgo-update.yaml`은 릴리스 자체 매니페스트 대신 [피드](#여러-릴리스-채널의-피드) 안의 릴리스를 확인합니다.

### 다른 곳에서 빌드한 패키지에 서명하기

`nsgo sign updates`는 Nix 빌드처럼 `nsgo build`가 만들지 않은 패키지를 위해 `nsgo-update.yaml`을 쓰고 `NSGO_UPDATES_KEY`의 키로 서명합니다.

```sh
nsgo sign updates -o dist/nsgo-update.yaml -version 1.2.0 -build-number 12 \
  linux_x64=dist/hello.deb windows_x64:exe=dist/hello.exe
```

- 패키지는 매니페스트와 같은 폴더에 두세요. 상대 경로로 나열하므로 폴더를 미러링하면 모두 제공됩니다.
- 각 패키지의 종류는 파일 이름으로 정해집니다. 정해지지 않으면 대상 뒤에 적으세요: `dmg`, `zip`, `setup`, `exe`, `deb`, `pacman`, `appimage`, `apk`.
- `-o`에 이미 있는 매니페스트가 기준이 됩니다. 지정한 대상은 그 패키지를 바꾸고, 인수로 준 다른 매니페스트는 그 대상을 더합니다. 서로 다른 대상을 빌드한 여러 머신에 필요합니다.
- `-patch-from previous/nsgo-update.yaml`은 패키지 옆에 있는 이전 릴리스의 매니페스트를 지정합니다. AppImage, 포터블 실행 파일, APK마다 그 릴리스의 패키지에서 만든 패치를 새 패키지 옆에 쓰고(`PACKAGE.from-VERSION.patch`) 목록에 올립니다. 패치도 패키지와 함께 올리세요. 그 패키지로 설치한 사본은 패치만, 다른 사본은 패키지 전체를 내려받습니다.
- `NSGO_UPDATES_KEY`에는 공백으로 구분한 여러 비밀 키를 넣을 수 있고, 각각 서명합니다. 다른 키로 명령을 다시 실행하면 그 서명이 추가되어 키를 교체하거나 하이브리드 키로 옮길 수 있습니다.

### 여러 릴리스 채널의 피드

릴리스 채널은 조립용 부품입니다. NSGo는 기본 스트림 외에는 어떤 채널도 정하지 않고, 어디에 호스팅할지도 정하지 않습니다. `nsgo sign feed`는 릴리스 매니페스트들을 각 채널의 최신 릴리스를 나열한 하나의 서명된 피드로 합칩니다. 모든 채널을 담은 피드 하나든, 채널마다 피드 하나든 어떤 호스트에나 둘 수 있습니다.

```sh
nsgo sign feed -o feed/nsgo-update.yaml \
  dist/releases/nsgo-update.yaml=https://example.com/downloads/1.3.0-beta.1/nsgo-update.yaml
```

- 채널과 빌드 번호가 같은 릴리스는 피드의 릴리스를 대체합니다. 각 채널은 최신 릴리스(`-keep N`이면 N개)를 남기고 오래된 것은 버립니다. 사용자에게는 최신 릴리스만 제공됩니다.
- `-o`에 이미 있는 피드가 기반이 됩니다. 모든 매니페스트는 `NSGO_UPDATES_KEY`의 키로 서명되어 있어야 하며, 결과도 그 키로 서명됩니다.
- `MANIFEST=URL`은 그 매니페스트가 제공되는 위치를 알려 주므로, 패키지가 피드 옆에 없으면 그곳에서 내려받습니다.

Linux, Windows, macOS, Android는 `updates.feed` 아래의 `nsgo-update.yaml`을 읽어 사용자의 채널이나 기본 스트림의 최신 릴리스를 고릅니다. 어떤 채널이 있고 어느 채널이 어느 채널을 포함하는지는 앱이 [설정합니다](#실행-중에-설정하기).

GitHub에서의 배치 예시입니다(규칙이 아닌 한 가지 예). 피드는 `releases/latest/download/`가 제공하는 최신 안정 릴리스 옆에 두고, 프리릴리스 패키지는 절대 URL로 가리킵니다.

```sh
# 프리릴리스로 게시한 베타: 최신 안정 릴리스의 피드에 추가합니다.
gh release download v1.2.0 -p nsgo-update.yaml -D feed
nsgo sign feed -o feed/nsgo-update.yaml \
  dist/releases/nsgo-update.yaml=https://github.com/OWNER/REPO/releases/download/v1.3.0-beta.1/nsgo-update.yaml
gh release upload v1.2.0 feed/nsgo-update.yaml --clobber

# 안정 릴리스: 업로드하기 전에 이전 피드를 새 릴리스의 매니페스트로 옮깁니다.
gh release download v1.2.0 -p nsgo-update.yaml -D previous
nsgo sign feed -o dist/releases/nsgo-update.yaml \
  previous/nsgo-update.yaml=https://github.com/OWNER/REPO/releases/download/v1.2.0/nsgo-update.yaml
```

### 릴리스 노트

릴리스 노트는 Markdown입니다. 자체 노트가 없는 모든 언어에 표시되는 기본 노트를 주고, 이어서 각 번역을 [언어 태그](../localization.md)(`zh-Hans` 등)와 함께 줍니다:

```sh
nsgo build -release-notes notes.md -release-notes zh-Hans=notes.zh-Hans.md -release-notes ja=notes.ja.md
```

- 4 KB 이하의 노트는 `nsgo-update.yaml` 안에 남습니다. 더 긴 노트는 그 옆의 `nsgo-update-notes-<버전>.<언어>.md`로 들어가고, 서명된 매니페스트가 이를 고정합니다. 매니페스트와 함께 올리세요. 언어별 노트는 64 KB까지입니다.
- `nsgo sign updates`도 같은 `-release-notes`를 받습니다.
- 이전 릴리스를 보관하는 피드(`nsgo sign feed -keep N`)는 그 노트도 보관하므로, 여러 릴리스 뒤처진 사용자도 각 릴리스에서 바뀐 점을 봅니다.
- 업데이트 안내는 사용자 버전 이후 각 릴리스의 노트를 앱이 표시하는 언어의 일반 텍스트로 보여 줍니다.

### 릴리스 채널과 단계적 배포

- `-release-channel beta`는 `updater.SetChannel(cx, "beta")`로 참여한 사용자에게만 릴리스를 줍니다. 채널 항목을 합친 `feed`를 관리하세요.
- `-phased-rollout 24h`는 매일 사용자의 7분의 1씩 넓히며, 수동 확인은 바로 받습니다.

### 미러

Linux, Windows, macOS, Android는 `nsgo-update.yaml`과 그 패키지를 먼저 `updates.mirrors`를 통해 읽고, 그다음 피드 자체에서 읽습니다. 각 미러는 전체 URL 앞에 붙이는 https 접두사로, 예를 들어 `https://mirror.example/https://github.com/OWNER/REPO/releases/latest/download/nsgo-update.yaml`과 같습니다.

- 지난번에 성공한 소스를 먼저 시도합니다. 한 번의 확인은 시간을 각 소스에 나눠 주고, 한 소스에서 멈춘 다운로드는 다음 소스에서 이어 받습니다.
- 무엇을 설치할지는 매니페스트의 서명과 각 패키지의 SHA-256이 정하므로, 미러는 실패할 수는 있어도 업데이트를 바꿀 수는 없습니다. 앱이 이미 받아들인 것보다 오래된 매니페스트는 거부됩니다.
- `updater.SetMirrors(cx, list)`는 목록을 바꿉니다(사용자가 고른 소스 등). `nil`은 `nsgo.yaml`의 목록으로 되돌립니다. `updater.Mirrors(cx)`는 현재 목록을 알려 줍니다.
- `github.com/nsgo-dev/nsgo/updater/updatehttp`의 `updatehttp.Use(client)`는 이 요청을 앱 자체의 `*http.Client`(사용자의 프록시를 쓰는 클라이언트 등)로 보냅니다. 앱은 이때만 `net/http`를 링크합니다.

### 채널

채널은 누가 앱을 업데이트할지 정합니다. `-channel`은 `updates.channel`을 덮어씁니다.

| 채널 | 용도 | 업데이트 |
| --- | --- | --- |
| `direct` | GitHub, 자신의 웹사이트, Homebrew, winget | 앱이 스스로 업데이트 |
| `store` | 앱 스토어와 Flathub | 스토어가 업데이트([스토어 패키지](stores.md)) |
| `steam` | Steam | Steam이 업데이트([디포](stores.md#steam-디포)) |
| `none` | Linux 배포판과 다시 패키징하는 사람 | 아무것도 안 함 |

직접 배포 빌드를 스토어에 올리지 마세요. 직접 배포 릴리스는 `dist/releases`에 Homebrew cask와 winget 매니페스트도 씁니다. 스토어, Flatpak, Nix, Scoop, TestFlight가 설치한 앱은 업데이트를 그쪽에 맡깁니다.

### Linux의 사본

Linux에서 앱은 시작할 때 사본이 어디서 왔는지 살펴보고, 기본적으로 NSGo가 배포한 것만 업데이트합니다.

| 사본 | 기본 동작 |
| --- | --- |
| 사용자가 쓸 수 있는 폴더의 AppImage | 스스로를 교체합니다 |
| `nsgo build`가 `direct`용으로 만든 `.deb` 또는 Arch 패키지 | apt(없으면 dpkg) 또는 pacman으로 다음 버전을 설치하고, 암호를 물을 polkit 에이전트가 없으면 페이지를 안내합니다 |
| 어떤 패키지 관리자도 설치하지 않은 실행 파일, 또는 읽기 전용 AppImage | 릴리스 페이지를 안내합니다 |
| 그 밖의 패키지: 배포판, PPA, AUR이 빌드한 패키지, rpm, Nix, Guix, Homebrew, Flatpak, Snap | 해당 패키지 관리자에게 맡깁니다 |

`nsgo build`는 direct 패키지의 메타데이터에 표시를 남깁니다(`NSGo-Channel: direct`, `xdata = nsgo-channel=direct`). 릴리스 파일로 다시 만든 패키지에는 이 표시가 없으므로 패키저는 아무것도 바꿀 필요가 없습니다. 직접 정하려면 `nsgo.Run` 전에 정책을 설정하세요.

```go
updater.Configure(updater.Config{Policy: func(o updater.Origin) updater.Action {
	if o.Manager == "pacman" {
		return updater.ActionPackage // AUR 빌드도 업데이트
	}
	return updater.DefaultPolicy(o)
}})
```

`ActionPackage`, `ActionReplace`, `ActionPage`, `ActionNone`을 반환하며, 각각 패키지 설치, AppImage 교체, 릴리스 페이지 안내, 아무것도 하지 않음을 뜻합니다.

### Windows의 사본

Windows에서는 설치 프로그램이 설치한 폴더에 있는 사본이 다음 릴리스의 설치 프로그램을 실행합니다. 설치 프로그램은 앱의 `OnQuitRequest` 핸들러가 종료를 허락하면 조용히 설치하고 앱을 다시 엽니다. 핸들러가 취소하면 앱은 계속 실행되고, 설치 프로그램은 다음에 앱이 종료될 때 설치합니다. `windows.portable: true`는 사용자가 둔 곳에서 실행하는 실행 파일 하나, `<name>-<version>-windows-<arch>.exe`도 함께 릴리스합니다.

| 사본 | 기본 동작 |
| --- | --- |
| 사용자나 winget이 실행한 설치 프로그램이 설치한 것 | 다음 설치 프로그램을 실행합니다 |
| 사용자가 쓸 수 있는 폴더의 포터블 실행 파일 | 자신을 교체하고, 이전 파일은 다음 실행까지 `<name>.exe.old`로 남깁니다 |
| 둘 중 사용자가 쓸 수 없는 폴더에 있는 것 | 릴리스 페이지를 안내합니다 |
| Scoop이나 MSIX 패키지로 설치했거나 winget이 포터블 패키지로 설치한 것 | 업데이트를 그쪽에 맡깁니다 |

포터블 실행 파일은 라이선스 고지를 안에 담고 있으므로 그 패키지에는 다른 것이 없어야 합니다. 리소스, 라이브러리, 명령, `windows.command_line`은 쓸 수 없습니다. `updater.Origin`은 설치 프로그램을 `Manager: "setup"`으로, 포터블 사본을 `OriginPortable`로 알려 주며, 같은 `Policy`가 결정합니다. NSGo가 쓴 매니페스트로 설치 프로그램이 실행되었거나 winget이 포터블 패키지를 설치했다면 `Manager`는 `"winget"`이고, Scoop과 MSIX의 사본은 `"Scoop"`과 `"MSIX"`입니다. macOS에서 Homebrew cask가 설치한 앱은 `Manager: "Homebrew"`인 `OriginBundle`이며, cask가 `auto_updates true`를 선언하므로 다른 앱처럼 자신을 교체합니다.

### 앱에서 확인

- `updater.Check(cx)`는 메뉴 항목처럼 지금 확인하고, `updater.CheckInBackground(cx)`는 새것이 있을 때만 알리고, `updater.CheckDaily(cx)`는 하루 한 번까지입니다.
- `updater.Status(cx)`는 Linux, Windows, macOS, Android의 다운로드 진행률을 포함해 상태를 따릅니다.
- `updater.SetAutomaticChecks`, `updater.SetAutomaticDownloads`, `updater.SetChannel`은 사용자의 선택을 저장합니다.
- 자동 다운로드(`updates.automatic_downloads`)가 켜져 있으면 백그라운드 확인이 새 버전을 묻지 않고 내려받습니다. Linux, Windows, macOS는 앱이 종료될 때 설치하고, Android는 내려받은 뒤 제안합니다.
- `updater.CapabilityOf(cx)`는 네트워크 요청 없이 이 사본의 업데이트 방식을 알려 주고, Linux, Windows, macOS에서는 어디서 왔는지(`Origin`)도 알려 줍니다.

개발 빌드는 업데이트되지 않습니다.

### 직접 만드는 업데이트 UI

`updater.Check`는 NSGo의 알림을 보여 줍니다. 직접 보여 주려면 같은 단계를 사용하세요.

```go
updater.Find(cx, false, func(u updater.Update) {
	if !u.Found() {
		return
	}
	// u.Version과, 실행 중인 버전 이후의 모든 릴리스인 u.Releases의 노트를 보여 줍니다.
	if u.Size == 0 {
		cx.OpenURL(u.Page, nil) // 이 사본은 직접 설치할 수 없습니다
		return
	}
	updater.Download(cx, u, func(err error) {
		if err == nil {
			updater.InstallOnQuit(cx) // 바로 다시 시작하려면 updater.Install(cx, nil)
		}
	})
})
```

- `Find`에 `true`를 넘기면 단계적 배포를 포함해 자동 확인처럼 확인합니다. 사용자가 NSGo 창에서 건너뛴 버전도 찾으므로 `updater.Status(cx).Skipped`는 알리지 마세요.
- 각 릴리스의 `Notes`는 앱이 표시하는 언어의 Markdown이며, 없으면 기본 노트입니다. 매니페스트 옆 파일에 있는 노트는 `updater.LoadNotes(cx, r.Notes, func(markdown string, err error) {…})`가 읽기 전까지 `Markdown`이 비어 있습니다. `ui.TextView{Markdown: markdown}`로 표시하세요.
- `updater.Status(cx)`는 업데이트가 준비될 때(`PhaseReady`)까지 다운로드(`Phase`, `Loaded`, `Total`)를 따라갑니다.
- `Install`은 바로 설치하고 다시 시작합니다. `InstallOnQuit`은 Linux, Windows, macOS에서 앱이 종료될 때 설치합니다. Android는 설치 프로그램이 사용자에게 묻기 때문에 `Install`을 사용하세요.

### 실행 중에 설정하기

`nsgo.Run` 전에 호출하는 `updater.Configure`는 `nsgo build`가 `nsgo.yaml`의 `updates`에서 가져오는 값을 대신합니다. `go build`나 Nix처럼 다른 방식으로 빌드하거나 시작할 때 정하는 앱을 위한 것입니다.

```go
updater.Configure(updater.Config{
	Version:  version, // 빌드에서 정한 값
	Feed:     "https://example.com/downloads/nsgo-update.yaml",
	Keys:     []string{"mldsa65-ed25519:…"}, // updates.key
	Feeds:    map[string]string{"nightly": "https://example.com/nightly/nsgo-update.yaml"},
	Channels: map[string][]string{"nightly": {"beta", ""}},
	Schedule: &updater.Schedule{Checks: true, Downloads: true},
})
nsgo.Run(app)
```

- 설정한 필드는 `nsgo.yaml`의 값을 대신하고, 비워 둔 필드는 그대로 둡니다. `Mirrors`, `Target`, `Policy`도 있습니다.
- `nsgo build`가 만들지 않은 빌드도 피드를 지정하면 스스로 업데이트합니다. `nsgo dev`는 확인하지 않습니다.
- `Feeds`는 채널에 전용 매니페스트를 주고, `Channels`는 한 채널이 어떤 채널을 더 포함하는지 정합니다. 지정하지 않은 채널은 자기 릴리스와 기본 스트림의 릴리스를 포함합니다.
- Linux, Windows, macOS, Android가 읽습니다.
