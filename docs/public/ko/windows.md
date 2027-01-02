---
title: 창과 패널
description: 데스크톱 창, 패널, 트레이 아이콘을 열고 배치하며, 전역 단축키를 연결하고, 디스플레이를 읽습니다.
group: 플랫폼 기능
order: 63
---

## 창이 있는 앱

`nsgo.Run(Root)`는 창 하나를 보여 줍니다. 창, 패널, 트레이 아이콘을 직접 열려면 대신 앱 함수를 넘깁니다. 한 번 실행되며, 연 것들은 그 시그널을 공유합니다.

```go
func main() { nsgo.Run(App) }

func App(app *core.Scope) {
	nsgo.SetMainView(app, Root)
	desktop.NewTray(app, desktop.TrayOptions{Title: "Timer"})
}
```

`nsgo.Run(App, nsgo.StartHidden())`은 트레이 앱을 위해 메인 창을 숨긴 채 열고, `app.MainWindow().Show()`로 보여 줍니다. macOS, Windows, Linux에서 동작합니다.

## 크기와 배치

- `desktop.SetWindowConstraints`는 크기를 제한하고 크기 조절, 최소화, 최대화를 막을 수 있습니다.
- `desktop.SetWindowFrame`은 창을 옮기고 크기를 바꾸며, `desktop.Frame`으로 읽습니다. Wayland는 직접 배치하므로 `desktop.CanPlaceWindows`를 확인하세요.
- `desktop.SetMaximized`는 최대화하고, `nsgo.WindowMaximized()`는 메인 창을 최대화로 엽니다.
- `desktop.SetWindowLevel`은 창을 다른 창 위에 띄우고(`WindowLevelScreenSaver`는 스크린샷 오버레이처럼 다른 앱이 연 메뉴 위에도), `desktop.SetWindowWorkspaces`는 타이머처럼 모든 작업 공간에 둡니다.
- `WindowOptions.Parent`는 부모와 함께 닫히는 자식 창을 만듭니다.

메인 창을 사용자가 떠난 위치에서 다시 열려면 프레임을 저장해 두었다가 창이 보이기 전에 복원합니다.

```go
func App(app *core.Scope) {
	frame := core.NewPersisted(app, "window.frame", core.WindowFrame{}, core.PersistOptions{})
	desktop.SetMainWindowFrame(app, core.Untracked(app, frame.Get))
	nsgo.SetMainView(app, func(cx *core.Scope) core.Node {
		cx.Effect(func() {
			if f := desktop.Frame(cx); f.Width > 0 {
				_ = frame.Set(f)
			}
		})
		return Root(cx)
	})
}
```

크기 조절은 레이아웃을 최대 16밀리초 기다리므로 그 처리는 짧게 하세요.

## 제목 표시줄

기본 제목 표시줄은 내용 위쪽의 색을 따라 어우러집니다. `desktop.TitleBarSystem`은 시스템의 불투명한 표시줄을 유지합니다.

`desktop.TitleBarHidden`은 게임이나 몰입형 앱을 위해 제목 표시줄을 없애고 창 버튼은 남깁니다. 직접 만든 표시줄에 `Desktop.WindowDrag`를 주면 창을 계속 옮길 수 있습니다.

```go
nsgo.Run(App, nsgo.WindowTitleBar(core.TitleBarHidden, 40))
```

`desktop.TitleBar`는 표시줄의 높이와 창 버튼의 위치를 읽습니다. 메뉴 막대가 없으면 Windows와 Linux에서 Alt나 F10이 애플리케이션 메뉴를 엽니다.

## 투명한 창

`desktop.WindowOptions{Transparent: true}`(또는 `nsgo.WindowTransparent()`)는 배경을 그리지 않아, 앱이 아무것도 그리지 않은 곳에 데스크톱이 보입니다. 데스크톱 펫에 씁니다. `NoShadow`는 그림자를 없애고, `SkipTaskbar`는 작업 표시줄에서 뺍니다. `desktop.CanMakeWindowsTransparent`로 지원 여부를 압니다.

## 클릭이 통과하는 창

`desktop.SetWindowPointerEvents`는 포인터를 아래 창으로 통과시킵니다. HUD처럼 모두 통과하는 `WindowPointerNone`과, 데스크톱 펫 주변처럼 그리지 않은 곳만 통과하는 `WindowPointerPainted`가 있습니다.

```go
desktop.OpenPanel(cx, desktop.PanelOptions{Width: 600, Height: 400, PointerEvents: desktop.WindowPointerPainted}, Pet)
```

`Image`와 컨트롤 없는 `Video`의 `HitTestAlpha`는 macOS, Windows, Linux에서 투명한 픽셀과 맞춰진 그림 주변의 빈 공간으로 포인터를 통과시킵니다. 포인터를 받지 않는 창에는 단축키나 트레이 아이콘 같은 돌아갈 방법을 두세요.

## 화면 녹화에서 제외

`WindowOptions`나 `PanelOptions`의 `ExcludeFromCapture: true`는 녹화 조작부나 비밀번호 입력처럼 창을 스크린샷, 녹화, 화면 공유에서 뺍니다. `desktop.CanExcludeWindowsFromCapture`로 지원 여부를 압니다(macOS와 Windows 10 2004 이상).

## 패널

`desktop.OpenPanel`은 다른 창 위에 테두리 없는 창을 열며, 단축키나 트레이 아이콘에서 보여 줍니다.

