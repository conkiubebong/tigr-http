# tigr-http

HTTP/1.1 for Tigr: a sans-IO protocol core (request and response parsing and serialization, chunked transfer encoding, keep-alive, pipelining, limits, header canonicalization) with byte bodies, a pull-style and a `Handler`-style server API, routing and middleware, a small client, and thin socket adapters.

Install with `daomai install tigr-http`. Import `tigr_http` (package) or one of its submodules. No external Tigr packages; the socket helpers use the built-in `net` module.

## Capabilities

| Task | Public API | Source |
| --- | --- | --- |
| Parse a request or response head, find body framing | `parse_request_head`, `parse_response_head`, `request_framing`, `response_framing`, `ChunkDecoder` | `tigr_http/parser.tg` |
| Parse one whole message from a byte buffer | `parse_request_bytes`, `parse_response_bytes` | `tigr_http/oneshot.tg` |
| Serialize heads, chunks, whole messages | `serialize_request_head`, `serialize_response_head`, `encode_chunk`, `encode_last_chunk`, `encode_chunked_body`, `request_to_bytes`, `response_to_bytes` | `tigr_http/serialize.tg` |
| Hold messages and headers | `Request`, `Response`, `Headers`, `Limits`, `canonical_key`, `reason_phrase` | `message.tg`, `headers.tg` |
| Drive one server or client connection without I/O | `ServerConn`, `ClientConn`, `Event` | `tigr_http/conn.tg` |
| Serve requests (pull loop, any target) | `PullSession` | `tigr_http/pull.tg` |
| Serve requests (handler objects) | `Handler`, `Mux`, `Middleware`, `SetHeader`, `MaxBody`, `Session` | `tigr_http/server.tg` |
| Route by method and path pattern | `Router.add`, `Router.mount`, `Router.resolve` | `tigr_http/router.tg` |
| Make requests | `ClientSession`, `split_url`, `fetch`, `post`, `exchange_socket` | `client.tg`, `stream.tg` |
| Run a connection over a socket or buffer | `socket_read`, `socket_write`, `socket_accept`, `Stream`, `BufferStream`, `NetStream`, `serve_stream`, `serve_listener` | `stream.tg`, `streams.tg` |
| `str` API of v0.1.x | `parse_request`, `parse_response`, `build_request`, `serialize_response`, `HttpRequest`, `HttpResponse`, `request_once`, `serve_once`, `serve_routed_n` | `wire.tg`, `transport.tg` |
| Compose JSON response bodies | `json_string`, `json_array`, `json_object` | `tigr_http/json.tg` |

## Install

```sh
daomai install tigr-http
```

## Use

Sans-IO server connection: feed bytes in, send bytes out. This runs anywhere, with no socket.

```tigr
from tigr_http.message import Limits, text_response
from tigr_http.pull import PullSession
from tigr_http._bytes import utf8, decode_all

session = PullSession(Limits())
out = session.feed(utf8("GET /hi HTTP/1.1\r\nHost: x\r\n\r\nGET /two HTTP/1.1\r\n\r\n"))
req = session.next_request()                       # first of two pipelined requests
assert req.method == "GET" and req.path() == "/hi"
reply = session.respond(text_response(200, "hello"))   # bytes to write to the peer
print(decode_all(reply))
```

`Handler`, `Mux` and middleware (needs a compiler that builds class hierarchies, see Targets):

```tigr
from tigr_http.message import Limits, Request, Response, text_response
from tigr_http.server import Handler, Mux, SetHeader, Session
from tigr_http._bytes import utf8, decode_all


class Hello(Handler):
    def serve(self, req: Request) -> Response:
        return text_response(200, "hello " + req.param("name") + "\n")


mux = Mux()
mux.get("/hello/{name}", Hello())
app = SetHeader(mux, "X-Frame-Options", "DENY")
session = Session(app, Limits())
print(decode_all(session.feed(utf8("GET /hello/tigr HTTP/1.1\r\n\r\n"))))
```

