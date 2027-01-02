---
title: 파일과 저장소
description: 파일과 사진을 고르고 저장하며, 번들 에셋을 읽고, 데이터를 저장하고, 클라우드로 동기화하고, 비밀을 보관합니다.
group: 플랫폼 기능
order: 65
---

## 사진과 파일

`cx.PickImages`는 시스템의 사진 선택기를 보여 줍니다.

```go
cx.PickImages(core.PickOptions{Limit: 1, MaxDimension: 2048}, func(files []core.PickedFile) {
	if len(files) == 1 {
		avatar.Set(files[0].Data)
	}
})
```

- `cx.TakePhoto`는 카메라를 열며, `cx.Env().CanTakePhoto`로 카메라가 있는지 압니다.
- `cx.ScanCode`는 QR 코드나 바코드를 읽습니다. 읽은 텍스트는 신뢰할 수 없는 입력으로 다루세요. `NSCameraUsageDescription`과 Android의 `CAMERA` 권한이 필요합니다.
- `cx.PickFiles`는 파일을, `cx.PickDirectories`는 폴더를 고르고, `cx.SaveFile`은 저장 대화상자를 보여 줍니다. `SaveOptions.Accept`는 쓰기 전에 저장 위치를 거부할 수 있습니다.
- `Multiple`을 설정하면 `PickFiles`, `PickMedia`, `PickDirectories`는 `Limit`을 정하지 않는 한 사용자가 고른 것을 모두 돌려줍니다. `PickImages`는 모든 이미지를 메모리에 담으므로 `Limit`으로 바꾸지 않으면 `core.MaxPicked`(100)장까지입니다. 대부분의 시스템 대화상자에서는 제한보다 많이 고를 수 있으며, 이때 `done`이 앞부분을 받기 전에 `OnOverLimit`이 고른 전체 개수를 알려 줍니다. HarmonyOS의 500개, 미니 프로그램의 100개처럼 자체 제한이 있는 시스템 선택기도 있습니다.
- `PickDirectoriesOptions.Persist`는 실행 사이에 폴더 접근을 유지합니다. `Token`을 저장하고 나중에 `cx.OpenDirectory`로 다시 엽니다.
- `PickDirectoriesOptions.Write`를 주면 `Directory`의 `Create`, `Mkdir`, `Rename`, `Remove`로 폴더에 쓸 수 있습니다. 폴더에 `Path`가 없는 Android에서도 동작하지만, 앱의 고루틴 밖에서 호출하고 이름 바꾸기는 같은 폴더 안에서만 됩니다. `Write`가 없으면 `fs.ErrPermission`으로 실패하고, 웹에서는 폴더에 쓸 수 없습니다.
- Android에서는 클라우드 파일처럼 제공자가 크기를 알려 주지 않는 파일이 폴더에 있을 수 있습니다. 이때 `fs.FileInfo`의 `Size()`는 -1이고, 0은 빈 파일뿐입니다. 그런 파일은 합계에서 빼거나 합계 없이 진행 상황을 표시하세요.
- `cx.PickScreenColor`는 화면 어디서든 색을 고릅니다.

테스트에서는 `app.PickImages`, `app.PickFiles` 등이 시스템 UI 대신 선택기에 답합니다.

### 사진 저장

`mobile.SavePhoto`는 iOS와 Android에서 이미지를 사진 보관함에 더합니다. iOS에는 `NSPhotoLibraryAddUsageDescription`이 필요합니다. 데스크톱에서는 `cx.SaveFile`을 쓰세요.

### 번들 에셋

`resources/` 아래의 파일은 앱과 함께 배포됩니다. `cx.ReadAsset("asset:maps/level.bin", done)`으로 읽고, 파일이 없으면 `core.ErrAssetNotFound`입니다.

점으로 시작하는 파일과 `*.pem`, `credentials.json`처럼 자격 증명처럼 보이는 파일은 패키징할 때 거부됩니다. 안전한 파일은 명시적으로 나열합니다.

```yaml
build:
  allow_resources:
    - resources/.well-known/
    - resources/certs/public-ca.pem
```

## 저장소

`cx.Storage()`는 기기에 키별로 문자열을 저장합니다.

```go
store := cx.Storage()
if tab, ok := store.GetItem("tab"); ok {
	selected.Set(tab)
}
if err := store.SetItem("tab", "library"); err != nil {
	log.Printf("settings could not be saved: %v", err)
}
```

