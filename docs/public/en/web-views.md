---
title: Web views, video and camera
description: Show web pages, play video and preview the camera inside the app.
group: Core concepts
order: 25
---

## Web views

`core.WebView` shows a web page or HTML.

```go
core.WebView{Source: core.WebSource{Src: "https://nsgo.dev"}, Style: core.Style{FlexGrow: 1}}
```

- Attach a `core.Ref` to call `Load`, `Reload`, `GoBack`, `GoForward`, `Evaluate` and `EvaluateContext` (settling once with `core.ErrWebPageLeft`, `core.ErrWebViewClosed`, `core.ErrWebEvaluateTimeout`, `ctx.Err()` or `errors.ErrUnsupported` if the page leaves, closes, times out or is unavailable).
- `Evaluate` takes an expression and gives its result as JSON, awaiting a promise; put statements in a function: `(() => { ... })()`. It works whatever the page's Content Security Policy, except on the web, where a policy that refuses both `eval` and inline scripts makes it an error.
- `Find` selects the next match of a text in the page, for a search field of the app's own: see [Find in the page](#find-in-the-page).
- `OnNavigationStateChange` reports the URL, title and history.
- `UserAgent` replaces the user agent; `UserAgentSuffix` appends to it.
- `InjectedJavaScriptBeforeContent` runs a script before the page's own.
- Under `DisplayNone` from its first frame, a view is not made and loads nothing until it first shows, so tabs the user never opens cost no web process; call `Reload` on its `Ref` to load the page before then. Hidden later, it keeps running. On Linux the page always waits to be shown.
- `RunInBackground` keeps a page running while its view is out of sight, such as in a hidden window, on macOS 14 and iOS 17 or later. WebKit otherwise suspends the page, timers included, minutes after it last showed, or seconds after it loaded when it never has. Its timers still slow down, as in a browser's background tab, and iOS still suspends the whole app in the background. Windows, Linux, Android and the web do not suspend a page for being out of sight.
- On macOS, iOS, Linux and Windows, a page the platform refuses for its server's certificate, such as a self-signed one, reports it as the `*core.WebError`'s `Certificate`, in DER form. Show the user the host and the certificate's SHA-256 fingerprint, and when they accept it call `Ref.TrustCertificate(host, err.Certificate)`, then `Reload` or `Load`: the view takes exactly that certificate from that host, and keeps nothing on disk. The system's web engine shares the decision: every view with the same `DataStore` takes the certificate until the app quits, without reporting it again, so do not offer it as a choice for one view. A view with a `DataStore` of its own still refuses it, except on Linux, where every view takes it. App Transport Security on macOS and iOS still refuses it for a public domain name, unless `NSAllowsArbitraryLoadsInWebContent` is set.
- When the engine's process showing the page ends, crashed or ended by the system to reclaim memory (as iOS does while the app is in the background), `OnError` receives a `*core.WebError` wrapping `core.ErrWebProcessGone`, pending `Evaluate`s end with it (and late replies from the old renderer are ignored), and the view loads the page again unless the process ended again before that page loaded; `Ref.Reload`, `Ref.Load`, and changing `Source` / `SourceFunc` recover through the same `Ref` with storage isolation (`Incognito`, `DataStore`) and navigation policies intact. macOS and iOS (`WKWebView`) and Linux (`WebKitGTK`) reload in place, Windows (`WebView2`) reloads on renderer exit and recreates the controller on browser-process exit, and Android (`WebView`) replaces the dead native view with a fresh one bound to the same `Ref`; test an app's handling with `nsgotest`'s `App.EndWebProcess` (or `Surface.EndWebProcess`).
- Windows shows pages with the WebView2 Runtime, Linux with WebKitGTK 6.0 and Android with its WebView provider, usually Android System WebView. Where that is not installed, or is disabled on Android, the view shows a placeholder and `OnError` receives, once, a `*core.WebError` wrapping `core.ErrWebEngineMissing`: ask the user to install or enable it and start the app again.

tvOS and mini programs have no web view: `cx.Env().HasWebView()` is false there, and the view reports an error through `OnError`. Show something else on those targets.

Check `cx.Env().HasIsolatedWebDataStore()` and `cx.Env().WebViewCapabilities()` (`IsolatedDataStore`, `FilterNavigation`, `RestrictSubresources`, `HandleSchemes`, `Proxy`) before relying on per-profile storage isolation or desktop WebView restrictions:

