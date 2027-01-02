---
title: Integração com o sistema
description: Inicie no login, abra documentos e links, receba compartilhamentos, pré-visualize arquivos no QuickLook e entregue App Clips.
group: Compilação e publicação
order: 82
---

## Iniciar no login

`desktop.SetLaunchAtLogin(cx, on)` inicia o app no login, e `desktop.LaunchAtLogin(cx, done)` lê a configuração. `desktop.LaunchedAtLogin(cx)` diz se esta execução veio do login, para iniciar oculto. O Flatpak pergunta ao usuário por um portal. Um Snap declara o arquivo de inicialização automática por conta própria:

```yaml
apps:
  app:
    command: bin/app
    autostart: app.desktop
```

Por padrão, um Flatpak não consegue ler a configuração: `desktop.LaunchAtLogin` devolve a última resposta do portal nesta execução e, depois de reiniciar, false até o app defini-la de novo. Para ler o que o sistema tem, inclusive após uma mudança fora do app, adicione a pasta de inicialização automática a `finish-args` na sua cópia de `flatpak/<id>.yml`, pois cada build reescreve esse arquivo:

```yaml
finish-args:
  - --filesystem=xdg-config/autostart:ro
```

O `.flatpak` que `nsgo build` grava não tem essa permissão. O usuário pode concedê-la com `flatpak override --user --filesystem=xdg-config/autostart:ro <id>`.

## Tipos de arquivo

`file_types` registra os documentos que o app abre, no macOS, Windows, Linux, iOS, Android e HarmonyOS:

```yaml
file_types:
  - name: Flow File
    extensions: [flow]
    # id: dev.example.hello.flow   # <id>.<first extension> by default; another's ID imports its type
    # icon: assets/Flow.icns       # macOS document icon; or a square PNG
    # role: viewer                 # editor by default
    # conforms: [public.json]      # public.data by default
    # mime: [application/json]     # existing MIME types; otherwise inferred on Linux
```

O app os recebe com `desktop.OnOpenFiles`, também quando já está rodando:

```go
desktop.OnOpenFiles(cx, func(paths []string) { open(paths[0]) })
```

- No Windows e Linux, caminhos de arquivos entre os argumentos de inicialização são abertos; `nsgo.LaunchFiles(parse)` deixa um app de linha de comando decidir quais argumentos são arquivos.
- iOS, Android e HarmonyOS copiam documentos para arquivos temporários; mova-os para `cx.DataDir()` para mantê-los.
- O Android escolhe apps pelo tipo de mídia, não pela extensão: com uma extensão própria, o app é oferecido para todo arquivo de tipo desconhecido. Indique `platforms` sem `android` para evitar isso.
- `desktop.AddRecentFile` adiciona a Abrir Recentes e à Jump List.
- `desktop.SetDockMenu` define ações no ícone do app no Dock ou na barra de tarefas.
- `desktop.SetAppIcon` troca o ícone do app em execução no Dock ou nos botões da barra de tarefas das suas janelas, e `nil` restaura o do pacote; dura até o app fechar, então defina-o de novo ao iniciar, e `desktop.CanSetAppIcon` é false no Linux.

## Links

`url_schemes` dá ao app links como `myapp://settings`:

```yaml
url_schemes: [myapp]
# app_links: [links.example.com]  # HTTPS hosts for the full app
```

```go
desktop.OnOpenLinks(cx, func(links []string) { show(links[0]) })
```

