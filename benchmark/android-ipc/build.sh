#!/bin/sh
# Builds the benchmark into DIR, for the device run.sh pushes it to.
# Usage: build.sh amd64|arm64 DIR
# It needs a JDK 17+, ANDROID_HOME with a platform and build-tools, and ANDROID_NDK_HOME: a library in the Java process is linked by the NDK's clang on every architecture, where the executable needs it for amd64 alone.
set -eu
[ $# = 2 ] || { echo "usage: $0 amd64|arm64 DIR" >&2; exit 2; }
arch=$1
case $arch in
amd64) triple=x86_64 ;;
arm64) triple=aarch64 ;;
*) echo "unknown architecture $arch" >&2; exit 2 ;;
esac
mkdir -p "$2"
out=$(CDPATH= cd -- "$2" && pwd)
cd -- "$(dirname -- "$0")"
cc=$(ls "$ANDROID_NDK_HOME"/toolchains/llvm/prebuilt/*/bin/"$triple"-linux-android28-clang)
d8=$(ls "$ANDROID_HOME"/build-tools/*/d8 | sort -V | tail -1)
jar=$(ls "$ANDROID_HOME"/platforms/android-*/android.jar | sort -V | tail -1)

export GOOS=android GOARCH="$arch" CC="$cc"
pipe_cgo=0
[ "$arch" = arm64 ] || pipe_cgo=1
CGO_ENABLED=$pipe_cgo go build -trimpath -ldflags "-s -w" -o "$out/peer" ./peer
CGO_ENABLED=1 go build -trimpath -ldflags "-s -w" -tags inprocess -buildmode=c-shared -o "$out/libpeer.so" ./peer

rm -rf "$out/classes"
javac -nowarn -Xlint:-options --release 17 -classpath "$jar" -d "$out/classes" java/dev/nsgo/bench/ipc/*.java
"$d8" --release --min-api 28 --lib "$jar" --output "$out" $(find "$out/classes" -name '*.class')
ls -l "$out/peer" "$out/libpeer.so" "$out/classes.dex"
