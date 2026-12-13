#!/bin/sh
# mcplcompare.sh MCPL_DIR OLD_BRANCH NEW_BRANCH OLD.json NEW.json
#
# Optional cross-check of layoutgen against GeyserMC's MCProtocolLib (hand-written per version;
# use its feature/<version> branches, master is stale). Lists the Java classes MCProtocolLib
# changed between two branches next to the classes whose layouts layoutgen found changed, by
# simple class name: both, only MCProtocolLib (often ids, enum values or refactors, which are not
# layouts), only layoutgen (a change MCProtocolLib may have missed).
#
#   git clone https://github.com/GeyserMC/MCProtocolLib mcpl && git -C mcpl fetch origin feature/26.3 feature/26.4
#   tools/mcplcompare.sh mcpl origin/feature/26.3 origin/feature/26.4 v777/layout_gen.json v778/layout_gen.json
set -e
[ $# -eq 5 ] || { sed -n 2,12p "$0"; exit 2; }
repo=$(cd "$(dirname "$0")/.." && pwd)
tmp=$(mktemp -d)
git -C "$1" diff --name-only "$2" "$3" -- '*.java' | grep -v /test/ | sed 's#.*/##; s#\.java$##' | sort -u >"$tmp/mcpl"
(cd "$repo" && go run ./cmd/layoutgen -diff "$4,$5") | sed -n '/^## Changed/,/^## Added/p' |
	sed -n 's/^- `\([^`]*\)`.*/\1/p' | sed 's/#enum$//; s/\.[A-Za-z_]*(.*$//; s/\.[A-Z_]*$//; s/.*\.//; s/\$.*//' | sort -u >"$tmp/lg"
echo "== both"
comm -12 "$tmp/mcpl" "$tmp/lg"
echo "== only MCProtocolLib"
comm -23 "$tmp/mcpl" "$tmp/lg"
echo "== only layoutgen"
comm -13 "$tmp/mcpl" "$tmp/lg"
rm -rf "$tmp"
