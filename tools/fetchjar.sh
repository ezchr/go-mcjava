#!/bin/sh
# fetchjar.sh VERSION [DIR]: download Mojang's server jar for VERSION and unpack the bundler into
# DIR (default ~/.cache/go-mcjava/VERSION): server.jar (the real server classes) and libs/ (its
# libraries). Prints DIR. Nothing from the jar is kept in the repository.
set -e
V=$1; D=${2:-$HOME/.cache/go-mcjava/$V}
[ -n "$V" ] || { echo "usage: fetchjar.sh VERSION [DIR]" >&2; exit 2; }
if [ ! -f "$D/server.jar" ]; then
  mkdir -p "$D"
  M=$(curl -fsS https://piston-meta.mojang.com/mc/game/version_manifest_v2.json |
    python3 -c "import json,sys;print([v[\"url\"] for v in json.load(sys.stdin)[\"versions\"] if v[\"id\"]==sys.argv[1]][0])" "$V")
  U=$(curl -fsS "$M" | python3 -c "import json,sys;print(json.load(sys.stdin)[\"downloads\"][\"server\"][\"url\"])")
  curl -fsS -o "$D/bundler.jar" "$U"
  rm -rf "$D/x"; mkdir -p "$D/x" "$D/libs"
  (cd "$D/x" && unzip -q ../bundler.jar "META-INF/versions/*" "META-INF/libraries/*")
  mv "$D"/x/META-INF/versions/*/server-*.jar "$D/server.jar"
  find "$D/x/META-INF/libraries" -name "*.jar" -exec mv {} "$D/libs/" \;
  rm -rf "$D/x" "$D/bundler.jar"
fi
echo "$D"
