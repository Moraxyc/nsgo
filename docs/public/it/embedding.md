---
title: Incorporamento
description: Metti un'app NSGo dentro una tua app iOS, tvOS, Android, desktop o web.
group: Compilazione e rilascio
order: 88
---

L'incorporamento permette a un'app esistente di passare a NSGo una schermata alla volta. Ogni vista esegue la propria copia dell'app, con il proprio stato.

## Compilare un'app incorporabile

Un'app incorporabile è un'app normale, compilata con `-embed`:

```sh
nsgo build -embed -target ios examples/embedded
nsgo build -embed -target tvos examples/embedded
nsgo build -embed -target android_arm64 examples/embedded
nsgo build -target web examples/embedded
```

iOS e tvOS ricevono `<Name>.xcframework` e `<Name>Resources`, Android un `<Name>.aar` e il web una cartella con `nsgo.json`. `examples/embed-ios`, `embed-android`, `embed-desktop` ed `embed-web` mostrano ogni host.

## iOS e tvOS

1. Aggiungi il framework come libreria statica (non incorporata) e la cartella delle risorse come riferimento di cartella.
2. Chiama `NSGoStart()` una volta all'avvio.
3. Mostra una `NSGoView`:

```swift
import Embedded
import UIKit

@main
final class AppDelegate: UIResponder, UIApplicationDelegate {
	func application(_ app: UIApplication, didFinishLaunchingWithOptions: [UIApplication.LaunchOptionsKey: Any]?) -> Bool {
		NSGoStart()
		return true
	}
}

let view = NSGoView(frame: .zero)
view.params = ["user": "Ada"]              // cx.HostParams()
view.dataDirectory = documents.path        // where storage lives
view.localeIdentifier = "de-CH"            // in place of the system's
view.setFontScale(1.3)
view.overrideUserInterfaceStyle = .dark
view.tokens = ["accent": "#cf222e"]        // over the app's theme
view.handle("time") { _, reply in reply(Date().description, nil) }
view.send("message", ["text": "Hello"])    // cx.OnHostEvent("message", …)
view.onOpenURL = { url in router.open(url) }
view.onError = { message in log(message) }
view.register(component: "host.badge") { context in Badge(context) }
```

- Imposta i valori di avvio, come `params` e `dataDirectory`, prima che la vista sia in una finestra.
- Il manifest della privacy dell'host dichiara le API che usa NSGo: `CA92.1`, `C617.1` e `35F9.1` (un framework `-dynamic` porta il suo).
- Un'app che usa `base/terminal` richiede anche `GhosttyVT.xcframework`, con **Embed & Sign**.

### Widget

Per un'app con `widgets` o Attività in tempo reale, una build iOS scrive anche `<Name>Widgets`. Un tuo target firma l'estensione che contiene, con il tuo bundle ID, il tuo team e il tuo App Group:

1. Aggiungi un target **Widget Extension** ed elimina i file che Xcode vi inserisce.
2. Dagli una sola fase **Run Script**, `"$SRCROOT/EmbeddedWidgets/copy-extension.sh"`.
3. Imposta queste build setting:

   ```
   // The project
   NSGO_APP_GROUP = group.com.example.host
   NSGO_APP_GROUP[sdk=macosx*] = $(DEVELOPMENT_TEAM).com.example.host  // Mac Catalyst

   // The widget extension target
   INFOPLIST_FILE = EmbeddedWidgets/Widgets-Info.plist
   CODE_SIGN_ENTITLEMENTS = EmbeddedWidgets/Widgets.entitlements
   ENABLE_APP_SANDBOX = YES
   ENTITLEMENTS_DESTINATION = Signature
   CODE_SIGN_INJECT_BASE_ENTITLEMENTS[sdk=iphonesimulator*] = NO
   ENABLE_USER_SCRIPT_SANDBOXING = NO
   ```

4. Dai l'App Group anche al target dell'app, e al suo Info.plist le voci di `App-Info.plist`.
5. Aggiungi `NSGoWidgetKit.xcframework` al target dell'app, con **Embed & Sign**.
6. Per i pulsanti nei widget e nelle Attività in tempo reale, includi i loro intent nell'app; se ha già un `AppIntentsPackage`, aggiungili lì:

   ```swift
   import AppIntents
   import NSGoWidgetKit

   @available(iOS 17.0, *)
   struct HostIntents: AppIntentsPackage {
   	static var includedPackages: [any AppIntentsPackage.Type] { [NSGoWidgetIntents.self] }
   }
   ```