Over a socket (`daomai build`, not `run`; `run` does not interpret C calls):

```tigr
import net
from tigr_http.streams import serve_listener      # Handler based, Windows x64
# or: PullSession + socket_read / socket_write / socket_accept (all targets)
from tigr_http.stream import fetch
from tigr_http.message import Limits

r = fetch("http://127.0.0.1:8080/hello/tigr", Limits())
if r.ok:
    print(str(r.response.status) + " " + r.response.body_text())
```

`tests/net_server_pull.tg` is a complete pull-style server (builds for Windows and Linux); `tests/net_server.tg` is the `Handler` version.

## Design

**Sans-IO core.** `ServerConn` and `ClientConn` are state machines fed with bytes (`receive`, `receive_eof`) that report `Event`s (`HEAD`, `DATA`, `END`, `ERROR`, ...) and return the bytes to write. They own no socket and no clock, so one implementation serves TCP, TLS, a file or a test. This is the shape of Rust `h11`/`hyper`'s h1 codec; the `net` adapters are about 100 lines. Splitting the input at any byte gives the same events (`tests/fuzz_test.tg` checks every golden case and thousands of mutations at 1, 2, 3, 7 and 64 byte pieces).

**Byte bodies.** Bodies are `list[int]` (0..255). Header names and values are `str`: valid UTF-8 decodes as UTF-8, other bytes decode byte per code point (Latin-1) so none is dropped. All lengths count bytes. The v0.1.x `str` API counted characters and could not carry a body with a blank line.

**Headers are an ordered multi-map** (`Headers`): repeated names are kept in wire order, lookups ignore case, `joined()` uses `; ` for `Cookie` and `, ` otherwise. `canonical_key` follows Go's `CanonicalMIMEHeaderKey`.

**Limits** (`Limits`): head bytes (64 KiB), header lines (100), one line (16 KiB; request line 414), body (10 MiB, enforced for `Content-Length` and for the decoded size of chunked bodies), trailers (8 KiB), chunk extensions (1 KiB). Oversized heads fail as soon as the limit is crossed, before the blank line arrives.

**Request smuggling defences** (RFC 9112 section 6.1 and 11.2): a request with both `Transfer-Encoding` and `Content-Length`, a `Transfer-Encoding` that does not end in `chunked`, `Transfer-Encoding` in HTTP/1.0, whitespace before the colon, obsolete line folding, bare CR, NUL and control characters, and conflicting `Content-Length` values are rejected (400, 413, 431, 501 or 505); chunk framing needs CRLF.

**Keep-alive and pipelining** (RFC 9112 9.3, 9.6): HTTP/1.1 keeps the connection unless `Connection: close`; HTTP/1.0 only with `Connection: keep-alive` (answered explicitly). Pipelined requests stay buffered; the next is read only after the response to the previous one was produced, so responses leave in order and handlers never overlap. A response that cannot be framed safely, or an unread body, closes the connection (`Connection: close` is added). `Expect: 100-continue` is answered when the head arrives. A 101 response ends HTTP parsing; `take_buffered()` returns the bytes already received for the next protocol (WebSocket).

**Response safety.** `respond` validates names and values (header injection), refuses a `Content-Length` that disagrees with the body or a body on 1xx/204/304, and answers 500 instead. HEAD responses keep the length of the body they would have had and send none. Streaming responses use chunked framing (HTTP/1.1) or close-delimited bodies (HTTP/1.0).

