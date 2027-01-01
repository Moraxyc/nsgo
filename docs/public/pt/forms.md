---
title: Formulários
description: Campos de texto, foco, teclado, escolhas e validação.
group: Conceitos principais
order: 28
---

## Campos de texto

`ui.Input` é o campo de texto da plataforma. Com `Value` e `OnChange`, o app guarda o texto:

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

- `Masked` oculta caracteres; `Multiline` quebra linhas e cresce.
- `Readonly` permite selecionar, mas não editar; `Disabled` o desativa.
- `KeyboardType` escolhe o teclado do celular, como `core.KeyboardEmail`.
- `AutoComplete` diz ao sistema o que preencher automaticamente.
- `MaxLength` limita o tamanho.
- `OnKeyPress` e `OnPaste` ouvem teclas e colagens.
- `Suggest` com uma `ui.SuggestList` oferece sugestões depois de `@` ou outro gatilho.

## Foco e teclado

`Ref.Focus()` foca um campo; `cx.DismissKeyboard()` fecha o teclado do celular. `OnFocus` e `OnBlur` acompanham o foco.

```go
email := &core.Ref{}
ui.Input{Ref: email, Placeholder: "you@example.com"}
email.Focus()
```

Mantenha o conteúdo acima do teclado do celular com `core.EnvKeyboard`; ele acompanha a animação do teclado:

```go
core.VStack(core.Style{
	Padding:    core.All(16),
	PaddingEnv: core.EnvEdges{Bottom: core.EnvKeyboard},
	Gap:        12,
}, form...)
```

Uma scroll view pode esconder o teclado ao arrastar:

```go
core.Scroll{Behavior: core.ScrollBehavior{
	KeyboardDismissMode:       core.KeyboardDismissOnDrag,
	KeyboardShouldPersistTaps: core.KeyboardTapsHandled,
}, Children: []core.Node{form}}
```

## Escolhas

- `ui.Switch`: uma configuração que vale na hora.
- `ui.Checkbox`: marcado, desmarcado ou misto.
- `ui.RadioGroup` e `ui.Radio`: uma entre poucas.
- `ui.Select`: uma entre muitas, em um menu suspenso ou sheet.
- `ui.NumberInput`: um número com `Min`, `Max`, `Step` e `Precision`.
- `ui.DatePicker` (`DefaultMonth` é o mês em que um vazio abre), `ui.TimeField`, `ui.ColorPicker`, `ui.TagInput` e `ui.OtpInput` (`Validation: base.OtpInputAlphanumeric` aceita letras além de dígitos).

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

## Linhas agrupadas

`ui.FormSection` coloca linhas em um cartão, com um título em cima, um rodapé embaixo e um divisor entre as linhas. `ui.FormRow` é uma linha: um título, um detalhe, um ícone ou um controle.

- `CardStyle` muda o cartão; `DividerInset` ajusta os divisores.
- `LeadingWidth`, `TileSize` e `MinHeight` dimensionam uma linha.
- `TileColor` e `IconColor` colorem um ícone e seu bloco, `SymbolFunc` e `IconColorFunc` fazem com que ele siga um estado, `TitleMaxLines` e `DetailMaxLines` limitam as linhas de texto, `ValueStyle` estiliza o valor, e `Accessory: ui.FormRowAccessoryExternal` termina com uma seta uma linha que sai do app.
- `IconVariant: ui.FormRowIconPlain` mostra o ícone em sua cor, sem bloco, como o de um estado.
- `Menu` é o menu de contexto da linha; `SwipeLeading` e `SwipeTrailing` são as ações que um deslize revela, que os leitores de tela também oferecem. Um deslize completo executa a primeira quando ela é um `ui.SwipeActionDanger`.
- Para uma escolha única, envolva a seção em `base.RadioGroup` e dê às linhas `Role: core.RoleRadio` e `Accessory: ui.FormRowAccessoryCheck`, uma marca na linha que está `Checked`. Em uma `ui.FormList`, omita o grupo.

## Uma página de linhas

`ui.FormList` é uma página de seções que rola: configurações, um formulário ou milhares de linhas agrupadas por dia. Com `ui.Adapt{System: ui.SystemAuto}`, no iOS ela é a tabela do próprio sistema, uma `UITableView`, com suas células, deslizes, menus e texto grande. Nos demais, ela tem a aparência do `ui` e constrói as linhas de um `core.Each` longo conforme elas entram na tela.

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

- Seus filhos são `ui.FormSection`s, `ui.FormRow`s, quaisquer outras views e as regiões que os adicionam e removem, como `core.Each` e `core.Show`. Uma view que não é uma `ui.FormRow`, como um `ui.FormField` ou um trecho de um log, aparece no iOS dentro de uma célula, com a largura do cartão e a própria altura. Use `ui.FormRowMargin(cx)` como preenchimento lateral de uma linha sua para que os textos dela comecem e terminem onde os das outras linhas.
- Passe `Ref` ao `Scroll` de um `ui.NavHeader` para ter um título grande. `Ref.RevealKey(id, core.RevealOptions{})` rola até a linha de um `core.Each` pela chave dela.
- `OnLoadMore` roda perto do fim, mas não enquanto `LoadingMore` retorna true, quando um indicador aparece ali.
- Ela mantém seu fim livre da área segura, da barra flutuante de um `ui.TabShell` e do teclado: não adicione espaçamento interno para eles.
- Uma linha que pede o que a célula do sistema não tem, como `Leading`, `Below` ou um `Style`, mantém a aparência do `ui` dentro de sua célula.

## Validação

O app é dono das regras: guarde o erro em um sinal, defina-o em `OnSubmit` ou `OnBlur` e mostre-o com `core.Show`:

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

`AnimateLayout` no `Ref` da view que a contém anima a entrada da mensagem.