- Em celulares, use `mobile.OnOpenLinks`.
- Qualquer um pode escrever um link assim: verifique-o e pergunte antes de ele mudar algo.
- Teste um com `xcrun simctl openurl booted myapp://settings` ou `adb shell am start -a android.intent.action.VIEW -d myapp://settings`, ou `app.OpenLinks` em um teste.
- `app_links` lista hosts HTTPS para links universais do iOS. Cada host precisa servir um arquivo `apple-app-site-association` que nomeie o app ([guia da Apple](https://developer.apple.com/documentation/xcode/supporting-associated-domains)).
- `mobile.OpenedURL(cx)` lê o link que abriu o app.

## App Links do Android

O mesmo `app_links` abre links HTTPS no app Android:

```yaml
app_links: [example.com, shop.example.com]
```

Uma entrada com caminho recebe só esse caminho ou, com `*` no fim, todos os que começam assim: `example.com/invite`, `example.com/orders/*`. No iOS, o arquivo `apple-app-site-association` do host escolhe os caminhos.

Cada host serve `/.well-known/assetlinks.json` com o ID do app e a impressão digital do certificado ([guia do Android](https://developer.android.com/training/app-links/verify-applinks)).

## Compartilhamentos recebidos no Android

Liste os tipos que o app aceita da folha de compartilhamento e receba-os com [`mobile.OnShared`](../services.md#abrir-links-e-arquivos):

```yaml
android:
  share_types: [text/plain, 'image/*', application/pdf]
```

## Compartilhamentos recebidos no iOS

`build` adiciona uma extensão de compartilhamento que salva o que é compartilhado para o app receber com `mobile.OnShared` na próxima abertura:

```yaml
apple:
  share_types: [public.url, public.plain-text, public.image, com.adobe.pdf]
  # app_group: group.com.example.app  # defaults to group.<id>
sign:
  # share_profile: assets/Share.mobileprovision
```

- Para um IPA, dê a `<id>` e `<id>.share` o mesmo App Group nos seus perfis.
- O iOS não deixa uma extensão de compartilhamento abrir seu app. `share_open_app: true` abre mesmo assim, por um caminho não documentado que a revisão da App Store pode recusar.
- As palavras da extensão podem ser [traduzidas](../localization.md#as-palavras-do-nsgo).

## Pré-visualizações no QuickLook

No macOS, o Finder pode pré-visualizar e gerar miniaturas dos documentos do app com views do NSGo:

```yaml
quicklook:
  main: ./cmd/quicklook      # Go main package calling nsgo.RunQuickLook
  # id: dev.example.app.quicklook  # <id>.quicklook by default
  # types: [dev.example.app.doc]   # defaults to all UTIs declared in file_types
quicklook_thumbnail:
  main: ./cmd/thumbnail      # Go main package calling nsgo.RunQuickLookThumbnail
  # id: dev.example.app.thumbnail  # <id>.thumbnail by default
  # types: [dev.example.app.doc]   # defaults to all UTIs declared in file_types
```

O pacote da pré-visualização chama `nsgo.RunQuickLook(Preview)`, que recebe o caminho do arquivo; o da miniatura chama `nsgo.RunQuickLookThumbnail(Thumbnail)`, que recebe o caminho e o tamanho. Os dois rodam em sandbox, com acesso de leitura só a esse arquivo. Miniaturas não podem desenhar views de GPU, vídeo nem páginas web.

## App Clips

Um App Clip é uma pequena parte de um app iOS que roda a partir de um link, código ou etiqueta NFC sem instalação:

```yaml
app_clip:
  main: ./clip              # the clip's main package, the app's own by default
  domains: [example.com]    # whose links open it
  # name: Hello Clip        # "<name> Clip" by default
  # id: dev.example.hello.Clip  # <id>.Clip by default
  # minimum: "17.0"         # 16.0 by default; 17.0 allows 100 MB when only links open it
  # notifications: true     # ask for notifications for a day
  # location: true          # let the clip confirm where it was opened
```

- `mobile.OpenedURL` lê o link que o abriu; `mobile.IsAppClip` diz se o código roda como clip.
- O clip pode ter até 15 MB (100 MB a partir do iOS 17 quando só links o abrem); um clip com `ui` tem cerca de 11 MB.
- `nsgo dev -target ios_simulator -clip https://example.com/order?table=12` o executa sozinho.
- App Clips precisam de uma equipe paga do Apple Developer. Para a App Store, assine o clip com `sign.clip_profile`.
- `mobile.ShowAppClipOverlay` recomenda o app completo.

Para passar dados ao app completo, compartilhe um App Group; os dois passam a usar o mesmo `cx.DataDir()` e `cx.Storage()`:

```yaml
apple:
  app_group: group.dev.example.hello
```

Veja `examples/appclip`.

## Widgets e Live Activities

`build` e `dev` compilam a extensão de widget com o compilador Swift do Xcode. Para um IPA, dê a `<id>` e `<id>.widgets` o mesmo App Group e assine a extensão com `sign.widgets_profile`. O Android não precisa de nada a mais. Veja [Widgets](../widgets.md) e [Live Activities](../live-activities.md).
