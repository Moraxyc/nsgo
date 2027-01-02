---
title: Publicación y actualizaciones
description: Publica en GitHub e itch.io, y deja que las apps se actualicen solas mediante canales y lanzamientos escalonados.
group: Compilación y publicación
order: 86
---

## Publicar en GitHub

Una compilación de escritorio escribe `install.sh` e `install.ps1` en `dist/releases`, que instalan desde el repositorio de GitHub de `release.github`, o desde el remoto Git `origin`. Sube los archivos de la versión:

```sh
gh release create v1.2.0 dist/releases/*.*
```

Los usuarios instalan o actualizan con una línea, que imprime la compilación:

```sh
curl -fsSL https://github.com/me/hello/releases/latest/download/install.sh | sh    # macOS and Linux
```

```powershell
irm https://github.com/me/hello/releases/latest/download/install.ps1 | iex         # Windows
```

Los scripts comprueban las sumas y luego usan la imagen de disco, el gestor de paquetes de Linux o el instalador silencioso de Windows. `HELLO_VERSION=1.1.0` (el nombre de tu app en mayúsculas) elige una versión. Los scripts cubren todos los sistemas de escritorio de `build.targets`; si varias máquinas compilan cada una una parte con `-target`, basta con subir los scripts de cualquiera de ellas.

## Publicar en itch.io

```yaml
itch:
  project: example/my-game
  channels:
    macos_arm64: osx-arm64-beta
```

Con `BUTLER_API_KEY` definido, compila y sube:

```sh
nsgo build -channel none -installers=false -target web,macos_arm64
nsgo publish itch -target web,macos_arm64
```

