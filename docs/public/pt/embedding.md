---
title: Incorporação
description: Coloque um app NSGo dentro de um app iOS, tvOS, Android, desktop ou web seu.
group: Compilação e publicação
order: 88
---

A incorporação permite que um app existente passe para o NSGo uma tela de cada vez. Cada view roda sua própria cópia do app, com seu próprio estado.

## Compilar um app incorporável

Um app incorporável é um app normal, compilado com `-embed`:

```sh
nsgo build -embed -target ios examples/embedded
nsgo build -embed -target tvos examples/embedded
nsgo build -embed -target android_arm64 examples/embedded
nsgo build -target web examples/embedded
```

iOS e tvOS recebem `<Name>.xcframework` e `<Name>Resources`, o Android um `<Name>.aar` e a web uma pasta com `nsgo.json`. `examples/embed-ios`, `embed-android`, `embed-desktop` e `embed-web` mostram cada host.

## iOS e tvOS

1. Adicione o framework como biblioteca estática (não incorporada) e a pasta de recursos como referência de pasta.
2. Chame `NSGoStart()` uma vez ao iniciar.
3. Mostre uma `NSGoView`:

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

- Defina os valores de início, como `params` e `dataDirectory`, antes de a view estar em uma janela.
- O manifesto de privacidade do host declara as APIs que o NSGo usa: `CA92.1`, `C617.1` e `35F9.1` (um framework `-dynamic` leva o seu).
- Um app que usa `base/terminal` também precisa de `GhosttyVT.xcframework`, com **Embed & Sign**.

### Widgets

Para um app com `widgets` ou Atividades ao Vivo, um build de iOS também grava `<Name>Widgets`. Um target seu assina a extensão que está nele, com o seu bundle ID, a sua equipe e o seu App Group:

1. Adicione um target **Widget Extension** e apague os arquivos que o Xcode põe nele.
2. Dê a ele uma única fase **Run Script**, `"$SRCROOT/EmbeddedWidgets/copy-extension.sh"`.
3. Defina estas configurações de build:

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

4. Dê o App Group também ao target do app, e ao Info.plist dele as entradas de `App-Info.plist`.
5. Adicione `NSGoWidgetKit.xcframework` ao target do app, com **Embed & Sign**.
6. Para botões em widgets e Atividades ao Vivo, inclua os intents deles no app; se ele já tem um `AppIntentsPackage`, acrescente-os ali:

   ```swift
   import AppIntents
   import NSGoWidgetKit

   @available(iOS 17.0, *)
   struct HostIntents: AppIntentsPackage {
   	static var includedPackages: [any AppIntentsPackage.Type] { [NSGoWidgetIntents.self] }
   }
   ```

- Um toque abre o seu app com o link da entrada, em um esquema de URL seu; repasse-o com `view.send`.
- Para Mac Catalyst, ative **Mac Catalyst** e **App Sandbox** (`ENABLE_APP_SANDBOX = YES`) nos targets do app e da extensão de widgets e defina `NSGO_APP_GROUP[sdk=macosx*]` com um App Group prefixado pela equipe, como `$(DEVELOPMENT_TEAM).com.example.host` (não use `$(TeamIdentifierPrefix)`, pois o Xcode o deixa vazio em `Info.plist`). Atividades ao Vivo são exclusivas do iOS.

## Android

Adicione o AAR e mantenha as bibliotecas nativas extraídas:

```kotlin
implementation(files("libs/Embedded.aar"))

android { packaging { jniLibs { useLegacyPackaging = true } } }
```

Crie `NsgoView`s no código ou em layouts. Cada uma inicia o app quando recebe um tamanho pela primeira vez; `stop()` o encerra.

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

Repasse os resultados de atividade para cada view, e trate mudanças de configuração na atividade para os apps não reiniciarem:

```java
@Override
protected void onActivityResult(int request, int result, Intent data) {
	super.onActivityResult(request, result, data);
	for (NsgoView app : apps) app.activityResult(request, result, data);
}
```

- Para tirar a view da tela mantendo o app rodando, ligue-a a um `NsgoEngine`:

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

