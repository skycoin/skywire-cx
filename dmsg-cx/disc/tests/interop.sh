#!/bin/sh
# The discovery interop test: skywire's Go dmsg discovery serves on
# localhost with an in-memory store, and the CX client looks entries up
# over HTTP. Both print each result as one line, and the lines must match.
set -eu
cx=${CX:-cx}
here=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$here/../../.." && pwd)
work=$(mktemp -d)
trap 'exec 3>&-; kill $(jobs -p) 2>/dev/null || true; rm -rf "$work"' EXIT
(cd "$root/dmsg-cx/dmsg/oracle" && GOWORK=off go build -o "$work/oracle" .)
mkfifo "$work/stdin"
"$work/oracle" discovery <"$work/stdin" >"$work/go.log" 2>&1 &
exec 3>"$work/stdin"
for _ in $(seq 100); do
	grep -q '^expect available' "$work/go.log" && break
	sleep 0.1
done
port=$(sed -n 's/^listening //p' "$work/go.log")
keys=$(sed -n 's/^keys //p' "$work/go.log")
[ -n "$port" ] || { cat "$work/go.log"; exit 1; }
args=""
for key in $keys; do args="$args ++$key"; done
# shellcheck disable=SC2086
"$cx" --enable=net "$root/dmsg-cx/json/json.cx" "$root/dmsg-cx/http/http.cx" "$root/dmsg-cx/disc/disc.cx" "$here/disc-lookup.cx" ++127.0.0.1 "++$port" $args >"$work/cx.log" 2>&1 || { cat "$work/cx.log"; exit 1; }
grep -v '^warning: object model' "$work/cx.log"
sed -n 's/^expect //p' "$work/go.log" | sort >"$work/want"
grep -E '^(lookup|available|error) ' "$work/cx.log" | sort >"$work/got"
diff "$work/want" "$work/got"
echo "discovery interop ok, $(wc -l <"$work/want") lines match"
