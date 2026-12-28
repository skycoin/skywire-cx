# dmsg-cx/t0-yamux

This folder ports the client side of yamux, the stream multiplexer a dmsg
session runs over its TCP connection after the noise handshake. A dmsg
server always serves yamux (`server.go` `handleSession`), and a client
takes smux only from an entry that advertises it, which no server does.

The yamux frames themselves are not encrypted. Each dmsg stream carries
its own encryption: the session noise on the signed objects, then the KK
noise of the stream on the data.

## What dmsg uses

| Part | yamux with `dmsg.YamuxConfig` | Go source |
| --- | --- | --- |
| Header | 12 bytes: version 0, type, flags (2 bytes), stream id (4), length (4), big endian | `github.com/0magnet/yamux` `const.go` |
| Types | data 0, window update 1, ping 2, go away 3 | `const.go` |
| Flags | SYN 1, ACK 2, FIN 4, RST 8 | `const.go` |
| Stream ids | the client opens odd ids from 1, the server even ids | `session.go` |
| Open | a window update with SYN and a delta of 0, as `MaxStreamWindowSize` is the initial 256 KiB window. The other side answers with ACK | `Session.OpenStream`, `Stream.sendWindowUpdate` |
| Window | each side may send 256 KiB on a stream before the other credits it. The reader credits what it read once that reaches half the window | `Stream.sendWindowUpdate` |
| Keepalive | the server pings every 30 seconds, and a ping with SYN is answered with ACK and the same id | `Session.keepalive`, `handlePing` |
| Close | a window update with FIN, or RST to reset | `Stream.Close` |

## Tests

`tests/test-yamux-vectors.cx` replays an exchange between dmsg's Go yamux
client and server over a pipe: the client opens a stream, writes, reads
the answer, pings, accepts a stream the server opens and closes its own.
CX writes the same 360 bytes as the Go client, given the server's bytes in
two cuts. It also fails a session that sends past the window and credits
the window after half of it is read.
