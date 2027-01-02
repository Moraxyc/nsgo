---
title: Fenêtres et panneaux
description: Ouvrir et placer des fenêtres, panneaux et icônes de barre d'état, lier des raccourcis globaux et lire les écrans.
group: Fonctionnalités plateforme
order: 63
---

## Une application de fenêtres

`nsgo.Run(Root)` affiche une fenêtre. Pour ouvrir vous-même des fenêtres, panneaux et icônes de barre d'état, passez plutôt une fonction de l'application. Elle s'exécute une fois, et ce qu'elle ouvre partage ses signaux :

```go
func main() { nsgo.Run(App) }

func App(app *core.Scope) {
	nsgo.SetMainView(app, Root)
	desktop.NewTray(app, desktop.TrayOptions{Title: "Timer"})
}
```

`nsgo.Run(App, nsgo.StartHidden())` ouvre la fenêtre principale cachée, pour une application de barre d'état ; `app.MainWindow().Show()` l'affiche. Cela fonctionne sur macOS, Windows et Linux.

## Taille et position

- `desktop.SetWindowConstraints` limite la taille et désactive le redimensionnement, la réduction ou l'agrandissement.
- `desktop.SetWindowFrame` déplace et dimensionne une fenêtre ; `desktop.Frame` la lit. Wayland place lui-même les fenêtres, vérifiez donc `desktop.CanPlaceWindows`.
- `desktop.SetMaximized` agrandit ; `nsgo.WindowMaximized()` ouvre ainsi la fenêtre principale.
- `desktop.SetWindowLevel` fait flotter une fenêtre au-dessus des autres, ou avec `WindowLevelScreenSaver` aussi au-dessus des menus ouverts d'autres apps, comme il le faut pour un calque de capture ; `desktop.SetWindowWorkspaces` la garde sur tous les espaces de travail, comme pour un minuteur.
- `WindowOptions.Parent` crée une fenêtre enfant qui se ferme avec son parent.

Pour rouvrir la fenêtre principale là où l'utilisateur l'a laissée, enregistrez son cadre et restaurez-le avant qu'elle s'affiche :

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

Gardez les gestionnaires de redimensionnement rapides : un redimensionnement attend jusqu'à 16 ms votre mise en page.

## Barres de titre

La barre de titre par défaut prend la couleur du haut de votre contenu, pour s'y fondre. `desktop.TitleBarSystem` garde la barre opaque du système.

`desktop.TitleBarHidden` retire la barre de titre, comme le veut un jeu ou une application immersive ; les contrôles de fenêtre restent. Marquez votre propre barre avec `Desktop.WindowDrag` pour que la fenêtre se déplace toujours :

```go
nsgo.Run(App, nsgo.WindowTitleBar(core.TitleBarHidden, 40))
```

`desktop.TitleBar` lit la hauteur de la barre et la position des contrôles de fenêtre. Sans barre de menus, Alt ou F10 ouvre le menu de l'application sur Windows et Linux.

## Fenêtres transparentes

`desktop.WindowOptions{Transparent: true}` (ou `nsgo.WindowTransparent()`) ne dessine pas de fond, donc le bureau apparaît là où l'application ne dessine rien, comme pour un compagnon de bureau. `NoShadow` retire l'ombre, et `SkipTaskbar` la garde hors de la barre des tâches. `desktop.CanMakeWindowsTransparent` dit si le système le prend en charge.

## Fenêtres traversables

`desktop.SetWindowPointerEvents` laisse passer le pointeur vers les fenêtres en dessous : `WindowPointerNone` partout, comme pour un HUD, ou `WindowPointerPainted` seulement là où rien n'est dessiné, comme autour d'un compagnon de bureau :

```go
desktop.OpenPanel(cx, desktop.PanelOptions{Width: 600, Height: 400, PointerEvents: desktop.WindowPointerPainted}, Pet)
```

`HitTestAlpha` d'une `Image` ou d'une `Video` sans contrôles laisse passer le pointeur à travers ses pixels transparents et l'espace autour de l'image ajustée sur macOS, Windows et Linux. Une fenêtre qui ne prend pas le pointeur a besoin d'un autre chemin de retour, comme un raccourci ou une icône de barre d'état.

## Rester hors des captures d'écran

`ExcludeFromCapture: true` dans `WindowOptions` ou `PanelOptions` garde une fenêtre hors des captures, enregistrements et partages d'écran, comme pour les contrôles d'un enregistreur ou une demande de mot de passe. `desktop.CanExcludeWindowsFromCapture` dit si cela fonctionne : sur macOS et Windows 10 2004 ou plus récent.

## Panneaux

`desktop.OpenPanel` ouvre une fenêtre sans bordure au-dessus des autres, affichée depuis un raccourci ou une icône de barre d'état :