- Un tocco apre la tua app con il link della voce, in uno schema URL tuo; passalo con `view.send`.
- Per Mac Catalyst, abilita **Mac Catalyst** e **App Sandbox** (`ENABLE_APP_SANDBOX = YES`) nei target dell'app e dell'estensione widget, e imposta `NSGO_APP_GROUP[sdk=macosx*]` su un App Group con prefisso del team come `$(DEVELOPMENT_TEAM).com.example.host` (non usare `$(TeamIdentifierPrefix)`, che Xcode lascia vuoto in `Info.plist`). Le Attività in tempo reale sono solo per iOS.

## Android

Aggiungi l'AAR e tieni estratte le librerie native:

```kotlin
implementation(files("libs/Embedded.aar"))

android { packaging { jniLibs { useLegacyPackaging = true } } }
```

Crea le `NsgoView` nel codice o nei layout. Ognuna avvia l'app quando riceve per la prima volta una dimensione; `stop()` la termina.

```java
NsgoView app = new NsgoView(context);
app.setParams(Map.of("user", "Ada"));
app.setStorageDirectory(dir);
app.setLocale(Locale.forLanguageTag("de-CH"));
app.setFontScale(1.3f);
app.setAppearance(NsgoView.APPEARANCE_DARK);
app.setTokens(Map.of("accent", "#cf222e"), null);
app.handle("time", (data, reply) -> reply.resolve(now()));
app.handle("tapped", (data, reply) -> status.setText("tapped " + ((Map<?, ?>) data).get("count")));
app.setOpenUrlHandler(url -> router.open(url));
app.setErrorListener(message -> log(message));
app.registerComponent("host.badge", Badge::new);
```

Inoltra i risultati delle activity a ogni vista, e gestisci i cambi di configurazione nell'activity perché le app non si riavviino:

```java
@Override
protected void onActivityResult(int request, int result, Intent data) {
	super.onActivityResult(request, result, data);
	for (NsgoView app : apps) app.activityResult(request, result, data);
}
```

- Per togliere la vista dallo schermo mantenendo l'app in esecuzione, collegala a un `NsgoEngine`:

```java
NsgoEngine engine = new NsgoEngine(context.getApplicationContext());
app.attachToEngine(engine);
// Before taking the view off screen:
app.detachFromEngine();
// Reuse the same view later:
app.attachToEngine(engine);
// When the host ends the app:
engine.destroy();
```

