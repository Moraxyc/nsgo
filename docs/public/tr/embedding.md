---
title: Gömme
description: Bir NSGo uygulamasını kendi iOS, tvOS, Android, masaüstü veya web uygulamanızın içine koyun.
group: Derleme ve yayınlama
order: 88
---

Gömme, mevcut bir uygulamanın NSGo'ya ekran ekran geçmesini sağlar. Her görünüm, kendi durumuyla uygulamanın kendi kopyasını çalıştırır.

## Gömülebilir bir uygulama derlemek

Gömülebilir bir uygulama, `-embed` ile derlenmiş normal bir uygulamadır:

```sh
nsgo build -embed -target ios examples/embedded
nsgo build -embed -target tvos examples/embedded
nsgo build -embed -target android_arm64 examples/embedded
nsgo build -target web examples/embedded
```

iOS ve tvOS `<Name>.xcframework` ve `<Name>Resources`, Android bir `<Name>.aar`, web ise `nsgo.json` içeren bir klasör alır. `examples/embed-ios`, `embed-android`, `embed-desktop` ve `embed-web` her ana makineyi gösterir.

## iOS ve tvOS

1. Framework'ü statik kitaplık (gömülü değil), kaynak klasörünü klasör başvurusu olarak ekleyin.
2. Açılışta bir kez `NSGoStart()` çağırın.
3. Bir `NSGoView` gösterin:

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

- `params` ve `dataDirectory` gibi başlangıç değerlerini görünüm bir pencereye girmeden önce ayarlayın.
- Ana makinenin gizlilik manifesti NSGo'nun kullandığı API'leri bildirir: `CA92.1`, `C617.1` ve `35F9.1` (bir `-dynamic` framework kendisininkini taşır).
- `base/terminal` kullanan bir uygulama ayrıca **Embed & Sign** ile `GhosttyVT.xcframework` gerektirir.

### Widget'lar

`widgets` ya da Canlı Etkinlikleri olan bir uygulama için iOS derlemesi `<Name>Widgets` klasörünü de yazar. İçindeki uzantıyı sizin bir hedefiniz, sizin paket kimliğiniz, ekibiniz ve App Group'unuzla imzalar:

1. Bir **Widget Extension** hedefi ekleyin ve Xcode'un içine koyduğu dosyaları silin.
2. Ona tek bir **Run Script** aşaması verin: `"$SRCROOT/EmbeddedWidgets/copy-extension.sh"`.
3. Şu derleme ayarlarını yapın:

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

4. App Group'u uygulama hedefine de verin ve `App-Info.plist` girdilerini onun Info.plist'ine ekleyin.
5. `NSGoWidgetKit.xcframework`'ü uygulama hedefine **Embed & Sign** ile ekleyin.
6. Widget'lardaki ve Canlı Etkinliklerdeki düğmeler için intent'lerini uygulamaya katın; uygulamanın zaten bir `AppIntentsPackage`'i varsa oraya ekleyin:

   ```swift
   import AppIntents
   import NSGoWidgetKit

   @available(iOS 17.0, *)
   struct HostIntents: AppIntentsPackage {
   	static var includedPackages: [any AppIntentsPackage.Type] { [NSGoWidgetIntents.self] }
   }
   ```

- Dokunma, uygulamanızı girdinin bağlantısıyla, sizin bir URL şemanızla açar; onu `view.send` ile iletin.
- Mac Catalyst için uygulama ve widget uzantısı hedeflerinde **Mac Catalyst** ve **App Sandbox** (`ENABLE_APP_SANDBOX = YES`) seçeneklerini etkinleştirin ve `NSGO_APP_GROUP[sdk=macosx*]` ayarını `$(DEVELOPMENT_TEAM).com.example.host` gibi ekip önekli bir App Group olarak belirleyin (`Info.plist` içinde Xcode tarafından genişletilmediği için `$(TeamIdentifierPrefix)` kullanmayın). Canlı Etkinlikler yalnızca iOS içindir.

## Android

AAR'ı ekleyin ve yerel kitaplıkları açılmış halde tutun:

```kotlin
implementation(files("libs/Embedded.aar"))

android { packaging { jniLibs { useLegacyPackaging = true } } }
```

`NsgoView`'ları kodda veya düzenlerde oluşturun. Her biri ilk boyutunu aldığında uygulamayı başlatır; `stop()` onu bitirir.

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

Etkinlik sonuçlarını her görünüme iletin ve uygulamalar yeniden başlamasın diye yapılandırma değişikliklerini etkinlikte işleyin:

```java
@Override
protected void onActivityResult(int request, int result, Intent data) {
	super.onActivityResult(request, result, data);
	for (NsgoView app : apps) app.activityResult(request, result, data);
}
```

- Uygulama çalışmaya devam ederken görünümü ekrandan almak için onu bir `NsgoEngine`'e bağlayın:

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

