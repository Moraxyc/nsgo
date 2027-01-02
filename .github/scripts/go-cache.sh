#!/bin/bash
# Keeps a Go build cache that a job on main restores, adds to and saves again to what the job uses, as Go itself trims only what it has not used in five days and the cache would grow with every merge.
#
#	go-cache.sh age
#		dates every entry of the cache two days back; go dates again each one it uses, once it is an hour old, and trims none younger than five days
#	go-cache.sh sweep
#		deletes the entries still dated so, which nothing has used since
#
# An entry is a file, or for an executable a directory, in one of the cache's two-digit directories; go keeps its own notes, such as trim.txt, beside those.
set -euo pipefail

cache=$(go env GOCACHE)
cache=${cache//\\//} # on Windows, for find
case "$(uname)" in
Darwin) aged=$(date -v-2d +%Y%m%d%H%M) recent=$(date -v-1d +%Y%m%d%H%M) ;;
*) aged=$(date -d '2 days ago' +%Y%m%d%H%M) recent=$(date -d '1 day ago' +%Y%m%d%H%M) ;;
esac

case "${1:-}" in
age)
	find "$cache" -mindepth 2 -maxdepth 2 -exec touch -t "$aged" {} +
	;;
sweep)
	reference=$(mktemp)
	touch -t "$recent" "$reference"
	before=$(du -sm "$cache" | cut -f1)
	find "$cache" -mindepth 2 -maxdepth 2 ! -newer "$reference" -exec rm -rf {} +
	rm "$reference"
	echo "The Go cache holds $(du -sm "$cache" | cut -f1) MB of the $before MB it had."
	;;
*)
	echo "usage: go-cache.sh age | sweep" >&2
	exit 2
	;;
esac
