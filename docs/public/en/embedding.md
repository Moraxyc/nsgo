---
title: Embedding
description: Put an NSGo app inside an iOS, tvOS, Android, desktop or web app of your own.
group: Build and release
order: 88
---

Embedding lets an existing app move over to NSGo one screen at a time. Each view runs its own copy of the app, with its own state.

## Build an embeddable app

An embeddable app is a normal app, built with `-embed`:

```sh
nsgo build -embed -target ios examples/embedded
nsgo build -embed -target tvos examples/embedded
nsgo build -embed -target android_arm64 examples/embedded
nsgo build -target web examples/embedded
```

iOS and tvOS get `<Name>.xcframework` and `<Name>Resources`, Android an `<Name>.aar`, and the web a folder with `nsgo.json`. `examples/embed-ios`, `embed-android`, `embed-desktop` and `embed-web` show each host.

## iOS and tvOS

1. Add the framework as a static library (not embedded) and the resources folder as a folder reference.
2. Call `NSGoStart()` once at launch.
3. Show an `NSGoView`:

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
view.onStopped = { reason in replace(view) } // see "When the app stops"
view.register(component: "host.badge") { context in Badge(context) }
```

- Set launch values, such as `params` and `dataDirectory`, before the view is in a window.
- The host's privacy manifest declares the APIs NSGo uses: `CA92.1`, `C617.1` and `35F9.1` (a `-dynamic` framework carries its own).
- An app whose Go code links a C library passes it as cgo does, `CGO_LDFLAGS="-L<dir> -l<library>"`. `-slices` builds only the slices that library has: `device`, `simulator` or `catalyst`, optionally with an architecture (`-slices device,simulator/arm64`).
- A process holds one Go runtime. A host that already links a Go archive imports that archive's exporting package from the app's main package instead, so `NSGoStart` and its own exports come from this one framework.
- An app using `base/terminal` also needs `GhosttyVT.xcframework`, with **Embed & Sign**.

### Widgets

For an app with `widgets` or Live Activities, an iOS build also writes `<Name>Widgets`. A target of yours signs the extension in it, with your bundle ID, team and App Group:

1. Add a **Widget Extension** target and delete the files Xcode puts in it.
2. Give it one **Run Script** phase, `"$SRCROOT/EmbeddedWidgets/copy-extension.sh"`.
3. Set these build settings:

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

4. Give the app target the App Group too, and the entries of `App-Info.plist` in its Info.plist.
5. Add `NSGoWidgetKit.xcframework` to the app target, with **Embed & Sign**.
6. For buttons in widgets and Live Activities, include their intents in the app; an app with an `AppIntentsPackage` adds them to it:

   ```swift
   import AppIntents
   import NSGoWidgetKit

   @available(iOS 17.0, *)
   struct HostIntents: AppIntentsPackage {
   	static var includedPackages: [any AppIntentsPackage.Type] { [NSGoWidgetIntents.self] }
   }
   ```

- A tap opens your app with the entry's link, in a URL scheme of yours; pass it on with `view.send`.
- For Mac Catalyst, enable **Mac Catalyst** and **App Sandbox** (`ENABLE_APP_SANDBOX = YES`) on the app and widget extension targets, and set `NSGO_APP_GROUP[sdk=macosx*]` to a team-prefixed App Group such as `$(DEVELOPMENT_TEAM).com.example.host` (do not use `$(TeamIdentifierPrefix)`, which Xcode leaves empty in `Info.plist`). Live Activities are iOS-only.

## Android

Add the AAR and keep native libraries extracted:

```kotlin
implementation(files("libs/Embedded.aar"))

android { packaging { jniLibs { useLegacyPackaging = true } } }
```

Make `NsgoView`s in code or layouts. Each starts the app as it first gets a size; `stop()` ends it.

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
app.setStoppedListener(reason -> replace(app)); // see "When the app stops"
app.registerComponent("host.badge", Badge::new);
```

Forward activity results to every view, and handle configuration changes in the activity so apps do not restart:

```java
@Override
protected void onActivityResult(int request, int result, Intent data) {
	super.onActivityResult(request, result, data);
	for (NsgoView app : apps) app.activityResult(request, result, data);
}
```

The pickers of photos, files and folders answer through it. Without it a web page's file input acts as if the user canceled.

- To take the view off screen but keep the app running, attach it to an `NsgoEngine`:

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

