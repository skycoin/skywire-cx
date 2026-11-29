# skywire-cx report

This report records what skywire-cx has ported from Go to CX, how each part
was checked against the Go implementation, and what is still missing. It
has one section for dmsg-cx and one for skywire-cx. Charts, when there are
any, are separate PNG files in `report/`, one chart per image.

The oracle is skywire's Go code. A CX part counts as ported only when it
makes the same bytes as the Go code it replaces.

## dmsg-cx

dmsg-cx is the CX port of the dmsg wire protocol. The order of work is the
noise layer, then frames and the client session, then discovery. Milestone
1 is a CX client that joins the real dmsg network.

### Ported

| Part | Status | Folder |
| --- | --- | --- |
| Noise handshakes (XK for the session, KK for each stream, secp256k1, ChaCha20-Poly1305, SHA-256, ML-KEM-768 hybrid) | ported, byte identical | `dmsg-cx/noise` |
| Noise transport frames (length prefix, nonce, AEAD) | ported, byte identical | `dmsg-cx/noise` |
| Nonce window for out of order frames (`DecryptWithNonceWindow`) | ported, same accept and refuse decisions | `dmsg-cx/noise` |
| Signed objects (stream request and response, gob, signatures) | ported, byte identical | `dmsg-cx/dmsg`, `dmsg-cx/gob` |
| Stream multiplexing (yamux, client side; dmsg servers never offer smux) | ported, byte identical | `dmsg-cx/yamux` |
| Discovery client (entry and server list lookups over HTTP) | ported, reads what Go reads | `dmsg-cx/disc`, `dmsg-cx/http`, `dmsg-cx/json` |
| Client session (TCP, XK, yamux, stream request and response, KK data) | works against Go | `dmsg-cx/dmsg` |

The noise parameters dmsg uses are listed in
[dmsg-cx/noise/README.md](dmsg-cx/noise/README.md). The signed objects are described in
[dmsg-cx/dmsg/README.md](dmsg-cx/dmsg/README.md).

### Test results

The oracle is skywire `v1.3.115-0.20261129130718-b1c5199388f8`, run by
`dmsg-cx/noise/oracle`.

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
`dmsg-cx/noise/noise.cx`.

### Gaps that remain

- The cipher functions take slices, so they run on the old loop and in a
  core, not on the vm or in a native executable. The noise package runs on
  the old loop.
- CX has no constants, so the frame limits are globals.
- The CX compiler panics on a conversion call inside an index, such as
  `bitmap[ui64.i32(index / 64UL)]` ("type is not cx argument deprecate"
  in `PostfixExpressionArray`). The nonce window puts the index in a local
  first.
- During one file of the second compile pass the compiler holds at most
  256 struct type signatures, and every expression argument of a struct
  type takes one, field uses included
  (`CXTypeSignature_StructAlloc on a full manager, Cap 256`). The managers
  grow only between files. The gob decoder keeps its state in globals for
  this reason, and the dmsg package is split in three files. The need is
  for the manager to grow inside a file, or for a field use not to
  allocate a signature.
- CX has no bit cast between `f64` and `ui64` (Go `math.Float64bits`).
  gob sends a float as its bits, so `StreamResponse` keeps the geo
  coordinates as `ui64` bits.
- CX has no unary `^` on integers, and `field` cannot name a variable.
  The gob code writes `18446744073709551615UL - x`.
- The session holds one server connection at a time and dials streams
  out. It does not yet accept streams other clients dial to it or
  register its own entry in discovery.

## skywire-cx

skywire-cx is the CX port of skywire. It imports dmsg-cx. Nothing is ported
yet.
