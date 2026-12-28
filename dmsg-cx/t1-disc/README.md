# dmsg-cx/t1-disc

This folder ports the client side of dmsg discovery, skywire's
`pkg/dmsg/disc`: looking up the entry of a public key and the list of
available servers. It needs three small packages beside it.

- `dmsg-cx/t0-http` is the CX package `http`: a GET request and the
  parse of an HTTP/1.1 response with a Content-Length, chunked, or ended
  by the close. It works on bytes, so the same code reads a response from
  TCP or from a dmsg stream.
- `dmsg-cx/t0-json` is the CX package `json`, which splits a JSON
  document into a table of values and looks them up.
- `dmsg-cx/t0-hexadecimal` is the CX package `hexadecimal`, for keys as text.
- This folder is the CX package `disc`: the endpoint paths and the entry
  fields a client uses.

## What dmsg does

| Part | dmsg | Go source |
| --- | --- | --- |
| Entry lookup | `GET /dmsg-discovery/entry/{pk}` with the key in hex. 200 carries the entry as JSON, other codes an `HTTPMessage` with a `message` | `disc/client.go` `Entry` |
| Server list | `GET /dmsg-discovery/available_servers`, a JSON array of server entries, or 404 with a message when there is none | `disc/client.go` `AvailableServers` |
| Entry | `version`, `sequence`, `timestamp`, `static`, `client.delegated_servers`, `server.address`, `server.availableSessions` and `protocol`, the stream multiplexer (yamux when empty, `smux`, or `quic` with yamux over TCP) | `disc/entry.go` |
| Compression | the discovery gzips large bodies only for a client that sends `Accept-Encoding: gzip`. The CX request does not | `discovery/api/api.go` |

## Tests

- `tests/test-disc-vectors.cx` parses raw responses of Go's `net/http`
  server, chunked and with a Content-Length, and a JSON string with every
  escape `encoding/json` makes. The vectors are in `dmsg-cx/t1-dmsg/tests`.
- `tests/interop.sh` runs skywire's dmsg discovery API with an in-memory
  store on localhost, registers two servers and a client with skywire's
  disc client, and compares what the Go client reads back with what
  `tests/disc-lookup.cx` reads.
