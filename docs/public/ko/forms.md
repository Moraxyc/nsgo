---
title: 폼
description: 텍스트 필드, 포커스, 키보드, 선택지, 검증.
group: 핵심 개념
order: 28
---

## 텍스트 필드

`ui.Input`은 플랫폼의 텍스트 필드입니다. `Value`와 `OnChange`를 쓰면 텍스트는 앱이 가집니다.

```go
name, email := core.NewSignal(cx, ""), &core.Ref{}

ui.Input{
	Value:         name.Get,
	OnChange:      name.Set,
	Placeholder:   "Your name",
	ReturnKeyType: core.ReturnKeyNext,
	OnSubmit:      func(string) { email.Focus() },
}
```

- `Masked`는 글자를 숨기고, `Multiline`은 줄바꿈하며 늘어납니다.
- `Readonly`는 선택은 되지만 편집은 안 되고, `Disabled`는 끕니다.
- `KeyboardType`은 휴대폰 키보드를 고릅니다(`core.KeyboardEmail` 등).
- `AutoComplete`는 자동 완성할 내용을 시스템에 알립니다.
- `MaxLength`는 길이를 제한합니다.
- `OnKeyPress`와 `OnPaste`는 키와 붙여넣기를 받습니다.
- `Suggest`와 `ui.SuggestList`로 `@` 등의 뒤에 제안을 띄웁니다.

## 포커스와 키보드

`Ref.Focus()`는 필드에 포커스를 주고, `cx.DismissKeyboard()`는 휴대폰 키보드를 닫습니다. `OnFocus`와 `OnBlur`로 포커스를 추적합니다.

```go
email := &core.Ref{}
ui.Input{Ref: email, Placeholder: "you@example.com"}
email.Focus()
```

`core.EnvKeyboard`로 내용을 휴대폰 키보드 위에 두고, 키보드 애니메이션에 맞춰 움직입니다.

```go
core.VStack(core.Style{
	Padding:    core.All(16),
	PaddingEnv: core.EnvEdges{Bottom: core.EnvKeyboard},
	Gap:        12,
}, form...)
```

스크롤 뷰는 드래그할 때 키보드를 닫을 수 있습니다.

```go
core.Scroll{Behavior: core.ScrollBehavior{
	KeyboardDismissMode:       core.KeyboardDismissOnDrag,
	KeyboardShouldPersistTaps: core.KeyboardTapsHandled,
}, Children: []core.Node{form}}
```

## 선택지

- `ui.Switch`: 바로 적용되는 설정.
- `ui.Checkbox`: 켜짐, 꺼짐, 혼합.
- `ui.RadioGroup`과 `ui.Radio`: 몇 개 중 하나.
- `ui.Select`: 많은 것 중 하나, 드롭다운이나 시트로.
- `ui.NumberInput`: `Min`, `Max`, `Step`, `Precision`이 있는 숫자.
- `ui.DatePicker`(`DefaultMonth`는 비어 있을 때 여는 달), `ui.TimeField`, `ui.ColorPicker`, `ui.TagInput`, `ui.OtpInput`(`Validation: base.OtpInputAlphanumeric`은 숫자와 함께 문자도 받습니다).

```go
notifications := core.NewSignal(cx, true)
ui.Switch{Checked: notifications.Get, OnChange: notifications.Set, Label: "Notifications"}

size := core.NewSignal(cx, "m")
ui.Select[string]{
	Options:  []ui.Option[string]{{Value: "s", Label: "Small"}, {Value: "m", Label: "Medium"}, {Value: "l", Label: "Large"}},
	Value:    size.Get,
	OnChange: size.Set,
	Label:    "Size",
}
```

```go
gravity := core.NewSignal(cx, 9.81)
ui.NumberInput{Value: gravity.Get, OnChange: gravity.Set, Min: 0, Max: 100, Step: 0.1, Precision: 0.01, Label: "Gravity"}
```

## 그룹 행

`ui.FormSection`은 행을 카드에 올리고, 위에 제목, 아래에 바닥글, 행 사이에 구분선을 둡니다. `ui.FormRow`는 한 행으로, 제목, 세부 정보, 아이콘, 컨트롤을 가집니다.

- `CardStyle`로 카드를 바꾸고, `DividerInset`으로 구분선을 조정합니다.
- `LeadingWidth`, `TileSize`, `MinHeight`로 행 크기를 정합니다.
- `TileColor`와 `IconColor`는 아이콘과 그 타일의 색을 정하고, `SymbolFunc`와 `IconColorFunc`는 아이콘이 상태를 따르게 하며, `TitleMaxLines`와 `DetailMaxLines`는 줄 수를 제한합니다. `ValueStyle`은 값의 스타일을 정하고, `Accessory: ui.FormRowAccessoryExternal`은 앱 밖으로 나가는 행 끝에 화살표를 붙입니다.
- `IconVariant: ui.FormRowIconPlain`은 상태를 나타내는 아이콘처럼 타일 없이 아이콘을 자기 색으로 보여 줍니다.
- `Menu`는 행의 컨텍스트 메뉴입니다. `SwipeLeading`과 `SwipeTrailing`은 스와이프하면 나타나는 동작으로, 스크린 리더에서도 쓸 수 있습니다. 끝까지 스와이프하면 첫 번째 동작이 `ui.SwipeActionDanger`일 때 그 동작을 실행합니다.
- 단일 선택은 섹션을 `base.RadioGroup`으로 감싸고 행에 `Role: core.RoleRadio`와, `Checked`인 행에 체크 표시를 붙이는 `Accessory: ui.FormRowAccessoryCheck`를 줍니다. `ui.FormList` 안에서는 그룹을 빼세요.

