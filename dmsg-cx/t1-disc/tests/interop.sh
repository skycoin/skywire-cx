#!/bin/sh
# The discovery interop test: skywire's Go dmsg discovery serves on
# localhost with an in-memory store, and the CX client looks entries up
# over HTTP. Both print each result as one line, and the lines must match.
# Where unprivileged user namespaces work, the run happens in a network
# namespace of its own, with only a loopback.
set -eu
cx=${CX:-cx}
here=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$here/../../.." && pwd)
if [ -z "${DISCOVERY_ORACLE:-}" ]; then
	work=$(mktemp -d)
	trap 'rm -rf "$work"' EXIT
	(cd "$root/dmsg-cx/t1-dmsg/oracle" && GOWORK=off go build -o "$work/oracle" .)
	export DISCOVERY_ORACLE="$work/oracle" CX="$cx"
	if command -v ip >/dev/null && unshare -rn true 2>/dev/null; then
		echo "running in a network namespace"
		unshare -rn sh -c 'ip link set lo up && exec "$0"' "$0"
	else
		"$0"
	fi
	exit
fi
work=$(mktemp -d)
trap 'exec 3>&-; kill $(jobs -p) 2>/dev/null || true; rm -rf "$work"' EXIT
mkfifo "$work/stdin"
"$DISCOVERY_ORACLE" discovery <"$work/stdin" >"$work/go.log" 2>&1 &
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
"$cx" --enable=cipher,net "$root"/dmsg-cx/t0-hexadecimal/*.cx "$root"/dmsg-cx/t0-http/*.cx "$root"/dmsg-cx/t0-json/*.cx "$root"/dmsg-cx/t1-disc/*.cx "$here/disc-lookup.cx" ++127.0.0.1 "++$port" $args >"$work/cx.log" 2>&1 || { cat "$work/cx.log"; exit 1; }
grep -v '^warning: object model' "$work/cx.log"
sed -n 's/^expect //p' "$work/go.log" | sort >"$work/want"
grep -E '^(lookup|available|error) ' "$work/cx.log" | sort >"$work/got"
diff "$work/want" "$work/got"
echo "discovery interop ok, $(wc -l <"$work/want") lines match"
