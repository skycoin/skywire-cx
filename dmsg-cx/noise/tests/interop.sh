#!/bin/sh
# The interop test over TCP on localhost: a CX initiator against a Go
# responder, then a Go initiator against a CX responder. CX is the cx binary
# to run, from skycoin-cx at or after #643.
set -eu
cx=${CX:-cx}
here=$(cd "$(dirname "$0")" && pwd)
noise=$(dirname "$here")
work=$(mktemp -d)
trap 'kill $(jobs -p) 2>/dev/null || true; rm -rf "$work"' EXIT
(cd "$noise/oracle" && GOWORK=off go build -o "$work/oracle" .)
cxrun() {
	"$cx" --enable=cipher,net "$noise/noise.cx" "$noise/noise-kk.cx" "$noise/noise-transport.cx" "$here/noise-vectors.cx" "$here/interop-noise.cx" "$@"
}

# portWait prints the port a log line "listening ...PORT" names.
portWait() {
	for _ in $(seq 100); do
		port=$(sed -n 's/^listening [^0-9]*\([0-9.]*:\)\{0,1\}\([0-9][0-9]*\).*/\2/p' "$1" | head -n 1)
		if [ -n "$port" ]; then
			echo "$port"
			return
		fi
		sleep 0.1
	done
	echo "no listening line in $1" >&2
	cat "$1" >&2
	exit 1
}

echo "== CX initiator, Go responder"
"$work/oracle" respond -listen 127.0.0.1:0 >"$work/go-responder.log" 2>&1 &
goResponder=$!
port=$(portWait "$work/go-responder.log")
cxrun ++initiate "++$port" >"$work/cx-initiator.log" 2>&1 || { cat "$work/cx-initiator.log"; exit 1; }
grep -v '^warning: object model' "$work/cx-initiator.log"
wait "$goResponder"
sed 's/^/go responder: /' "$work/go-responder.log"

echo "== Go initiator, CX responder"
cxrun ++respond ++0 >"$work/cx-responder.log" 2>&1 &
cxResponder=$!
port=$(portWait "$work/cx-responder.log")
"$work/oracle" initiate -dial "127.0.0.1:$port"
wait "$cxResponder"
grep -v '^warning: object model' "$work/cx-responder.log" | sed 's/^/cx responder: /'
echo "interop ok"
