# Background time acceptance

This fixture (#5877, #5886) checks `core.Scope.HoldBackgroundTime` where iOS and watchOS really suspend apps, using only its own bundle ID, notifications and data directory. Build it from the repository root with `go tool nsgo build -target ios_simulator -output /tmp/backgroundtime internal/testhost/testdata/backgroundtime` (or `-target watchos_simulator` for Apple Watch) and install it in a booted simulator.

Each time the app leaves the screen it starts work, lasting `-work=15s` or, with `-server=<address>`, until that TCP server closes the connection, then shows a notification. Send it away by launching another app and bring it back by launching it again:

```sh
xcrun simctl launch booted dev.nsgo.test.background5877 -work=15s && sleep 4
xcrun simctl launch booted com.apple.Preferences && sleep 25
xcrun simctl launch booted dev.nsgo.test.background5877 && sleep 2
find "$(xcrun simctl get_app_container booted dev.nsgo.test.background5877 data)" -name log.txt -exec cat {} +
```

(On a watchOS simulator, launch another built-in watch app such as `com.apple.NanoSettings` in place of `com.apple.Preferences`.)

`log.txt` ticks each second while the app runs, so a gap is a suspension:

- By default, `end` and `delivered` come 15 seconds after `lifecycle background`, and the ticks stop right after them.
- With `-hold=false`, the ticks stop as the app leaves, and `end` comes only once it is back.
- With `-work=60s`, `expired` comes after about 26 seconds with a few left, its notification is delivered, and the same process, without another `start`, goes on once the app is back.
