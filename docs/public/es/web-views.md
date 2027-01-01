---
title: Vistas web, vídeo y cámara
description: Muestra páginas web, reproduce vídeo y previsualiza la cámara dentro de la app.
group: Conceptos básicos
order: 25
---

## Vistas web

`core.WebView` muestra una página web o HTML.

```go
core.WebView{Source: core.WebSource{Src: "https://nsgo.dev"}, Style: core.Style{FlexGrow: 1}}
```

- Adjunta un `core.Ref` para llamar a `Load`, `Reload`, `GoBack`, `GoForward` y `Evaluate`.
- `OnNavigationStateChange` informa de la URL, el título y el historial.
- `UserAgent` sustituye el agente de usuario; `UserAgentSuffix` le añade texto.
- `InjectedJavaScriptBeforeContent` ejecuta un script antes que los de la página.
- Una vista que está bajo `DisplayNone` desde su primer fotograma no se crea ni carga nada hasta que se muestra por primera vez, así las pestañas que nadie abre no gastan un proceso web; llama a `Reload` en su `Ref` para cargar la página antes. Si se oculta después, sigue funcionando. En Linux la página siempre espera a mostrarse.
- `RunInBackground` mantiene una página en marcha mientras su vista no está a la vista, como en una ventana oculta, en macOS 14 e iOS 17 o posteriores. Si no, WebKit suspende la página, con sus temporizadores, minutos después de mostrarse por última vez, o segundos después de cargar si nunca se mostró. Sus temporizadores siguen yendo más lentos, como en una pestaña en segundo plano del navegador, e iOS sigue suspendiendo toda la app en segundo plano. Windows, Linux, Android y la web no suspenden una página por no estar a la vista.

tvOS y los miniprogramas no tienen vista web: allí `cx.Env().HasWebView()` es false y la vista informa de un error en `OnError`. Muestra otra cosa en esos objetivos.

### Permisos y límites

- **Cámara y micrófono**: pon `Media` en `core.WebCamera`, `core.WebMicrophone` o ambos, y declara los permisos en `nsgo.yaml` ([permisos](permissions.md)). En la web solo puede capturar una página de otro sitio, no el HTML, que se carga sin origen.
- **Bloqueo del puntero**: en macOS, Windows, Linux y la web una página puede bloquear el puntero tras un clic, como en un navegador, para un juego o un visor 3D, y Escape lo libera. Las compilaciones para la Mac App Store (`nsgo build -channel store`) y iOS lo rechazan: WebKit solo lo permite mediante una API privada, que App Review puede rechazar. La vista web de Android también lo rechaza.
- **Qué puede cargar una página**: `Subresources` restringe scripts, imágenes y peticiones, como `&core.WebSubresources{Schemes: []string{"data"}}` para HTML que no escribiste.
- **Adónde puede ir una página**: `AllowNavigation` limita una vista a hosts como `[]string{"example.com", "*.example.com"}`: su origen, `Ref.Load` y las páginas a las que navega en el nivel superior. En un ámbito con `Access`, reduce los hosts que concede el ámbito y nunca los amplía; una lista vacía rechaza cualquier página web. El HTML pierde una URL base que la lista no incluya, y donde `WebViewCapabilities().FilterNavigation` es false (la web), un origen URL falla de forma cerrada con `core.ErrWebRestrictionUnsupported` salvo que la lista sea `"*"`.
- **Ventanas emergentes**: `OnOpenWindow` recibe las peticiones de ventana nueva; abre la URL tú mismo o ignórala.
- **Pantalla completa**: una página, o un marco con `allow="fullscreen"`, puede mostrar un elemento a pantalla completa como en un navegador, y `OnFullScreenChange` avisa a la app cuando empieza y termina. macOS e iOS muestran el elemento en una ventana propia. En Windows y Linux la ventana de la app pasa a pantalla completa, pero el elemento solo llena la vista, así que haz que la vista llene la ventana hasta que termine. En Android el elemento cubre la ventana de la actividad con las barras del sistema ocultas, y Atrás u ocultar la vista lo termina; una app que incrusta la tuya no necesita código para ello.
- **Descargas**: `OnDownload` guarda archivos en la carpeta de datos de la app; sin él, las descargas se cancelan.
- **Sonido**: `Muted` silencia la página.
- **Diseño de teléfono**: `Mobile` muestra una página como la vería un teléfono, en escritorio.
- **Herramientas de desarrollo**: salvo en las compilaciones de lanzamiento de `nsgo build`, las herramientas de desarrollo del motor pueden abrir una página: el menú Desarrollo de Safari en macOS 13.3 e iOS 16.4 o posterior, Inspeccionar en el menú contextual de la página en Windows y Linux, y `chrome://inspect` en Android. Activa `Inspectable` para permitirlo también en una compilación de lanzamiento, por ejemplo para testers.

## Vídeo

`core.Video` reproduce un archivo o URL en el reproductor de la plataforma.

```go
core.Video{Source: "https://video.example/clip.mp4", Controls: true}
```

- `Paused`, `Rate` y `Muted` controlan la reproducción; sus formas `Func` siguen a señales. `OnPlay` y `OnPause` informan de los controles integrados, así que mantén tu estado sincronizado.
- `OnLoad` da `VideoInfo`, como si se puede cambiar la velocidad.
- `Headers` envía cabeceras HTTP, como `Referer`, en Android, plataformas Apple y Linux.
- `AudioSource` reproduce el sonido desde un archivo aparte en plataformas Apple.
- El vídeo transparente funciona con HEVC con alfa en plataformas Apple, y VP9 con alfa en WebM en Linux y navegadores compatibles. Si no se puede conservar el alfa, `OnError` recibe un `*core.MediaError` con `core.MediaErrorAlphaUnsupported`.

En Linux, el vídeo necesita los plugins de GStreamer, incluidos `scaletempo` para cambiar la velocidad y `souphttpsrc` para HTTP.

## Vista previa de la cámara

`core.CameraPreview` muestra la cámara en directo dentro de tu diseño, en macOS.

```go
core.CameraPreview{
    Mirrored: true,
    Style:    core.Style{Width: core.Pt(160), Height: core.Pt(160), CornerRadius: 80},
    OnError:  func(err error) { log.Print(err) },
}
```

- `Device` elige una de `cx.Env().Cameras()`; vacío significa la cámara por defecto.
- Pide permiso de cámara la primera vez, lo que necesita `NSCameraUsageDescription` en `apple.info`. Una negativa llega a `OnError` con `core.CodeDenied`.
- `cx.Env().CanPreviewCamera()` indica si la plataforma lo admite.