```go
lookup := desktop.OpenPanel(cx, desktop.PanelOptions{Width: 380, Height: 520, Transparent: true, FitContent: true, HideOnBlur: true}, Card)
desktop.RegisterHotKey(cx, "alt+space", lookup.Toggle)
```

- `Transparent` 패널은 그린 것만 보여 주므로 카드의 둥근 모서리와 그림자만 보입니다. `FitContent`는 패널을 내용 크기에 맞춥니다.
- `HideOnBlur`는 포커스를 잃으면 숨기고, `NoActivate`는 키보드를 원래 자리에 둡니다.
- macOS에서는 배경 머티리얼이 투명한 패널 뒤의 데스크톱을 젖빛 유리처럼 만듭니다.

```go
desktop.OpenPanel(cx, desktop.PanelOptions{Width: 320, Height: 64, Transparent: true}, func(cx *core.Scope) core.Node {
	return core.View{
		Style: core.Style{CornerRadius: 16, BackdropFilters: []core.Filter{core.Blur(30)}},
		IOS:   core.IOSViewProps{BackdropMaterial: core.BackdropThin},
	}
})
```

- `Dock`은 입력기의 후보 창처럼 패널을 화면 가장자리에 둡니다.

```go
panel := desktop.OpenPanel(cx, desktop.PanelOptions{
	Width: 320, Height: 80, NoActivate: true,
	Dock: desktop.PanelDock{Edge: core.PlaceBottom, Margin: 12},
}, Candidates)
panel.OnPlacementError(cx, func(err error) { /* offer another presentation */ })
panel.Show()
```

창, 패널, 트레이는 넘긴 스코프에 속하므로, 앱의 스코프를 넘기면 그것을 연 버튼이 사라져도 남습니다.

## 트레이 아이콘

`desktop.NewTray`는 메뉴 막대나 알림 영역에 `Menu`, `OnClick`, `Panel`이 있는 아이콘을 더합니다. `TrayOptions.View`는 살아 움직이는 아이콘을 그리고, `Title`은 macOS에서 옆에 글자를 보여 줍니다.

macOS는 자리가 없는 아이콘을 숨깁니다. `tray.Visible()`로 보이는지 알 수 있으므로, 앱은 대신 자체 조작부를 보여 줄 수 있습니다.

```go
tray := desktop.NewTray(app, desktop.TrayOptions{Title: "0:42"})
controls := desktop.OpenPanel(app, desktop.PanelOptions{Width: 160, Height: 44, NoActivate: true}, recordingControls)
app.Effect(func() {
	if tray.Visible() {
		controls.Hide()
	} else {
		controls.Show()
	}
})
```

## 전역 단축키

`desktop.RegisterHotKey`는 어떤 앱이 앞에 있어도 동작하는 단축키를 연결합니다. `State`로 시스템이 받아들였는지 알 수 있어, 단축키 설정에서 다른 조합을 요청할 수 있습니다.

```go
shortcut := desktop.RegisterHotKey(cx, "alt+space", launcher.Toggle)
warning := core.Text{ContentFunc: func() string {
	if shortcut.State() == desktop.HotKeyTaken {
		return "Another app uses Alt+Space"
	}
	return ""
}}
```

## 포인터와 유휴 시간

- `desktop.CursorPoint`는 앱 밖에서도 포인터 위치를 읽습니다.
- `desktop.IdleTime`은 사용자가 마지막으로 키보드나 마우스를 만진 뒤의 시간을 알려 주고, `desktop.WatchIdle`은 채팅 앱의 자리 비움처럼 떠날 때와 돌아올 때 호출됩니다.

휴대폰과 웹에서는 동작하지 않습니다. 대부분의 Wayland 컴포지터에서는 `desktop.WatchIdle`만 동작하므로 `desktop.CanWatchIdle`과 `desktop.CanReadIdleTime`을 확인하세요.

## 전체 화면

`desktop.SetFullScreen(cx, true, displayID)`는 디스플레이를 채우고, `false`로 나옵니다. 웹에서는 누를 때 호출하세요. `cx.Env().FullScreen()`으로 상태를 따릅니다.

## 디스플레이

`cx.Env().Display()`는 창이 있는 디스플레이를, `cx.Env().Displays()`는 모든 디스플레이를 주사율과 HDR 지원과 함께 알려 줍니다.

GPU 뷰는 `gpu.ViewProps.ColorSpace`로 HDR 표면을 요청할 수 있습니다. `gpu.ColorSpaceExtendedLinearSRGB`에서 1.0은 Apple 플랫폼에서는 SDR 흰색이지만 HDR 모드인 Windows 디스플레이에서는 80니트입니다. 따라서 인터페이스 색처럼 1.0이 SDR 흰색인 선형 색에는 `SurfaceSDRWhiteScale`을 곱하세요:

```go
OnFrame: func(f *gpu.Frame) {
	// The fragment shader multiplies its linear output by this uniform.
	uniforms.SDRWhite = f.Device().SurfaceSDRWhiteScale()
	draw(f, uniforms)
},
```

이 값은 SDR 밝기 설정, HDR 전환, 창의 디스플레이 이동을 따라갑니다. 그때 `OnDemand` 뷰는 한 프레임을 그리고, `OnFrame` 없이 그리는 뷰는 `OnSDRWhiteScaleChange`에서 다시 그리면 됩니다. 다른 색 공간에서는 항상 1이며, HDR을 쓸 수 없을 때 대신 쓰는 sRGB도 마찬가지입니다(`Device.SurfaceColorSpace`).
