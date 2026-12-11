# tigr-http

Register and match native HTTP routes, and parse/serialize bounded HTTP/1.x
messages. Literal paths use direct lookup. Parameter and wildcard paths use
specificity ranking, and exact paths keep their precedence when the requested
method is unsupported.

## Capabilities

Install with `daomai install tigr-http`. Imports: `tigr_http`. No external Tigr packages. Socket helpers use the built-in `net` module. Verified targets: Windows x64 and Linux x64. See the [consumer example](#import).

| Task | Public API | Source owner |
| --- | --- | --- |
| Register and resolve HTTP routes using literal, parameter or wildcard paths | `Router.add`, `Router.mount`, `Router.resolve` | `tigr_http/router.tg` |
| Build requests and parse or serialize HTTP messages | `build_request`, `parse_request`, `parse_response`, `serialize_response` | `tigr_http/wire.tg` |
| Run one client exchange or a finite sequential server loop | `request_once`, `serve_once`, `serve_routed_n` | `tigr_http/transport.tg` |
| Compose bounded JSON response bodies | `json_string`, `json_array`, `json_object` | `tigr_http/json.tg` |

The wire codec handles bounded HTTP/1.x messages. Socket helpers require a native build. Callers manage clients and listeners, TLS, redirects and connection pooling.

## Install

Run from the consumer project's directory.

```sh
daomai install tigr-http
```

You can also pass the exact ZIP URL listed in [the release](https://github.com/conkiubebong/tigr-http/releases/latest) to `daomai install`.

## Import

Save as `app.tg` and run `daomai run app.tg` after installation:

```tigr
from tigr_http import Router, build_request, parse_request

router = Router()
assert router.add("GET", "/health", 7)
raw = build_request("GET", "/health", "localhost", {}, "")
request = parse_request(raw)
assert request.method == "GET"
print(router.resolve(request.method, request.target).handler_id)
```

This prints `7` without opening a socket.

The public import is `tigr_http`; submodules are available as `tigr_http.router`, `tigr_http.wire`, `tigr_http.transport` and `tigr_http.json`.

The package uses one directory organized by responsibility:

```text
tigr_http/__init__.tg   # stable public package entry
tigr_http/json.tg        # bounded JSON response composition
tigr_http/router.tg      # route registration and matching
tigr_http/transport.tg   # bounded socket lifecycles
tigr_http/wire.tg        # HTTP/1.x parsing and serialization
```

`tigr_http/__init__.tg` re-exports the public API. The ZIP contains the
`tigr_http/` package. Test programs live in the source checkout.

`tigr_http.json` provides bounded scalar, array and object JSON composition.
Values are explicit JSON tokens, duplicate object names are rejected, and
string/object/array size budgets return an empty result instead of allocating
unbounded output. It is intended for safe route responses, not as a schema or
reflection system.

`tigr_http.wire` provides `build_request`, `parse_request`, `parse_response` and
`serialize_response` without opening sockets. It enforces a maximum message
size, header count, duplicate header rejection, content-length consistency and
CR/LF header-injection checks. The caller still owns the listener, TLS,
timeouts and handler lifecycle; a full server and socket client are separate
milestones. `tigr_http.transport` connects the wire layer to Tigr's native
`net` module for one bounded request/response exchange; the caller owns
listener lifecycle, concurrency, TLS and shutdown policy. `serve_once` is a
bounded convenience lifecycle: accept one client, validate one request, send
one response and close that client. It never starts a background worker or
silently chooses a concurrency model.

`serve_routed_n` provides an explicit finite loop for a caller-owned listener.
It accepts and closes at most the requested number of clients, dispatches each
through the same router, and returns the number served. It is sequential by
design so a scheduler or worker pool remains an application decision.

`request_once` is the matching bounded client lifecycle: it connects, sends one
already validated request, parses one response and closes the socket. It does
not add pooling, redirects, TLS or background workers; those remain explicit
application policies.

The wire and transport source is shared across targets. The Linux native path
uses explicit dictionary key views, avoiding tuple materialization in the
current SSA backend; Windows and Linux release probes both pass.

## Test

The package has no external module dependencies. From the source checkout,
build and run the release-profile test:

```sh
daomai build tests/router_probe.tg --path . --release -o module-test
./module-test
```

On Windows use `module-test.exe` for the output and executable. Verified native hosts: windows-x64, linux-x64.
The router probe exits with status 42 after its assertions pass. The strict wire
probe and its native release build both exit with status 0.

## Runtime measurement

With 64 fixed routes and one parameter route, the native release benchmark resolved and checked 40,000 exact paths. Three alternating process runs produced a median of 452 to 121 ms on Windows x64 and 369 to 76 ms on Linux x64 under WSL. A separate Linux sample used 38,016 KiB before and 23,616 KiB after. The measurements compare the previous router with the indexed version and include process startup. HTTP networking and request throughput require a server and load-test client.

The server and client layers can build on the distinct API examples in [Axum](https://github.com/tokio-rs/axum), [Hyper](https://github.com/hyperium/hyper), [Go net/http](https://pkg.go.dev/net/http) and [fasthttp](https://github.com/valyala/fasthttp).

## Metadata and license

[update.json](update.json) records the release ZIP, SHA-256, public imports and dependencies.

[LICENSE](LICENSE)
## API reference

Import these names from `tigr_http` or their corresponding submodule. The transport requires native TCP and reads a request or response with a single receive call. Use the wire API separately when you need to assemble a message across reads.

| Submodule | API | Behavior |
| --- | --- | --- |
| `router` | `Router()`, `RouteMatch` | Create a route table and inspect a result's `status`, `handler_id`, `params` and `allow`. |
| `router` | `Router.add`, `Router.mount`, `Router.resolve` | Register a route, copy a group under a literal prefix or resolve a path without its query string. Resolve returns status `200`, `400`, `404` or `405`; captures preserve percent escapes. |
| `wire` | `HttpRequest`, `HttpResponse` | Hold request or response metadata and body. An empty request method or response status `0` signals that parsing failed. |
| `wire` | `build_request`, `serialize_response` | Format a bounded HTTP/1.1 message. Return an empty string when validation or the size check fails. |
| `wire` | `parse_request`, `parse_response` | Parse one complete HTTP/1.x message, with limits on input size and header count. |
| `json` | `JsonField`, `json_string`, `json_int`, `json_bool`, `json_null` | Hold a named, already encoded value or create an encoded scalar token. |
| `json` | `json_array`, `json_object` | Compose caller-supplied JSON tokens into a bounded array or object. Duplicate object keys or an exceeded budget yield an empty string. |
| `transport` | `receive_request` | Receive once from a connected socket and parse the bytes. An empty method signals that the read did not contain a valid complete request. |
| `transport` | `send_response` | Serialize and send one response on a caller-owned socket. Return the send byte count or `-1` if serialization fails. |
| `transport` | `request_once` | Connect, send one request, receive once, close and parse the response. Status `0` signals an invalid request, an invalid response or a failure represented as a negative connect or send result. Native errors follow `net`'s error policy. |
| `transport` | `serve_once` | Accept one client, validate its request and send the supplied response. Return the send byte count or `-1` on failure. |
| `transport` | `serve_routed_once` | Accept one client and select a response by handler ID. Return a send byte count or `-1` on failure. The router can produce 404 or 405 responses. |
| `transport` | `serve_routed_n` | Serve up to the supplied client count sequentially and return the count served, or `-1` on a failed exchange. The listener stays caller-owned. |

### `tigr_http/json.tg`

- `def json_string(value: str, max_bytes: int = 1048576) -> str:`
- `def json_int(value: int) -> str:`
- `def json_bool(value: bool) -> str:`
- `def json_null() -> str:`
- `def json_array(values: list[str], max_bytes: int = 1048576) -> str:`
- `def json_object(fields: list[JsonField], max_bytes: int = 1048576) -> str:`

### `tigr_http/router.tg`

- `def add(self, method: str, pattern: str, handler_id: int) -> bool:`
- `def mount(self, prefix: str, child: Router) -> bool:`
- `def resolve(self, method: str, path: str) -> RouteMatch:`

### `tigr_http/transport.tg`

- `def receive_request(sock: int, max_bytes: int = 1048576) -> HttpRequest:`
- `def send_response(sock: int, response: HttpResponse, max_bytes: int = 1048576) -> int:`
- `def request_once(host: str, port: int, request: str, max_bytes: int = 1048576) -> HttpResponse:`
- `def serve_once(listener: int, response: HttpResponse, max_bytes: int = 1048576) -> int:`
- `def serve_routed_once(listener: int, router: Router, responses: dict[int, HttpResponse], max_bytes: int = 1048576) -> int:`
- `def serve_routed_n(listener: int, router: Router, responses: dict[int, HttpResponse], max_requests: int, max_bytes: int = 1048576) -> int:`

### `tigr_http/wire.tg`

- `def build_request(method: str, target: str, host: str, headers: dict[str, str], body: str, max_bytes: int = 1048576) -> str:`
- `def parse_response(raw: str, max_bytes: int = 1048576, max_headers: int = 100) -> HttpResponse:`
- `def parse_request(raw: str, max_bytes: int = 1048576, max_headers: int = 100) -> HttpRequest:`
- `def serialize_response(response: HttpResponse, max_bytes: int = 1048576) -> str:`




## Module map

See [MODULE_MAP.md](MODULE_MAP.md) for source ownership, public API signatures and import/dependency edges.

