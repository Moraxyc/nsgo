# Benchmarks against other frameworks

The same three apps written for NSGo, [MyGo](https://github.com/egoist/mygo), [Fyne](https://github.com/fyne-io/fyne), [Wails](https://github.com/wailsapp/wails), [NSH](https://github.com/longbridge/nsh), [GPUI Kit](https://github.com/longbridge/gpui-kit) and [GPUI Fast](https://github.com/longbridge/gpui-fast), and the runner that measures them on macOS, Windows and Linux. The website's Benchmarks page shows `results/`.

| Case | What it does | Measured |
| --- | --- | --- |
| `counter` | A count and two buttons, left idle (360×260) | Startup, memory, binary size |
| `quotes` | 40 quotes, ten changed every display frame (560×860) | CPU, the compositor's CPU, memory, frames |
| `list` | 10,000 rows, scrolled a row further every display frame (480×800) | The same |
| `grid` | 600 numbers, all changed every display frame (1232×432), NSGo's alone and measured only when named | The same |

Each framework writes them its own way: NSGo's, NSH's and MyGo's rows are signals that a tick sets, and GPUI renders its view again when the frame asks. Fyne sets the changed texts from an animation, which it ticks before drawing each frame. Wails' page is HTML in the system webview: on each animation frame the quotes page asks Go to tick the market and sets the rows it returns, and the list page is a virtual list that scrolls itself and reports its frames to Go once a second. The quotes' market is mulberry32 from seed 42 in both `internal/bench` and `cases/`, whose tests pin the same rows.

Fyne draws from a 60 Hz ticker rather than the display's refresh, and the system webview gives Wails' pages animation frames at 60 Hz on macOS, so on a faster display both change half as many frames as the others: compare their CPU with their frames.

| Folder | What |
| --- | --- |
| `nsgo/`, `mygo/`, `fyne/`, `wails/` | The Go programs, a package a case, in this module; Wails' with its page |
| `nsh/` | NSH's, in Rust on the OS's own backend, a binary a case |
| `gpui/` | GPUI Kit's, a binary a case; the feature `fast` builds them on GPUI Fast |
| `cases/`, `internal/bench/` | What the Rust and the Go programs share |
| `runner/` | Builds, runs and measures them |
| `results/` | `darwin.json`, `windows.json` and `linux.json`, in [this format](#results) |

## Running it

Go, Rust and, on Linux, GTK 4 and a desktop session. From this folder, with
nothing else running and the display awake:

```sh
go run ./runner  # every framework and case, 3 runs of 10 s, into results/
go run ./runner -frameworks nsgo,nsh -cases list -out /tmp/list.json  # some of them
go run ./runner -frameworks nsgo -cases grid -out /tmp/grid.json      # where NSGo's frames run out
go run ./runner -frameworks nsgo -cases grid -grid-cols 20 -grid-rows 15 -out /tmp/grid.json
go run ./runner -runs 1 -seconds 3 -out /tmp/x.json
```

The Rust programs can be built on another Mac and copied into their target folders (`nsh/target/release/`, `gpui/target/release/` and `gpui/target/fast/release/`) with the same cargo commands; `-prebuilt` then measures them as they are, so the measured machine needs no Rust toolchain or room for their builds.

It builds release binaries (`go build -ldflags "-s -w"`, `cargo build
--release` with symbols stripped, GPUI Fast in `gpui/target/fast`), then runs
each case's programs one after another, as many rounds as `-runs`, and keeps
each value's median:

- A program prints `bench ready` on its first frame, then every second
  `bench frames N`, the frames it updated. Startup is from launching it to
  the first line.
- After 3 s to settle, the runner reads the process's CPU time over `-seconds`, and its memory at the end: the physical footprint on macOS, the proportional set size on Linux, the working set on Windows. On macOS the XPC services the program started count with it: a system webview (WKWebView, which Wails draws in) lays out, runs and paints its page in WebKit's GPU, WebContent and Networking services rather than in the app's process. The runner takes those started since the program that macOS holds on the same process' account (the app for an app bundle, the terminal for a program a terminal starts).
- It reads the compositor's CPU over the same time, less what it spent at
  rest, measured before each round with none of the programs open:
  WindowServer on macOS, `dwm.exe` on Windows, the Wayland compositor and
  Xwayland on Linux. Native views (NSGo, NSH) leave drawing to it, where GPU
  renderers (MyGo, GPUI) draw in their process, so compare the two added.
  Reading `dwm.exe` takes an elevated runner.

Updates follow the display: frames stay at its refresh rate while an app keeps
up, and a 120 Hz display does twice a 60 Hz one's work. Compare results of one
machine, not across machines.

The grid is configurable for capacity runs without rebuilding the benchmark. `-grid-cols` and `-grid-rows` set the dimensions for the NSGo `grid` process, with the published 30 by 20 case as the default, and the results name the size they used in `grid`. Run one dimension at a time and compare the resulting FPS, CPU and memory on the same machine, writing them with `-out` elsewhere than the published `results/`. The flags only affect `grid`; other cases keep their normal process environment.

The compositor's rest follows everything else on screen, so close other
apps, or at least keep them still. On Windows, run it from the desktop's own
session, as an elevated terminal there: a program started from an SSH session
has no desktop to draw on.

## Results

nsgo.dev reads `results/` from `main` when it builds, so the files' format is a contract with [nsgo-website](https://github.com/nsgo-dev/nsgo-website). Each desktop has one file, named by its GOOS: `darwin.json`, `windows.json` or `linux.json`. A missing file means that desktop has not been measured.

| Field | | Value |
| --- | --- | --- |
| `schema` | Required | The format's version, `1`; the site takes a file without it as `1` |
| `date` | Required | The day of the run in UTC, `YYYY-MM-DD` |
| `machine` | Required | `os` (the file's GOOS), `arch` (GOARCH), `cpu` (its name) and `memory` (bytes) |
| `runs` | Required | Runs of each program, whose median is kept |
| `seconds` | Required | How long each run measured |
| `versions` | Required | The version by framework |
| `size` | Required | The `counter` binary's bytes by framework |
| `cases` | Required | The measurements by case, then framework |
| `compositorAtRest` | Optional | The compositor's CPU by case with no program open, in percent of one core; a case it could not be read in is left out |
| `grid` | Optional | The `grid` case's columns by rows, such as `20x15`, when flags changed them |

A measurement holds the medians of one program:

| Field | | Value |
| --- | --- | --- |
| `startup` | Required | Milliseconds to the first frame |
| `memory` | Required | Bytes |
| `cpu` | Required | Percent of one core |
| `compositor` | Optional | Percent of one core above `compositorAtRest`; left out when it is 0 or could not be read, which `compositorAtRest` tells apart |
| `fps` | Optional | Frames per second, for the cases that change every frame |
| `error` | Optional | Why the program could not be measured; the required values are then 0 and mean nothing |

Frameworks and cases are keyed by their IDs, the values of `-frameworks` and `-cases`, which are never renamed once published. A framework or case that was not measured has no key.

- Only the runner writes these files: never edit a value by hand, and send partial or experimental runs elsewhere with `-out`.
- Adding an optional field keeps `schema`. Renaming or removing a field, or changing its unit or meaning, raises it, in the runner's `schema` constant. The site must support the new version first, as its build stops on a schema it does not know.
- When adding a framework or case, open an issue in nsgo-website: the site leaves it out, with a build warning, until it has a name, a color and words for it.

`go tool nsgo test ./benchmark/runner`, from the repository root, checks the committed files against this format.

## Android list frame pacing

`android-list/` measures how evenly a scrolling list presents frames on a real Android phone, which the desktop runner cannot: the same 1,000 recycled rows of variable-height text, flung by the same `adb input` strokes, in three apps.

| Folder | What | Build and install |
| --- | --- | --- |
| `android-list/nsgo/` | NSGo, a `core.List` | `go tool nsgo build benchmark/android-list/nsgo` from the repository root, then `adb install` the APK in `android-list/nsgo/dist/releases` |
| `android-list/recyclerview/` | A platform `RecyclerView`, the baseline | `gradle -p android-list/recyclerview installRelease` |
| `android-list/nsh/` | NSH's TSX app | `nsh run android-list/nsh --target android` |
| `android-list/fling.sh` | The workload, run on the phone: five downward flings, three reversals mid-glide, three upward flings | |
| `android-list/run.sh` | Traces `fling.sh` in one installed app with Perfetto (`trace.pbtx`) and keeps each run's trace and gfxinfo | `./android-list/run.sh PACKAGE OUT [RUNS]` |
| `android-list/report/` | Prints the apps' frame intervals, FrameTimeline jank, UI thread and RenderThread time a frame, and CPU, overall and by phase | `go run ./android-list/report -tp trace_processor_shell nsgo=OUT recyclerview=OUT nsh=OUT` |

`run.sh` changes no setting on the phone. Keep the phone awake, unlocked and still, with nothing else in the foreground, and compare results of one phone at one refresh rate: Perfetto's FrameTimeline needs Android 12 or later.

## Android transport

`android-ipc/` measures what the pipes between the Android runtime's Java and the app's Go process cost, against a prototype that loads Go into the Java process and calls it through JNI. The prototype exists for this comparison alone: no app uses it ([results](../docs/architecture/android-lifecycle.md#transport)).

| Folder | What |
| --- | --- |
| `android-ipc/peer/` | The Go side, one server built as an executable and, with `-tags inprocess`, as a shared library |
| `android-ipc/java/` | The Java side, whose pipe transport frames, buffers and copies as `NsgoEngine` does |
| `android-ipc/build.sh` | Builds both: `ANDROID_HOME=… ANDROID_NDK_HOME=… ./android-ipc/build.sh arm64 OUT` (`amd64` for the emulator) |
| `android-ipc/run.sh` | Runs both on the connected device in turns, a fresh process each: `./android-ipc/run.sh OUT 7 >ipc.csv` |
| `android-ipc/report/` | Prints the medians as a table: `go run ./android-ipc/report <ipc.csv` |

It runs under `app_process` from the shell, so it measures the transports alone: no views, no app sandbox, and the same message contents for both.