- Para manter o app rodando enquanto sua activity é recriada, guarde o motor em um serviço em primeiro plano. Uma view nova continua de onde a antiga se desligou; uma ligada ao lado de outra abre uma superfície própria, que `destroySurface()` encerra. Salve o `surfaceId()` de cada view com o `engineId()` do motor: uma activity recriada devolve assim a cada view sua superfície com `attachToEngine(engine, surfaceId)`. Na recriação, desligue as views antigas com `detachFromEngine()`. As views compartilham os sinais que a função do app cria antes de `nsgo.SetMainView` ([exemplo](https://github.com/nsgo-dev/nsgo/tree/main/examples/embed-android)).
- Sem nenhuma view ligada, continuam funcionando as notificações, o Now Playing, a saída PCM, os quadros de vídeo, as mudanças de rede e as câmeras e o microfone já permitidos. O que só uma activity pode fazer, como pedir uma permissão ou iniciar `microphone.RecordWAV`, falha na hora.
- `setBackgroundVideoPlaybackEnabled(true)` mantém o `core.Video` tocando em segundo plano, com seu próprio serviço `mediaPlayback`.
- Para verificar atualizações do Google Play, adicione `com.google.android.play:app-update:2.1.0` e mantenha suas classes ([regras](https://github.com/nsgo-dev/nsgo/blob/main/internal/platform/android/runtime/play-review.pro)).
- Para `mobile.asset_packs`, inclua nos settings do Gradle cada módulo que o build grava em `asset-packs/`, liste-os nos `assetPacks` do app e adicione `com.google.android.play:asset-delivery` para que os pacotes `fast-follow` sejam lidos assim que o Play os baixar ([pacotes de recursos das lojas](building/stores.md#pacotes-de-recursos-das-lojas)).
- Para sessões de login, declare o esquema de callback na atividade e repasse seus links para `view.openLink`.
- O AAR não registra `file_types`: declare seu próprio filtro `VIEW` na activity e abra os documentos no host.
- Os `widgets` do app vêm no AAR, que o build do host mescla: ele não escreve nenhum provider. Um toque num widget abre a atividade de inicialização do host com o link da entrada como dados do intent; repasse-o para `view.openLink` em `onCreate` e `onNewIntent`. Para abrir outra atividade, indique-a pelo nome completo em `<meta-data android:name="dev.oneo.nsgo.widget.activity" android:value="…" />` da aplicação; um toque a traz ao topo da sua tarefa, fechando as atividades acima dela. Um NSGo cujo runtime Android incluído é anterior aos widgets em hosts incorporados os deixa fora do AAR com um aviso.

## Desktop

Um host Go coloca o `Handle` de cada view em sua própria janela:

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

Com o host rodando em `nsgo dev`, suas views mostram as falhas de build e de renderização do app e recarregam com Command ou Control+R, como as janelas de um app.

## Web

Uma página monta o app em um elemento e atua como seu host:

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

- Sem a opção `host`, o carregador usa o módulo que `web.host` nomeia:

```yaml
web:
  host: host.js
```

- `appearance`, `locale` e `fontScale` substituem os do navegador; os setters do player os mudam depois.
- `onProgress` substitui a barra de carregamento.
- `onPanic({ message, stack, code })` recebe o pânico do app, com a linha `panic:` ou `fatal error:` do runtime e o rastro das goroutines, e `onExit(code)` a saída do seu programa Go, depois de `onPanic`. O módulo de `web.host` pode exportar qualquer um dos dois.
- O armazenamento pertence à origem da página. O app não mexe no histórico nem no título da página.

## O canal do host

`core.Host` é o contrato que todo host implementa. Os valores trafegam como JSON.

- `cx.HostParams()` lê os parâmetros de início.
- `cx.OnHostEvent` ouve os eventos que o host envia.
- `cx.CallHost` chama um handler do host e recebe a resposta; `cx.PostHost` chama sem resposta.
- `Host.HandleOpenURL` vê `cx.OpenURL` primeiro e decide se o sistema o abre.

## Componentes nativos

`core.Native` mostra uma view que o host cria:

```go
core.Native{
	Component: "host.badge",
	PropsFunc: func() map[string]any { return map[string]any{"count": count.Get()} },
	OnEvent:   func(name string, data any) { if name == "tap" { count.Set(0) } },
	Style:     core.Style{MinWidth: core.Pt(120), MinHeight: core.Pt(28)},
}
```

Registre-a com `register(component:)` no iOS, `registerComponent` no Android ou `nsgo.Component` no desktop. A web não tem.

## Configurações

`tokens` substitui cores do tema por papel, como `accent`. O host também define o idioma, o tamanho do texto, a aparência e a pasta de dados, e ouve os erros. Um panic só para o app daquela view; crie uma nova view para reiniciá-lo. `-embed` não cria janelas, menus nem ícones de bandeja: eles são do host.
