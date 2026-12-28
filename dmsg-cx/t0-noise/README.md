# dmsg-cx/t0-noise

This folder ports the noise layer of dmsg, skywire's `pkg/dmsg/noise`, to CX.
A dmsg client session and a dmsg server session both start with this
handshake, and every byte of the session after it travels in these frames.

The oracle is skywire at `v1.3.115-0.20261129130718-b1c5199388f8` (develop
of 2026-11-29), pinned in `oracle/go.mod`.

## Files

- `01-` holds byte and key functions, `02-` the handshake state and what both
  patterns share, `03-` the XK pattern, `04-` the KK pattern, `05-` picks
  between the two, `06-` holds the frames and `07-` the nonce window. Together
  they are the CX package `noise`. Every cryptographic primitive is an
  opcode of the skycoin-cx cipher library, added in
  [skycoin-cx#643](https://github.com/skycoin/skycoin-cx/pull/643).
- `oracle/` is a Go program that runs skywire's own `pkg/dmsg/noise`. It
  prints the test vectors and serves as the Go peer of the interop test.
- `tests/noise-vectors.txt` and `tests/noise-vectors.cx` are the vectors the
  oracle prints, as text and as the CX package `noisevectors`.
- `tests/test-noise-vectors.cx` is the vector test.
- `tests/interop-noise.cx` and `tests/interop.sh` are the interop test over
  TCP on localhost.

Run `make check CX=/path/to/cx` at the repository root.

## What dmsg uses

These are the parameters of `noise.New` with `noise.HandshakeXK`, which
`SessionCommon.initClient`, `SessionCommon.initServer` and `tcpnoise.Dial`
all call.

| Part | dmsg | Go source |
| --- | --- | --- |
| Protocol name | `Noise_XK_Secp256k1_ChaChaPoly_SHA256` | flynn/noise v1.1.0 `NewHandshakeState` |
| Pattern | XK: `<- s`, then `-> e, es`, `<- e, ee`, `-> s, se` | `noise.HandshakeXK` |
| Prologue | empty | `noise.Config` sets none |
| Curve | secp256k1 of Skycoin, 33 byte compressed public keys | `dh.go` |
| DH | the SHA-256 of the compressed point `sk * pk` (`cipher.ECDH` of Skycoin), in 33 bytes whose last byte is 0, as `DHLen` is 33 | `dh.go` `ecdh` |
| Cipher | ChaCha20-Poly1305, nonce = 4 zero bytes and the counter little endian | `cipher.go` |
| Hash | SHA-256, with HMAC-SHA256 HKDF of the Noise specification | flynn/noise `hkdf.go` |
| Hybrid | ML-KEM-768. Message 1 carries the initiator's 1184 byte encapsulation key as its payload, message 2 the responder's 1088 byte ciphertext. A handshake without it is refused | `noise.go`, `pqhybrid.go` |
| Transport keys | flynn's `Split` gives k1 and k2. The initiator sends with k2 and the responder with k1. Each key becomes HKDF-SHA256 of RFC 5869 with the key followed by the ML-KEM secret as input, the handshake hash as salt and `skywire-pq-hybrid-v1` as info, 32 bytes | `noise.go` `applyHybrid` |
| Handshake frame | 2 byte big endian length, then the message | `read_writer.go` `WriteRawFrame` |
| Transport frame | 2 byte big endian length, 8 byte big endian nonce, sealed payload with its 16 byte tag. A frame holds at most 4070 bytes of payload and its length at most 4094 | `read_writer.go`, `noise.go` `encryptAppend` |
| Nonces | the sender's counter starts at 1 and goes up by one per frame. The receiver refuses a nonce that is not above the last one it opened | `noise.go` `decryptAppend` |
| Nonce window | a session reads its signed objects with `DecryptWithNonceWindow`: 1024 nonces below the highest are accepted once each, in any order. Zero, a replay and an older nonce are refused. The nonce is recorded before the tag is checked | `nonce_window.go`, `noise.go` |
| KK | a dmsg stream runs `Noise_KK_Secp256k1_ChaChaPoly_SHA256` end to end between the two clients: the pre-messages `-> s` and `<- s`, then `-> e, es, ss` in the stream request and `<- e, ee, se` in the response. The hybrid rides in the two payloads as in XK. The writer of the last message sends with k2, so the KK responder sends with k2 | `stream.go` `prepareFields`, `noise.go` |
| Keys | the static key pair is the visor's `cipher.PubKey` and `cipher.SecKey`. The ephemeral keys come from a pool of `secp256k1.GenerateKeyPair` | `dh.go` `keypairPool` |

The message sizes follow: message 1 is 33 + 1184 + 16 = 1233 bytes, message
2 is 33 + 1088 + 16 = 1137 bytes and message 3 is 33 + 16 + 16 = 65 bytes.

## How the vectors are fixed

dmsg passes no ephemeral key to flynn/noise, so the oracle reaches into it.

- The ephemeral secp256k1 keys: the oracle replaces dmsg's `keypairPool`
  channel through `go:linkname` with one that holds the two fixed keys.
- The initiator's ML-KEM-768 key: the oracle sets the unexported fields
  `pqInit` and `pqSendData` to the key of a fixed 64 byte seed before
  message 1.
- The responder's encapsulation: after reading message 1 the oracle sets
  `pqSecret` and `pqSendData` to `mlkemtest.Encapsulate768` with 32 fixed
  random bytes.

Everything else, from the handshake messages to the frames, is skywire's
code. The oracle checks that the Go handshake finishes with the hybrid
active and that the frames decrypt.
