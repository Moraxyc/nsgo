---
title: Visualizações web, vídeo e câmera
description: Mostre páginas web, reproduza vídeo e visualize a câmera dentro do app.
group: Conceitos principais
order: 25
---

## Visualizações web

`core.WebView` mostra uma página web ou HTML.

```go
core.WebView{Source: core.WebSource{Src: "https://nsgo.dev"}, Style: core.Style{FlexGrow: 1}}
```

- Anexe um `core.Ref` para chamar `Load`, `Reload`, `GoBack`, `GoForward` e `Evaluate`.
- `OnNavigationStateChange` informa a URL, o título e o histórico.
- `UserAgent` substitui o user agent; `UserAgentSuffix` acrescenta a ele.
- `InjectedJavaScriptBeforeContent` executa um script antes dos da página.
- Uma view sob `DisplayNone` desde o primeiro quadro não é criada nem carrega nada até aparecer pela primeira vez, então abas nunca abertas não custam um processo web; chame `Reload` na `Ref` dela para carregar a página antes. Ocultada depois, ela continua rodando. No Linux a página sempre espera ser exibida.
- `RunInBackground` mantém uma página rodando enquanto a view não está à vista, como em uma janela oculta, no macOS 14 e no iOS 17 ou posteriores. Sem isso, o WebKit suspende a página, com os timers, minutos depois de ela aparecer pela última vez, ou segundos depois de carregar se nunca apareceu. Os timers ainda ficam mais lentos, como em uma aba em segundo plano do navegador, e o iOS ainda suspende o app inteiro em segundo plano. Windows, Linux, Android e a web não suspendem uma página por ela não estar à vista.

tvOS e miniprogramas não têm visualização web: `cx.Env().HasWebView()` é false neles, e a view informa um erro por `OnError`. Mostre outra coisa nesses alvos.

### Permissões e limites

- **Câmera e microfone**: defina `Media` como `core.WebCamera`, `core.WebMicrophone` ou ambos, e declare as permissões no `nsgo.yaml` ([permissões](permissions.md)). Na web só uma página de outro site pode capturar, não o HTML, que carrega sem origem.
- **Bloqueio do ponteiro**: no macOS, Windows, Linux e na web, uma página pode bloquear o ponteiro após um clique, como em um navegador, para um jogo ou visualizador 3D, e Escape o libera. Builds para a Mac App Store (`nsgo build -channel store`) e iOS o recusam: o WebKit só o permite por uma API privada, que a App Review pode rejeitar. A visualização web do Android também o recusa.
- **O que uma página pode carregar**: `Subresources` restringe scripts, imagens e requisições, como `&core.WebSubresources{Schemes: []string{"data"}}` para HTML que você não escreveu.
- **Para onde uma página pode ir**: `AllowNavigation` restringe uma view a hosts como `[]string{"example.com", "*.example.com"}`: sua origem, `Ref.Load` e as páginas para as quais navega no nível superior. Em um escopo com `Access`, estreita os hosts que o escopo concede e nunca os amplia; uma lista vazia recusa qualquer página web. O HTML perde uma URL base que a lista deixa de fora, e onde `WebViewCapabilities().FilterNavigation` é false (a web), uma origem URL falha fechada com `core.ErrWebRestrictionUnsupported`, a menos que a lista seja `"*"`.
- **Popups**: `OnOpenWindow` recebe pedidos de nova janela; abra a URL você mesmo ou ignore.
- **Tela cheia**: uma página, ou um frame com `allow="fullscreen"`, pode exibir um elemento em tela cheia como em um navegador, e `OnFullScreenChange` avisa o app quando começa e termina. macOS e iOS mostram o elemento em uma janela própria. No Windows e no Linux a janela do app entra em tela cheia, mas o elemento preenche apenas a view, então faça a view preencher a janela até terminar. No Android o elemento cobre a janela da activity com as barras do sistema ocultas, e Voltar ou ocultar a view o encerra; um app que incorpora o seu não precisa de código para isso.
- **Downloads**: `OnDownload` salva arquivos na pasta de dados do app; sem ele, downloads são cancelados.
- **Som**: `Muted` silencia a página.
- **Layout de celular**: `Mobile` mostra uma página como um celular mostraria, em desktops.
- **Ferramentas de desenvolvimento**: exceto nos builds de lançamento do `nsgo build`, as ferramentas de desenvolvimento do mecanismo podem abrir uma página: o menu Desenvolvedor do Safari no macOS 13.3 e iOS 16.4 ou posterior, Inspecionar no menu de contexto da página no Windows e Linux, e `chrome://inspect` no Android. Defina `Inspectable` para permitir isso também em um build de lançamento, como um para testadores.

## Vídeo

`core.Video` reproduz um arquivo ou URL no player da plataforma.

```go
core.Video{Source: "https://video.example/clip.mp4", Controls: true}
```

- `Paused`, `Rate` e `Muted` controlam a reprodução; suas formas `Func` seguem sinais. `OnPlay` e `OnPause` informam os controles embutidos, então mantenha seu estado sincronizado.
- `OnLoad` dá `VideoInfo`, como se a velocidade pode mudar.
- `Headers` envia cabeçalhos HTTP, como `Referer`, no Android, nas plataformas Apple e no Linux.
- `AudioSource` toca o som de um arquivo separado nas plataformas Apple.
- Vídeo transparente funciona com HEVC alpha nas plataformas Apple, WebM VP9 alpha no Linux e navegadores compatíveis. Onde o alpha não pode ser mantido, `OnError` recebe um `*core.MediaError` com `core.MediaErrorAlphaUnsupported`.

No Linux, vídeo precisa dos plug-ins do GStreamer, incluindo `scaletempo` para mudar a velocidade e `souphttpsrc` para HTTP.

## Visualização da câmera

`core.CameraPreview` mostra a câmera ao vivo dentro do seu layout, no macOS.

```go
core.CameraPreview{
    Mirrored: true,
    Style:    core.Style{Width: core.Pt(160), Height: core.Pt(160), CornerRadius: 80},
    OnError:  func(err error) { log.Print(err) },
}
```

- `Device` escolhe uma das `cx.Env().Cameras()`; vazio significa a câmera padrão.
- Ela pede a permissão da câmera na primeira vez, o que precisa de `NSCameraUsageDescription` em `apple.info`. Uma recusa chega a `OnError` com `core.CodeDenied`.
- `cx.Env().CanPreviewCamera()` diz se a plataforma oferece suporte.
