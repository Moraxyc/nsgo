#!/bin/bash
# Decides what a change can affect, for changes.yml, which documents each answer, and for check.yml's primary, which does not wait for changes.yml's runner and runs it in a step of its own. It writes each answer as key=value to $GITHUB_OUTPUT, or prints it when that is unset, and as NSGO_CHANGES_KEY=value to $GITHUB_ENV, for scoped.sh in the steps after it, from the change EVENT names: a pull_request's merge commit against its first parent, a merge_group's GROUP_BASE..GROUP_HEAD, and true for everything else.
set -euo pipefail
: "${GITHUB_OUTPUT:=/dev/stdout}"
: "${EVENT:=}"

answer() {
  echo "$1=$2" >> "$GITHUB_OUTPUT"
  if [ -n "${GITHUB_ENV:-}" ]; then
    echo "NSGO_CHANGES_$(tr '[:lower:]' '[:upper:]' <<<"$1")=$2" >> "$GITHUB_ENV"
  fi
}
# Without --no-renames a file moved out of an Apple or Windows directory would list only its new path. A failing git diff fails this step, and every job and step gated here runs unless the answer is false.
case "$EVENT" in
  pull_request)
    # The merge commit against its first parent is what the pull request changes.
    changed=$(git diff --name-only --no-renames HEAD^1 HEAD) ;;
  merge_group)
    # The whole batch, not only its last rebased commit, which HEAD^1..HEAD would see.
    changed=$(git diff --name-only --no-renames "$GROUP_BASE" "$GROUP_HEAD") ;;
  *)
    for key in code apple apple_own windows windows_ime android web linux; do
      answer "$key" true
    done
    exit 0 ;;
esac
code=false
while IFS= read -r path; do
  case "$path" in
    "" | docs/* | changelog.d/* | *.md) ;;
    *)
      echo "$path is not a docs file, so the jobs for every system run."
      code=true
      break ;;
  esac
done <<< "$changed"
if [ "$code" = false ]; then
  echo "::notice::Every changed file is a docs file, so only the Linux tests, which read the docs, run."
fi
answer code "$code"
apple=false
while IFS= read -r path; do
  [ -n "$path" ] || continue
  case "$path" in
    # Apple's own code wins over the directories below, so a _darwin.go anywhere runs the jobs.
    internal/platform/macos/* | internal/platform/ios/* | internal/platform/apple/* | internal/platform/tvos/* | internal/platform/watchos/* | internal/platform/objcblock/* | \
      *_darwin.go | *_darwin_*.go | *_ios.go | *_ios_*.go)
      apple=true ;;
    # Code that only other platforms run, Android's Java and runtime included, and the docs. The untagged Go in these directories still compiles for macOS in check.yml's vets.
    internal/platform/android/* | internal/platform/windows/* | internal/platform/linux/* | internal/platform/web/* | internal/platform/harmonyos/* | internal/platform/miniprogram/* | \
      docs/* | changelog.d/* | *.md)
      ;;
    *)
      apple=true ;;
  esac
  if [ "$apple" = true ]; then
    echo "$path can affect Apple's targets, so the Apple jobs run."
    break
  fi
done <<< "$changed"
if [ "$apple" = false ]; then
  echo "::notice::Every changed file belongs to another platform or the docs, so the Apple jobs skip."
fi
answer apple "$apple"
# Apple's own code, whose tests a pull request runs on a Mac before it merges (apple.yml): the backends, the FFI under them, what the tool builds for Apple's targets with, a file name that names one of its systems, and the modules. Shared code can break Apple's targets too, which is the answer above: check.yml vets macOS for it on Linux, and apple.yml tests main on a Mac after it merged.
apple_own=false
while IFS= read -r path; do
  case "$path" in
    internal/platform/macos/* | internal/platform/ios/* | internal/platform/apple/* | internal/platform/applelog/* | internal/platform/tvos/* | internal/platform/watchos/* | internal/platform/objcblock/* | \
      internal/purego/* | cmd/nsgo/ios* | cmd/nsgo/macos* | cmd/nsgo/apple* | cmd/nsgo/watch* | cmd/nsgo/widget* | cmd/nsgo/storekit* | cmd/nsgo/notarize* | cmd/nsgo/sign* | \
      *_darwin.go | *_darwin_*.go | *_ios.go | *_ios_*.go | *.swift | *.m | go.mod | go.sum | .github/workflows/apple*)
      echo "$path is Apple's own code, so the pull request tests it on a Mac."
      apple_own=true
      break ;;
  esac
done <<< "$changed"
answer apple_own "$apple_own"
windows=false
while IFS= read -r path; do
  [ -n "$path" ] || continue
  case "$path" in
    # Windows's own code wins over the directories below, and cmd/nsgo, which the windows job tests, imports internal/platform/android/runtime.
    internal/platform/windows/* | internal/platform/android/runtime/* | *_windows.go | *_windows_*.go)
      windows=true ;;
    # Code that only other platforms run, Android's Java and runtime included, and the docs. The untagged Go in these directories still compiles for Windows in check.yml's vets.
    internal/platform/macos/* | internal/platform/ios/* | internal/platform/apple/* | internal/platform/tvos/* | internal/platform/watchos/* | internal/platform/objcblock/* | \
      internal/platform/android/* | internal/platform/linux/* | internal/platform/web/* | internal/platform/harmonyos/* | internal/platform/miniprogram/* | \
      docs/* | changelog.d/* | *.md)
      ;;
    *)
      windows=true ;;
  esac
  if [ "$windows" = true ]; then
    echo "$path can affect the Windows backend, so the windows job runs."
    break
  fi
done <<< "$changed"
if [ "$windows" = false ]; then
  echo "::notice::Every changed file belongs to another platform or the docs, so the windows job skips."
fi
answer windows "$windows"
# The IME tests are TestTestHostCommitsCompositionBeforeBlur and TestWindowsCJKIMEComposition in internal/platform/windows and TestTextIMECorpus in internal/testhost/testdata/contract. The list is what they compile and run that touches text input: the Windows backend, the test host and nsgotest's IME corpus, core and the driver, engine and backend beneath it, keys and keystrokes, field editing, selection, ICU segmentation, the view tree, the main-thread queue and layout, the root package the contract app imports, and the module's dependencies. The test host's other test apps under its testdata are not.
windows_ime=false
while IFS= read -r path; do
  case "$path" in
    internal/testhost/testdata/contract/*)
      windows_ime=true ;;
    internal/testhost/testdata/*)
      ;;
    internal/platform/windows/* | internal/testhost/* | nsgotest/* | core/* | internal/driver/* | internal/engine/* | internal/backend/* | \
      keyboard/* | internal/keystroke/* | internal/platform/field/* | internal/platform/textselect/* | internal/platform/icu/* | \
      internal/platform/viewtree/* | internal/platform/queue/* | internal/layout/*)
      windows_ime=true ;;
    */*)
      ;;
    # The root package, which the contract app imports, and the module's dependencies.
    *.go | go.mod | go.sum)
      windows_ime=true ;;
  esac
  if [ "$windows_ime" = true ]; then
    echo "$path can affect IME composition on Windows, so the Windows IME job runs on a hosted runner too."
    break
  fi