- **Fail-closed named profiles**: On macOS 14+, iOS 17+, Windows and Linux, `HasIsolatedWebDataStore()` is true and each `DataStore` isolates cookies, `localStorage`, IndexedDB and caches. On Android, HarmonyOS, the web and earlier Apple OS versions, `HasIsolatedWebDataStore()` is false; setting a non-empty `DataStore` (without `Incognito`) or calling named-store cookie/data APIs fails closed with `core.ErrWebDataStoreUnsupported` (wrapping `errors.ErrUnsupported`) instead of silently sharing the app's default store.
- **Desktop vs browser boundaries**: On the web target (`<iframe>`), `WebViewCapabilities()` is all false. Guarded `srcdoc` HTML (including `Subresources` via CSP and `Access` navigation guards) and unrestricted external URLs work normally, while browser same-origin policy keeps native iframe history and prevents enforcing custom `ServeScheme` handlers, `Subresources` on external URLs, `Proxy`, named `DataStore`, or restricted `Access` host/scheme allowlists on external cross-origin URLs; requesting any of those fails closed with `core.ErrWebRestrictionUnsupported` or `core.ErrWebDataStoreUnsupported` (wrapping `errors.ErrUnsupported`).

### Find in the page

`Ref.Find` selects a match of a text in the page and scrolls to it, and calls back with whether there is one:

```go
page.Find(core.WebFind{Text: query, Backward: previous}, func(found core.WebFindResult, err error) {
	missing.Set(err == nil && !found.Found)
	count.Set(found.Matches)
})
```

- Each call goes on from the match selected last, and at the other end of the page past the last one. While the text grows, the search stays at its match as long as that still fits.
- `MatchCase` tells upper and lower case apart.
- `core.WebFind{}`, with no `Text`, ends the search: the marks go and the match stays selected.
- It moves no focus, so the user goes on typing in the app's field. On macOS, Windows and Linux, `Focus` on the web view's `Ref` gives the page the keyboard as the search closes.
- `Matches` counts up to 1,000 on macOS and Linux, where the page marks them all. It is 0 on Windows, iOS and in a Mac App Store build, whose engines tell only `Found`.
- Android, HarmonyOS, the web, tvOS, watchOS, mini programs and terminals answer `core.CodeUnavailable`.
- In headless tests, answer it with `App.FindWeb`.

### Permissions and limits

- **Camera and microphone**: set `Media` to `core.WebCamera`, `core.WebMicrophone` or both, and declare the permissions in `nsgo.yaml` ([permissions](permissions.md)). On the web only a page of another site can capture, not HTML, which loads without an origin.
- **Pointer lock**: on macOS, Windows, Linux and the web a page can lock the pointer after a click, for a game or 3D viewer, as in a browser, and Escape releases it. Mac App Store builds (`nsgo build -channel store`) and iOS refuse it: WebKit allows it only through private API, which App Review may reject. Android's web view refuses it too.
- **What a page may load**: `Subresources` restricts scripts, images and requests, such as `&core.WebSubresources{Schemes: []string{"data"}}` for HTML you did not write. On targets where `WebViewCapabilities().RestrictSubresources` is false, external URL sources (and HTML on HarmonyOS) fail closed with `core.ErrWebRestrictionUnsupported`.
- **Where a page may go**: `AllowNavigation` holds one view to hosts such as `[]string{"example.com", "*.example.com"}`: its source, `Ref.Load` and the pages it navigates to at the top level. In a scope with `Access` it narrows the hosts the scope grants and never widens them; an empty list refuses every web page. HTML loses a base URL the list leaves out, and where `WebViewCapabilities().FilterNavigation` is false (the web), a URL source fails closed with `core.ErrWebRestrictionUnsupported` unless the list is `"*"`. Frames in a page may show other hosts; `Subresources` holds them. On Linux a refused navigation's request, form data included, can still reach its host, whose page never shows; to keep a page from sending anything there, set `Subresources` without that host too.
- **Popups**: `OnOpenWindow` receives new-window requests; open the URL yourself or ignore it. A page whose request it receives gets `null` from `window.open` either way, as from a popup blocker, and cannot tell which. Your own page should post the URL with `window.nsgo.postMessage` and let the app open it and answer. For a page you did not write that then says the popup was blocked, or goes to the URL itself, set `InjectedJavaScriptBeforeContent` to give it a closed window instead (Android gives the page a closed window by itself, and without `OnOpenWindow` shows the link in the view):

  ```js
  const open = window.open;
  window.open = (...args) => open.apply(window, args) ?? { closed: true, close() {}, focus() {} };
  ```
