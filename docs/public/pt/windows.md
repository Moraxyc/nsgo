---
title: Janelas e painéis
description: Abra e posicione janelas, painéis e ícones de bandeja no desktop, associe atalhos globais e leia as telas.
group: Recursos de plataforma
order: 63
---

## Um app de janelas

`nsgo.Run(Root)` mostra uma janela. Para abrir janelas, painéis e ícones de bandeja você mesmo, passe uma função do app. Ela roda uma vez, e o que ela abre compartilha seus sinais:

```go
func main() { nsgo.Run(App) }

func App(app *core.Scope) {
	nsgo.SetMainView(app, Root)
	desktop.NewTray(app, desktop.TrayOptions{Title: "Timer"})
}
```

`nsgo.Run(App, nsgo.StartHidden())` abre a janela principal oculta, para um app de bandeja; `app.MainWindow().Show()` a mostra. Isso funciona no macOS, Windows e Linux.

## Tamanho e posição

- `desktop.SetWindowConstraints` limita o tamanho e desativa redimensionar, minimizar ou maximizar.
- `desktop.SetWindowFrame` move e dimensiona uma janela; `desktop.Frame` a lê. O Wayland posiciona as janelas por conta própria, então verifique `desktop.CanPlaceWindows`.
- `desktop.SetMaximized` maximiza; `nsgo.WindowMaximized()` abre a janela principal assim.
- `desktop.SetWindowLevel` faz uma janela flutuar sobre as outras, ou com `WindowLevelScreenSaver` também sobre os menus abertos de outros apps, como precisa uma sobreposição de captura; `desktop.SetWindowWorkspaces` a mantém em todas as áreas de trabalho, como para um timer.
- `WindowOptions.Parent` cria uma janela filha que fecha com a mãe.

Para reabrir a janela principal onde o usuário a deixou, salve seu quadro e restaure-o antes de a janela aparecer:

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

Mantenha os handlers de redimensionamento rápidos: um redimensionamento espera até 16 ms pelo seu layout.

## Barras de título

A barra de título padrão pega a cor do topo do seu conteúdo, para se misturar. `desktop.TitleBarSystem` mantém a barra opaca do sistema.

`desktop.TitleBarHidden` remove a barra de título, como um jogo ou app imersivo quer; os controles da janela continuam. Marque sua própria barra com `Desktop.WindowDrag` para a janela continuar se movendo:

```go
nsgo.Run(App, nsgo.WindowTitleBar(core.TitleBarHidden, 40))
```

`desktop.TitleBar` lê a altura da barra e onde ficam os controles da janela. Sem barra de menus, Alt ou F10 abre o menu do app no Windows e Linux.

## Janelas transparentes

`desktop.WindowOptions{Transparent: true}` (ou `nsgo.WindowTransparent()`) não desenha fundo, então o desktop aparece onde o app não desenha nada, como para um mascote de desktop. `NoShadow` tira a sombra, e `SkipTaskbar` a mantém fora da barra de tarefas. `desktop.CanMakeWindowsTransparent` diz se o sistema oferece suporte.

## Janelas que deixam o clique passar

`desktop.SetWindowPointerEvents` deixa o ponteiro passar para as janelas de baixo: `WindowPointerNone` em toda parte, como para um HUD, ou `WindowPointerPainted` só onde nada é desenhado, como em volta de um mascote de desktop:

```go
desktop.OpenPanel(cx, desktop.PanelOptions{Width: 600, Height: 400, PointerEvents: desktop.WindowPointerPainted}, Pet)
```

`HitTestAlpha` de uma `Image` ou de um `Video` sem controles deixa o ponteiro passar pelos pixels transparentes e pelo espaço em volta da imagem ajustada no macOS, Windows e Linux. Uma janela que não recebe o ponteiro precisa de outro caminho de volta, como um atalho ou ícone de bandeja.

## Ficar fora de capturas de tela

`ExcludeFromCapture: true` em `WindowOptions` ou `PanelOptions` mantém uma janela fora de capturas, gravações e compartilhamento de tela, como para os controles de um gravador ou um pedido de senha. `desktop.CanExcludeWindowsFromCapture` diz se funciona: no macOS e Windows 10 2004 ou posterior.

## Painéis

`desktop.OpenPanel` abre uma janela sem borda acima das outras, mostrada a partir de um atalho ou ícone de bandeja:

