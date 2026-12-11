# tigr-http

HTTP/1.1 for Tigr. A sans-IO protocol core (parsing and serialization, chunked encoding, keep-alive, pipelining, limits, smuggling defences) with byte bodies; **streaming of large bodies in both directions**; **multipart/form-data** reading and writing; **ranges and conditional requests** (Go `http.ServeContent`); a **server and a client over tigr-net** (many connections in one loop, limits, timeouts, graceful shutdown, a replaceable transport for TLS); static files; gzip; cookies; routing with path parameters; and the older handler API.

Install with `daomai install tigr-http`. Import `tigr_http` (package) or a submodule. The core needs nothing else; the socket, file, gzip and cookie layers need the modules listed under [Install](#install).

## Capabilities

| Task | Public API | Source |
| --- | --- | --- |
| Parse a request or response head, find body framing | `parse_request_head`, `parse_response_head`, `request_framing`, `response_framing`, `ChunkDecoder` | `parser.tg` |
| Parse one whole message from a byte buffer | `parse_request_bytes`, `parse_response_bytes` | `oneshot.tg` |
| Serialize heads, chunks, whole messages | `serialize_request_head`, `serialize_response_head`, `encode_chunk`, `encode_last_chunk`, `request_to_bytes`, `response_to_bytes` | `serialize.tg` |
| Hold messages and headers | `Request`, `Response`, `Headers`, `Limits`, `canonical_key`, `reason_phrase` | `message.tg`, `headers.tg` |
| Drive one connection without I/O | `ServerConn`, `ClientConn`, `Event` (`respond_length_head`, `respond_stream_data`, `respond_stream_head` for streamed answers) | `conn.tg` |
| Serve requests with a pull loop (any target) | `PullSession` | `pull.tg` |
| **Serve many connections over sockets** | `http_listen`, `HttpServer.poll`, `respond`, `respond_stream`, `send`, `finish`, `reject`, `shutdown`, `detach`, `ServerConfig`, `ServerEvent` (`SE_*`) | `netserver.tg` |
| **Stream a large request body to a sink, a large response from a source** | `ServerConfig.stream_over`, events `SE_HEAD` / `SE_DATA` / `SE_END`, `respond_stream(id, resp, length)` + `send` + `finish`, `can_send`, `ClientStream.send_data` / `read_data` | `netserver.tg`, `netclient.tg` |
| **Multipart form data** | `MultipartParser` (events `MP_PART`, `MP_DATA`, `MP_PART_END`, `MP_DONE`), `parse_form`, `boundary_of`, `MultipartWriter`, `valid_boundary` | `multipart.tg` |
| **Ranges, ETag, If-* preconditions, 304, 206, 416, multipart/byteranges** | `plan_content`, `ContentInfo`, `ServePlan`, `BodyCursor`, `parse_range`, `etag_for`, `make_boundary` | `serve.tg` |
| **Static files** (Windows / Linux adapters over tigr-fs) | `serve_file`, `serve_static`, `pump_files`, `clean_url_path` | `static_windows.tg`, `static_linux.tg`, `mimetypes.tg` |
| **gzip responses and request bodies** (tigr-compression) | `compress_response`, `GzipStream`, `start_gzip_stream`, `gunzip_request`, `accepts_encoding`, `encoding_quality` | `gzip.tg`, `negotiate.tg` |
| **Cookies** (tigr-cookie) | `request_cookies`, `request_cookie`, `set_cookie`, `delete_cookie`, `jar_apply`, `jar_store` | `cookies.tg` |
| **A replaceable transport (TLS hook)** | `ServerConfig.layered`, `take_cipher_in`, `feed_plain`, `take_plain_out`, `queue_cipher_out`, events `SE_CIPHER` / `SE_PLAIN` | `netserver.tg` |
| Media type parameters, HTTP dates | `parse_media_type`, `format_http_date`, `parse_http_date` | `params.tg`, `httpdate.tg` |
| Route by method and path pattern (`/users/{id}`, `/files/{*rest}`) | `Router.add`, `Router.mount`, `Router.resolve` | `router.tg` |
| Handlers and middleware (class hierarchies; windows-x64 and the interpreter) | `Handler`, `Mux`, `Middleware`, `SetHeader`, `MaxBody`, `Session` | `server.tg` |
| Make requests (collect small answers) | `http_get`, `http_post`, `ClientSession`, `split_url`, `fetch`, `post` | `netclient.tg`, `client.tg`, `stream.tg` |
| `str` API of v0.1.x | `parse_request`, `parse_response`, `build_request`, `serialize_response`, `request_once`, `serve_once` | `wire.tg`, `transport.tg` |

## Install

```sh
daomai install tigr-http                 # the core (nothing else is needed)
daomai install tigr-net                  # netserver, netclient
daomai install tigr-fs-0.1.1             # static files (Windows also: tigr-win32-0.1.0)
daomai install tigr-bytesutil-0.1.5      # gzip needs these five
daomai install tigr-base64-0.1.5
daomai install tigr-deflate-0.2.0
daomai install tigr-compression-0.2.0
daomai install tigr-checksums-0.2.0
daomai install tigr-url-0.2.0            # cookies need these two
daomai install tigr-cookie-0.1.0
```

`daomai install` does not install dependencies (compiler gap 7): install what the submodules you import need. On Linux put the one-line file of tigr-net next to the program, `tigr_net_sys.tg`: `from tigr_net.linux.sys import *`.

**Read this before running a server for a long time.** The native runtime never frees the values of a type that the ownership checker marked shared, and one finding in any imported module is enough to mark `list[int]` shared for the whole program (see [Memory](#memory-the-strict-checker-and-the-runtime)). `tigr-net` 0.2.1 has such findings: a server built against it grows by 8 bytes per byte transferred. A corrected copy is in the coordination repository (`work/ecosystem/tigr-net-strict`, ten small changes in `addr.tg` and `sock.tg`; pass it with `--path`); everything in this module passes `daomai --strict`, so with that copy the server stays at a few MB.

## Use

A server (`tests/net_srv.tg` is a complete one with every feature):

```tigr
from tigr_http.netserver import ServerConfig, HttpServer, ServerEvent, http_listen, SE_NONE, SE_REQUEST
from tigr_http.message import text_response

cfg = ServerConfig()
srv = http_listen("127.0.0.1:8080", cfg)
while True:
    ev = srv.poll(100)                 # all I/O happens here; one event per call
    if ev.kind == SE_REQUEST:          # a whole request, body in ev.request.body
        srv.respond(ev.conn_id, text_response(200, "hello\n"))
```

Large uploads (`cfg.stream_over = 65536`: bigger or chunked bodies arrive in pieces, nothing is held):

```tigr
# SE_HEAD: ev.request without a body, ev.expect_continue. Refuse early with srv.reject(id, 413, "too big"),
# or accept with srv.send_continue(id). Then SE_DATA pieces (ev.data), then SE_END.
# Send each piece to a file (tigr-fs append_file), a hash, a multipart parser...
```

Large downloads, from memory or a file, with backpressure:

```tigr
srv.respond_stream(id, resp, 100000000)      # Content-Length known; -1 = chunked
# in the loop, while srv.can_send(id): srv.send(id, next_piece); at the end srv.finish(id)
# or let the server do it: serve_file(srv, id, req, "/var/www/video.mp4") / serve_static(srv, id, req, root, req.param("path"))
# and call pump_files(srv) once per loop turn (tigr_http.static_windows or static_linux).
```

Multipart (sans-IO, any piece size):

```tigr
from tigr_http.multipart import MultipartParser, MultipartLimits, boundary_of, MP_PART, MP_DATA, MP_PART_END, MP_DONE, MP_NEED_DATA

p = MultipartParser(boundary_of(req.headers.get("Content-Type")), MultipartLimits())
p.feed(piece)                          # repeat; p.feed_eof() when the body ends
ev = p.next()                          # until MP_NEED_DATA
# MP_PART: ev.part.form_name(), ev.part.file_name(), ev.part.headers; MP_DATA: ev.data; MP_PART_END; MP_DONE
```

Ranges and conditional requests as a pure decision (what `serve_file` uses):

```tigr
from tigr_http.serve import ContentInfo, plan_content, BodyCursor
plan = plan_content(req, ContentInfo(size, mtime, etag, "text/plain"), boundary)
# plan.status (200, 206, 304, 412, 416), plan.headers, plan.send_size; BodyCursor walks the byte ranges to send
```

A client with streaming bodies (`tests/net_cli.tg`): `s = http_open("host:port", 5000, ClientConfig())`, `s.send_head(req, length)` (-1 = chunked), `s.send_data(piece)`, `s.end_request()`, `s.read_head()`, `s.read_data()` until `s.done`.

The sans-IO core, unchanged from 0.2:

```tigr
from tigr_http.message import Limits, text_response
from tigr_http.pull import PullSession
from tigr_http._bytes import utf8, decode_all

session = PullSession(Limits())
out = session.feed(utf8("GET /hi HTTP/1.1\r\nHost: x\r\n\r\n"))
req = session.next_request()
print(decode_all(session.respond(text_response(200, "hello"))))
```

## Design

**Sans-IO core, thin adapters.** `ServerConn` and `ClientConn` are state machines fed with bytes that report events; they own no socket and no clock. `netserver` and `netclient` are the only code that touches sockets (`tigr_net.Poller`, `try_read`, `try_write`), and they are plain functions and concrete classes: no virtual calls, no module variables, so they build for linux-x64 where `Handler` hierarchies cannot. One loop serves any number of connections: each `poll` call does the I/O that is ready and returns one event; a connection waiting for its answer is not read ahead beyond `max_input_buffered`, and an answer is not produced beyond `max_output_pending`, so memory per connection is bounded.

**Streaming.** `ServerConn` already delivers a body as `EV_DATA` events; 0.3 adds the pieces around it: `Limits.max_stream_bytes` (the cap a streaming server enforces on a body it never holds), `respond_length_head` + `respond_stream_data` for an answer of known length, a decision per request (`stream_over`), `Expect: 100-continue` under the application's control, early refusal (`reject`), and backpressure (`can_send`, `SE_DRAINED`). A file is read in 64 KiB pieces by `pump_files`; a 100 MB upload or download keeps the server at 28 to 52 MB (measured, below). Why not `Read`/`Write` interfaces like Go's `io`: the Linux back end of DaoMai 0.2.4 rejects virtual calls, so the source and the sink are the loop itself: you receive pieces and send pieces.

**Multipart** is a streaming state machine with the decisions of Go `mime/multipart` (preamble and epilogue ignored, a boundary counts only before white space, a line end or `--`, bare LF files, folded headers, transport padding). Where Go and this module differ, it is listed under [Tests](#tests-and-golden-vectors). Rust `multer` agrees with Go on 42 of the 65 corpus cases; the 23 differences are its own choices (it rejects bare LF, requires `Content-Disposition`, ...) and are not followed.

**Content serving is a decision, not an action.** `plan_content` is Go `serveContent`: it gives the status, the headers and the list of byte ranges; a cursor hands the pieces out. So the same code serves a file, a buffer, a ZIP entry or a generated stream, and it is tested against Go byte for byte without any I/O.

**A replaceable transport.** With `cfg.layered = True` the server stops reading plaintext from the socket: ciphertext waits for `take_cipher_in` (announced by `SE_CIPHER`), plaintext goes in with `feed_plain`, the answer waits in `take_plain_out` (`SE_PLAIN`) and the bytes for the socket go in with `queue_cipher_out`. That is the whole interface; a TLS engine such as the sans-IO `tls.Connection` of tigr-tls sits between the four calls (about 20 lines). No TLS code is here. `tests/net_srv.tg` runs it with an XOR layer and the Go client (`layer_xor=1`), over Windows and Linux.

**Ownership checker clean.** Every module of the core, the netserver, netclient, multipart, serve, params, gzip, cookies and the static adapters pass `daomai build --strict`. That needed API shapes that differ from 0.2 in small ways (see Breaking changes). The only exception is `server.tg` / `streams.tg` (`Mux.handle`, `serve_stream`), which store a handler passed to a method; Tigr cannot express that under `--strict` (compiler gap 2), so `Mux.route` is the strict-friendly way.

**Limits** (`Limits` and `ServerConfig`): head 64 KiB, header lines, line length, body 10 MiB, stream cap, trailers, chunk extensions, connections (503 beyond `max_connections`), `head_timeout_ms` (408), `idle_timeout_ms`, `body_timeout_ms` (408), `write_timeout_ms` (peer that does not read is dropped), `max_requests_per_conn`, buffered input and output per connection. `shutdown(grace_ms)` stops accepting, finishes running exchanges with `Connection: close`, closes idle connections and the rest at the deadline.

**Request smuggling defences and the rest of the 0.2 design** (byte bodies, ordered multi-map headers, strict framing, keep-alive and pipelining rules, response validation) are unchanged; see the 0.2.0 README text kept in the sources' module docstrings.

## Memory, the strict checker and the runtime

Native Tigr frees owned values at the end of their scope, but only when the ownership pass can prove who owns them. A violation anywhere (E0403, E0406, E0407, E0650...) makes the values of that type *shared*, together with every type reachable from it, program-wide, and shared values are not freed. `daomai build` without `--strict` accepts the program and the leak is silent. For a server this is the difference between a flat 30 MB and a process that grows by the size of everything it has transferred. Practical rules:

- build servers with `--strict` (it refuses until every module passes) or look at `daomai build --explain-shared`;
- until tigr-net, tigr-deflate and tigr-compression pass `--strict`, use the corrected tigr-net copy and keep gzip out of long-running servers (or accept the growth: `GzipStream`/`compress_response` allocate per response);
- the findings and reproduction commands are in `work/ecosystem/compiler-gaps-http.md` (item 1).

## Compression

`tigr_http.gzip` compresses a body that is in memory (`compress_response`: only when the client accepts gzip, the type is compressible, the body is at least `min_bytes`, not partial, not already encoded, not `no-transform`; weak `ETag`, `Vary`), a streamed body (`GzipStream.feed` / `sync` / `finish`) and inflates request bodies with a size cap (`gunzip_request`, bomb protection: 33 checks in `tests/test_optional.tg`). Static files can use a precompressed `name.gz` sibling (`Content-Encoding`, `Vary`) with no compression at run time. Speed is that of tigr-compression (about 3 to 5 MB/s compressing).

## Breaking changes (v0.3.0)

Everything exported by 0.2.0 still exists and behaves the same on its documented paths. Changes:

- **`PullSession.req` and `.ready` internals are gone**; use `next_request()` (unchanged). `PullSession(limits)` sets `limits.max_stream_bytes = 0` (a buffering session never streams).
- **`ChunkDecoder` keeps the three limits it needs as integers** instead of a reference to the `Limits` object, and `take_out()` returns a copy of the pending bytes.
- **`Limits` gained `max_stream_bytes`** (default 0 = unchanged), `copy()` and `request_body_cap()`; `Request.copy()`, `Response.copy()`, `Headers.copy()` (faster: no key recomputation) and `Framing.assign()` are new.
- **A constructor that stores a `Limits` consumes it under `--strict`** (`ServerConn(lim)` moves `lim`; pass a fresh one or `lim.copy()`). Without `--strict` nothing changes. The socket helpers of 0.2 (`stream.tg`) copy the limits they are given.
- **`Event.request`/`.response`/`.trailers` of `ServerConn`/`ClientConn` are copies** of what the parser built (they were the same objects); mutate yours freely.
- `Mux.handle` and its shortcuts are unchanged (and still not strict-clean); `Mux.route()` is new, and a route whose handler was never appended answers 500 instead of failing an index check.
- `ClientConn.send_request_head_length` and `ServerConn.respond_length_head` / `response_done` are new.
- The private helper class `_Src` of `parser.tg` changed its method signature (`piece(buf, a, b)`); it was never exported.

Consumers found in `E:\github`: `DaoMaiViewPhone-Tigr/core/server/srv_api.tg` imports `tigr_http.router` (unchanged); `tigr-websocket` 0.3.0 imports `PullSession`, `ClientConn`, `Headers`, `Request`, `Response`, `Limits` from v0.2.0 (compatible: no signature changed). No other `tigr-*` module imports `tigr_http`.

## Tests and golden vectors

```sh
powershell -NoProfile -ExecutionPolicy Bypass -File tests/run_tests.ps1 [-Daomai PATH] [-Linux] [-Interop] [-Net PATH]
```

From a clean checkout it runs, in the interpreter (also with `--strict`), natively and, with `-Linux`, in WSL Debian:

| Test | Compares with | Checks |
| --- | --- | --- |
| `core_test`, `handler_test`, `fuzz_test`, probes | unit tests; fuzz at 1, 2, 3, 7, 64 byte pieces | 93, 17, 5,310 runs |
| `golden_test` | Rust httparse 1.10.1 and Go `net/http.ReadRequest`/`ReadResponse` (118 cases, 24 documented divergences) | 236 |
| `golden_serve` | Go `http.ServeContent` (go1.27.4): 127 request shapes over `Range`, `If-Range`, `If-Match`, `If-None-Match`, `If-(Un)Modified-Since`, HEAD, POST; status, headers and body bytes | 459 |
| `golden_multipart` | Go `mime/multipart.Reader`: 65 bodies (preamble, epilogue, boundary look-alikes, bare LF, padding, truncation at every point, folded and malformed headers, odd names) fed whole and in pieces of 1, 2, 5, 17, 4096 bytes; plus the writer | 397 |
| `golden_params` | Go `mime.ParseMediaType`: 59 values (quotes, escapes, RFC 2231 `*` and continuations, duplicates, junk) | 59 |
| `test_optional` | gzip round trips, limits and bomb refusal, `Accept-Encoding` q-values, cookies (header parsing, `Set-Cookie`, a jar over two exchanges) | 33 |
| `interop/run_interop.ps1` | the server against the Go `net/http` client; the Tigr client against a Go server | 89 (Windows) and 89 (Linux) |

Differences from Go that are decisions, each checked by the test: truncated part headers or a truncated final delimiter line are errors here (Go reports a clean end of input), a space before the colon of a part header is rejected (RFC 9112), and the bytes handed out before a truncation error differ by the held-back delimiter prefix. Multipart `file_name()` returns the parameter as sent; `base_name()` strips directories (both separators).

`tests/golden/multipart/rust` (multer 3.1.0) and the three Go programs regenerate the vectors; `multer.tsv` is the second oracle (42 of 65 agree with Go, see Design).

The interop run (`tests/interop`) starts the Tigr server (`net_srv.tg`) and the Go client (`main.go`) and checks: keep-alive, pipelining, echo, 404/405/HEAD/204, smuggling shapes (`Content-Length` with `Transfer-Encoding`, space before colon), HTTP/1.0, bad version; static files with every range form, multipart/byteranges parsed by Go, 304/412, `If-Range`, precompressed gzip, traversal attempts (`..`, `%2e%2e`, `%5c`, NUL, bad escapes); multipart uploads from Go (fields, 1 MB, boundary look-alike, quoted file names, 50 MB) and a body written by `MultipartWriter` read by Go; uploads (Content-Length, chunked, to a file with a SHA-256 comparison, 100-continue accepted and refused) and downloads (Content-Length, chunked) of the configured size with the server's peak memory; limits (head, request line, body cap, slow head and body 408, idle close, requests per connection, 503 at the connection limit); a replaced transport; graceful shutdown with a download in flight; and the Tigr client against a Go server.

## Performance

Native release build, DaoMai 0.2.4, this machine (loopback, Go client; one process, no threads):

| Measure | Windows x64 | linux-x64 (WSL Debian) |
| --- | --- | --- |
| Upload, `Content-Length`, streamed to a counter | 49 MB/s (100 MB in 2.0 s) | 32 MB/s |
| Upload, chunked | 46 MB/s | 26 MB/s |
| Download, `Content-Length`, generated | 38 MB/s (100 MB in 2.6 s) | 32 MB/s |
| Download, chunked | 23 MB/s | 29 MB/s |
| Peak memory of the server for 100 MB in each direction | 52 MB (13 MB at start) | 28 MB (9 MB at start) |
| Multipart parse (`tests/bench_http3.tg`, 8 MB file part, 64 KiB pieces) | about 47 MB/s | |
| `plan_content` with a range and a conditional | about 59,000 per second | |
| `parse_media_type` of a `Content-Disposition` | about 120,000 per second | |
| 0.2 core: request head parse; `Content-Length` body; chunked body | 62,000 to 66,000 per second; 167 to 176 MB/s; 72 to 77 MB/s | |

The transfers are limited by the per-byte conversion between `list[int]` (the HTTP core) and `list[u8]` (the socket layer) and by the poll loop, not by the protocol code.

## Targets

| Target | What ran |
| --- | --- |
| windows-x64 | everything: interpreter, `--strict`, native, loopback, the interop run with the Go client, 100 MB transfers |
| linux-x64 (WSL Debian 12, cross-built) | core, golden (httparse, Go serve, multipart, params), fuzz, loopback with `PullSession`, and the full interop run: `net_srv` (server) and `net_cli` (client) built for Linux, Go client and Go server run in WSL, 89 checks, 100 MB transfers |

Not run: macOS and Android (tigr-net does not support them); `gzip` and `cookies` on Linux (tigr-deflate and tigr-cookie list windows-x64 only); `server.tg`/`streams.tg` on Linux (virtual calls). TLS: only the transport interface exists and is tested with a stand-in layer; no TLS code is in this module.

## Limits

- HTTP/1.1 only; no HTTP/2 (see tigr-http2), no `Upgrade` helper besides `take_upgraded` and `detach` (the WebSocket adapter in tigr-websocket 0.3 does its own handshake).
- `netclient` speaks `http://` to a host or address that tigr-net can dial; no redirects, no pooling, no TLS (use `tls_net.tls_dial` with `ClientSession`).
- Static files: no directory listing, no `Content-Type` sniffing (unknown extension gives `application/octet-stream`), 64 KiB pieces, a file changing while it is sent is not detected.
- `gzip` leaks until tigr-deflate and tigr-compression pass `--strict`.
- Names in the Router captures are not percent-decoded (`clean_url_path` decodes a path for the file system).
- The old text socket helpers (`stream.tg`, `transport.tg`) read at most 4096 bytes per call and carry UTF-8 text only.

## API reference

The signatures are in [MODULE_MAP.md](MODULE_MAP.md). Every public symbol has a docstring.

## Origin

The wire rules are implemented from RFC 9110, RFC 9111 (conditional requests), RFC 9112, RFC 2046 and RFC 7578; RFC 2231 for parameters. The designs compared and the reference outputs for the golden vectors come from Rust [httparse](https://github.com/seanmonstar/httparse) 1.10.1 (MIT OR Apache-2.0) and [multer](https://github.com/rwf2/multer) 3.1.0 (MIT), and Go [`net/http`](https://pkg.go.dev/net/http) (`fs.go` `ServeContent`), `mime`, `mime/multipart` and `net/textproto` (go1.27.4, BSD-3-Clause); design ideas (not code) also come from Rust `http`, `hyper` and `axum`, tower-http `ServeDir`, and Go `ServeMux`, `chi` and `httprouter`, known from their documentation. No upstream source code is copied. The upstream notices are in [LICENSE-UPSTREAM](LICENSE-UPSTREAM); this module is under the [MIT license](LICENSE).