**Routing stays here.** `tigr_http.router` (literal beats parameter beats wildcard, 405 with `Allow`, HEAD from GET) already shipped in this module and the DaoMaiViewPhone-Tigr server imports it; it is about 200 lines coupled to `Mux`, so no separate `tigr-router` module was created. `Mux` is the Go `ServeMux`/axum idea on top: `Handler` is the single small interface (Go's `http.Handler`), middleware wraps a handler, path parameters arrive in `req.param(name)`.

**Two server APIs because of the compiler.** Compiling a program with a `Handler` subclass for linux-x64 fails in `daomai` 0.2.4 (`call_virtual` is outside the Linux SSA pipeline). `PullSession` has no callbacks: the caller loops `feed` / `next_request` / `respond`, so it builds on every target. `Session`, `Mux` and `serve_listener` are the convenient version for targets that build class hierarchies.

**What I did not copy.** `httparse` is zero-copy over a borrowed slice; Tigr has no borrowed byte slices, so the parser decodes the head once (ASCII fast path) and cuts fields as zero-copy `str` slices. Go's `Header` is a `map[string][]string` that loses wire order and canonicalizes names; `Headers` keeps order and the sender's spelling. Go unfolds obsolete line folding and accepts `Transfer-Encoding` with `Content-Length`; this module rejects both.

## Breaking changes (v0.2.0)

The v0.1.22 exports all still exist. Behavior of the `str` API in `tigr_http.wire` and `tigr_http.transport` changed:

- `parse_request` and `parse_response` accept a body that contains a blank line (they used to split the whole message on the first `\r\n\r\n` into exactly two parts and reject it).
- `Content-Length` counts bytes. `"café"` is 5. Before, it was compared with the character count.
- Repeated header names are accepted. `headers` holds the joined value (`Cookie` lines joined with `; `, others with `, `); every line is in `header_lines`.
- Chunked bodies are decoded; `Transfer-Encoding` plus `Content-Length`, folded headers, whitespace before the colon and unknown versions are rejected.
- `serialize_response` accepts an empty `reason` (standard text) and reasons with spaces; `build_request` and `serialize_response` limit and measure bytes, not characters.
- `receive_request` and `request_once` read until the message is complete (several receives), not one.
- `serve_routed_*` match the path without the query string.
- `HttpRequest` and `HttpResponse` gained `body_bytes` and `header_lines`.

Migration: nothing to change for ASCII traffic. If you worked around the limits (for example a consumer that carries its own byte parser, as `core/server/srv_http.tg` of DaoMaiViewPhone-Tigr does), you can switch to `ServerConn`/`PullSession` and `Headers`; that is optional.

Consumers found in `E:\github`: `DaoMaiViewPhone-Tigr/core/server/srv_api.tg` imports `tigr_http.router` (`Router`, `RouteMatch`), which is unchanged. No other `tigr-*` repository imports `tigr_http`.

## Tests and golden vectors

```sh
powershell -NoProfile -ExecutionPolicy Bypass -File tests/run_tests.ps1 [-Daomai PATH] [-Linux]
```

Runs, from a clean checkout: the interpreter and native Windows builds of `core_test` (93 checks), `handler_test` (17), `golden_test` (236 comparisons), `fuzz_test` (5,310 runs) and the older probes, a loopback socket pair for both server styles (including a 70,000 byte POST), and with `-Linux` the Linux-safe programs cross-built for linux-x64 and run in WSL Debian. Last run: all steps passed.

`tests/golden/cases.src` lists 118 inputs (valid, malformed and truncated heads, request and response lines, header edge cases, `Content-Length` and chunked bodies, pipelining). `make_cases.ps1` turns them into `cases.tsv` (hex). Two small programs print what the references decide for the same bytes: `tests/golden/rust` (httparse 1.10.1, `cargo run --release -- ../cases.tsv`) gives `httparse.tsv`, and `tests/golden/go` (Go 1.27.4 `net/http.ReadRequest` and `ReadResponse`, body read with `io.ReadAll`) gives `go.tsv`. `golden_test.tg` requires the same method, target, version, header lines (in order for httparse, sorted for Go), consumed bytes, body and leftover, and the same ok / error / partial class.

`tests/golden/divergence.tsv` lists the 24 cases where this module deliberately decides differently, with the reason; the test fails if a listed case stops differing. Main ones: leading empty lines are skipped (Go rejects); obsolete folding and space before the colon are rejected (Go accepts); only HTTP/1.0 and 1.1 are accepted; `Transfer-Encoding` with `Content-Length`, `Transfer-Encoding` in HTTP/1.0 and an empty `Content-Length` are rejected (Go accepts); `Content-Length: 3, 3` is accepted (Go rejects); more than 100 headers are rejected (like httparse with 100 slots).

## Performance

Native release build, Windows x64, DaoMai 0.2.4, three runs (`tests/bench_parse.tg`):

| Measure | Result |
| --- | --- |
| Request head, 335 bytes, 8 headers (`parse_request_head`) | 62,000-66,000 requests/s, about 20 MB/s |
| `Content-Length` body, 1 MiB through `ServerConn` | 167-176 MB/s |
| Chunked body, 1 MiB in 8 KiB chunks | 72-77 MB/s |
| v0.1.22 `parse_request` (str, same request) | 33,000 requests/s |
| v0.2.0 `parse_request` (str shell over the byte core) | 25,000-27,000 requests/s |

The byte API parses about twice as fast as the old `str` parser; the `str` compatibility shell converts to bytes and back and is about 20% slower than v0.1.22 for a request without body. Hot spots found and fixed: `decode_utf8` was slower than a table lookup (35 vs 23 MB/s), the head is decoded once and cut with zero-copy slices (+55%), header-name lowercasing is cached (+30%), and body pieces are copied by slice (`list[a:b]`, 40 to 170 MB/s). Real sockets: a 70,000 byte POST round trip works over loopback on Windows and Linux.

## Targets

| Target | What ran |
| --- | --- |
| windows-x64 | everything: interpreter, native tests, loopback sockets (both server styles), fetch client |
| linux-x64 (WSL Debian, cross-built) | `core_test`, `golden_test`, `fuzz_test`, loopback with `PullSession` and `fetch` |

Not available on linux-x64 with DaoMai 0.2.4, reported to the compiler owner: virtual calls (so `Handler`, `Mux`, `Session`, `Stream` and `serve_listener` cannot be built there), writes to module variables, and float constants and arithmetic. `net` on Linux reads at most 4096 bytes per call, is limited to localhost, returns `-11` from `tcp_accept` while no client waits (`socket_accept` polls) and reads time out after five seconds. `daomai run` cannot execute C calls: build natively to use sockets. `sys.argv` includes the program path on Windows and not on Linux.

## Limits

- Socket adapters use `net.send` and `net.recv`, which carry UTF-8 text. Binary bodies are exact in the core but pass over a socket only when they are valid UTF-8, until a byte socket module (`tigr-net`, not released when this was written) provides a `Stream`. The adapters are the only code that depends on this.
- `fetch` and `post` speak `http://` to an IPv4 address or `localhost`: there is no DNS or TLS module yet. No redirects, cookies, pooling or timeouts.
- One request is in flight per `ClientConn`; there is no HTTP/2.
- Trailers are exposed, never validated against the `Trailer` header.

## API reference

The signatures are in [MODULE_MAP.md](MODULE_MAP.md). Every public symbol has a docstring.

## Origin

The wire rules are implemented from RFC 9110 and RFC 9112. The designs compared and the reference outputs for the golden vectors come from Rust [httparse](https://github.com/seanmonstar/httparse) 1.10.1 (MIT OR Apache-2.0) and Go [`net/http`](https://pkg.go.dev/net/http) and `net/textproto` (go1.27.4, BSD-3-Clause); design ideas (not code) also come from Rust `http`, `hyper` (h1) and `axum` routing, and Go `ServeMux`, `chi` and `httprouter`, known from their documentation. No upstream source code is copied. The upstream notices are in [LICENSE-UPSTREAM](LICENSE-UPSTREAM); this module is under the [MIT license](LICENSE).
