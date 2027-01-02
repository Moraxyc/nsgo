---
title: Penyematan
description: Taruh aplikasi NSGo di dalam aplikasi iOS, tvOS, Android, desktop, atau web milik Anda.
group: Build dan rilis
order: 88
---

Penyematan memungkinkan aplikasi yang sudah ada pindah ke NSGo satu layar demi satu layar. Setiap view menjalankan salinan aplikasinya sendiri, dengan state sendiri.

## Mem-build aplikasi yang bisa disematkan

Aplikasi yang bisa disematkan adalah aplikasi biasa, di-build dengan `-embed`:

```sh
nsgo build -embed -target ios examples/embedded
nsgo build -embed -target tvos examples/embedded
nsgo build -embed -target android_arm64 examples/embedded
nsgo build -target web examples/embedded
```

iOS dan tvOS mendapat `<Name>.xcframework` dan `<Name>Resources`, Android `<Name>.aar`, dan web folder berisi `nsgo.json`. `examples/embed-ios`, `embed-android`, `embed-desktop`, dan `embed-web` menunjukkan setiap host.

## iOS dan tvOS

1. Tambahkan framework sebagai pustaka statis (tidak disematkan) dan folder resource sebagai referensi folder.
2. Panggil `NSGoStart()` sekali saat peluncuran.
3. Tampilkan `NSGoView`:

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

- Atur nilai peluncuran, seperti `params` dan `dataDirectory`, sebelum view berada di jendela.
- Manifest privasi host mendeklarasikan API yang dipakai NSGo: `CA92.1`, `C617.1`, dan `35F9.1` (framework `-dynamic` membawa miliknya sendiri).
- Aplikasi yang memakai `base/terminal` juga butuh `GhosttyVT.xcframework`, dengan **Embed & Sign**.

### Widget

Untuk aplikasi dengan `widgets` atau Aktivitas Langsung, build iOS juga menulis `<Name>Widgets`. Target milik Anda menandatangani ekstensi di dalamnya, dengan bundle ID, tim, dan App Group Anda:

1. Tambahkan target **Widget Extension** dan hapus berkas yang ditaruh Xcode di dalamnya.
2. Beri satu fase **Run Script** saja, `"$SRCROOT/EmbeddedWidgets/copy-extension.sh"`.
3. Atur build setting ini:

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

4. Beri App Group itu juga pada target aplikasi, dan masukkan entri `App-Info.plist` ke Info.plist-nya.
5. Tambahkan `NSGoWidgetKit.xcframework` ke target aplikasi, dengan **Embed & Sign**.
6. Untuk tombol di widget dan Aktivitas Langsung, sertakan intent-nya dalam aplikasi; jika sudah ada `AppIntentsPackage`, tambahkan di sana:

   ```swift
   import AppIntents
   import NSGoWidgetKit

   @available(iOS 17.0, *)
   struct HostIntents: AppIntentsPackage {
   	static var includedPackages: [any AppIntentsPackage.Type] { [NSGoWidgetIntents.self] }
   }
   ```

- Ketukan membuka aplikasi Anda dengan tautan entri, dalam skema URL milik Anda; teruskan dengan `view.send`.
- Untuk Mac Catalyst, aktifkan **Mac Catalyst** dan **App Sandbox** (`ENABLE_APP_SANDBOX = YES`) pada target aplikasi dan ekstensi widget, lalu atur `NSGO_APP_GROUP[sdk=macosx*]` ke App Group berawalan tim seperti `$(DEVELOPMENT_TEAM).com.example.host` (jangan gunakan `$(TeamIdentifierPrefix)`, karena Xcode membiarkannya kosong di `Info.plist`). Live Activities hanya untuk iOS.

## Android

Tambahkan AAR dan biarkan pustaka native tetap terekstrak:

```kotlin
implementation(files("libs/Embedded.aar"))

android { packaging { jniLibs { useLegacyPackaging = true } } }
```

Buat `NsgoView` di kode atau layout. Masing-masing memulai aplikasi saat pertama kali mendapat ukuran; `stop()` mengakhirinya.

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

Teruskan hasil activity ke setiap view, dan tangani perubahan konfigurasi di activity agar aplikasi tidak dimulai ulang:

```java
@Override
protected void onActivityResult(int request, int result, Intent data) {
	super.onActivityResult(request, result, data);
	for (NsgoView app : apps) app.activityResult(request, result, data);
}
```

- Untuk melepas view dari layar sambil menjaga aplikasi tetap berjalan, pasang ke `NsgoEngine`:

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

