---
title: Встраивание
description: Помещайте приложение NSGo в своё приложение для iOS, tvOS, Android, компьютера или веба.
group: Сборка и выпуск
order: 88
---

Встраивание позволяет существующему приложению переходить на NSGo по одному экрану за раз. Каждое представление запускает свою копию приложения со своим состоянием.

## Собрать встраиваемое приложение

Встраиваемое приложение — обычное приложение, собранное с `-embed`:

```sh
nsgo build -embed -target ios examples/embedded
nsgo build -embed -target tvos examples/embedded
nsgo build -embed -target android_arm64 examples/embedded
nsgo build -target web examples/embedded
```

iOS и tvOS получают `<Name>.xcframework` и `<Name>Resources`, Android — `<Name>.aar`, а веб — папку с `nsgo.json`. `examples/embed-ios`, `embed-android`, `embed-desktop` и `embed-web` показывают каждый хост.

## iOS и tvOS

1. Добавьте framework как статическую библиотеку (без встраивания), а папку ресурсов — как ссылку на папку.
2. Вызовите `NSGoStart()` один раз при запуске.
3. Покажите `NSGoView`:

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

- Задавайте стартовые значения, такие как `params` и `dataDirectory`, до того как представление окажется в окне.
- Манифест конфиденциальности хоста объявляет API, которые использует NSGo: `CA92.1`, `C617.1` и `35F9.1` (framework с `-dynamic` несёт свой).
- Приложению с `base/terminal` также нужен `GhosttyVT.xcframework` с **Embed & Sign**.

### Виджеты

Для приложения с `widgets` или Live Activities сборка iOS пишет ещё и `<Name>Widgets`. Расширение из неё подписывает ваша цель, с вашими bundle ID, командой и App Group:

1. Добавьте цель **Widget Extension** и удалите файлы, которые Xcode в неё положил.
2. Дайте ей одну фазу **Run Script**: `"$SRCROOT/EmbeddedWidgets/copy-extension.sh"`.
3. Задайте эти настройки сборки:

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

4. Дайте App Group и цели приложения, а в её Info.plist внесите записи из `App-Info.plist`.
5. Добавьте `NSGoWidgetKit.xcframework` в цель приложения с **Embed & Sign**.
6. Для кнопок в виджетах и Live Activities включите их интенты в приложение; если в нём уже есть `AppIntentsPackage`, добавьте их туда:

   ```swift
   import AppIntents
   import NSGoWidgetKit

   @available(iOS 17.0, *)
   struct HostIntents: AppIntentsPackage {
   	static var includedPackages: [any AppIntentsPackage.Type] { [NSGoWidgetIntents.self] }
   }
   ```

- Нажатие открывает ваше приложение по ссылке записи, в вашей схеме URL; передайте её через `view.send`.
- Для Mac Catalyst включите **Mac Catalyst** и **App Sandbox** (`ENABLE_APP_SANDBOX = YES`) в целях приложения и расширения виджетов и задайте `NSGO_APP_GROUP[sdk=macosx*]` с префиксом команды, например `$(DEVELOPMENT_TEAM).com.example.host` (не используйте `$(TeamIdentifierPrefix)`, который Xcode оставляет пустым в `Info.plist`). Live Activities доступны только на iOS.

## Android

Добавьте AAR и оставьте нативные библиотеки распакованными:

```kotlin
implementation(files("libs/Embedded.aar"))

android { packaging { jniLibs { useLegacyPackaging = true } } }
```

Создавайте `NsgoView` в коде или разметке. Каждое запускает приложение, когда впервые получает размер; `stop()` завершает его.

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

Передавайте результаты activity каждому представлению и обрабатывайте изменения конфигурации в activity, чтобы приложения не перезапускались:

```java
@Override
protected void onActivityResult(int request, int result, Intent data) {
	super.onActivityResult(request, result, data);
	for (NsgoView app : apps) app.activityResult(request, result, data);
}
```

- Чтобы убрать представление с экрана, оставив приложение работать, привяжите его к `NsgoEngine`:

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

