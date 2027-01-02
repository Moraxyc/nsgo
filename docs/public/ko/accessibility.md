---
title: 접근성
description: 스크린 리더와 키보드를 위한 레이블, 역할, 값, 동작, 포커스.
group: 핵심 개념
order: 32
---

`ui`의 컴포넌트는 이미 접근성을 갖추고 있습니다. 이 페이지는 직접 만드는 뷰를 위한 것입니다.

## 스크린 리더가 읽는 것

- `Label`: 읽어 줄 내용. 레이블이 없는 텍스트는 내용을 읽습니다.
- `Role`: 무엇인지. `core.RoleButton`, `RoleHeader`, `RoleCheckbox`, `RoleAdjustable` 등.
- `Hint`: 활성화하면 무엇을 하는지.
- `LabelFunc`와 `HintFunc`는 언어 전환 같은 시그널을 따릅니다.
- `KeyShortcuts`(`KeyShortcutsFunc`)는 컨트롤을 작동시키는 키를 스크린 리더에 알립니다. `cx.OnKey`와 같은 방식으로 쓰고 `"mod+k"`나 `"3 f5"`처럼 대안은 공백으로 구분합니다. 키를 바인딩하지는 않으므로 `cx.OnKey`도 호출하세요. `base.Button`, `base.Toggle`, `base.Checkbox`, `base.MenuItem`이 받으며, `Shortcut`이 있는 `ui` 컨트롤은 그 단축키를 알립니다. macOS, Windows, Linux(GTK 4.18 이상), 웹에서 알리며, iOS, Android 및 다른 플랫폼에는 해당 속성이 없습니다.

```go
core.View{
	Role:  core.RoleButton,
	Label: "Add to cart",
	Hint:  "Adds the item and opens the cart",
	OnPress: add,
	Children: []core.Node{core.Icon{SVGFunc: lucide.ShoppingCart}},
}
```

`Accessible`은 묶음을 하나의 요소로 읽어, 카드의 이름과 가격을 함께 읽게 합니다.

```go
core.View{Accessible: true, Label: "Apples, $1.20 a kilo", Children: []core.Node{
	core.Text{Content: "Apples"},
	core.Text{Content: "$1.20 a kilo"},
}}
```

- `AccessibilityElementsHidden`은 화살표 같은 장식을 숨깁니다.
- `AccessibilityValue`는 슬라이더의 숫자 같은 값을 전합니다.
- `AccessibilityOrientation`은 세로 슬라이더처럼 컨트롤의 방향을 전합니다. `base.Slider`가 설정합니다.
- `Checked`, `Selected`, `Expanded`, `Busy`, `Invalid`는 컨트롤의 상태를 전합니다.
- `AccessibilityCurrent`는 페이지네이션의 페이지나 마법사의 단계처럼 집합에서 현재 항목을 표시합니다. `base.Pagination`, `base.Link`, `ui.Breadcrumbs`, `ui.Stepper`가 설정합니다.

## 보이는 레이블

`LabelFor`는 텍스트와 컨트롤을 묶습니다. 텍스트를 누르면 컨트롤에 포커스가 가고, 텍스트가 그 이름이 됩니다.

```go
field := new(core.Ref)
return core.View{Children: []core.Node{
	core.Text{Content: "Email", LabelFor: field},
	base.Input{Ref: field},
}}
```

`LabelledBy`는 여러 요소로 컨트롤에 이름을 붙입니다.

## 동작

`AccessibilityActions`는 스크린 리더가 요소에 할 수 있는 동작(늘리기, 줄이기 등)을 나열하고, `OnAccessibilityAction`이 처리합니다.

```go
core.View{
	Role: core.RoleAdjustable,
	Label: "Quantity",
	AccessibilityValue: func() core.AccessibilityValue {
		return core.AccessibilityValue{Max: 10, Now: float32(n.Get()), Text: fmt.Sprintf("%d items", n.Get())}
	},
	AccessibilityActions: []core.AccessibilityAction{{Name: core.ActionIncrement}, {Name: core.ActionDecrement}},
	OnAccessibilityAction: func(name string) {
		if name == core.ActionIncrement {
			n.Update(func(v int) int { return v + 1 })
		} else {
			n.Update(func(v int) int { return v - 1 })
		}
	},
	Children: quantityControls,
}
```

## 실시간 변화

`LiveRegion`은 뷰의 텍스트가 바뀌면 읽어 줍니다. `core.LiveRegionPolite`는 기다리고, `LiveRegionAssertive`는 끼어듭니다. `cx.Announce`는 메시지 하나를 읽어 줍니다.

```go
core.Text{ContentFunc: func() string { return fmt.Sprintf("%d items in the basket", count.Get()) },
	LiveRegion: core.LiveRegionPolite}
```

## 포커스와 키보드

데스크톱, 웹, Apple TV에서 누를 수 있는 뷰는 Tab 정지 위치입니다. Return과 Space는 포커스된 뷰를 누르고, 화살표 키는 탭, 라디오 그룹, 메뉴 안을 이동합니다.

- `NoFocus`는 정지 위치를 빼고, `Focusable`은 더합니다.
- `Style.FocusVisible`은 키보드 포커스일 때만 포커스 링을 그립니다.
- `Ref.Focus()`는 포커스를 옮기고, `core.FocusedRef(cx)`는 나중에 되돌리려고 포커스 위치를 기억합니다.
- 하드웨어 키보드를 연결한 휴대폰도 누를 수 있는 뷰에 포커스할 수 있습니다.

## 사용자 설정

`cx.Env()`는 `ScreenReader()`, `ReduceMotion()`, `IncreaseContrast()`, `FontScale()`, `RTL()`을 알려 줍니다. 텍스트는 사용자의 글자 크기를 따릅니다(`NoFontScaling` 제외).