```go
lookup := desktop.OpenPanel(cx, desktop.PanelOptions{Width: 380, Height: 520, Transparent: true, FitContent: true, HideOnBlur: true}, Card)
desktop.RegisterHotKey(cx, "alt+space", lookup.Toggle)
```

- Painéis `Transparent` só mostram o que você desenha, então só aparecem os cantos arredondados e a sombra de um cartão. `FitContent` dimensiona o painel pelo conteúdo.
- `HideOnBlur` o esconde quando perde o foco; `NoActivate` deixa o teclado onde estava.
- No macOS, um material de fundo deixa fosco o desktop atrás de um painel transparente:

```go
desktop.OpenPanel(cx, desktop.PanelOptions{Width: 320, Height: 64, Transparent: true}, func(cx *core.Scope) core.Node {
	return core.View{
		Style: core.Style{CornerRadius: 16, BackdropFilters: []core.Filter{core.Blur(30)}},
		IOS:   core.IOSViewProps{BackdropMaterial: core.BackdropThin},
	}
})
```

- `Dock` mantém um painel na borda da tela, como para os candidatos de um método de entrada:

```go
panel := desktop.OpenPanel(cx, desktop.PanelOptions{
	Width: 320, Height: 80, NoActivate: true,
	Dock: desktop.PanelDock{Edge: core.PlaceBottom, Margin: 12},
}, Candidates)
panel.OnPlacementError(cx, func(err error) { /* offer another presentation */ })
panel.Show()
```

Uma janela, painel ou bandeja pertence ao escopo que você passa, então passar o escopo do app o mantém vivo depois que o botão que o abriu sumir.

## Ícones de bandeja

`desktop.NewTray` adiciona um ícone na barra de menus ou na área de notificação com um `Menu`, um `OnClick` ou um `Panel`. `TrayOptions.View` desenha um ícone vivo; `Title` mostra texto ao lado no macOS.

O macOS esconde ícones para os quais não há espaço. `tray.Visible()` diz se o usuário consegue vê-lo, para um app mostrar seu próprio controle no lugar:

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

## Atalhos globais

`desktop.RegisterHotKey` associa um atalho que funciona com qualquer app na frente. `State` diz se o sistema o aceitou, para uma configuração de atalho pedir outro:

```go
shortcut := desktop.RegisterHotKey(cx, "alt+space", launcher.Toggle)
warning := core.Text{ContentFunc: func() string {
	if shortcut.State() == desktop.HotKeyTaken {
		return "Another app uses Alt+Space"
	}
	return ""
}}
```

## Ponteiro e tempo ocioso

- `desktop.CursorPoint` lê a posição do ponteiro, mesmo fora do app.
- `desktop.IdleTime` diz há quanto tempo o usuário não toca no teclado ou mouse; `desktop.WatchIdle` avisa quando ele fica ocioso e volta, como o status ausente de um app de chat.

Nenhum dos dois funciona em celulares ou na web. Na maioria dos compositores Wayland só `desktop.WatchIdle` funciona: verifique `desktop.CanWatchIdle` e `desktop.CanReadIdleTime`.

## Tela cheia

`desktop.SetFullScreen(cx, true, displayID)` preenche uma tela; `false` sai da tela cheia. Na web, chame-o a partir de um toque. `cx.Env().FullScreen()` acompanha o estado.

## Telas

`cx.Env().Display()` descreve a tela da janela e `cx.Env().Displays()` lista todas, com taxa de atualização e suporte a HDR.

Uma view de GPU pode pedir uma superfície HDR com `gpu.ViewProps.ColorSpace`. Em `gpu.ColorSpaceExtendedLinearSRGB`, 1.0 é o branco SDR nas plataformas da Apple, mas 80 nits em uma tela do Windows no modo HDR. Por isso, multiplique por `SurfaceSDRWhiteScale` as cores lineares cujo 1.0 é o branco SDR, como as de uma interface:

```go
OnFrame: func(f *gpu.Frame) {
	// The fragment shader multiplies its linear output by this uniform.
	uniforms.SDRWhite = f.Device().SurfaceSDRWhiteScale()
	draw(f, uniforms)
},
```

O valor acompanha o ajuste de brilho SDR, a ativação do HDR e a mudança da janela para outra tela. Uma view com `OnDemand` desenha então um quadro; uma que desenha sem `OnFrame` redesenha em `OnSDRWhiteScaleChange`. Ele é 1 em qualquer outro espaço de cor, inclusive no sRGB usado quando o HDR não está disponível (`Device.SurfaceColorSpace`).
