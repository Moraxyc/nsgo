#!/usr/bin/env bash
# Runs every test of the Windows backend, internal/platform/windows, that needs no build tag, so a new one runs without a workflow naming it. The tests behind nsgotest, nsgodev and nsgoautomation have steps of their own in test.yml (TestTaggedWindowsTestsRunInCI).
#
# The tests of a window's or a web view's file run in a process of that file's own: Direct2D, COM and WebView2 keep state in the process that the next app's thread cannot use. The others share a few. All processes run one binary, as linking it for each would take longer than the tests.
set -euo pipefail
export LC_ALL=C

# What fails on CI's Windows machines for a reason of the machine, each with that reason.
leave_out=(
  # Windows Server draws 中 in another font than Microsoft YaHei UI.
  'TestFallbackGlyphsPaintAsTheirFallback'
  # Without a GPU, text played from command lists has other edges than text drawn at once.
  'TestCanvasDithersShadowsAndGradients/gradient_of_a_text'
  'TestCanvasDithersTextShadows/(upright|italic|gradient|emoji|turned)'
)

cd internal/platform/windows
temp=${RUNNER_TEMP:-$(mktemp -d)}
# The runner's own TEMP may be a short path (RUNNER~1), which the system's dialogs answer with the long one.
TEMP=$(cygpath -w "$temp")
export TEMP TMP="$TEMP"
binary=$temp/windows-backend.test.exe
go test -c -o "$binary" .
"$binary" -test.list . | grep '^Test' | sort > "$temp/compiled.txt"
# A window that opens under the pointer hears it move, in the middle of the moves a test sends.
powershell -NoProfile -Command 'Add-Type -AssemblyName System.Windows.Forms, System.Drawing; [Windows.Forms.Cursor]::Position = [Drawing.Point]::new(0, 0)'
skip=$(IFS='|'; echo "${leave_out[*]}")

failed=()
ran=0
# run NAME TEST... runs the tests in one process, printing its log only when it fails.
run() {
  local name=$1 log=$temp/windows-backend.log start=$SECONDS code=0 tests
  shift
  tests=$(IFS='|'; echo "$*")
  "$binary" -test.v -test.timeout 3m -test.run "^($tests)\$" -test.skip "$skip" < /dev/null > "$log" 2>&1 || code=$?
  ran=$((ran + $#))
  echo "$name: $(grep -c '^--- PASS' "$log" || true) passed, $(grep -c '^--- SKIP' "$log" || true) skipped ($((SECONDS - start))s)"
  grep '^--- SKIP' "$log" || true
  if [ "$code" != 0 ]; then
    failed+=("$name")
    echo "::group::$name failed with exit code $code"
    cat "$log"
    echo "::endgroup::"
    grep '^ *--- FAIL' "$log" || true
  fi
}

shared=()
for file in *_test.go; do
  mapfile -t tests < <(sed -n 's/^func \(Test[A-Za-z0-9_]*\)(t \*testing\.T).*/\1/p' "$file" | sort | comm -12 - "$temp/compiled.txt")
  [ "${#tests[@]}" -gt 0 ] || continue
  case $file in
    *native_test.go | web*_test.go) run "$file" "${tests[@]}" ;;
    *) shared+=("${tests[@]}") ;;
  esac
done
# In parts, as a command line holds no more than 32,767 characters.
part=200
for ((i = 0; i < ${#shared[@]}; i += part)); do
  run "the other tests from $((i + 1))" "${shared[@]:i:part}"
done

total=$(wc -l < "$temp/compiled.txt")
echo "$ran of $total tests ran"
if [ "$ran" != "$total" ]; then
  echo "::error::$((total - ran)) tests of the Windows backend did not run."
  exit 1
fi
if [ "${#failed[@]}" -gt 0 ]; then
  echo "::error::Tests of the Windows backend failed: ${failed[*]}"
  exit 1
fi