Tras la primera subida web, fija el tipo de juego como HTML en itch.io ([Butler](https://itch.io/docs/butler/pushing.html)).

## Actualizaciones

`updates` hace que la app se actualice sola, a la manera de cada plataforma:

```yaml
updates:
  key: zE0hx2FZwwHy6X7LbEP3GjTTE3KWfCAp5gsaBysC+vg=  # the public key nsgo keygen prints
  # channel: store                    # direct, store, steam or none; direct by default with a key, none without
  # feed: https://example.com/hello/  # where the release manifest and installers are; by default the latest GitHub release
  # mirrors: [https://mirror.example/]  # tried before the feed on Linux, Windows, macOS and Android
  # automatic: false                  # check only when asked; true by default
  # automatic_downloads: true          # download updates on their own; false by default
  # legacy_appcasts: false            # stop writing the appcasts apps built with NSGo 0.6 update through; true by default
```

1. Ejecuta `nsgo keygen` (o `nsgo keygen -hybrid` para un par poscuántico de ML-DSA-65 y Ed25519). Confirma la clave pública como `updates.key`; guarda la secreta en `NSGO_UPDATES_KEY` donde se compilan las versiones, como un secreto de CI.
2. Con `NSGO_UPDATES_KEY`, cada compilación directa firma sus instaladores y escribe `nsgo-update.yaml`, un manifiesto firmado con los paquetes de todos los destinos, que leen Linux, Windows, macOS y Android. También escribe `appcast-<target>.xml`, el feed con el que se actualizan las copias compiladas con NSGo 0.6; pon `legacy_appcasts: false` cuando tus usuarios ya se hayan actualizado. Súbelos con los instaladores. Al reemplazar un instalador o APK se eliminan los feeds y las sumas de verificación anteriores de ese destino. Los canales de Windows comparten el instalador, así que usa un directorio de salida distinto para cada canal.
3. `-release-notes notes.md` añade [notas de versión](#notas-de-versión), que muestra el aviso de actualización.

| Plataforma | Cómo se actualiza |
| --- | --- |
| macOS | La app descarga y verifica la nueva imagen de disco, comprueba que la app que contiene está firmada por el mismo equipo y se reemplaza al salir; el menú de la app recibe Buscar actualizaciones…. Una app que no puede reemplazar, como una en una carpeta sin permiso de escritura, abre la página de la versión |
| Windows | La app descarga y verifica el nuevo instalador y lo ejecuta en silencio al reiniciarse; una copia portátil reemplaza su ejecutable |
| Linux, Android | La app descarga y verifica el paquete, y lo instala con el consentimiento del usuario |
| iOS | La App Store la actualiza |
| Web | `updater.Check` ofrece recargar una versión nueva |

### Comprobar una publicación directa

Antes de combinar los canales o subir los archivos, comprueba una sola versión `direct` sin conexión. El comando verifica las firmas de los instaladores con `updates.key`, las URL y las sumas SHA-256. También verifica la firma de `nsgo-update.yaml` y el tamaño de cada paquete. Si faltan archivos o firmas, falla la comprobación.

Con `-json`, incluso si hay opciones o ajustes del proyecto no válidos, la salida estándar incluye un informe con `passed: false` y `errors`.

```sh
nsgo publish preflight updates -target macos_universal,windows_x64 -channel direct -installers \
  -version 1.2.0 -build-number 12 -previous-build 11 -json
```

Reutiliza los valores de `nsgo build`, incluidos `-name`, `-id`, `-output` y `-release-channel` si los especificaste. Por defecto se comprueban los destinos de `build.targets` que generan appcasts. Cada destino indicado con `-target` es obligatorio salvo que el mismo comando excluya su sistema con `-skip-installers`. `skipped` enumera los destinos omitidos. La comprobación falla si no queda ninguno. Con `-previous-build` se exige un número de compilación mayor o, si no lo hay, una versión más reciente.

Usa el mismo `-phased-rollout` de la compilación para comprobar el intervalo. `-phased-rollout 0` exige una publicación inmediata para todos. `-manifest feed/nsgo-update.yaml` comprueba la versión dentro de una [fuente](#fuentes-de-varios-canales-de-versión) en lugar de en su propio manifiesto.

### Firmar paquetes compilados en otro sitio

`nsgo sign updates` escribe y firma `nsgo-update.yaml` para paquetes que no compiló `nsgo build`, como los de una compilación con Nix, con las claves de `NSGO_UPDATES_KEY`:

```sh
nsgo sign updates -o dist/nsgo-update.yaml -version 1.2.0 -build-number 12 \
  linux_x64=dist/hello.deb windows_x64:exe=dist/hello.exe
```

- Deja los paquetes en la carpeta del manifiesto: los lista con rutas relativas, así que un espejo de la carpeta lo sirve todo.
- El nombre del archivo indica el tipo de cada paquete; si no lo hace, escríbelo tras el destino: `dmg`, `zip`, `setup`, `exe`, `deb`, `pacman`, `appimage` o `apk`.
- Un manifiesto que ya esté en `-o` es la base: un destino indicado reemplaza sus paquetes, y otro manifiesto pasado como argumento añade sus destinos, como necesitan las máquinas que compilaron destinos distintos.
- `-patch-from previous/nsgo-update.yaml` indica el manifiesto de una versión anterior, junto a sus paquetes: para cada AppImage, ejecutable portátil y APK escribe un parche desde el paquete de esa versión junto al nuevo (`PAQUETE.from-VERSION.patch`) y lo lista. Sube los parches con los paquetes: una copia instalada desde ese paquete descarga solo el parche, y cualquier otra el paquete entero.
- `NSGO_UPDATES_KEY` puede contener varias claves secretas separadas por espacios, y cada una firma. Ejecutar el comando de nuevo con otra clave añade su firma, para rotar claves o pasar a una híbrida.

### Fuentes de varios canales de versión

Los canales de versión son piezas para construir: NSGo no nombra ninguno salvo el flujo predeterminado ni decide dónde se alojan. `nsgo sign feed` combina manifiestos de versión en una sola fuente firmada que lista la versión más reciente de cada canal, para mantener una fuente con todos los canales, o una por canal, en cualquier servidor:

```sh
nsgo sign feed -o feed/nsgo-update.yaml \
  dist/releases/nsgo-update.yaml=https://example.com/downloads/1.3.0-beta.1/nsgo-update.yaml
```

- Una versión del mismo canal y número de compilación sustituye a la de la fuente. Cada canal conserva su versión más reciente, o `-keep N`, y descarta las anteriores. A los usuarios solo se les ofrece la más reciente.
- Una fuente que ya exista en `-o` es la base. Cada manifiesto debe estar firmado por una clave de `NSGO_UPDATES_KEY`, que firma el resultado.
- `MANIFEST=URL` indica dónde se sirve ese manifiesto, para que sus paquetes se descarguen de allí cuando no están junto a la fuente.

Linux, Windows, macOS y Android leen la fuente `nsgo-update.yaml` bajo `updates.feed` y toman la versión más reciente del canal del usuario o del flujo predeterminado. Qué canales existen y cuál incluye a cuál lo [configura](#configurar-en-tiempo-de-ejecución) la app.

Una disposición posible en GitHub, como ejemplo: deja la fuente junto a la última versión estable, la que sirve `releases/latest/download/`, y apunta a los paquetes de las prerreleases con URL absolutas.

```sh
# Una beta publicada como prerrelease: añádela a la fuente de la última versión estable.
gh release download v1.2.0 -p nsgo-update.yaml -D feed
nsgo sign feed -o feed/nsgo-update.yaml \
  dist/releases/nsgo-update.yaml=https://github.com/OWNER/REPO/releases/download/v1.3.0-beta.1/nsgo-update.yaml
gh release upload v1.2.0 feed/nsgo-update.yaml --clobber

# Una versión estable: lleva la fuente anterior al manifiesto de la nueva versión antes de subirla.
gh release download v1.2.0 -p nsgo-update.yaml -D previous
nsgo sign feed -o dist/releases/nsgo-update.yaml \
  previous/nsgo-update.yaml=https://github.com/OWNER/REPO/releases/download/v1.2.0/nsgo-update.yaml
```

### Notas de versión

Las notas de versión son Markdown. Indica las notas predeterminadas, que muestra todo idioma sin las suyas, y luego cada traducción con su [etiqueta de idioma](../localization.md), como `zh-Hans`:

```sh
nsgo build -release-notes notes.md -release-notes zh-Hans=notes.zh-Hans.md -release-notes ja=notes.ja.md
```

- Las notas de hasta 4 KB quedan en `nsgo-update.yaml`. Las más largas van a `nsgo-update-notes-<versión>.<idioma>.md` a su lado, que el manifiesto firmado fija: súbelas con él. Las notas de cada idioma pueden ocupar hasta 64 KB.
- `nsgo sign updates` acepta el mismo `-release-notes`.
- Un feed que conserva versiones anteriores (`nsgo sign feed -keep N`) conserva sus notas, así que un usuario varias versiones atrás ve qué cambió en cada una.
- El aviso de actualización muestra las notas de cada versión desde la del usuario, como texto plano, en el idioma que muestra la app.

### Canales de versión y lanzamientos escalonados

- `-release-channel beta` ofrece una versión solo a los usuarios que se apuntaron con `updater.SetChannel(cx, "beta")`. Mantén un `feed` que combine las entradas de los canales.
- `-phased-rollout 24h` llega cada día a una séptima parte más de los usuarios; una comprobación manual la obtiene al momento.

### Espejos

Linux, Windows, macOS y Android leen `nsgo-update.yaml` y sus paquetes primero a través de `updates.mirrors`, cada uno un prefijo https puesto delante de la URL completa, como `https://mirror.example/https://github.com/OWNER/REPO/releases/latest/download/nsgo-update.yaml`, y después de la propia fuente.

- La fuente que funcionó la última vez va primero. Una comprobación da a cada fuente una parte de su tiempo, y una descarga que se detiene en una continúa en la siguiente.
- La firma del manifiesto y el SHA-256 de cada paquete deciden qué se instala, así que un espejo puede fallar pero no cambiar una actualización. Se rechaza un manifiesto más antiguo que uno que la app ya aceptó.
- `updater.SetMirrors(cx, list)` reemplaza la lista, por ejemplo con fuentes que eligió el usuario; `nil` restaura la de `nsgo.yaml`. `updater.Mirrors(cx)` la informa.
- `updatehttp.Use(client)`, de `github.com/nsgo-dev/nsgo/updater/updatehttp`, envía estas peticiones por el `*http.Client` propio de la app, como uno con el proxy del usuario. Solo entonces la app enlaza `net/http`.

### Canales

El canal decide quién actualiza la app. `-channel` sustituye a `updates.channel`:

| Canal | Para | Actualiza |
| --- | --- | --- |
| `direct` | GitHub, tu web, Homebrew y winget | La propia app |
| `store` | Tiendas de apps y Flathub | La tienda ([paquetes de tienda](stores.md)) |
| `steam` | Steam | Steam ([depots](stores.md#depots-de-steam)) |
| `none` | Distribuciones de Linux y reempaquetadores | Nada |

Nunca subas una compilación directa a una tienda. Las versiones directas también escriben un cask de Homebrew y un manifiesto de winget en `dist/releases`. Una app instalada por una tienda, Flatpak, Nix, Scoop o TestFlight deja las actualizaciones en sus manos.

### Copias en Linux

En Linux, la app mira al arrancar de dónde vino su copia y, por defecto, solo actualiza lo que publicó NSGo:

| Copia | Por defecto |
| --- | --- |
| Un AppImage en una carpeta donde el usuario puede escribir | Se reemplaza a sí mismo |
| Un paquete `.deb` o de Arch que `nsgo build` hizo para `direct` | Instala el siguiente con apt (si no, dpkg) o pacman, u ofrece la página donde ningún agente de polkit puede pedir la contraseña |
| Un ejecutable que nada instaló, o un AppImage de solo lectura | Ofrece la página de la versión |
| Cualquier otro paquete: de una distribución, un PPA o el AUR, rpm, Nix, Guix, Homebrew, Flatpak o Snap | Lo deja a su gestor de paquetes |

`nsgo build` marca sus paquetes direct en sus metadatos (`NSGo-Channel: direct`, `xdata = nsgo-channel=direct`), que un paquete reconstruido con los archivos de la versión no lleva, así que quienes empaquetan no cambian nada. Para decidir tú, define una política antes de `nsgo.Run`:

```go
updater.Configure(updater.Config{Policy: func(o updater.Origin) updater.Action {
	if o.Manager == "pacman" {
		return updater.ActionPackage // actualizar también las compilaciones del AUR
	}
	return updater.DefaultPolicy(o)
}})
```

Devuelve `ActionPackage`, `ActionReplace`, `ActionPage` o `ActionNone`: instalar el paquete, reemplazar el AppImage, ofrecer la página o dejar la copia como está.

### Copias en Windows

En Windows, una copia en la carpeta donde la instaló el instalador ejecuta el instalador de la siguiente versión, que instala en silencio y vuelve a abrir la app cuando sus manejadores `OnQuitRequest` le permiten salir; si uno cancela, la app sigue en marcha y el instalador instala cuando la app vuelve a cerrarse. `windows.portable: true` publica además el ejecutable solo, `<name>-<version>-windows-<arch>.exe`, para quienes lo ejecutan donde lo dejaron:

| Copia | Por defecto |
| --- | --- |
| Instalada por el instalador, lo ejecute el usuario o winget | Ejecuta el siguiente instalador |
| El ejecutable portátil, en una carpeta donde el usuario puede escribir | Se reemplaza a sí mismo y guarda el anterior como `<name>.exe.old` hasta el próximo inicio |
| Cualquiera de las dos, en una carpeta donde el usuario no puede escribir | Ofrece la página de la versión |
| Instalada por Scoop o un paquete MSIX, o por winget como paquete portátil | Deja las actualizaciones en sus manos |

El ejecutable portátil lleva dentro sus avisos de licencia, así que su paquete no debe contener nada más: ni recursos, ni bibliotecas, ni comandos, ni `windows.command_line`. `updater.Origin` informa del instalador como `Manager: "setup"` y de una copia portátil como `OriginPortable`, y decide la misma `Policy`. `Manager` es `"winget"` cuando el manifiesto que escribe NSGo ejecutó el instalador o winget instaló un paquete portátil, y `"Scoop"` o `"MSIX"` en sus copias. En macOS, la app que instaló un cask de Homebrew es un `OriginBundle` con `Manager: "Homebrew"`, que se reemplaza a sí mismo como cualquier otro, ya que el cask indica `auto_updates true`.

### Comprobar desde la app

- `updater.Check(cx)` comprueba ahora, como el elemento de menú; `updater.CheckInBackground(cx)` solo avisa cuando hay algo nuevo; `updater.CheckDaily(cx)` como mucho una vez al día.
- `updater.Status(cx)` sigue el estado, incluido el progreso de descarga en Linux, Windows, macOS y Android.
- `updater.SetAutomaticChecks`, `updater.SetAutomaticDownloads` y `updater.SetChannel` guardan las elecciones del usuario.
- Con las descargas automáticas, `updates.automatic_downloads`, una comprobación en segundo plano descarga una versión nueva sin preguntar: Linux, Windows y macOS la instalan al cerrar la app y Android la ofrece una vez descargada.
- `updater.CapabilityOf(cx)` dice cómo se actualiza esta copia y, en Linux, Windows y macOS, de dónde vino (`Origin`), sin petición de red.

Las compilaciones de desarrollo nunca se actualizan.

### Tu propia interfaz de actualización

`updater.Check` muestra las alertas de NSGo. Para mostrar las tuyas, usa los mismos pasos que ella:

```go
updater.Find(cx, false, func(u updater.Update) {
	if !u.Found() {
		return
	}
	// Muestra u.Version y las notas de u.Releases: cada versión desde la que se ejecuta.
	if u.Size == 0 {
		cx.OpenURL(u.Page, nil) // esta copia no puede instalarla por sí misma
		return
	}
	updater.Download(cx, u, func(err error) {
		if err == nil {
			updater.InstallOnQuit(cx) // o updater.Install(cx, nil) para reiniciar ya
		}
	})
})
```

- `true` en `Find` comprueba como las comprobaciones automáticas, despliegues por fases incluidos. También encuentra una versión que el usuario omitió en la ventana de NSGo: no avises de `updater.Status(cx).Skipped`.
- Las `Notes` de cada versión son Markdown en el idioma que muestra la app, o las predeterminadas. Las notas guardadas en un archivo junto al manifiesto tienen `Markdown` vacío hasta que `updater.LoadNotes(cx, r.Notes, func(markdown string, err error) {…})` las lee. Muéstralas con `ui.TextView{Markdown: markdown}`.
- `updater.Status(cx)` sigue la descarga (`Phase`, `Loaded`, `Total`) hasta que la actualización está lista (`PhaseReady`).
- `Install` instala ya y reinicia. `InstallOnQuit` instala cuando la app se cierra, en Linux, Windows y macOS; el instalador de Android pregunta al usuario, así que allí usa `Install`.

### Configurar en tiempo de ejecución

`updater.Configure`, antes de `nsgo.Run`, reemplaza lo que `nsgo build` toma de `updates` en `nsgo.yaml`, para apps compiladas de otra forma, como con `go build` o Nix, o que deciden al arrancar:

```go
updater.Configure(updater.Config{
	Version:  version, // como lo fija tu compilación
	Feed:     "https://example.com/downloads/nsgo-update.yaml",
	Keys:     []string{"mldsa65-ed25519:…"}, // updates.key
	Feeds:    map[string]string{"nightly": "https://example.com/nightly/nsgo-update.yaml"},
	Channels: map[string][]string{"nightly": {"beta", ""}},
	Schedule: &updater.Schedule{Checks: true, Downloads: true},
})
nsgo.Run(app)
```

- Cada campo fijado reemplaza el de `nsgo.yaml`; uno vacío lo conserva. También están `Mirrors`, `Target` y `Policy`.
- Una compilación que no hizo `nsgo build` se actualiza sola en cuanto nombra un feed; `nsgo dev` nunca comprueba.
- `Feeds` da a un canal su propio manifiesto, y `Channels` dice qué canales toma además un canal. Un canal que no nombra toma los suyos y los del flujo predeterminado.
- Linux, Windows, macOS y Android la leen.
