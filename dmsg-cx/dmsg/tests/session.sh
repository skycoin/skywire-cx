#!/bin/sh
# The client session interop test: skywire's Go code runs a dmsg discovery,
# a dmsg server and a dmsg client that echoes port 80, all on localhost. The
# CX client finds the Go client in discovery, dials its server, and talks
# to it over a dmsg stream. Where unprivileged user namespaces work, the
# run happens in a network namespace of its own, with only a loopback.
#
# With the argument "public", the Go client and the CX client meet on a
# public dmsg server instead, the one the oracle's public command names,
# and only the discovery is local. SERVER_ARGS may name another server:
# SERVER_ARGS="-server-pk PK -server-address HOST:PORT".
set -eu
mode=${1:-session}
cx=${CX:-cx}
here=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$here/../../.." && pwd)
if [ -z "${SESSION_ORACLE:-}" ]; then
	work=$(mktemp -d)
	trap 'rm -rf "$work"' EXIT
	(cd "$root/dmsg-cx/dmsg/oracle" && GOWORK=off go build -o "$work/oracle" .)
	export SESSION_ORACLE="$work/oracle" CX="$cx"
	if [ "$mode" = session ] && command -v ip >/dev/null && unshare -rn true 2>/dev/null; then
		echo "running in a network namespace"
		unshare -rn sh -c 'ip link set lo up && exec "$0" "$1"' "$0" "$mode"
	else
		"$0" "$mode"
	fi
	exit
fi
work=$(mktemp -d)
trap 'exec 3>&-; kill $(jobs -p) 2>/dev/null || true; rm -rf "$work"' EXIT
mkfifo "$work/stdin"
"$SESSION_ORACLE" "$mode" ${SERVER_ARGS:-} <"$work/stdin" >"$work/go.log" 2>&1 &
exec 3>"$work/stdin"
for _ in $(seq 600); do
	grep -q '^cx-sk ' "$work/go.log" && break
	sleep 0.1
done
port=$(sed -n 's/^discovery //p' "$work/go.log")
server_pk=$(sed -n 's/^server //p' "$work/go.log")
echo_pk=$(sed -n 's/^echo //p' "$work/go.log")
cx_sk=$(sed -n 's/^cx-sk //p' "$work/go.log")
[ -n "$cx_sk" ] || { cat "$work/go.log"; exit 1; }
d=$root/dmsg-cx
"$cx" --enable=cipher,net,clock \
	"$d/noise/noise.cx" "$d/noise/noise-kk.cx" "$d/noise/noise-transport.cx" \
	"$d/gob/gob-encoder.cx" "$d/gob/gob-decoder.cx" "$d/yamux/yamux.cx" \
	"$d/json/json.cx" "$d/http/http.cx" "$d/disc/disc.cx" \
	"$d/dmsg/objects.cx" "$d/dmsg/request.cx" "$d/dmsg/response.cx" "$d/dmsg/session.cx" "$d/dmsg/stream.cx" "$d/dmsg/stream-accept.cx" \
	"$here/session-dial.cx" ++127.0.0.1 "++$port" "++$cx_sk" "++$echo_pk" ++80 >"$work/cx.log" 2>&1 || { cat "$work/cx.log"; sed 's/^/go: /' "$work/go.log"; exit 1; }
grep -v '^warning: object model' "$work/cx.log"
sleep 0.5
grep '^go echo' "$work/go.log" | sed 's/^/go: /'
grep -q '^go echo stream from .* echoed 5030 bytes' "$work/go.log"
echo "$mode interop ok through server $server_pk"
