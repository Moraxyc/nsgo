---
title: Integración con el sistema
description: Inicio al iniciar sesión, abrir documentos y enlaces, recibir contenido compartido, vistas previas de QuickLook y App Clips.
group: Compilación y publicación
order: 82
---

## Inicio al iniciar sesión

`desktop.SetLaunchAtLogin(cx, on)` inicia la app al iniciar sesión, y `desktop.LaunchAtLogin(cx, done)` lee el ajuste. `desktop.LaunchedAtLogin(cx)` dice si este inicio vino del inicio de sesión, para arrancar oculta. Flatpak pregunta al usuario mediante un portal. Un Snap declara él mismo el archivo de inicio automático:

```yaml
apps:
  app:
    command: bin/app
    autostart: app.desktop
```

Un Flatpak no puede leer el ajuste por defecto: `desktop.LaunchAtLogin` devuelve la última respuesta del portal en esta ejecución y, tras reiniciar, false hasta que la app lo vuelva a definir. Para leer lo que tiene el sistema, también tras un cambio fuera de la app, añade la carpeta de inicio automático a `finish-args` en tu copia de `flatpak/<id>.yml`, ya que cada compilación reescribe ese archivo:

```yaml
finish-args:
  - --filesystem=xdg-config/autostart:ro
```

El `.flatpak` que escribe `nsgo build` no tiene ese permiso. Su usuario puede concederlo con `flatpak override --user --filesystem=xdg-config/autostart:ro <id>`.

## Tipos de archivo

`file_types` registra los documentos que abre la app, en macOS, Windows, Linux, iOS, Android y HarmonyOS:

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

La app los recibe con `desktop.OnOpenFiles`, también cuando ya está en marcha:

```go
desktop.OnOpenFiles(cx, func(paths []string) { open(paths[0]) })
```

- En Windows y Linux, se abren las rutas de archivo entre los argumentos de inicio; `nsgo.LaunchFiles(parse)` deja que una app de línea de comandos decida qué argumentos son archivos.
- iOS, Android y HarmonyOS copian los documentos a archivos temporales; muévelos a `cx.DataDir()` para conservarlos.
- Android elige las apps por tipo de medio, no por extensión: con una extensión propia, la app se ofrece para todo archivo de tipo desconocido. Indica `platforms` sin `android` para evitarlo.
- `desktop.AddRecentFile` los añade a Abrir recientes y a la Jump List.
- `desktop.SetDockMenu` pone acciones en el icono de la app en el Dock o la barra de tareas.
- `desktop.SetAppIcon` cambia el icono de la app en ejecución en el Dock o en los botones de la barra de tareas de sus ventanas, y `nil` restaura el del paquete; dura hasta que la app se cierra, así que vuelve a ponerlo al iniciar, y `desktop.CanSetAppIcon` es false en Linux.

## Enlaces

`url_schemes` da a la app enlaces como `myapp://settings`:

```yaml
url_schemes: [myapp]
# app_links: [links.example.com]  # HTTPS hosts for the full app
```

```go
desktop.OnOpenLinks(cx, func(links []string) { show(links[0]) })
```

- En teléfonos, usa `mobile.OnOpenLinks`.
- Cualquiera puede escribir un enlace así: compruébalo y pregunta antes de que cambie algo.
- Prueba uno con `xcrun simctl openurl booted myapp://settings` o `adb shell am start -a android.intent.action.VIEW -d myapp://settings`, o con `app.OpenLinks` en una prueba.
- `app_links` lista hosts HTTPS para los enlaces universales de iOS. Cada host debe servir un archivo `apple-app-site-association` que nombre la app ([guía de Apple](https://developer.apple.com/documentation/xcode/supporting-associated-domains)).
- `mobile.OpenedURL(cx)` lee el enlace que abrió la app.

## Android App Links

El mismo `app_links` abre enlaces HTTPS en la app de Android:

```yaml
app_links: [example.com, shop.example.com]
```

Una entrada con ruta toma solo esa ruta o, con `*` al final, todas las que empiezan así: `example.com/invite`, `example.com/orders/*`. En iOS, el archivo `apple-app-site-association` del host elige las rutas.

Cada host sirve `/.well-known/assetlinks.json` con el ID de la app y la huella del certificado ([guía de Android](https://developer.android.com/training/app-links/verify-applinks)).

## Recibir contenido compartido en Android

Lista los tipos que la app acepta desde la hoja de compartir, y recíbelos con [`mobile.OnShared`](../services.md#abrir-enlaces-y-archivos):

```yaml
android:
  share_types: [text/plain, 'image/*', application/pdf]
```

## Recibir contenido compartido en iOS

`build` añade una extensión de compartir que guarda lo compartido para que la app lo reciba con `mobile.OnShared` la próxima vez que se abra:

```yaml
apple:
  share_types: [public.url, public.plain-text, public.image, com.adobe.pdf]
  # app_group: group.com.example.app  # defaults to group.<id>
sign:
  # share_profile: assets/Share.mobileprovision
```

- Para una IPA, da a `<id>` y `<id>.share` el mismo App Group en sus perfiles.
- iOS no deja que una extensión de compartir abra su app. `share_open_app: true` lo hace de todos modos, por una vía no documentada que la revisión de la App Store puede rechazar.
- Las palabras de la extensión se pueden [traducir](../localization.md#las-palabras-de-nsgo).

## Vistas previas de QuickLook

En macOS, Finder puede previsualizar los documentos de la app y crear miniaturas con vistas NSGo:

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

El paquete de la vista previa llama a `nsgo.RunQuickLook(Preview)`, que recibe la ruta del archivo; el de la miniatura llama a `nsgo.RunQuickLookThumbnail(Thumbnail)`, que recibe la ruta y el tamaño. Ambos se ejecutan en sandbox, con acceso de lectura solo a ese archivo. Las miniaturas no pueden dibujar vistas GPU, vídeo ni páginas web.

## App Clips

Un App Clip es una pequeña parte de una app de iOS que se ejecuta desde un enlace, un código o una etiqueta NFC sin instalarse:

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

- `mobile.OpenedURL` lee el enlace que lo abrió; `mobile.IsAppClip` dice si el código se ejecuta como uno.
- El clip puede ocupar hasta 15 MB (100 MB desde iOS 17 cuando solo lo abren enlaces); un clip con `ui` ocupa unos 11 MB.
- `nsgo dev -target ios_simulator -clip https://example.com/order?table=12` lo ejecuta solo.
- Los App Clips necesitan un equipo de pago de Apple Developer. Para la App Store, firma el clip con `sign.clip_profile`.
- `mobile.ShowAppClipOverlay` recomienda la app completa.

Para pasar datos a la app completa, comparte un App Group; ambos usan entonces el mismo `cx.DataDir()` y `cx.Storage()`:

```yaml
apple:
  app_group: group.dev.example.hello
```

Consulta `examples/appclip`.

## Widgets y Live Activities

`build` y `dev` compilan la extensión de widgets con el compilador Swift de Xcode. Para una IPA, da a `<id>` y `<id>.widgets` el mismo App Group y firma la extensión con `sign.widgets_profile`. Android no necesita nada extra. Consulta [Widgets](../widgets.md) y [Live Activities](../live-activities.md).
