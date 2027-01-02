---
title: Formulaires
description: Champs de texte, focus, clavier, choix et validation.
group: Concepts clés
order: 28
---

## Champs de texte

`ui.Input` est le champ de texte de la plateforme. Avec `Value` et `OnChange`, l'application garde le texte :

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

- `Masked` cache les caractères ; `Multiline` passe à la ligne et s'agrandit.
- `Readonly` permet de sélectionner sans modifier ; `Disabled` le désactive.
- `KeyboardType` choisit le clavier du téléphone, comme `core.KeyboardEmail`.
- `AutoComplete` dit au système quoi remplir automatiquement.
- `MaxLength` plafonne la longueur.
- `OnKeyPress` et `OnPaste` entendent les touches et les collages.
- `Suggest` avec une `ui.SuggestList` propose des complétions après `@` ou un autre déclencheur.

## Focus et clavier

`Ref.Focus()` donne le focus à un champ ; `cx.DismissKeyboard()` ferme le clavier du téléphone. `OnFocus` et `OnBlur` suivent le focus.

```go
email := &core.Ref{}
ui.Input{Ref: email, Placeholder: "you@example.com"}
email.Focus()
```

Gardez le contenu au-dessus du clavier du téléphone avec `core.EnvKeyboard` ; il suit l'animation du clavier :

```go
core.VStack(core.Style{
	Padding:    core.All(16),
	PaddingEnv: core.EnvEdges{Bottom: core.EnvKeyboard},
	Gap:        12,
}, form...)
```

Une vue défilante peut cacher le clavier quand on fait glisser :

```go
core.Scroll{Behavior: core.ScrollBehavior{
	KeyboardDismissMode:       core.KeyboardDismissOnDrag,
	KeyboardShouldPersistTaps: core.KeyboardTapsHandled,
}, Children: []core.Node{form}}
```

## Choix

- `ui.Switch` : un réglage qui s'applique tout de suite.
- `ui.Checkbox` : coché, décoché ou mixte.
- `ui.RadioGroup` et `ui.Radio` : un parmi quelques-uns.
- `ui.Select` : un parmi beaucoup, dans une liste déroulante ou une feuille.
- `ui.NumberInput` : un nombre avec `Min`, `Max`, `Step` et `Precision`.
- `ui.DatePicker` (`DefaultMonth` est le mois sur lequel s'ouvre un sélecteur vide), `ui.TimeField`, `ui.ColorPicker`, `ui.TagInput` et `ui.OtpInput` (`Validation: base.OtpInputAlphanumeric` accepte des lettres en plus des chiffres).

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

## Lignes groupées

`ui.FormSection` place des lignes sur une carte, avec un titre au-dessus, un pied en dessous et un séparateur entre les lignes. `ui.FormRow` est une ligne : un titre, un détail, une icône ou un contrôle.

- `CardStyle` modifie la carte ; `DividerInset` ajuste les séparateurs.
- `LeadingWidth`, `TileSize` et `MinHeight` dimensionnent une ligne.
- `TileColor` et `IconColor` colorent une icône et sa tuile, `SymbolFunc` et `IconColorFunc` lui font suivre un état, `TitleMaxLines` et `DetailMaxLines` limitent le nombre de lignes de texte, `ValueStyle` met en forme la valeur, et `Accessory: ui.FormRowAccessoryExternal` termine par une flèche une ligne qui quitte l'app.
- `IconVariant: ui.FormRowIconPlain` affiche l'icône dans sa couleur, sans tuile, comme celle d'un état.
- `Menu` est le menu contextuel de la ligne ; `SwipeLeading` et `SwipeTrailing` sont les actions que révèle un balayage, que les lecteurs d'écran proposent aussi. Un balayage complet exécute la première quand c'est un `ui.SwipeActionDanger`.
- Pour un choix unique, enveloppez la section dans `base.RadioGroup` et donnez aux lignes `Role: core.RoleRadio` et `Accessory: ui.FormRowAccessoryCheck`, une coche sur la ligne qui est `Checked`. Dans une `ui.FormList`, omettez le groupe.

## Une page de lignes

`ui.FormList` est une page de sections qui défile : des réglages, un formulaire ou des milliers de lignes groupées par jour. Avec `ui.Adapt{System: ui.SystemAuto}`, c'est sur iOS le tableau du système lui-même, une `UITableView`, avec ses cellules, ses balayages, ses menus et son texte agrandi. Ailleurs, elle a l'apparence d'`ui` et construit les lignes d'un long `core.Each` à mesure qu'elles arrivent à l'écran.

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

- Ses enfants sont des `ui.FormSection`, des `ui.FormRow`, toute autre vue et les régions qui les ajoutent et les retirent, comme `core.Each` et `core.Show`. Une vue qui n'est pas une `ui.FormRow`, comme un `ui.FormField` ou un extrait de journal, s'affiche sur iOS dans une cellule, aussi large que la carte et avec sa propre hauteur. Donnez à une ligne à vous `ui.FormRowMargin(cx)` comme marge intérieure sur les côtés pour que ses textes commencent et finissent là où le font ceux des autres lignes.
- Donnez `Ref` au `Scroll` d'un `ui.NavHeader` pour un grand titre. `Ref.RevealKey(id, core.RevealOptions{})` fait défiler jusqu'à la ligne d'un `core.Each` d'après sa clé.
- `OnLoadMore` s'exécute près de la fin, mais pas tant que `LoadingMore` renvoie true ; un indicateur s'y affiche alors.
- Elle garde sa fin dégagée de la zone sûre, de la barre flottante d'un `ui.TabShell` et du clavier : n'ajoutez pas de marge intérieure pour eux.
- Une ligne qui demande ce que la cellule du système n'a pas, comme `Leading`, `Below` ou un `Style`, garde l'apparence d'`ui` dans sa cellule.

## Validation

L'application possède les règles : gardez l'erreur dans un signal, fixez-la dans `OnSubmit` ou `OnBlur`, et affichez-la avec `core.Show` :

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

`AnimateLayout` sur le `Ref` de la vue englobante anime l'apparition du message.