done <<< "$changed"
if [ "$windows_ime" = false ]; then
  echo "::notice::No changed file can affect IME composition on Windows, so the Windows IME job skips a hosted runner."
fi
answer windows_ime "$windows_ime"

# owners prints the platforms a path belongs to alone, docs for a docs file, and nothing for code that every platform shares: android, web and linux below are false only when every changed file is a docs file or another platform's alone.
# Only a platform's directory or a file name the go command itself constrains, _GOOS, _GOOS_GOARCH or either with _test at its end, makes a file one platform's. No other extension does: internal/purego's and nativeext's headers serve several platforms, and steam_linux_runtime.go builds everywhere. The tool, whose cmd/ runs on one system to build for all of them and embeds Swift, Java and JavaScript, and the Android runtime it embeds are shared whatever their names. A _linux.go file also builds for Android.
owners() {
  case "$1" in
    "" | docs/* | changelog.d/* | *.md) echo docs; return ;;
    cmd/* | internal/platform/android/runtime/*) return ;;
    internal/platform/macos/* | internal/platform/ios/* | internal/platform/apple/* | internal/platform/tvos/* | internal/platform/watchos/* | internal/platform/objcblock/*) echo apple; return ;;
    internal/platform/windows/*) echo windows; return ;;
    internal/platform/android/*) echo android; return ;;
    internal/platform/linux/*) echo linux android; return ;;
    internal/platform/web/* | internal/platform/miniprogram/* | internal/platform/harmonyos/*) echo web; return ;;
    *.go) ;;
    *) return ;;
  esac
  local name=${1%.go}
  name=${name%_test}
  if [[ $name =~ ^(.+)_(386|amd64|arm|arm64|loong64|ppc64|ppc64le|riscv64|s390x)$ ]]; then
    name=${BASH_REMATCH[1]}
  fi
  case "$name" in
    *_darwin | *_ios) echo apple ;;
    *_windows) echo windows ;;
    *_android) echo android ;;
    *_linux) echo linux android ;;
    *_js | *_wasm) echo web ;;
  esac
}
for platform in android web linux; do
  affected=false
  while IFS= read -r path; do
    own=$(owners "$path")
    if [ -z "$own" ] || [[ " $own " == *" $platform "* ]]; then
      echo "$path can affect $platform, so its builds run."
      affected=true
      break
    fi
  done <<< "$changed"
  if [ "$affected" = false ]; then
    echo "::notice::Every changed file belongs to another platform or the docs, so $platform's builds skip."
  fi
  answer "$platform" "$affected"
done
