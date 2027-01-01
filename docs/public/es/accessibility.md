---
title: Accesibilidad
description: Etiquetas, roles, valores, acciones y foco para lectores de pantalla y teclados.
group: Conceptos básicos
order: 32
---

Los componentes de `ui` ya son accesibles. Esta página es para las vistas que construyes tú.

## Lo que lee un lector de pantalla

- `Label`: lo que dice. Un texto sin etiqueta lee su contenido.
- `Role`: qué es, como `core.RoleButton`, `RoleHeader`, `RoleCheckbox` o `RoleAdjustable`.
- `Hint`: qué hace al activarlo.
- `LabelFunc` y `HintFunc` siguen a señales, como un cambio de idioma.
- `KeyShortcuts` (`KeyShortcutsFunc`) indica al lector de pantalla qué teclas activan el control, escritas como en `cx.OnKey` y con un espacio entre alternativas, como `"mod+k"` o `"3 f5"`. No asigna ninguna tecla: llama también a `cx.OnKey`. Lo aceptan `base.Button`, `base.Toggle`, `base.Checkbox` y `base.MenuItem`, y los controles de `ui` con `Shortcut` comunican ese atajo. macOS, Windows, Linux (GTK 4.18 o posterior) y la web lo comunican; iOS, Android y las demás plataformas no tienen una propiedad para ello.

```go
core.View{
	Role:  core.RoleButton,
	Label: "Add to cart",
	Hint:  "Adds the item and opens the cart",
	OnPress: add,
	Children: []core.Node{core.Icon{SVGFunc: lucide.ShoppingCart}},
}
```

`Accessible` lee un grupo como un solo elemento, para que el nombre y el precio de una tarjeta vayan juntos:

```go
core.View{Accessible: true, Label: "Apples, $1.20 a kilo", Children: []core.Node{
	core.Text{Content: "Apples"},
	core.Text{Content: "$1.20 a kilo"},
}}
```

- `AccessibilityElementsHidden` oculta la decoración, como un chevrón.
- `AccessibilityValue` da un valor, como el número de un deslizador.
- `AccessibilityOrientation` dice en qué dirección va un control, como un deslizador vertical; `base.Slider` la fija.
- `Checked`, `Selected`, `Expanded`, `Busy` e `Invalid` informan del estado de un control.
- `AccessibilityCurrent` marca el elemento actual de un conjunto, como la página de una paginación o el paso de un asistente; `base.Pagination`, `base.Link`, `ui.Breadcrumbs` y `ui.Stepper` lo fijan.

## Etiquetas visibles

`LabelFor` une un texto a un control: pulsar el texto enfoca el control, y el texto le da nombre.

```go
field := new(core.Ref)
return core.View{Children: []core.Node{
	core.Text{Content: "Email", LabelFor: field},
	base.Input{Ref: field},
}}
```

`LabelledBy` nombra un control a partir de varios elementos.

## Acciones

`AccessibilityActions` lista lo que un lector de pantalla puede hacer sobre un elemento, como aumentar y disminuir; `OnAccessibilityAction` las gestiona.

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

## Cambios en directo

`LiveRegion` anuncia el texto de una vista cuando cambia. `core.LiveRegionPolite` espera; `LiveRegionAssertive` interrumpe. `cx.Announce` dice un mensaje.

```go
core.Text{ContentFunc: func() string { return fmt.Sprintf("%d items in the basket", count.Get()) },
	LiveRegion: core.LiveRegionPolite}
```

## Foco y teclado

En escritorio, la web y Apple TV, las vistas que aceptan pulsaciones son paradas de Tab. Retorno y Espacio pulsan la vista enfocada, y las flechas recorren pestañas, grupos de opciones y menús.

- `NoFocus` quita una parada; `Focusable` añade una.
- `Style.FocusVisible` dibuja un anillo de foco solo para el foco por teclado.
- `Ref.Focus()` mueve el foco; `core.FocusedRef(cx)` recuerda dónde estaba, para restaurarlo luego.
- Los teléfonos con teclado físico también pueden enfocar elementos pulsables.

## Los ajustes del usuario

`cx.Env()` informa de `ScreenReader()`, `ReduceMotion()`, `IncreaseContrast()`, `FontScale()` y `RTL()`. El texto sigue el tamaño de texto del usuario salvo que se establezca `NoFontScaling`.