- To keep the app running while its activity is recreated, hold the engine in a foreground service. A new view takes over where the old one detached; one attached beside another opens a surface of its own, which `destroySurface()` ends. To give every view of a recreated activity its own surface back, save each `surfaceId()` with the engine's `engineId()`, leave the old views with `detachFromEngine()` and call `attachToEngine(engine, surfaceId)`. The views share the signals the app's function makes before `nsgo.SetMainView` ([example](https://github.com/nsgo-dev/nsgo/tree/main/examples/embed-android)).
- While no view is attached, notifications, Now Playing, PCM output, video frames, network changes, and the cameras and microphone the user already allowed still work. What only an activity can do, such as asking for a permission or starting `microphone.RecordWAV`, fails at once.
- `setBackgroundVideoPlaybackEnabled(true)` keeps `core.Video` playing in the background, with your own `mediaPlayback` service.
- `setBackgroundAudioPlaybackEnabled(true)` lets `audio.Player` start and continue playing out of its window. Retain the same view and engine in your `mediaPlayback` service. Explicit `detachFromEngine` pauses the players.
- For Google Play Billing in-app purchases, add `com.android.billingclient:billing` in Gradle, implement `dev.oneo.nsgo.NsgoBillingBridge`, and register it with `engine.setBillingBridge(bridge)` or `app.setBillingBridge(bridge)` ([in-app purchases](accounts.md#in-app-purchases)).
- For Google Play update checks, add `com.google.android.play:app-update:2.1.0` and keep its classes ([rules](https://github.com/nsgo-dev/nsgo/blob/main/internal/platform/android/runtime/play-review.pro)).
- For `mobile.asset_packs`, include each module the build writes in `asset-packs/` in Gradle's settings, list them in the app's `assetPacks`, and add `com.google.android.play:asset-delivery` so `fast-follow` packs read once Play downloads them ([store asset packs](building/stores.md#store-asset-packs)).
- For sign-in sessions, declare the callback scheme on the activity and forward its links to `view.openLink`.
- The AAR registers no `file_types`: declare your own `VIEW` filter on the activity and open the documents in the host.
- The app's `widgets` come in the AAR, which the host's build merges: it writes no provider. A tap on a widget opens the host's launcher activity with the entry's link as the intent's data; pass it to `view.openLink` in `onCreate` and `onNewIntent`. To open another activity, name it, fully qualified, in the application's `<meta-data android:name="dev.oneo.nsgo.widget.activity" android:value="…" />`; a tap brings it to the top of its task, closing the activities above it. An NSGo whose bundled Android runtime predates widgets in embedded hosts leaves them out of the AAR with a warning.

## Desktop

A Go host puts each view's `Handle` in its own window:

```go
channel := core.NewHost()
channel.SetParams(map[string]any{"user": "Ada"})
channel.Handle("time", func(c *core.HostCall) { c.Resolve(time.Now().Format("15:04:05")) })
channel.HandleOpenURL(func(url string, answer func(bool)) {
	answer(strings.HasPrefix(url, "https://example.com/orders/"))
})

var view *nsgo.View
view = nsgo.NewView(app.Root, nsgo.HostChannel(channel), nsgo.DataDir(dataDir),
	nsgo.OnError(func(err error) { log.Print(err) }),
	nsgo.OnStopped(func(reason error) { replace(view) })) // see "When the app stops"
defer view.Close()

view.SetTokens(core.Tokens{Values: map[string]string{"accent": "#cf222e"}})
view.SetLocale("de-CH")
view.SetFontScale(1.3)
view.SetAppearance(core.AppearanceDark)
handle := view.Handle() // an NSView, GtkWidget or child window
```

Run the host with `nsgo dev` and its views show the app's build and render failures and reload with Command or Control+R, as an app's windows do.

## Web

A page mounts the app in an element and acts as its host:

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
// When removing the app:
player.unmount();
</script>
```

- Without a `host` option, the loader uses the module `web.host` names:

```yaml
web:
  host: host.js
```

- `appearance`, `locale` and `fontScale` replace the browser's; the player's setters change them later.
- `onProgress` replaces the loading bar.
- `onPanic({ message, stack, code })` hears the app panic, with the runtime's `panic:` or `fatal error:` line and the goroutine trace, and `onExit(code)` hears its Go program exit, after `onPanic`. The `web.host` module can export either.
- `player.unmount()` stops the app, releases its listeners, observers, timers and storage handles, removes its realm iframe, and deletes its loader globals.
- Storage belongs to the page's origin. The app leaves the page's history and title alone.

## The host channel

`core.Host` is the contract every host implements. Values cross as JSON.

- `cx.HostParams()` reads launch parameters.
- `cx.OnHostEvent` hears events the host sends.
- `cx.CallHost` calls a host handler and gets its answer; `cx.PostHost` calls without one.
- `Host.HandleOpenURL` sees `cx.OpenURL` first and decides whether the system opens it.

## Native components

`core.Native` shows a view the host makes:

```go
core.Native{
	Component: "host.badge",
	PropsFunc: func() map[string]any { return map[string]any{"count": count.Get()} },
	OnEvent:   func(name string, data any) { if name == "tap" { count.Set(0) } },
	Style:     core.Style{MinWidth: core.Pt(120), MinHeight: core.Pt(28)},
}
```

Register it with `register(component:)` on iOS, `registerComponent` on Android or `nsgo.Component` on desktop. The web has none.

## When the app stops

On iOS, tvOS and Android a view tells its host of two things on the main thread, and `nsgo.NewView` gives a desktop host the same two callbacks:

- `onError` / `setErrorListener` / `nsgo.OnError` hears every failure the app does not catch. The app outlives most of them, such as a panic in an event handler, so keep the view.
- `onStopped` / `setStoppedListener` / `nsgo.OnStopped` hears once that the app has stopped by itself and the view will not draw again: it failed to start, its engine failed, or its Android process ended, as when the system reclaims memory. The reason is null when none is known.

Show a new view in place of the stopped one:

```swift
func show(in parent: UIView) {
	let view = NSGoView(frame: parent.bounds)
	view.onStopped = { [weak self, weak view] _ in
		view?.removeFromSuperview()
		self?.show(in: parent)
	}
	parent.addSubview(view)
}
```

```java
void show(ViewGroup parent) {
	NsgoView app = new NsgoView(parent.getContext());
	app.setStoppedListener(reason -> {
		app.stop();
		parent.removeView(app);
		show(parent);
	});
	parent.addView(app);
}
```

- An app that cannot start stops again at once, so limit how often you replace it.
- With an `NsgoEngine` of your own, call `engine.destroy()` and give the new view a new engine. A detached view hears nothing: check `engine.isAlive()` before attaching it again.
- Stopping or releasing the view, or destroying its engine, calls neither.

## Settings

`tokens` overrides theme colors by role, such as `accent`. The host also sets the language, text size, appearance and data folder, and hears errors. A failure in one view's app leaves the others running. `-embed` builds no windows, menus or tray icons: those are the host's.