```go
lookup := desktop.OpenPanel(cx, desktop.PanelOptions{Width: 380, Height: 520, Transparent: true, FitContent: true, HideOnBlur: true}, Card)
desktop.RegisterHotKey(cx, "alt+space", lookup.Toggle)
```

- Les panneaux `Transparent` n'affichent que ce que vous dessinez, donc seuls les coins arrondis et l'ombre d'une carte apparaissent. `FitContent` dimensionne le panneau selon son contenu.
- `HideOnBlur` le cache quand il perd le focus ; `NoActivate` laisse le clavier où il était.
- Sur macOS, un matériau d'arrière-plan givre le bureau derrière un panneau transparent :

```go
desktop.OpenPanel(cx, desktop.PanelOptions{Width: 320, Height: 64, Transparent: true}, func(cx *core.Scope) core.Node {
	return core.View{
		Style: core.Style{CornerRadius: 16, BackdropFilters: []core.Filter{core.Blur(30)}},
		IOS:   core.IOSViewProps{BackdropMaterial: core.BackdropThin},
	}
})
```

- `Dock` garde un panneau au bord de l'écran, comme pour les candidats d'une méthode de saisie :

```go
panel := desktop.OpenPanel(cx, desktop.PanelOptions{
	Width: 320, Height: 80, NoActivate: true,
	Dock: desktop.PanelDock{Edge: core.PlaceBottom, Margin: 12},
}, Candidates)
panel.OnPlacementError(cx, func(err error) { /* offer another presentation */ })
panel.Show()
```

Une fenêtre, un panneau ou une icône de barre d'état appartient au scope que vous passez, donc passer le scope de l'application le garde en vie après la disparition du bouton qui l'a ouvert.

## Icônes de barre d'état

`desktop.NewTray` ajoute une icône à la barre de menus ou à la zone de notification avec un `Menu`, un `OnClick` ou un `Panel`. `TrayOptions.View` dessine une icône vivante ; `Title` affiche du texte à côté sur macOS.

macOS cache les icônes pour lesquelles il manque de place. `tray.Visible()` dit si l'utilisateur la voit, pour qu'une application affiche plutôt son propre contrôle :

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

## Raccourcis globaux

`desktop.RegisterHotKey` lie un raccourci qui fonctionne quelle que soit l'application au premier plan. `State` dit si le système l'a pris, pour qu'un réglage de raccourci en demande un autre :

```go
shortcut := desktop.RegisterHotKey(cx, "alt+space", launcher.Toggle)
warning := core.Text{ContentFunc: func() string {
	if shortcut.State() == desktop.HotKeyTaken {
		return "Another app uses Alt+Space"
	}
	return ""
}}
```

## Pointeur et inactivité

- `desktop.CursorPoint` lit la position du pointeur, même hors de l'application.
- `desktop.IdleTime` dit depuis combien de temps l'utilisateur n'a pas touché le clavier ni la souris ; `desktop.WatchIdle` rappelle quand il devient inactif et revient, comme le statut absent d'une application de chat.

Aucun des deux ne fonctionne sur les téléphones ou le web. Sur la plupart des compositeurs Wayland, seul `desktop.WatchIdle` fonctionne : vérifiez `desktop.CanWatchIdle` et `desktop.CanReadIdleTime`.

## Plein écran

`desktop.SetFullScreen(cx, true, displayID)` remplit un écran ; `false` quitte le plein écran. Sur le web, appelez-le depuis un appui. `cx.Env().FullScreen()` suit l'état.

## Écrans

`cx.Env().Display()` décrit l'écran de la fenêtre et `cx.Env().Displays()` les liste tous, avec leur fréquence de rafraîchissement et leur prise en charge HDR.

Une vue GPU peut demander une surface HDR avec `gpu.ViewProps.ColorSpace`. Dans `gpu.ColorSpaceExtendedLinearSRGB`, 1.0 est le blanc SDR sur les plateformes Apple, mais 80 nits sur un écran Windows en mode HDR. Multipliez donc par `SurfaceSDRWhiteScale` les couleurs linéaires dont le 1.0 est le blanc SDR, comme celles d'une interface :

```go
OnFrame: func(f *gpu.Frame) {
	// The fragment shader multiplies its linear output by this uniform.
	uniforms.SDRWhite = f.Device().SurfaceSDRWhiteScale()
	draw(f, uniforms)
},
```

La valeur suit le réglage de luminosité SDR, l'activation du HDR et le passage de la fenêtre d'un écran à l'autre. Une vue avec `OnDemand` dessine alors une image ; une vue qui dessine sans `OnFrame` redessine dans `OnSDRWhiteScaleChange`. Elle vaut 1 dans tout autre espace colorimétrique, y compris le sRGB utilisé quand le HDR est indisponible (`Device.SurfaceColorSpace`).