- **Full screen**: a page, or a frame with `allow="fullscreen"`, can put an element in full screen as in a browser, and `OnFullScreenChange` tells the app when it enters and leaves. macOS and iOS show the element in a window of its own. On Windows and Linux the app's window goes full screen while the element fills only the view, so make the view fill the window until the element leaves. On Android the element covers the activity's window with the system bars hidden, and Back or hiding the view ends it; an app that embeds yours needs no code for it.
- **Dialogs and file inputs**: `alert`, `confirm` and `prompt` show the system's dialog, named after the page's origin, and `<input type="file">` opens the system's picker, with nothing to set, except in an Android host, which [forwards activity results](embedding.md#android). On macOS a page in a window the user cannot see gets no dialog, and goes on as if they canceled, and the picker offers every file whatever `accept` says.
- **Downloads**: `OnDownloadStart` runs before a download's body is written, receiving a `core.WebDownloadRequest` (`ID`, `URL`, `SuggestedFilename`, `MIMEType`, `TotalBytes`) and a one-shot `decide(path string)` callback: pass an absolute file path to stage beside it and atomically rename on completion, or `""` to cancel before writing the body (abandoning `decide` or unmounting cancels it cleanly). Pair it asynchronously with `Scope.ChooseSaveDestination` on macOS, iOS (`WKWebView`) and Windows (`WebView2`); on Linux (`WebKitGTK`), `decide-destination` is a synchronous GTK signal with a bounded wait, so decide programmatically or cancel (`decide("")`) and hand off to `Scope.ChooseSaveDestination` and `Scope.Download`. On Android, where no save dialog answers a path, decide on a file in the app's own storage, at once or after asking the user; nothing is requested again before. Without `OnDownloadStart`, `OnDownload` saves files into `downloads/<id>/` in the app's data folder; with neither, downloads are cancelled. Test download decisions headlessly with `nsgotest`'s `App.StartWebDownload`.
- **Profiles**: `DataStore` keeps cookies, `localStorage` and IndexedDB in a named persistent store apart from other profiles and the default store when `cx.Env().HasIsolatedWebDataStore()` is true (`Incognito` keeps data in memory and takes precedence). A frame from another origin than its page is the exception on macOS and Linux, in the default store too: WebKit keeps its `localStorage` and IndexedDB only until the app quits, so have it hand what it must keep, such as an embedded game's saves, to the page with `window.parent.postMessage`. Expect the same on iOS, whose engine is WebKit too; Windows keeps a frame's storage as the page's, and Android, HarmonyOS and the web are untested. On unsupported targets, a non-empty `DataStore` without `Incognito` fails closed with `core.ErrWebDataStoreUnsupported`.
- **Proxy and request/response headers**: `Proxy` (`core.WebProxy{URL: "socks5://127.0.0.1:1080", Bypass: ...}`) routes traffic through an HTTP, HTTPS or SOCKS5 proxy on macOS 14+, iOS 17+, Windows and Linux; paired with `DataStore`, it applies to views sharing that store, and without one it uses an ephemeral store so default views stay direct. `WebView.Headers` applies only to the initial URL request: NSGo does not offer a cross-platform hook to rewrite request or response headers on subresources, `fetch` or `XMLHttpRequest` because `WKWebView` forbids `http`/`https` scheme handlers and cannot rewrite headers in `WKContentRuleList` or `decidePolicyForNavigationAction`, `WebKitGTK 6.0` cannot rewrite headers from the UI process without an out-of-process `WebKitWebProcessExtension` shared library, and Android's `shouldInterceptRequest` omits `POST` request bodies. When an app needs full request/response header rewriting for embedded pages, pair `WebView.Proxy` with an app-owned local Go HTTP proxy.
- **Sound**: `Muted` silences the page.
- **Phone layout**: `Mobile` shows a page as a phone would, on desktops.
- **Developer tools**: in every build but `nsgo build`'s release, the engine's developer tools can open a page: Safari's Develop menu for macOS 13.3 and iOS 16.4 or later, Inspect in the page's own menu on Windows and Linux, and `chrome://inspect` for Android. Set `Inspectable` to allow it in a release build too, such as one for testers.
- **State preservation on Android**: `PreserveState` opts into checkpointing and restoring non-sensitive navigation history across native view detach and reattach (ignored when `Incognito` is true; form data is never persisted, and failed restores fall back to loading `Source`).

## Video

`core.Video` plays a file or URL in the platform's player.

```go
core.Video{Source: "https://video.example/clip.mp4", Controls: true}
```

