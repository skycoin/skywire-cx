# skywire-cx report

This report records what skywire-cx has ported from Go to CX, how each part
was checked against the Go implementation, and what is still missing. It
has one section each for dmsg-cx, cx-skychat and skywire-cx. Charts, when there are
any, are separate PNG files in `report/`, one chart per image.

The oracle is skywire's Go code. A CX part counts as ported only when it
makes the same bytes as the Go code it replaces.

## dmsg-cx

dmsg-cx is the CX port of the dmsg wire protocol. The order of work is the
noise layer, then frames and the client session, then discovery. Milestone
1, a CX client that joins the real dmsg network, is reached.

### Ported

| Part | Status | Folder |
| --- | --- | --- |
| Noise handshakes (XK for the session, KK for each stream, secp256k1, ChaCha20-Poly1305, SHA-256, ML-KEM-768 hybrid) | ported, byte identical | `dmsg-cx/t0-noise` |
| Noise transport frames (length prefix, nonce, AEAD) | ported, byte identical | `dmsg-cx/t0-noise` |
| Nonce window for out of order frames (`DecryptWithNonceWindow`) | ported, same accept and refuse decisions | `dmsg-cx/t0-noise` |
| Signed objects (stream request and response, gob, signatures) | ported, byte identical | `dmsg-cx/t1-dmsg`, `dmsg-cx/t0-gob` |
| Stream multiplexing (yamux, client side; dmsg servers never offer smux) | ported, byte identical | `dmsg-cx/t0-yamux` |
| Discovery client (entry and server list lookups over HTTP) | ported, reads what Go reads | `dmsg-cx/t1-disc`, `dmsg-cx/t0-http`, `dmsg-cx/t0-json` |
| Client session (TCP, XK, yamux, stream request and response, KK data) | works against Go | `dmsg-cx/t1-dmsg` |
| Streams other clients dial (listen on a port, accept, refuse) | works against Go | `dmsg-cx/t1-dmsg` |
| Registration of a client in discovery, over dmsg, renewed each 20 minutes | works against Go | `dmsg-cx/t2-registration`, `dmsg-cx/t1-disc` |

The noise parameters dmsg uses are listed in
[dmsg-cx/t0-noise/README.md](dmsg-cx/t0-noise/README.md). The signed objects are described in
[dmsg-cx/t1-dmsg/README.md](dmsg-cx/t1-dmsg/README.md).

### Milestone 1

Milestone 1 is reached on 2026-11-29: a CX program joins the real dmsg
network as a client.

- `make demo-public` runs a Go dmsg client that connects to the public dmsg
  server `0255117bf8d4687dacd5f7ac4c241f008060f1972911552a5b67b76f0e7922f5c7`
  at `172.105.179.5:30085` and echoes port 80. The CX client finds it in a
  local discovery that lists that server, dials the server over the
  internet, runs the session handshake, opens a stream to the Go client
  through the server and sends 27, 5000 and 3 bytes. All three come back.
  The run also passed through `0281a102c82820e811368c8d028cf11b1a985043b726b1bcdb8fce89b27384b2cb`
  at `139.162.160.227:30086` and through
  `02a2d4c346dabd165fd555dfdba4a7f4d18786fe7e055e562397cd5102bdd7f8dd` at
  `45.79.124.73:30082`, a server that advertises QUIC and serves yamux over
  TCP.
- `make demo-public-discovery` reads the real public dmsg discovery, read
  only, the way skywire reaches it: a stream to
  `022e607e0914d6e7ccda7587f95790c09e126bbd506cc476a1eda852325aadd1aa:80`
  through a public server, with an HTTP GET inside it. The answer lists 9
  available servers, the same keys and addresses as the seeded
  `dmsg_servers` of the pinned skywire's `deployment/services-config.json`.
  An entry lookup of `0255117bf8d4687dacd5f7ac4c241f008060f1972911552a5b67b76f0e7922f5c7`
  returned sequence 453 and its address.
