---
title: 터미널
description: 터미널에서 프로그램을 실행하거나 원격 세션을 보여 줍니다.
group: 핵심 개념
order: 35
---

## 세션

`base/terminal`은 터미널 세션을 실행해 보여 주고, `ui/terminal`은 `ui`의 외형, 컨텍스트 메뉴, 터치 키 바를 더합니다. 세션은 앱이 만들고 닫습니다.

```go
t, err := terminal.New(terminal.Options{CursorBlink: true})
if err != nil {
	return core.Text{Content: err.Error()}
}
cx.Cleanup(func() { t.Close() })
return terminal.View{
	Terminal: t, AutoFocus: true,
	MinimumContrast: 4.5, PaddingColor: terminal.PaddingExtend,
	Style: core.Style{FlexGrow: 1},
}
```

- 데스크톱은 로컬 프로그램을 실행하며, `Command`로 고릅니다.
- 휴대폰과 브라우저는 `Options.Conn`(WebSocket 어댑터 같은 `io.ReadWriteCloser`)으로 원격 프로그램에 연결합니다.
- 브라우저 빌드는 libghostty-vt를 WebAssembly로 내장해 설치할 것이 없습니다.

## 외형

- `Font`, `Theme`, `DarkTheme`으로 글꼴과 색을 정합니다.
- `MinimumContrast: 4.5`는 어떤 배경에서도 글자를 읽기 쉽게 합니다.
- `Padding`과 `PaddingColor`로 그리드 주변 여백을 정합니다.
- `Options.Cursor`와 `CursorBlink`로 커서를 정합니다.

## 검색

`Search(text)`는 일치 항목을 강조하고, `SearchNext`와 `SearchPrevious`로 이동하며, `EndSearch`로 지웁니다.

## 키와 확대

`Keybinds`로 단축키를 바꿉니다. 기본은 `mod+=`와 `mod+-`로 확대·축소, `mod+0`으로 원래대로입니다.

```go
ref := &terminal.Ref{}
view := terminal.View{
	Terminal: session, Ref: ref,
	Keybinds: []terminal.Keybind{
		{Key: "ctrl+shift+k", Action: terminal.ClearScreen},
		{Key: "mod+=", Action: terminal.IncreaseFontSize, Amount: 2},
	},
}
```

`Ref.SetFontSize`와 `Ref.Perform`으로 앱 자체 컨트롤에서 동작을 실행합니다.

## 마우스와 메뉴

- 마우스를 요청하는 프로그램은 클릭과 드래그를 받으며, 프로그램이 Shift를 요청하지 않는 한 Shift를 누르면 선택할 수 있습니다. 이 동작은 `MouseShiftCapture`로 바꿉니다. `MouseReporting`이 false를 반환하면 마우스는 선택에 쓰입니다.
- `ReadOnly: true`는 프로그램의 출력을 보여 주되 키, 붙여넣기, 마우스, 포커스를 보내지 않습니다. 선택, 복사, 검색, 스크롤은 그대로 됩니다.
- 오른쪽 클릭으로 복사, 붙여넣기, 모두 선택, 지우기를 엽니다. `RightClickAction`으로 바꿉니다.
- 프로그램은 Kitty 프로토콜로 이미지를 보여 줄 수 있고, `Options.ImageLimit`이 메모리를 제한합니다.

## 링크와 클립보드

- Command 클릭(Windows와 Linux는 Control 클릭)으로 URL과 로컬 파일 경로를 엽니다.
- `AllowClipboardRead`와 `AllowClipboardWrite`로 허용하지 않으면 프로그램은 클립보드를 읽거나 쓸 수 없습니다.
