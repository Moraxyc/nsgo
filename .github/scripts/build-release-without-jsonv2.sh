#!/bin/bash
# Builds the gallery's release for the non-Apple primary targets it is given, linux_x64,windows_x64,android_arm64 by default, and checks that each binary links encoding/json without JSON v2 (GOEXPERIMENT=nojsonv2, cmd/nsgo/build.go), which only a release does and no test or vet but mini programs', so what that breaks shows before a release. check.yml's tagsets job runs it for the targets a change can affect (scoped.sh) and test.yml's test job for all-jobs; it uses $NSGO, the tool a job built, or go tool nsgo.
set -euo pipefail

targets=${1:-linux_x64,windows_x64,android_arm64}
out="${RUNNER_TEMP:-$(mktemp -d)}/gallery-release"
nsgo=(go tool nsgo)
if [ -n "${NSGO:-}" ]; then
	nsgo=("$NSGO")
fi
cd examples/gallery
"${nsgo[@]}" build -target "$targets" -installers=false -open=false -output "$out"
bins=()
IFS=, read -ra list <<<"$targets"
for target in "${list[@]}"; do
	case "$target" in
	android_*)
		abi=arm64-v8a
		[ "$target" = android_x64 ] && abi=x86_64
		unzip -q -o "$out"/NSGoGallery-*-"$target"/NSGoGallery.apk "lib/$abi/libnsgo.so" -d "$out/apk-$target"
		bins+=("$out/apk-$target/lib/$abi/libnsgo.so") ;;
	windows_*) bins+=("$out"/NSGoGallery-*-"$target"/NSGoGallery.exe) ;;
	*) bins+=("$out"/NSGoGallery-*-"$target"/NSGoGallery) ;;
	esac
done
for bin in "${bins[@]}"; do
	if ! grep -q 'GOEXPERIMENT=.*nojsonv2' <<<"$(go version -m "$bin")"; then
		echo "::error::$bin did not link with GOEXPERIMENT=nojsonv2."
		exit 1
	fi
done
echo "Each release binary links encoding/json without JSON v2: $targets."