- The discovery demo uses a new random key each run, the echo demo a fixed
  test key. Neither registers anything in the public discovery: the Go
  echo client registers in the local discovery only.

### Test results

The oracle is skywire `v1.3.115-0.20261129130718-b1c5199388f8`, run by
`dmsg-cx/t0-noise/oracle`.

- The vector test, `make test-noise-vectors`, compares 28 values. CX makes
  the three handshake messages (1233, 1137 and 65 bytes), the ML-KEM
  ciphertext and shared key, the channel binding, both transport keys and
  the five transport frames byte for byte as Go makes them. It opens the Go
  frames and refuses a replayed one. 0 mismatches.
- The interop test, `make test-noise-interop`, runs over TCP on localhost
  with random ephemeral and ML-KEM keys. A CX initiator completes the
  handshake with a Go responder, and a Go initiator with a CX responder,
  both with the post-quantum hybrid active. In each direction the
  initiator sends payloads of 24, 5000 and 3 bytes and checks the echo.
  The 5000 byte payload spans two frames. Both directions pass.
- `make check-noise-vectors` regenerates the vectors from the Go code and
  fails when they differ from the committed ones.
- The KK vector test, in `make test-noise-vectors`, makes the two KK
  messages a stream request and response carry (1233 and 1137 bytes), the
  transport keys and one frame each way byte for byte as Go, and refuses
  message 1 at a responder that expects another key. 0 mismatches.
- The nonce window vectors are 21 frame bodies that arrive out of order,
  replayed, too old, with nonce 0, past a jump of more than the window, and
  one forged frame whose nonce is then sent again. Go opened them with
  `DecryptWithNonceWindow`. CX opens the same 13 and refuses the same 8.
  A forged frame uses up its nonce in both, as Go records the nonce before
  it checks the tag.
- The signed object test, `make test-dmsg-objects`, encodes five stream
  requests and responses from Go byte for byte, among them an IP request
  with a negative timestamp, a refusal with an error code and an IP
  response with geo fields. It decodes the Go signed objects and encodes
  them back to the same bytes, verifies their signatures, and decodes a
  response of another shape with a map and an unknown field, as gob
  matches fields by name. It checks a response the way a dialer does. Go
  verifies and decodes four objects CX signed. 0 mismatches.
- The discovery vector test, `make test-disc-vectors`, parses raw
  responses of Go's net/http server, chunked and with a Content-Length,
  waits on a cut one and fails it at the close, and decodes a JSON string
  with every escape encoding/json makes. 0 mismatches.
- The discovery interop test, `make test-disc-interop`, serves skywire's
  dmsg discovery API with an in-memory store on localhost and registers
  two servers and a client through skywire's disc client. The CX client
  looks up the three entries, a key with no entry, and the available
  servers over TCP. Its six lines match what the Go client reads, among
  them the delegated servers, the sequence, the smux protocol and the
  "entry of public key is not found" message.
- The yamux vector test, `make test-yamux-vectors`, replays an exchange
  between dmsg's Go yamux client and server: a stream opened, written
  and answered, a ping, a stream the server opens, and a close. CX writes
  the same 360 bytes as the Go client and reads the server's bytes fed in
  two cuts. 0 mismatches.
- The session interop test, `make test-session-interop`, runs skywire's
  Go dmsg discovery, a Go dmsg server and a Go dmsg client that echoes
  port 80, in a network namespace of its own where user namespaces work.
  The CX client finds the Go client's delegated server in discovery,
  dials it, runs the session handshake, opens a stream to the Go client
  through the server and sends 27, 5000 and 3 bytes. Each comes back, and
  the Go client reports 5030 bytes echoed on the stream from the CX key.