- Per tenere l'app in esecuzione mentre la sua activity viene ricreata, conserva il motore in un servizio in primo piano. Una nuova vista riprende da dove la precedente si è scollegata; una collegata accanto a un'altra apre una superficie propria, che `destroySurface()` termina. Salva il `surfaceId()` di ogni vista insieme all'`engineId()` del motore: un'activity ricreata restituisce così a ogni vista la sua superficie con `attachToEngine(engine, surfaceId)`. Durante la ricreazione, scollega le vecchie viste con `detachFromEngine()`. Le viste condividono i segnali che la funzione dell'app crea prima di `nsgo.SetMainView` ([esempio](https://github.com/nsgo-dev/nsgo/tree/main/examples/embed-android)).
- Senza viste collegate continuano a funzionare notifiche, Now Playing, uscita PCM, fotogrammi video, cambi di rete e le fotocamere e il microfono già consentiti. Ciò che può fare solo un'activity, come chiedere un permesso o avviare `microphone.RecordWAV`, fallisce subito.
- `setBackgroundVideoPlaybackEnabled(true)` mantiene `core.Video` in riproduzione in background, con un tuo servizio `mediaPlayback`.
- Per verificare gli aggiornamenti di Google Play, aggiungi `com.google.android.play:app-update:2.1.0` e conservane le classi ([regole](https://github.com/nsgo-dev/nsgo/blob/main/internal/platform/android/runtime/play-review.pro)).
- Per `mobile.asset_packs`, includi nei settings di Gradle ogni modulo che la build scrive in `asset-packs/`, elencali negli `assetPacks` dell'app e aggiungi `com.google.android.play:asset-delivery` perché i pacchetti `fast-follow` si leggano appena Play li ha scaricati ([pacchetti di risorse degli store](building/stores.md#pacchetti-di-risorse-degli-store)).
- Per le sessioni di accesso, dichiara lo schema di callback sull'activity e inoltra i suoi link a `view.openLink`.
- L'AAR non registra `file_types`: dichiara un tuo filtro `VIEW` sull'activity e apri i documenti nell'host.
- I `widgets` dell'app arrivano nell'AAR, che la build dell'host unisce: non scrive alcun provider. Un tocco su un widget apre l'activity di avvio dell'host con il link della voce come dati dell'intent; passalo a `view.openLink` in `onCreate` e `onNewIntent`. Per aprire un'altra activity, indicala con il nome completo in `<meta-data android:name="dev.oneo.nsgo.widget.activity" android:value="…" />` dell'applicazione; un tocco la porta in cima al suo task chiudendo le activity sopra. Un NSGo il cui runtime Android incluso precede i widget negli host incorporati li lascia fuori dall'AAR con un avviso.

## Desktop

Un host Go mette l'`Handle` di ogni vista in una sua finestra:

```go
channel := core.NewHost()
channel.SetParams(map[string]any{"user": "Ada"})
channel.Handle("time", func(c *core.HostCall) { c.Resolve(time.Now().Format("15:04:05")) })
channel.HandleOpenURL(func(url string, answer func(bool)) {
	answer(strings.HasPrefix(url, "https://example.com/orders/"))
})

view := nsgo.NewView(app.Root, nsgo.HostChannel(channel), nsgo.DataDir(dataDir))
defer view.Close()

view.SetTokens(core.Tokens{Values: map[string]string{"accent": "#cf222e"}})
view.SetLocale("de-CH")
view.SetFontScale(1.3)
view.SetAppearance(core.AppearanceDark)
handle := view.Handle() // an NSView, GtkWidget or child window
```

Se l'host gira con `nsgo dev`, le sue viste mostrano gli errori di build e di rendering dell'app e si ricaricano con Command o Control+R, come le finestre di un'app.

## Web

Una pagina monta l'app in un elemento e ne fa da host:

```html
<div id="app"></div>
<script type="module">
const url = new URL("./Embedded-0.1.0-web/nsgo.json", location.href);
const config = await (await fetch(url)).json();
const { mount } = await import(new URL(config.loader, url));

const player = await mount(document.getElementById("app"), url.href, {
	config,
	params: { user: "Ada" },
	host: {
		call(name) {
			if (name === "time") return new Date().toLocaleTimeString();
			throw new Error(`no host function ${name}`);
		},
		post(name, data) { console.log(name, data); },
		openURL(url) { return url.startsWith("https://example.com/orders/"); },
	},
});
player.hostEvent("message", { text: "Hello from the page" });
</script>
```

- Senza l'opzione `host`, il loader usa il modulo indicato da `web.host`:

```yaml
web:
  host: host.js
```

- `appearance`, `locale` e `fontScale` sostituiscono quelli del browser; i setter del player li cambiano in seguito.
- `onProgress` sostituisce la barra di caricamento.
- `onPanic({ message, stack, code })` riceve il panic dell'app, con la riga `panic:` o `fatal error:` del runtime e la traccia delle goroutine, e `onExit(code)` l'uscita del suo programma Go, dopo `onPanic`. Il modulo di `web.host` può esportare l'uno o l'altro.
- L'archiviazione appartiene all'origine della pagina. L'app non tocca la cronologia né il titolo della pagina.

## Il canale dell'host

`core.Host` è il contratto che ogni host implementa. I valori passano come JSON.

- `cx.HostParams()` legge i parametri di avvio.
- `cx.OnHostEvent` ascolta gli eventi che invia l'host.
- `cx.CallHost` chiama un gestore dell'host e riceve la risposta; `cx.PostHost` chiama senza risposta.
- `Host.HandleOpenURL` vede per primo `cx.OpenURL` e decide se lo apre il sistema.

## Componenti nativi

`core.Native` mostra una vista che crea l'host:

```go
core.Native{
	Component: "host.badge",
	PropsFunc: func() map[string]any { return map[string]any{"count": count.Get()} },
	OnEvent:   func(name string, data any) { if name == "tap" { count.Set(0) } },
	Style:     core.Style{MinWidth: core.Pt(120), MinHeight: core.Pt(28)},
}
```

Registrala con `register(component:)` su iOS, `registerComponent` su Android o `nsgo.Component` su desktop. Il web non ne ha.

## Impostazioni

`tokens` sostituisce i colori del tema per ruolo, come `accent`. L'host imposta anche lingua, dimensione del testo, aspetto e cartella dati, e ascolta gli errori. Un panic ferma solo l'app di quella vista; crea una nuova vista per riavviarla. `-embed` non crea finestre, menu né icone nella barra di sistema: sono dell'host.
