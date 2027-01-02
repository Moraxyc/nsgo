---
title: 드래그 앤 드롭
description: 뷰 사이에서 값을 드래그하고, 파일을 앱 밖으로 드래그합니다.
group: 핵심 개념
order: 29
---

## 앱 안에서

`base/dragdrop`은 하나의 `Area` 안에서 `Source`와 `Target`을 연결합니다.

```go
import "github.com/nsgo-dev/nsgo/base/dragdrop"

dragdrop.Area{Children: []core.Node{
	dragdrop.Source{
		View: core.View{
			Label: "Film", TestID: "poster",
			Style: core.Style{Width: core.Pt(80), Height: core.Pt(80)},
			Children: []core.Node{core.Text{Content: "Poster"}},
		},
		Data: func() any { return filmID },
		Preview: func(any) core.Node { return core.Text{Content: "Film"} },
	},
	dragdrop.Target{
		View: core.View{
			TestID: "playlist",
			Style: core.Style{Width: core.Pt(160), Height: core.Pt(80)},
			Children: []core.Node{core.Text{Content: "Playlist"}},
		},
		Accept: func(value any) bool { _, ok := value.(string); return ok },
		OnDrop: func(e dragdrop.Event) { addToPlaylist(e.Data.(string)) },
	},
}}
```

- `Data`는 드래그를 시작할 때 실행됩니다. 슬라이스를 반환하면 여러 항목을, nil을 반환하면 드래그를 끕니다.
- `Preview`는 포인터를 따라가며, 없으면 소스의 레이블이 보입니다.
- `Accept`는 대상이 받는 것을 정하고 `OnDrop`이 처리합니다. `OnEnter`와 `OnLeave`로 대상을 강조할 수 있습니다.
- `Activation: dragdrop.AfterLongPress`는 길게 누르기를 기다려서 스와이프로 스크롤할 수 있게 합니다.
- `OnEnd`는 드롭되었는지 보고합니다.

드래그는 지름길입니다. 같은 동작의 메뉴 항목이나 버튼도 제공하세요. `app.DragTo("id:poster", "id:playlist")`로 테스트합니다([테스트](testing.md)).

다른 앱에서 드롭한 파일은 `OnFileDrop`으로 옵니다. `core.FileFromURL`은 파일의 URL을 `core.File`로 열고, 데스크톱에서는 `core.DirectoryFromURL`이 폴더의 URL을 `core.Directory`로 엽니다. 선택한 폴더와 똑같이 읽을 수 있습니다.

## 앱 밖으로 파일 보내기

`Desktop.DragFiles`는 뷰에서 Finder, 탐색기, 메일 등 파일을 받는 앱으로 파일을 드래그하게 합니다.

```go
core.View{
	Label: "Recording", OnPress: func(core.PressEvent) { open(rec) },
	Desktop: core.DesktopViewProps{
		DragFiles:      func() []string { return []string{rec.Path} },
		OnDragFilesEnd: func(op core.DragOperation) { status.Set(op.String()) },
	},
	Children: []core.Node{thumbnail(rec)},
}
```

- 상대 앱이 파일을 복사하며, `DragFilesMove`로 이동도 허용합니다.
- `OnDragFilesEnd`는 `core.DragCopied`, `DragMoved`, `DragLinked`, `DragCancelled`를 보고합니다.
- iOS와 Android에서는 뷰를 길게 누르면 드래그가 시작되고 상대 앱은 항상 복사합니다.
- macOS, Windows, Linux, iOS, Android에서는 `Desktop.LoadDragFile`이 상대 앱이 파일을 요청할 때 비로소 파일을 씁니다(Linux에서는 `text/uri-list` 요청 시 실행되므로 호버 중에 URI를 미리 읽는 파일 관리자는 드롭 전에 호출할 수 있습니다).
- Android에서는 폴더와 앱 자체 저장소 밖의 파일이 제외됩니다.
- 웹에서는 `DragFiles`가 URL을 반환하며, 페이지 밖에 놓은 파일은 Windows와 macOS의 Chromium 브라우저만, 첫 번째 파일만 저장합니다.

`app.DragFilesOut("id:recording", core.DragCopied)`로 테스트합니다.
