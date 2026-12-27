#!/bin/sh
# The Skychat interop test: the direct message code of a skywire visor against
# the CX Skychat client, both ways, through a dmsg server.
#
#	skychat.sh local PACKAGE-FILES...
#	skychat.sh public PACKAGE-FILES...
#
# local runs the dmsg server and the discovery on localhost, in a network
# namespace of its own where user namespaces work. public uses the public
# servers and registers the random keys of the test in the public discovery,
# where they expire.
set -eu
mode=$1
shift
cx=${CX:-cx}
here=$(cd "$(dirname "$0")" && pwd)
if [ -z "${SKYCHAT_ORACLE:-}" ]; then
	build=$(mktemp -d)
	trap 'rm -rf "$build"' EXIT
	(cd "$here/../oracle" && GOWORK=off go build -o "$build/oracle" .)
	export SKYCHAT_ORACLE="$build/oracle" CX="$cx"
	if [ "$mode" = local ] && command -v ip >/dev/null && unshare -rn true 2>/dev/null; then
		echo "running in a network namespace"
		unshare -rn sh -c 'ip link set lo up && exec "$0" "$@"' "$0" "$mode" "$@"
	else
		"$0" "$mode" "$@"
	fi
	exit
fi
work=$(mktemp -d)
trap 'exec 3>&-; kill $(jobs -p) 2>/dev/null || true; rm -rf "$work"' EXIT
mkfifo "$work/stdin"
"$SKYCHAT_ORACLE" "$mode" <"$work/stdin" >"$work/go.log" 2>&1 &
exec 3>"$work/stdin"
for _ in $(seq 600); do
	grep -q '^ready' "$work/go.log" && break
	sleep 0.1
done
value() { sed -n "s/^$1 //p" "$work/go.log"; }
[ -n "$(value echo)" ] || { cat "$work/go.log"; exit 1; }
"$cx" --enable=cipher,net,clock,terminal "$@" "$here/skychat-exchange.cx" \
	"++$(value server)" "++$(value host)" "++$(value port)" "++$(value discovery)" "++$(value echo)" "++$(value caller)" \
	>"$work/cx.log" 2>&1 || { cat "$work/cx.log"; sed 's/^/go: /' "$work/go.log"; exit 1; }
grep -v '^warning: object model' "$work/cx.log"
grep '^go ' "$work/go.log" | cut -c1-200
grep -q '^exchange ok' "$work/cx.log"
# Four echoes and the message of the caller, each with a receipt from CX.
[ "$(grep -c '^go .* receipt true error <nil>' "$work/go.log")" = 5 ]
grep -qF 'go received "\"quoted\" back\\slash <tag> & tab\t line\n ünï 😀 \x01"' "$work/go.log"
echo "$mode Skychat interop ok"
