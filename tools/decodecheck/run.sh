#!/bin/sh
# run.sh [PROTOCOL...]: decode go-mcjava's writer fixtures with the real client codecs of each
# protocol's server jar (default: every supported protocol). Fetches the jars with
# tools/fetchjar.sh, compiles DecodeCheck.java against each, writes the fixtures with
# `go test ./tools/decodecheck` and runs the check. Exits non-zero if any packet fails.
#
#   run.sh FILE.txt PROTOCOL   decode a capture of your own (lines: PHASE PACKET HEX [LABEL])
set -e
here=$(cd "$(dirname "$0")" && pwd)
repo=$(cd "$here/../.." && pwd)
jarname() {
	case $1 in
	776) echo 26.2 ;; 777) echo 26.3 ;; 778) echo 26.4 ;;
	*) echo "run.sh: no version known for protocol $1 (add it here)" >&2; exit 2 ;;
	esac
}
check() { # check PROTOCOL FILE...
	p=$1; shift
	dir=$("$repo/tools/fetchjar.sh" "$(jarname "$p")")
	cp="$dir/server.jar:$dir/libs/*"
	mkdir -p "$dir/decodecheck"
	sum=$(cksum <"$here/DecodeCheck.java")
	if [ "$(cat "$dir/decodecheck/src.cksum" 2>/dev/null)" != "$sum" ]; then
		javac -nowarn -cp "$cp" -d "$dir/decodecheck" "$here/DecodeCheck.java" || return 1
		echo "$sum" >"$dir/decodecheck/src.cksum"
	fi
	# a scratch directory: bootstrapping may write logs
	work=$(mktemp -d)
	(cd "$work" && java -Xmx1g -cp "$cp:$dir/decodecheck" DecodeCheck $VERBOSE "$@") || status=1
	rm -rf "$work"
	return ${status:-0}
}
if [ -f "$1" ]; then
	check "$2" "$(cd "$(dirname "$1")" && pwd)/$(basename "$1")"
	exit
fi
out=$(mktemp -d)
(cd "$repo" && DECODECHECK_OUT="$out" go test -count=1 -run TestWriteFixtures ./tools/decodecheck >/dev/null)
fail=0
for p in ${@:-776 777 778}; do
	check "$p" "$out/$p.txt" || fail=1
done
rm -rf "$out"
exit $fail
