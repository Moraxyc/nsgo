# Embedding an NSGo app in an Android app

An Android app of its own that embeds the NSGo app in `examples/embedded`, with two launcher
activities:

| Activity | Shows |
| --- | --- |
| `MainActivity` | The app twice, each `NsgoView` a process of the app of its own, which ends with the activity |
| `SharedEngineActivity` | The one app whose `NsgoEngine` the foreground service `EngineService` holds, however often the activity is recreated, in one view or several ([sharing an engine](#sharing-an-engine)) |

To run it, build the app as a library and then the host, with Gradle 8.13 or later, a JDK 17 or
later and `ANDROID_HOME`:

```sh
go tool nsgo build -embed -target android_arm64 examples/embedded
mkdir -p examples/embed-android/libs
cp examples/embedded/dist/Embedded-0.1.0-android_arm64/Embedded.aar examples/embed-android/libs/
gradle -p examples/embed-android installDebug
```

In an app of your own:

1. Build the app as a library: `go tool nsgo build -embed -target android_arm64 examples/embedded`
   (`android_x64` for the emulator, which needs an NDK). `Embedded.aar` holds NSGo's Java
   runtime (`dev.oneo.nsgo`), the app as `libnsgo.so` and its resources as assets.
2. Add it to the app module: `implementation(files("libs/Embedded.aar"))`. The runtime starts the
   app from the native library directory, so the module packages native libraries extracted:

   ```kotlin
   android { packaging { jniLibs { useLegacyPackaging = true } } }
   ```

3. Make `dev.oneo.nsgo.NsgoView`s, in code or in a layout. Each starts a process of the app as it
   first gets a size, and stops it with `stop()`, which the activity calls as it is destroyed.
   The activity should handle configuration changes itself (`android:configChanges`), or each
   change restarts the apps.
4. An app's `widgets` from its `nsgo.yaml` come in the AAR, merged by the host's build. A tap
   on one opens the launcher activity with the entry's link as the intent's data, for the
   activity to pass to `NsgoView.openLink` in `onCreate` and `onNewIntent`, as `MainActivity`
   does. To open another activity, name it, fully qualified, in the application's
   `<meta-data android:name="dev.oneo.nsgo.widget.activity" android:value="…" />`.

Set what the app starts with before it has a size, the rest at any time:

```java
NsgoView app = new NsgoView(context);
app.setParams(Map.of("user", "Ada"));              // cx.HostParams()
app.setStorageDirectory(dir);                      // where its storage lives
app.setLocale(Locale.forLanguageTag("de-CH"));     // in place of the system's
app.setFontScale(1.3f);
app.setAppearance(NsgoView.APPEARANCE_DARK);
app.setTokens(Map.of("accent", "#cf222e"), null);  // cx.Env().Token("accent")
app.handle("time", (data, reply) -> reply.resolve(now()));     // cx.CallHost("time", …)
app.send("message", Map.of("text", "Hello"));      // cx.OnHostEvent("message", …)
app.setOpenUrlHandler(url -> router.open(url));    // cx.OpenURL, before the system
app.setErrorListener(message -> log(message));
app.setStoppedListener(reason -> replace(app));    // it will not draw again
app.registerComponent("host.badge", Badge::new);   // core.Native, an NsgoComponent
```

Handlers, components and listeners run on the UI thread; a reply may come later from any
thread. Values cross as JSON: maps, lists, strings, numbers, booleans and null.

## Sharing an engine

`EngineService` makes one `NsgoEngine` with the application's context and destroys it, once, as it is
stopped. `SharedEngineActivity` handles no configuration change itself, so a rotation recreates
it:

- Each new activity makes new `NsgoView`s and calls `attachToEngine(engine)`. The first takes the
  app over where the last activity's left it; one attached while another shows it opens a surface of
  its own, with the app's shared state and a tree of its own.
- `onSaveInstanceState` keeps each view's `surfaceId()` and the engine's `engineId()`. A recreated
  activity's views call `attachToEngine(engine, surfaceId)` and take over the surfaces as they were,
  second view included. IDs from another engine mean nothing, so the engine's are compared first.
- `onDestroy` calls `detachFromEngine()` on each view while the system recreates the activity, and
  `destroySurface()` once it finishes, which ends a further surface and only detaches the first. The
  engine then holds neither the view nor its activity, and the app runs on.
- The app keeps what its views share in its own scope: `app.App` makes its signals once and sets the
  view each surface builds with `nsgo.SetMainView`. Its storage is shared as well: a star set in one
  view shows in the others, and outlasts the engine.

A foreground service makes it less likely that Android ends the app, not impossible. The app runs in
a process beside the host's, which ends with it, so what it kept in signals alone is lost: save what
must last as it changes, such as with `core.NewPersisted`, and expect no last call.

- When the system kills the host for memory, or the user stops it from the list of active apps
  (Android 13 and later), `onDestroy` does not run. The service returns `START_NOT_STICKY`, so the
  system does not start it again: one started again would show its notification over an engine
  without the app's state. The app starts afresh as the user next opens the activity.
- When the user restricts the app's battery use, Android takes the running service out of the
  foreground once the app is in the background, which leaves its process among the first to be
  killed, and lets it start no foreground service from there. Makers add limits of their own.
  `ActivityManager.isBackgroundRestricted()` tells, for the host to explain it to the user.

`go tool nsgo test` drives it on an emulator, from the repository root, with the SDK's build tools
and a JDK in place of Gradle:

```sh
NSGO_FULL_MATRIX=android NSGO_ANDROID_E2E=1 go tool nsgo test -run '^TestAndroidNativePackagedView$/shared_engine' ./cmd/nsgo
```