- Etkinliği yeniden oluşturulurken uygulamanın çalışmaya devam etmesi için motoru bir ön plan servisinde tutun. Yeni görünüm, eskisinin ayrıldığı yerden sürdürür; bir başkasının yanında bağlanan görünüm kendi yüzeyini açar ve onu `destroySurface()` sonlandırır. Her görünümün `surfaceId()` değerini motorun `engineId()` değeriyle birlikte saklayın: yeniden oluşturulan etkinlik, `attachToEngine(engine, surfaceId)` ile her görünüme kendi yüzeyini geri verir. Yeniden oluşturma sırasında eski görünümleri `detachFromEngine()` ile ayırın. Görünümler, uygulama işlevinin `nsgo.SetMainView` öncesinde oluşturduğu sinyalleri paylaşır ([örnek](https://github.com/nsgo-dev/nsgo/tree/main/examples/embed-android)).
- Bağlı görünüm yokken bildirimler, Now Playing, PCM çıkışı, video kareleri, ağ değişiklikleri ve kullanıcının önceden izin verdiği kameralar ile mikrofon çalışmaya devam eder. İzin istemek veya `microphone.RecordWAV` başlatmak gibi yalnızca bir etkinliğin yapabileceği işler hemen başarısız olur.
- `setBackgroundVideoPlaybackEnabled(true)`, kendi `mediaPlayback` servisinizle `core.Video`'nun arka planda oynamasını sürdürür.
- Google Play güncelleme denetimleri için `com.google.android.play:app-update:2.1.0` ekleyin ve sınıflarını koruyun ([kurallar](https://github.com/nsgo-dev/nsgo/blob/main/internal/platform/android/runtime/play-review.pro)).
- `mobile.asset_packs` için derlemenin `asset-packs/` içine yazdığı her modülü Gradle ayarlarına ekleyin, uygulamanın `assetPacks` listesine yazın ve `com.google.android.play:asset-delivery` ekleyin; böylece `fast-follow` paketleri Play onları indirir indirmez okunur ([mağaza varlık paketleri](building/stores.md#mağaza-varlık-paketleri)).
- Oturum açma oturumları için geri çağrı şemasını etkinlikte bildirin ve bağlantılarını `view.openLink`'e iletin.
- AAR hiçbir `file_types` kaydetmez: activity üzerinde kendi `VIEW` filtrenizi bildirin ve belgeleri ana uygulamada açın.
- Uygulamanın `widgets` öğeleri AAR içinde gelir ve ana makinenin derlemesi onları birleştirir: provider yazmaz. Bir widget'a dokunmak, girdinin bağlantısını intent verisi olarak taşıyan ana makinenin başlatıcı etkinliğini açar; onu `onCreate` ve `onNewIntent` içinde `view.openLink`'e iletin. Başka bir etkinliği açmak için tam adını uygulamanın `<meta-data android:name="dev.oneo.nsgo.widget.activity" android:value="…" />` öğesinde verin; dokunma onu görevinin en üstüne getirir ve üstündeki etkinlikleri kapatır. Paketlenmiş Android çalışma zamanı gömülü ana makinelerdeki widget'lardan eski olan bir NSGo, onları bir uyarıyla AAR'nin dışında bırakır.

## Masaüstü

Bir Go ana makinesi her görünümün `Handle`'ını kendi penceresine koyar:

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

Ana uygulama `nsgo dev` ile çalışınca görünümleri, bir uygulamanın pencereleri gibi, derleme ve çizim hatalarını gösterir ve Command ya da Control+R ile yeniden yüklenir.

## Web

Bir sayfa uygulamayı bir öğeye bağlar ve onun ana makinesi olur:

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

- `host` seçeneği olmadan yükleyici, `web.host`'un adlandırdığı modülü kullanır:

```yaml
web:
  host: host.js
```

- `appearance`, `locale` ve `fontScale` tarayıcınınkilerin yerine geçer; oynatıcının ayarlayıcıları onları sonra değiştirir.
- `onProgress` yükleme çubuğunun yerine geçer.
- `onPanic({ message, stack, code })` uygulamanın panic'ini, çalışma zamanının `panic:` ya da `fatal error:` satırı ve goroutine izleriyle alır, `onExit(code)` ise `onPanic`'ten sonra Go programının çıkışını alır. `web.host` modülü ikisini de dışa aktarabilir.
- Depolama sayfanın kökenine aittir. Uygulama sayfanın geçmişine ve başlığına dokunmaz.

## Ana makine kanalı

`core.Host`, her ana makinenin uyguladığı sözleşmedir. Değerler JSON olarak aktarılır.

- `cx.HostParams()` başlangıç parametrelerini okur.
- `cx.OnHostEvent` ana makinenin gönderdiği olayları dinler.
- `cx.CallHost` bir ana makine işleyicisini çağırır ve yanıtını alır; `cx.PostHost` yanıtsız çağırır.
- `Host.HandleOpenURL`, `cx.OpenURL`'ü önce görür ve sistemin onu açıp açmayacağına karar verir.

## Yerel bileşenler

`core.Native`, ana makinenin oluşturduğu bir görünümü gösterir:

```go
core.Native{
	Component: "host.badge",
	PropsFunc: func() map[string]any { return map[string]any{"count": count.Get()} },
	OnEvent:   func(name string, data any) { if name == "tap" { count.Set(0) } },
	Style:     core.Style{MinWidth: core.Pt(120), MinHeight: core.Pt(28)},
}
```

Onu iOS'ta `register(component:)`, Android'de `registerComponent` veya masaüstünde `nsgo.Component` ile kaydedin. Web'de yoktur.

## Ayarlar

`tokens`, tema renklerini `accent` gibi rollere göre değiştirir. Ana makine ayrıca dili, metin boyutunu, görünümü ve veri klasörünü ayarlar, hataları dinler. Bir panic yalnızca o görünümün uygulamasını durdurur; yeniden başlatmak için yeni bir görünüm oluşturun. `-embed` pencere, menü veya tepsi simgesi oluşturmaz: bunlar ana makineye aittir.