- Agar aplikasi tetap berjalan saat activity-nya dibuat ulang, simpan engine di layanan latar depan. View baru melanjutkan dari tempat view lama dilepas; view yang dipasang di samping view lain membuka permukaannya sendiri, yang diakhiri `destroySurface()`. Simpan `surfaceId()` setiap view bersama `engineId()` milik engine: activity yang dibuat ulang mengembalikan permukaan tiap view dengan `attachToEngine(engine, surfaceId)`. Saat pembuatan ulang, lepaskan view lama dengan `detachFromEngine()`. Semua view berbagi signal yang dibuat fungsi aplikasi sebelum `nsgo.SetMainView` ([contoh](https://github.com/nsgo-dev/nsgo/tree/main/examples/embed-android)).
- Saat tidak ada view yang terpasang, notifikasi, Now Playing, keluaran PCM, frame video, perubahan jaringan, serta kamera dan mikrofon yang sudah diizinkan tetap berfungsi. Hal yang hanya bisa dilakukan activity, seperti meminta izin atau memulai `microphone.RecordWAV`, langsung gagal.
- `setBackgroundVideoPlaybackEnabled(true)` menjaga `core.Video` tetap diputar di latar belakang, dengan layanan `mediaPlayback` milik Anda.
- Untuk pemeriksaan pembaruan Google Play, tambahkan `com.google.android.play:app-update:2.1.0` dan pertahankan kelasnya ([aturan](https://github.com/nsgo-dev/nsgo/blob/main/internal/platform/android/runtime/play-review.pro)).
- Untuk `mobile.asset_packs`, sertakan setiap modul yang ditulis build di `asset-packs/` dalam settings Gradle, daftarkan di `assetPacks` aplikasi, dan tambahkan `com.google.android.play:asset-delivery` agar pack `fast-follow` terbaca begitu Play selesai mengunduhnya ([asset pack toko](building/stores.md#asset-pack-toko)).
- Untuk sesi masuk, deklarasikan skema callback di activity dan teruskan tautannya ke `view.openLink`.
- AAR tidak mendaftarkan `file_types`: deklarasikan filter `VIEW` sendiri pada activity dan buka dokumennya di host.
- `widgets` aplikasi ikut di AAR, yang digabungkan oleh build host: host tidak menulis provider. Ketukan pada widget membuka activity peluncur host dengan tautan entri sebagai data intent; teruskan ke `view.openLink` di `onCreate` dan `onNewIntent`. Untuk membuka activity lain, sebutkan nama lengkapnya di `<meta-data android:name="dev.oneo.nsgo.widget.activity" android:value="…" />` milik aplikasi; ketukan membawanya ke atas task-nya dan menutup activity di atasnya. NSGo yang runtime Android bawaannya lebih lama dari widget di host tersemat meninggalkannya dari AAR dengan peringatan.

## Desktop

Host Go menaruh `Handle` setiap view di jendelanya sendiri:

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

Jalankan host dengan `nsgo dev`, maka view-nya menampilkan kegagalan build dan render aplikasi serta memuat ulang dengan Command atau Control+R, seperti jendela aplikasi.

## Web

Halaman memasang aplikasi di sebuah elemen dan bertindak sebagai host-nya:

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

- Tanpa opsi `host`, loader memakai modul yang dinamai `web.host`:

```yaml
web:
  host: host.js
```

- `appearance`, `locale`, dan `fontScale` menggantikan milik browser; setter pemutar mengubahnya kemudian.
- `onProgress` menggantikan bilah pemuatan.
- `onPanic({ message, stack, code })` menerima panic aplikasi, dengan baris `panic:` atau `fatal error:` dari runtime dan jejak goroutine, dan `onExit(code)` menerima keluarnya program Go-nya, setelah `onPanic`. Modul `web.host` dapat mengekspor keduanya.
- Penyimpanan milik origin halaman. Aplikasi tidak menyentuh riwayat dan judul halaman.

## Kanal host

`core.Host` adalah kontrak yang diimplementasikan setiap host. Nilai dikirim sebagai JSON.

- `cx.HostParams()` membaca parameter peluncuran.
- `cx.OnHostEvent` mendengar event yang dikirim host.
- `cx.CallHost` memanggil handler host dan mendapat jawabannya; `cx.PostHost` memanggil tanpa jawaban.
- `Host.HandleOpenURL` melihat `cx.OpenURL` lebih dulu dan memutuskan apakah sistem membukanya.

## Komponen native

`core.Native` menampilkan view yang dibuat host:

```go
core.Native{
	Component: "host.badge",
	PropsFunc: func() map[string]any { return map[string]any{"count": count.Get()} },
	OnEvent:   func(name string, data any) { if name == "tap" { count.Set(0) } },
	Style:     core.Style{MinWidth: core.Pt(120), MinHeight: core.Pt(28)},
}
```

Daftarkan dengan `register(component:)` di iOS, `registerComponent` di Android, atau `nsgo.Component` di desktop. Web tidak punya.

## Pengaturan

`tokens` menimpa warna tema per peran, seperti `accent`. Host juga mengatur bahasa, ukuran teks, mode tampilan, dan folder data, serta mendengar galat. Panic hanya menghentikan aplikasi view itu; buat view baru untuk memulainya lagi. `-embed` tidak mem-build jendela, menu, atau ikon tray: semuanya milik host.
