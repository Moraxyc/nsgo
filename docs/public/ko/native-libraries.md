---
title: 네이티브 라이브러리
description: 미리 빌드한 공유 라이브러리와 Apple 프레임워크를 Go 패키지와 함께 배포합니다.
group: 툴체인
order: 59
---

purego로 네이티브 라이브러리를 불러오는 Go 패키지는 디렉터리에 `nsgo-natives.yaml`을 두어 그것을 함께 배포합니다. 앱이 패키지를 임포트하면 NSGo가 파일을 검증, 서명, 패키징합니다. 앱 작성자는 따로 할 일이 없습니다.

macOS, Windows, Linux, Android arm64 빌드는 기본적으로 cgo를 비활성화합니다. cgo가 꺼진 타깃에서 `nsgo build`와 `nsgo check`는 앱 모듈에서 임포트하는 패키지를 포함해 앱 패키지의 cgo 사용을 거부하고, 의존성이 cgo 파일 없이 빌드되면 경고하며, 동작하지 않는 것으로 알려진 스텁은 거부합니다. `nsgo add`도 추가할 패키지와 그 의존성에 같은 검사를 적용합니다. cgo 없이 SQLite를 쓰려면 `github.com/mattn/go-sqlite3` 대신 `github.com/ncruces/go-sqlite3`을, GORM에는 그 라이브러리의 `gormlite` 방언을 사용합니다. 앱에 cgo가 꼭 필요하면(SQLCipher나 C/Objective-C 바인딩 등) `nsgo.yaml`의 [`build.cgo`](building/configuration.md#플래그-태그-링커-플래그)로 타깃별로 켭니다. cgo 빌드가 링크하는 C 공유 라이브러리는 NSGo가 알아서 패키징하지 않으며, 바이너리가 선언되지 않은 비시스템 공유 라이브러리를 링크하면 `nsgo build`와 `nsgo package`가 오류로 중단됩니다. 정적으로 링크하거나 `nsgo-natives.yaml`에 선언하고, Linux 패키지는 `linux` 아래에 적습니다.

## 라이브러리 선언

```yaml
version: 2
libraries:
  macos_arm64:
    - name: libexample.dylib
      path: lib/macos-arm64/libexample.dylib
      sha256: "<64 hexadecimal digits for this file>"
      licenses: [licenses/LICENSE, licenses/NOTICE]
  macos_x64:
    - name: libexample.dylib
      url: https://downloads.example.org/v1.0/macos-x64/libexample.dylib
      sha256: "<64 hexadecimal digits for this file>"
      licenses: [licenses/LICENSE, licenses/NOTICE]
  windows_arm64: []
  windows_x64: []
  linux_arm64: []
  linux_x64: []
  ios:
    - name: Example.framework
      url: https://downloads.example.org/v1.0/ios/Example
      sha256: "<64 hexadecimal digits for this file>"
      licenses: [licenses/LICENSE, licenses/NOTICE]
  ios_simulator:
    - name: Example.framework
      path: lib/ios-simulator/Example
      sha256: "<64 hexadecimal digits for this file>"
      licenses: [licenses/LICENSE, licenses/NOTICE]
  tvos: []
  tvos_simulator: []
```

- 패키지가 빌드되는 모든 타깃을 나열하며, `[]`는 필요 없다는 뜻입니다.
- 각 라이브러리는 `name`, 패키지 안의 `path`나 https `url`, `sha256`, 그리고 앱의 고지에 실리는 `licenses`를 가집니다.
- `macos_universal`은 두 macOS 항목을 `lipo`로 합칩니다.
- Android, HarmonyOS, watchOS, 웹, 미니 프로그램은 이 파일에서 아무것도 패키징하지 않습니다.

## 패키징과 불러오기

| 타깃 | 라이브러리 위치 |
| --- | --- |
| macOS | `<app>.app/Contents/Frameworks` |
| Windows, Linux, 터미널 | 실행 파일 옆 |
| iOS와 tvOS | `<app>.app/Frameworks/<Name>.framework/<Name>` |

라이브러리는 실행 파일 기준으로 그 폴더에서 불러옵니다. 의존하는 다른 라이브러리도 선언하세요.

## iOS와 tvOS 프레임워크

프레임워크는 해당 플랫폼용 arm64 동적 라이브러리여야 하고, 최소 OS가 앱보다 높지 않으며, 설치 이름이 `@rpath/<Name>.framework/<Name>`이어야 합니다. NSGo가 `Info.plist`를 쓰고 앱과 함께 서명합니다. `nsgo build -embed`는 아직 프레임워크를 담지 못합니다.

## Linux 패키지

`linux`는 앱의 `.deb`와 Arch 패키지가 의존하거나 추천할 시스템 패키지를 지정합니다.

```yaml
version: 2
libraries:
  # ...
linux:
  linux_x64:
    depends:
      deb: [libva2, libva-drm2, libpulse0]
      arch: [libva, libpulse]
    recommends:
      deb: [va-driver-all]
      arch: ["intel-media-driver: hardware decoding on Intel GPUs"]
  linux_arm64:
    depends:
      deb: [libavcodec61, libavformat61, libpulse0]
      arch: [ffmpeg, libpulse]
```

## vendor 시 파일 유지

매니페스트와 라이선스를 임베드해 `go mod vendor`가 유지하게 합니다.

```go
import "embed"

//go:embed nsgo-natives.yaml licenses/*
var _ embed.FS
```
