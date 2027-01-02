---
title: Listas y desplazamiento
description: Vistas de desplazamiento nativas, y listas que solo construyen las filas en pantalla.
group: Conceptos básicos
order: 26
---

## Una vista de desplazamiento

`core.Scroll` es la vista de desplazamiento de la plataforma: la inercia, el rebote y las barras son nativos. Los hijos se apilan en columna, o en fila con `Horizontal`.

```go
core.Scroll{Style: core.Style{FlexGrow: 1}, Children: []core.Node{
	core.VStack(core.Style{Padding: core.All(16), Gap: 12}, rows...),
}}
```

Pon el padding en el contenido, no alrededor de la vista de desplazamiento, para que la barra quede en el borde.

- `Behavior` establece paginación, ajuste, rebote y cuándo se oculta el teclado.
- `OnRefresh` y `Refreshing` añaden tirar para actualizar.
- `OnLoadMore` se ejecuta cerca del final, para cargar la página siguiente, y no mientras `LoadingMore` devuelve true.
- `MinZoomScale` y `MaxZoomScale` permiten el zoom con pellizco.
- `OnScroll` informa del desplazamiento; `Ref` desplaza desde código con `ScrollTo`, `ScrollToEnd` y `ScrollBy`, y hasta la fila de un `core.Each` con `RevealKey`.

```go
page := core.Scroll{
	OnScroll: func(e core.ScrollEvent) { y.Set(e.Offset.Y) },
	Behavior: core.ScrollBehavior{
		Paging:                    true,
		KeyboardDismissMode:       core.KeyboardDismissOnDrag,
		KeyboardShouldPersistTaps: core.KeyboardTapsHandled,
	},
	Children: []core.Node{...},
}
```

## Una lista

`core.List` muestra cualquier número de filas y solo construye las cercanas a la pantalla. `Count` dice cuántas, `Row` construye una, y `Key` mantiene cada fila con su elemento.

```go
core.List{
	Count:         func() int { return len(items.Get()) },
	Key:           func(i int) any { return items.Get()[i].ID },
	EstimatedSize: 56,
	Row: func(cx *core.Scope, r core.ListRow) core.Node {
		return core.VStack(core.Style{Padding: core.All(12)},
			core.Text{ContentFunc: func() string { return items.Get()[r.Index()].Title }},
		)
	},
}
```

Las filas se reciclan: lee `r.Index()` dentro de funciones como `ContentFunc`, no una sola vez al construir la fila.

- `Header`, `Footer`, `Empty` y `Separator` rellenan alrededor y entre filas.
- `NumColumns` crea una cuadrícula; `Horizontal` desplaza en horizontal.
- `StickyHeaderIndices` fija filas, como encabezados de sección.
- `OnLoadMore` se ejecuta cerca del final, para cargar la página siguiente.
- `Alignment: core.ListAlignEnd` empieza por el final y sigue las filas nuevas, como un chat.
- `Ref.ScrollToIndex` desplaza hasta una fila.

```go
core.List{Ref: list, Count: count, EstimatedSize: 64, Row: row, OnLoadMore: loadMore,
	StickyHeaderIndices: headers(cx), Footer: core.View{Style: core.Style{Height: core.Pt(24)}}}
```

## Listas agrupadas

`ui.FormList` muestra filas en tarjetas, en secciones con títulos, como ajustes o elementos por día, y en iOS como la tabla propia del sistema cuando `ui.Adapt.System` está activado: [una página de filas](forms.md#una-página-de-filas).

## Tablas

`base/datatable` muestra un millón de filas con cabecera fija, columnas fijas, ordenación, selección, y cambio de tamaño y orden de columnas. `base.Table` es una tabla sencilla para pocos datos, y `base/plot` dibuja gráficos.