- `Paused`, `Rate` and `Muted` control playback; their `Func` forms follow signals. `OnPlay` and `OnPause` report the built-in controls, so keep your state in sync.
- `OnLoad` gives `VideoInfo`, such as whether the rate can change.
- `OnFirstFrame` fires once per source after `OnLoad` when the first video frame is ready to display (and again after a source change), so a clip mounted at opacity 0 can reveal without flashing the background; audio-only sources do not fire it.
- `Headers` sends HTTP headers, such as `Referer`, on Android and Apple platforms and Linux.
- `AudioSource` plays sound from a separate file on Apple platforms.
- `PreserveState` opts into checkpointing and restoring playback position, rate and play state across Android surface detach and reattach (ignored if `Source` changes while detached).
- `core.CanPlayMedia("video/webm; codecs=\"vp9,opus\"")` says whether the platform's players play a type, as a browser's `canPlayType` does: `core.MediaProbably` when the container and every codec named play, `core.MediaMaybe` when only trying tells, as for a container without its codecs, and `core.MediaUnsupported`. GStreamer answers on Linux, Media Foundation on Windows, AVFoundation on Apple platforms, the browser on the web and `MediaCodecList`'s decoders on Android, where a container its extractors do not read is `core.MediaMaybe`.
- `core.MediaDecoders` takes the same type and names what decodes it, for diagnostics: on Linux, GStreamer's decoders of each codec named, such as `avdec_h264`, in the order it tries them, and on Android `MediaCodecList`'s, such as `c2.android.avc.decoder`, in the order `MediaPlayer` tries them; elsewhere the player, `mediafoundation`, `avfoundation` or `browser`, as those platforms do not say which decoder they pick. It is empty for an unsupported type.
- Transparent video works with HEVC alpha on Apple platforms, VP9 alpha WebM on Linux and supporting browsers. Where alpha cannot be kept, `OnError` gets a `*core.MediaError` with `core.MediaErrorAlphaUnsupported`.

On Linux, video needs GStreamer's plug-ins, including `playbin3`, `scaletempo` for rate changes and `souphttpsrc` for HTTP. Without `playbin3`, `OnError` gets a `*core.MediaError` with `core.MediaErrorNoPlayer` rather than the app aborting. If a Linux video stalls before loading with no preroll progress for 30 seconds, `OnError` receives a `*core.MediaError` rather than waiting indefinitely. Video and audio go through the proxy that `http_proxy` names, except to the addresses in `no_proxy`.

## Camera preview

`core.CameraPreview` shows the live camera inside your layout, on macOS.

```go
core.CameraPreview{
    Mirrored: true,
    Style:    core.Style{Width: core.Pt(160), Height: core.Pt(160), CornerRadius: 80},
    OnError:  func(err error) { log.Print(err) },
}
```

- `Device` picks one of `cx.Env().Cameras()`; empty means the default camera.
- It asks for camera permission the first time, which needs `NSCameraUsageDescription` in `apple.info`. A refusal reaches `OnError` with `core.CodeDenied`.
- `cx.Env().CanPreviewCamera()` says whether the platform supports it.

## Camera frame streaming

Package `camera` (`Experimental`) lists cameras (`camera.Devices`) and streams raw real-time video frames (`camera.Frames`) in `FormatNV12`, `FormatI420`, `FormatBGRA` or `FormatRGBA` on macOS, iOS, Windows, Linux, Android and the web, reporting `camera.ErrUnsupported` on other targets.

```go
stop := camera.Frames(cx, camera.Options{
    Facing: camera.FacingFront,
    Width:  1280,
    Height: 720,
    FPS:    30,
    Format: camera.FormatNV12,
}, func(f camera.Frame) {
    // Runs on a capture goroutine; use cx.Post before touching signals.
    _ = f.PlaneBytes(0)
}, func(err error) {
    if err != nil {
        log.Print(err)
    }
})
defer stop()
```

- `Device.ID` matches `core.CameraDevice.ID` on platforms with `cx.Env().Cameras()`, so preview and raw frame streaming address the same cameras.
- Apple builds need `NSCameraUsageDescription` in `apple.info`, and Android builds need `android.permission.CAMERA` in `android.permissions`; without permission, `Devices` and `Frames` answer `camera.ErrDenied`.
- Disposing `cx` automatically stops an active stream. Headless tests drive the flow through `nsgotest` (`SetCameraDevices`, `SetCameraDenied`, `EmitCameraFrame`, `InterruptCamera`).