- 읽기는 변화를 따릅니다. 값이 저장소를 할당량(기본 5 MiB) 너머로 늘리면 `SetItem`이 실패합니다.
- `cx.DataDir()`과 `cx.CacheDir()`에는 큰 파일을, `cx.LogsDir()`에는 로그를 둡니다.
- 웹의 저장소는 `localStorage`입니다. 더 저장하려면 [`web.storage: indexeddb`](web.md#웹-저장소)를 설정합니다.
- 저장소는 암호화되지 않습니다. 토큰은 [비밀](#비밀)에 두세요.

### 사용자 폴더

`desktop.UserDir`은 데스크톱에서 문서, 다운로드, 바탕화면, 사진, 음악, 비디오 폴더를 줍니다. 다른 곳에서는 실패하므로 선택기로 물어보세요.

```go
dir, err := desktop.UserDir(cx, desktop.DownloadsDir)
if err != nil {
	dir = cx.DataDir()
}
```

### 충돌 보고서

릴리스 빌드는 충돌 기록을 남깁니다. `cx.CrashReports()`는 다음 실행 때 그것을 나열하고, `Open()`으로 읽고, `Acknowledge()`로 지웁니다.

## 디스크 공간

`cx.DiskSpace`는 전체와 사용 가능한 공간을 보고합니다. Apple 빌드는 `apple.privacy.accessed_apis`에 이유를 선언해야 합니다([Apple이 승인한 이유](https://developer.apple.com/documentation/bundleresources/app-privacy-configuration/nsprivacyaccessedapitypes/nsprivacyaccessedapitype)).

## 클라우드 저장소

`cloud` 패키지는 Apple 플랫폼에서는 iCloud로, Android에서는 Play 게임즈의 저장된 게임으로 작은 항목과 파일을 기기 사이에 동기화합니다.

```go
if cx.Env().CanUseCloudStorage() {
	cloud.WriteFile(cx, "saves/slot1.sav", saveBytes, func(err error) {
		if err != nil {
			status.Set(err.Error())
		}
	})
}

cloud.WatchChanges(cx, func(ev cloud.ChangeEvent) {
	reload(ev.Keys, ev.Files)
})

cloud.OnConflict(cx, func(c cloud.Conflict) {
	_ = c.Resolve(mergeSaves(c.Local, c.Remote))
})
```

`nsgo.yaml`에서 iCloud를 켭니다. 서명 프로필이 허용해야 합니다.

```yaml
cloud:
  kv_store: true
  containers:
    - iCloud.com.example.myapp
```

Windows, Linux, 웹처럼 백엔드가 없으면 호출은 `cloud.ErrUnavailable`을 반환합니다. Steam에서는 Auto-Cloud가 코드 없이 `cx.DataDir()`을 동기화합니다.

## 비밀

`cx.Secrets()`는 토큰과 비밀번호를 시스템의 안전한 저장소에 보관합니다. 기다릴 수 있으니 고루틴에서 호출하세요.

```go
secrets := cx.Secrets()
go func() {
	token, ok, err := secrets.Get("refresh-token")
	cx.Post(func() {
		if err == nil && ok {
			login(token)
		}
	})
}()
```

| 플랫폼 | 비밀 정보가 보관되는 곳 |
| --- | --- |
| macOS | 로그인 키체인의 일반 암호: `kSecAttrService`가 서비스, `kSecAttrAccount`가 계정 |
| iOS, tvOS, watchOS | 같은 방식의 키체인 일반 암호 |
| Windows | 대상이 `service/account`인 자격 증명 관리자의 일반 자격 증명, 최대 2560바이트 |
| Linux | `service`와 `account` 속성을 가진 Secret Service(GNOME Keyring, KWallet)의 항목. 세션에서 Secret Service가 실행되지 않거나 기본 키링이 없으면 사용할 수 없음 |
| Android | Android Keystore의 AES 키로 암호화되어 앱의 비공개 파일에 저장되며 백업에서 제외됨. 읽기 시에는 `expo-secure-store`가 자신의 `SecureStore` `SharedPreferences`에 암호화해 둔 값으로도 대체함 |
| WeChat 미니 프로그램 | 플랫폼이 암호화하는 저장소(`encrypt: true`를 지정한 `wx.setStorage` / `wx.getStorage`, 기본 라이브러리 2.21.3 이상). 이전 기본 라이브러리에서는 사용할 수 없음 |
| 웹, 기타 미니 프로그램 | 사용할 수 없음(`core.ErrSecretsUnavailable`): 브라우저에는 OS가 보호하는 클라이언트 비밀 저장소가 없으며(웹 세션은 서버가 설정하는 `HttpOnly` 쿠키에 보관하세요), QQ, Alipay, Douyin 미니 프로그램에는 암호화 저장소가 없음 |

다른 프레임워크에서 옮겨 오나요? `Service`와 (Apple에서는) `AccessGroup`을 설정하면 그것이 쓴 항목을 읽을 수 있습니다.

```go
s := cx.Secrets()
s.Service = "app:no-auth" // the service an earlier build used
s.Accessible = core.SecretAfterFirstUnlockThisDeviceOnly
err := s.Set("refresh-token", token)
```

테스트는 비밀을 메모리의 `app.Secrets`에 둡니다.