- The Skychat interop test, `make test-skychat-interop`, runs a Go dmsg
  server, the Go discovery behind dmsg port 80 and two Go peers with the
  direct message controller of a visor, `pkg/skychat/dm` of skywire
  v1.3.145. The CX client registers, registers again, loses its session
  and registers on a new one. It sends four texts of up to 8192 bytes,
  gets a receipt and the same text back for each, and takes a message of
  a peer it never dialed, which finds it in the discovery. The Go peers
  get a receipt from CX for all five. A message to a key nobody has
  fails with dmsg error 307.
- `make demo-skychat-public` runs the same exchange on the public network,
  with random keys that expire in the public discovery. It passed on
  2026-12-27 with the CX client on another dmsg server than the Go peer.
- The public HTTP discovery, `http://dmsgd.skywire.skycoin.com`, answers
  every path with 404 "404 page not found" from its Caddy front on
  2026-11-29, and the CX client reads that answer. The production config
  of the pinned skywire lists the discovery only as a dmsg address,
  `dmsg://022e607e0914d6e7ccda7587f95790c09e126bbd506cc476a1eda852325aadd1aa:80`,
  so a client reaches it through a dmsg server, which needs step 4.

### Gaps closed in skycoin-cx

The CX cipher library had BLAKE3, secp256k1 signatures and random key
pairs. dmsg needs the primitives below as well, and
[skycoin-cx#643](https://github.com/skycoin/skycoin-cx/pull/643) added them
as opcodes 984 to 994.

| Primitive | Opcode |
| --- | --- |
| SHA-256 | `cipher.Sha256OfBytes` |
| HMAC-SHA256 | `cipher.HmacSha256OfBytes` |
| ChaCha20-Poly1305 | `cipher.ChaCha20Poly1305Seal`, `cipher.ChaCha20Poly1305Open` |
| secp256k1 public key of a secret key | `cipher.PubKeyOfSecKey` |
| secp256k1 ECDH as Skycoin hashes it | `cipher.EcdhSharedSecret` |
| ML-KEM-768 | `cipher.MlKem768KeyPairGenerate`, `cipher.MlKem768EncapsulationKeyOfSeed`, `cipher.MlKem768Encapsulate`, `cipher.MlKem768EncapsulateDerandomized`, `cipher.MlKem768Decapsulate` |

HKDF is two HMAC calls and the Noise state machine is CX, in
`dmsg-cx/t0-noise/noise.cx`.

### Gaps that remain

The skycoin-cx gaps below remain from the port. None blocks milestone 1,
as each has a workaround in this repository, but each costs code or speed.
They are listed with the exact need, so they can be closed in skycoin-cx.

| Gap | Need | Why | Workaround here |
| --- | --- | --- | --- |
| Struct type signatures per file | `CXTypeSignature_StructMng` grows inside one file of the second compile pass, or a struct field use stops allocating a signature. Today a file that uses struct-typed arguments more than about 256 times asserts with `CXTypeSignature_StructAlloc on a full manager, Cap 256`, because the managers grow only between files (`t9-cx-compiler-parsing/cxparsing.go`) | Protocol state is naturally a struct. The noise package and the dmsg session hit the limit | The gob decoder, json, yamux and the session keep their state in globals, and noise and dmsg are split in several files |
| Cipher on the vm | the cipher opcodes take slices, so they run on the old loop and in a core, not on the vm or in a native executable | speed of every frame | none, the packages run on the old loop |

The port itself still lacks these parts of a dmsg client:

- The session holds one server connection at a time. A client that lost its
  server dials the same one again and does not pick another.
- The discovery lookups over TCP (`make test-disc-interop`) run their own
  net loop, so they run before the session socket opens. Over dmsg they
  run inside the session, as `make demo-public-discovery` shows.

## cx-skychat

cx-skychat sends direct messages to the Skychat of a normal visor and gets
them from it. It needs no visor of its own. `make chat` starts it in the
terminal.

It lacks groups, files, voice, history and pairing. It ignores a request of
the peer to delete a message, and it does not send read receipts.

## skywire-cx

skywire-cx is the CX port of skywire. It imports dmsg-cx. Nothing is ported
yet.
