# dmsg-cx/t1-dmsg

This folder ports the dmsg session protocol, skywire's `pkg/dmsg/dmsg`, to
CX. It starts with the signed objects a client sends and reads on each
stream. The gob encoding they use is in `dmsg-cx/t0-gob`.

The oracle is skywire at `v1.3.115-0.20261129130718-b1c5199388f8`, pinned
in `oracle/go.mod`.

## Files

- This folder is the CX package `dmsg`. The files `01-` hold the types and
  the signed object, `02-` the stream request, `03-` the stream response and
  the checks a dialer makes.
- `04-` holds the state of a session, `05-` the streams a client uses, `06-`
  and `07-` how streams are accepted and served, and `08-` the session: the
  XK handshake with a dmsg server and yamux over the connection.
- `../t0-gob` is the CX package
  `gob`, the part of Go's `encoding/gob` the objects use.
- `oracle/` is a Go program that runs skywire's own `pkg/dmsg/dmsg`. It
  prints the vectors and verifies the objects CX signs.
- `tests/dmsg-vectors.txt` and `tests/dmsg-vectors.cx` are the vectors.
- `tests/test-dmsg-objects.cx` is the vector test.
- `tests/test-dmsg-session.cx` checks the state of a session without a network.
- `tests/session.sh` and `tests/session-dial.cx` are the session interop
  test.

## What dmsg sends

| Part | dmsg | Go source |
| --- | --- | --- |
| Signed object | the 65 byte signature, then the gob encoded object. The signature is Skycoin's secp256k1 signature of the SHA-256 of the object | `types.go` `MakeSignedStreamRequest`, `SignBytes`, `cipher.SignPayload` |
| Encoding | `encoding/gob` with a new encoder per object, so each object carries its type definitions, then its value. Zero fields are left out. `cipher.PubKey` encodes with `MarshalBinary`, `cipher.SHA256` as an array of 32 unsigned integers | `util.go` `encodeGob` |
| Type ids | gob numbers types per process in the order it first meets them. A process whose first object is a `StreamRequest` gives it 64, `Addr` 65 and `cipher.PubKey` 66, then 67 to `StreamResponse` and 68 to `cipher.SHA256`. A reader matches fields by name and never depends on the ids | `encoding/gob` |
| Request hash | a response carries the SHA-256 of the whole signed request as `ReqHash` | `SignedObject.Hash` |
| On the wire | each object is one transport frame of the session noise: the 2 byte length, the 8 byte nonce and the sealed object. It travels on the stream it opens, and the reader opens it with the session's nonce window | `session_common.go` `writeObject`, `readObject` |
| Checks | a request needs both PKs, both ports and a newer timestamp, and is signed by its source. A response must carry the request's hash. An acceptance is signed by the destination. A refusal may instead be signed by the session's server, and carries an error code | `types.go` `Verify`, `stream.go` `readResponse` |

## How the vectors stay fixed

Skycoin signs with a random nonce. `oracle vectors -keep FILE` keeps each
signature of the committed vectors that is still valid for the same body
and key, so the vectors only change when the encoding does.

## The client session

| Step | dmsg | Go source |
| --- | --- | --- |
| Find the peer | look up the peer's entry, take a delegated server, look up the server's entry for its address | `client_dial.go` `DialStream` |
| Session | dial the server over TCP and run the XK handshake as the initiator with the server's key. Then yamux runs over the same connection, unencrypted, with the client opening odd streams | `client_sessions.go` `dialSession`, `session_common.go` `initClient` |
| Stream request | open a yamux stream and send the signed `StreamRequest` as one transport frame of the session noise. It carries the source port, 49152 and up, and KK message 1 | `stream.go` `writeRequest` |
| Response | the server relays the request to the peer's session and the peer's signed `StreamResponse` back. It is opened with the session's nonce window and checked against the request. An acceptance carries KK message 2 | `stream.go` `readResponse`, `server_session.go` `bridge` |
| Data | the stream then carries KK transport frames end to end, which the server copies without reading | `stream.go` `prepareFields` |

The session and streams are byte machines: the program runs the net loop,
feeds what arrives to `dmsg.SessionInputFeedFon` and writes what
`dmsg.SessionOutputTakeFon` returns. The program holds the
`DmsgSessionState` and passes it as the first argument, so it can hold more
than one session. It also passes the time, so the package reads no clock.
