---
title: Formularios
description: Campos de texto, foco, el teclado, opciones y validación.
group: Conceptos básicos
order: 28
---

## Campos de texto

`ui.Input` es el campo de texto de la plataforma. Con `Value` y `OnChange`, la app guarda el texto:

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

- `Masked` oculta los caracteres; `Multiline` ajusta y crece.
- `Readonly` permite seleccionar pero no editar; `Disabled` lo desactiva.
- `KeyboardType` elige el teclado del teléfono, como `core.KeyboardEmail`.
- `AutoComplete` dice al sistema qué autocompletar.
- `MaxLength` limita la longitud.
- `OnKeyPress` y `OnPaste` reciben teclas y pegados.
- `Suggest` con un `ui.SuggestList` ofrece sugerencias tras `@` u otro disparador.

## Foco y teclado

`Ref.Focus()` enfoca un campo; `cx.DismissKeyboard()` cierra el teclado del teléfono. `OnFocus` y `OnBlur` siguen el foco.

```go
email := &core.Ref{}
ui.Input{Ref: email, Placeholder: "you@example.com"}
email.Focus()
```

Mantén el contenido sobre el teclado del teléfono con `core.EnvKeyboard`; se mueve con la animación del teclado:

```go
core.VStack(core.Style{
	Padding:    core.All(16),
	PaddingEnv: core.EnvEdges{Bottom: core.EnvKeyboard},
	Gap:        12,
}, form...)
```

Una vista de desplazamiento puede ocultar el teclado al arrastrar:

```go
core.Scroll{Behavior: core.ScrollBehavior{
	KeyboardDismissMode:       core.KeyboardDismissOnDrag,
	KeyboardShouldPersistTaps: core.KeyboardTapsHandled,
}, Children: []core.Node{form}}
```

## Opciones

- `ui.Switch`: un ajuste que se aplica al momento.
- `ui.Checkbox`: marcado, desmarcado o mixto.
- `ui.RadioGroup` y `ui.Radio`: uno entre pocos.
- `ui.Select`: uno entre muchos, en un desplegable o una hoja.
- `ui.NumberInput`: un número con `Min`, `Max`, `Step` y `Precision`.
- `ui.DatePicker` (`DefaultMonth` es el mes en que abre uno vacío), `ui.TimeField`, `ui.ColorPicker`, `ui.TagInput` y `ui.OtpInput` (`Validation: base.OtpInputAlphanumeric` acepta letras además de dígitos).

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

## Filas agrupadas

`ui.FormSection` pone filas en una tarjeta, con un título encima, un pie debajo y un divisor entre filas. `ui.FormRow` es una fila: un título, un detalle, un icono o un control.

- `CardStyle` cambia la tarjeta; `DividerInset` ajusta los divisores.
- `LeadingWidth`, `TileSize` y `MinHeight` dimensionan una fila.
- `TileColor` e `IconColor` colorean un icono y su recuadro, `SymbolFunc` e `IconColorFunc` hacen que siga un estado, `TitleMaxLines` y `DetailMaxLines` limitan las líneas, `ValueStyle` da estilo al valor y `Accessory: ui.FormRowAccessoryExternal` termina con una flecha una fila que sale de la app.
- `IconVariant: ui.FormRowIconPlain` muestra el icono en su color y sin recuadro, como el de un estado.
- `Menu` es el menú contextual de la fila; `SwipeLeading` y `SwipeTrailing` son las acciones que revela un deslizamiento, que los lectores de pantalla también ofrecen. Un deslizamiento completo ejecuta la primera cuando es `ui.SwipeActionDanger`.
- Para una elección única, envuelve la sección en `base.RadioGroup` y da a las filas `Role: core.RoleRadio` y `Accessory: ui.FormRowAccessoryCheck`, una marca en la fila que está `Checked`. En una `ui.FormList`, omite el grupo.

## Una página de filas

`ui.FormList` es una página de secciones que se desplaza: ajustes, un formulario o miles de filas agrupadas por día. Con `ui.Adapt{System: ui.SystemAuto}`, en iOS es la tabla propia del sistema, una `UITableView`, con sus celdas, deslizamientos, menús y texto grande. En otros sitios tiene la apariencia de `ui` y construye las filas de un `core.Each` largo a medida que entran en pantalla.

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

- Sus hijos son `ui.FormSection`, `ui.FormRow`, cualquier otra vista y las regiones que los añaden y quitan, como `core.Each` y `core.Show`. Una vista que no es `ui.FormRow`, como un `ui.FormField` o un extracto de un registro, se muestra en iOS dentro de una celda, tan ancha como la tarjeta y con su propia altura. Usa `ui.FormRowMargin(cx)` como relleno lateral de una fila propia para que sus textos empiecen y terminen donde los de las demás filas.
- Pasa `Ref` al `Scroll` de un `ui.NavHeader` para tener un título grande. `Ref.RevealKey(id, core.RevealOptions{})` desplaza hasta la fila de un `core.Each` por su clave.
- `OnLoadMore` se ejecuta cerca del final, y no mientras `LoadingMore` devuelve true, cuando aparece allí un indicador de carga.
- Mantiene su final libre del área segura, de la barra flotante de un `ui.TabShell` y del teclado: no añadas padding para ellos.
- Una fila que pide algo que la celda del sistema no tiene, como `Leading`, `Below` o un `Style`, conserva la apariencia de `ui` dentro de su celda.

## Validación

La app decide las reglas: guarda el error en una señal, establécelo en `OnSubmit` u `OnBlur`, y muéstralo con `core.Show`:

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

`AnimateLayout` en el `Ref` de la vista que lo contiene hace aparecer el mensaje con animación.