## 행으로 된 페이지

`ui.FormList`는 섹션으로 이루어진 스크롤되는 페이지로, 설정, 폼, 날짜별로 묶은 수천 개의 행에 씁니다. `ui.Adapt{System: ui.SystemAuto}`를 설정하면 iOS에서는 시스템 자체의 테이블인 `UITableView`가 되어 셀, 스와이프, 메뉴, 큰 텍스트까지 시스템의 것을 씁니다. 다른 곳에서는 `ui`의 외형을 가지며, 긴 `core.Each`의 행을 스크롤되어 들어올 때 만듭니다.

```go
ui.FormList{
	OnRefresh: reload, Refreshing: refreshing.Get,
	OnLoadMore: nextPage, LoadingMore: loading.Get,
	Children: []core.Node{
		core.Each(days.Get, func(d Day) string { return d.Name }, func(cx *core.Scope, day func() Day, _ func() int) core.Node {
			return ui.FormSection{TitleFunc: func() string { return day().Name }, Children: []core.Node{
				core.Each(func() []Build { return day().Builds }, func(b Build) int { return b.ID }, func(cx *core.Scope, build func() Build, _ func() int) core.Node {
					return ui.FormRow{
						Icon: lucide.CircleCheck, Symbol: "checkmark.circle.fill", IconVariant: ui.FormRowIconPlain, IconColor: core.ColorSuccess,
						TitleFunc: func() string { return build().Title }, DetailFunc: func() string { return build().Branch },
						Value:         func() string { return build().Took },
						OnPress:       func() { open(build().ID) },
						Menu:          []core.Node{ui.MenuItem{Text: "Copy link", Symbol: "link", OnSelect: func() { copyLink(build()) }}},
						SwipeTrailing: []ui.SwipeAction{{Label: "Delete", Symbol: "trash", Variant: ui.SwipeActionDanger, OnPress: func() { remove(build().ID) }}},
					}
				}),
			}}
		}),
	},
}
```

- 자식은 `ui.FormSection`, `ui.FormRow`, 그 밖의 모든 뷰, 그리고 이들을 추가하고 제거하는 `core.Each`, `core.Show` 같은 영역입니다. `ui.FormField`나 로그 발췌처럼 `ui.FormRow`가 아닌 뷰는 iOS에서 셀 안에, 카드와 같은 너비와 뷰 자체의 높이로 표시됩니다. 직접 만든 행은 양옆 패딩에 `ui.FormRowMargin(cx)`를 쓰면 텍스트의 시작과 끝이 다른 행과 맞습니다.
- 큰 제목을 쓰려면 `Ref`를 `ui.NavHeader`의 `Scroll`에 주세요. `Ref.RevealKey(id, core.RevealOptions{})`는 `core.Each`의 행으로 키를 써서 스크롤합니다.
- `OnLoadMore`는 끝에 가까워지면 실행되며, `LoadingMore`가 true를 반환하는 동안에는 실행되지 않고 그 자리에 스피너가 보입니다.
- 끝부분이 안전 영역, `ui.TabShell`의 떠 있는 바, 키보드에 가리지 않게 하므로, 이를 위한 패딩을 더하지 마세요.
- `Leading`, `Below`, `Style`처럼 시스템 셀에 없는 것을 쓰는 행은 셀 안에서 `ui`의 외형을 유지합니다.

## 검증

규칙은 앱이 정합니다. 오류를 시그널에 두고, `OnSubmit`이나 `OnBlur`에서 설정하고, `core.Show`로 보여 줍니다.

```go
address := core.NewSignal(cx, "")
err := core.NewSignal(cx, "")
core.VStack(core.Style{Gap: 4},
	ui.Input{
		Value:    address.Get,
		OnChange: func(v string) { address.Set(v); err.Set("") },
		Label:    "Email",
		OnSubmit: func(string) {
			if !strings.Contains(address.Get(), "@") {
				err.Set("Enter an email address.")
			}
		},
	},
	core.Show{
		When: func() bool { return err.Get() != "" },
		Then: func(*core.Scope) core.Node {
			return core.Text{ContentFunc: err.Get, Style: core.Style{FontSize: 12, Color: core.ColorDanger}}
		},
	},
)
```

바깥 뷰의 `Ref`에서 `AnimateLayout`을 호출하면 메시지가 애니메이션과 함께 나타납니다.
