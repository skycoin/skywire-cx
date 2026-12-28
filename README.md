# skywire-cx

skywire-cx ports dmsg and skywire from Go to the
[CX language](https://github.com/skycoin/skycoin-cx).

The port is split at the wire protocol, not at the Go packages.

- `dmsg-cx/` holds everything needed to speak dmsg on the wire.
- `skywire-cx/` holds skywire. It imports dmsg-cx, and dmsg-cx never imports it.
- `cx-skychat/` is a Skychat client on top of dmsg-cx. `make chat` starts it.

A folder name starts with its tier. A module of t0 imports no other module, and
each other module is one tier above the highest one it imports.

The live Go implementation in
[skycoin/skywire](https://github.com/skycoin/skywire) `pkg/dmsg` is the
oracle. The CX code must produce the same bytes as the Go code.

The order of work is the noise layer first, then frames and the client
session, then discovery. Milestone 1, a CX client that joins the real dmsg
network, is reached. See [REPORT.md](REPORT.md) and `make demo-public`.