- Чтобы приложение работало, пока его activity пересоздаётся, держите движок в сервисе переднего плана. Новое представление продолжает с места, где отвязалось прежнее; привязанное рядом с другим открывает собственную поверхность, которую завершает `destroySurface()`. Сохраните `surfaceId()` каждого представления вместе с `engineId()` движка: пересозданная activity вернёт каждому его поверхность вызовом `attachToEngine(engine, surfaceId)`. При пересоздании отвязывайте прежние представления через `detachFromEngine()`. Представления разделяют сигналы, которые функция приложения создаёт до `nsgo.SetMainView` ([пример](https://github.com/nsgo-dev/nsgo/tree/main/examples/embed-android)).
- Пока ни одно представление не привязано, работают уведомления, Now Playing, вывод PCM, кадры видео, изменения сети, а также уже разрешённые камеры и микрофон. То, что может только activity, например запрос разрешения или запуск `microphone.RecordWAV`, сразу завершается ошибкой.
- `setBackgroundVideoPlaybackEnabled(true)` оставляет `core.Video` играть в фоне с вашим собственным сервисом `mediaPlayback`.
- Для проверки обновлений Google Play добавьте `com.google.android.play:app-update:2.1.0` и сохраните его классы ([правила](https://github.com/nsgo-dev/nsgo/blob/main/internal/platform/android/runtime/play-review.pro)).
- Для `mobile.asset_packs` подключите в settings Gradle каждый модуль, который сборка пишет в `asset-packs/`, перечислите их в `assetPacks` приложения и добавьте `com.google.android.play:asset-delivery`, чтобы пакеты `fast-follow` читались, как только Play их скачает ([пакеты ресурсов в магазинах](building/stores.md#пакеты-ресурсов-в-магазинах)).
- Для сессий входа объявите схему callback у activity и передавайте её ссылки в `view.openLink`.
- AAR не регистрирует `file_types`: объявите в activity собственный фильтр `VIEW` и открывайте документы в хосте.
- `widgets` приложения приходят в AAR, который сборка хоста сливает: провайдер писать не нужно. Нажатие на виджет открывает launcher-activity хоста со ссылкой записи в данных intent; передайте её в `view.openLink` в `onCreate` и `onNewIntent`. Чтобы открывалась другая activity, укажите её полное имя в `<meta-data android:name="dev.oneo.nsgo.widget.activity" android:value="…" />` приложения; нажатие поднимает её на вершину задачи и закрывает activity над ней. NSGo, чей встроенный Android-рантайм старше виджетов во встраивающих хостах, оставляет их вне AAR с предупреждением.

## Компьютеры

Хост на Go помещает `Handle` каждого представления в своё окно:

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

Если хост запущен через `nsgo dev`, его представления показывают ошибки сборки и отрисовки приложения и перезагружаются по Command или Control+R, как окна приложения.

## Web

Страница монтирует приложение в элемент и служит его хостом:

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

- Без параметра `host` загрузчик использует модуль, указанный в `web.host`:

```yaml
web:
  host: host.js
```

- `appearance`, `locale` и `fontScale` заменяют браузерные; сеттеры плеера меняют их позже.
- `onProgress` заменяет полосу загрузки.
- `onPanic({ message, stack, code })` узнаёт о панике приложения, со строкой `panic:` или `fatal error:` среды выполнения и трассировкой горутин, а `onExit(code)` о завершении его программы на Go, после `onPanic`. Модуль `web.host` может экспортировать любой из них.
- Хранилище принадлежит источнику страницы. Приложение не трогает историю и заголовок страницы.

## Канал хоста

`core.Host` — контракт, который реализует каждый хост. Значения передаются в JSON.

- `cx.HostParams()` читает стартовые параметры.
- `cx.OnHostEvent` слышит события, которые шлёт хост.
- `cx.CallHost` вызывает обработчик хоста и получает ответ; `cx.PostHost` вызывает без ответа.
- `Host.HandleOpenURL` первым видит `cx.OpenURL` и решает, откроет ли его система.

## Нативные компоненты

`core.Native` показывает представление, которое создаёт хост:

```go
core.Native{
	Component: "host.badge",
	PropsFunc: func() map[string]any { return map[string]any{"count": count.Get()} },
	OnEvent:   func(name string, data any) { if name == "tap" { count.Set(0) } },
	Style:     core.Style{MinWidth: core.Pt(120), MinHeight: core.Pt(28)},
}
```

Регистрируйте его через `register(component:)` на iOS, `registerComponent` на Android или `nsgo.Component` на компьютере. В вебе их нет.

## Настройки

`tokens` переопределяет цвета темы по ролям, например `accent`. Хост также задаёт язык, размер текста, вид и папку данных и слышит ошибки. Panic останавливает только приложение этого представления; создайте новое представление, чтобы перезапустить его. `-embed` не создаёт окон, меню и значков в трее: они принадлежат хосту.
