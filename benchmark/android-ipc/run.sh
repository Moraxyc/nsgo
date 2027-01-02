#!/bin/sh
# Measures both transports on the connected device, one fresh process each, in turns, ROUNDS times, and prints every round's values as CSV for report/.
# Usage: run.sh DIR [ROUNDS]   (DIR is build.sh's; ANDROID_SERIAL picks the device when several are connected)
# It changes no setting and removes its files from /data/local/tmp.
set -eu
[ $# -ge 1 ] || { echo "usage: $0 DIR [ROUNDS]" >&2; exit 2; }
dir=$1
rounds=${2:-5}
on=/data/local/tmp/nsgobench-ipc
adb shell mkdir -p $on
trap 'adb shell rm -r $on' EXIT
adb push "$dir/peer" "$dir/libpeer.so" "$dir/classes.dex" $on/ >/dev/null
adb shell chmod 755 $on/peer
measure() {
	adb shell CLASSPATH=$on/classes.dex app_process $on dev.nsgo.bench.ipc.Main "$1" "$on/$2" | tr -d '\r'
}
i=1
while [ "$i" -le "$rounds" ]; do
	# Each round starts with the other transport, so neither always runs on the warmer device.
	if [ $((i % 2)) = 1 ]; then
		measure pipe peer; measure inprocess libpeer.so
	else
		measure inprocess libpeer.so; measure pipe peer
	fi
	i=$((i + 1))
done
