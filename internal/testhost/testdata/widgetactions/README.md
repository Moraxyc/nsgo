# Widget button actions

Checks real taps on a system widget's buttons: each must reach `widget.OnAction` once, with no activity, whether the app runs or not. Build from the repository root:

```sh
go tool nsgo build -target android_arm64 internal/testhost/testdata/widgetactions
go tool nsgo build -target ios_simulator internal/testhost/testdata/widgetactions
go tool nsgo build -target macos_arm64 -sign - internal/testhost/testdata/widgetactions
```

Android needs a runtime rebuilt from the Java (`internal/platform/android/runtime/build.sh`) until the committed one has it; never commit that rebuild. macOS refuses an unsigned widget extension, so sign the app.

Install the app, open it once, add its widget from the system's own gallery and end the app. Tap **Press** in each row, then read `presses.log` in the app's data directory: `main` tells a start of Go, `view` a started view, and each `press` line its action, whether it had an activity and whether a view had run. The large widget's **Slow** holds the handler for 20 seconds. Sending the broadcast or the intent directly does not satisfy this check.

## Results

- Android 15 emulator (API 35, Pixel Launcher, 2027-01-02): passed, no tap opening the app.
  - App in the background: each single tap and five bursts of five quick taps arrived once each, in order.
  - App not running: single taps and four bursts of five, all delivered once, without a view. The large widget's four rows each sent their own action. The first tap after a reboot, with the app never opened since, arrived too.
  - Opening the app after such a start, also after `am send-trim-memory … COMPLETE`, showed its view, and the next tap arrived.
  - **Slow**, then row 1: row 1 ran once **Slow** had ended. With the process killed in **Slow**'s handler, **Slow** did not run again and the tap behind it stayed queued: `JobScheduler` held its job ready for more than 200 seconds in one run, and in another ran it together with a later tap.
  - With `RUN_ANY_IN_BACKGROUND` ignored, a tap waited and arrived once allowed. After a force stop a tap did nothing until the app was opened.
  - Not covered: the restricted standby bucket, which the system did not set, Android 11 and earlier, and a real device.
- iOS 27.3 simulator (iPhone 17, small widget on the home screen, 2027-01-02): single taps passed, each reaching `OnAction` once with `activity=false`, both with the app not running, which started it in the background, and with it in the background. Of 19 more taps, 0.5 to 3.5 seconds apart, 8 arrived: the system called `perform()` exactly ten times for the ten presses logged in all, so the rest never reached the app. Not run with the app in front, nor on an iPhone.
- macOS 27.3, signed ad hoc (2027-01-02): **not passed**. A tap started the app in the background with no window on screen, but `perform()` never ran: `linkd` logs `Failed to generate bundleIdentity` and `Rejecting invalid client due to requiresValidatedBundle`, and `chronod` gives up after 30 seconds. A plain AppKit app in the same bundle failed alike, so Go is not the cause; the ad hoc signature probably is. Repeat with a Developer ID or development certificate.
