# tigr-http

HTTP/1.1 client and server for Tigr. Includes sans-IO parsing and serialization, a handler/mux server API, a client session, multipart, SSE, WebSocket upgrade, static file serving, and JSON helpers.

## Install

```
daomai install tigr-http
```

## Quick start

```tigr
from tigr_http.stream import fetch, post, FetchResult
from tigr_http.message import Limits, text_response
from tigr_http.server import Handler, Mux, Session
from tigr_http.transport import serve_routed_n

# GET request
limits: Limits = Limits()
result: FetchResult = fetch("http://127.0.0.1:8080/hello", limits)
if result.ok:
    print(str(result.response.status))

# POST request
body: list[int] = [104, 105]
result2: FetchResult = post("http://127.0.0.1:8080/data", "text/plain", body, limits)

# Simple server
class HelloHandler(Handler):
    def serve(self, req: Request) -> Response:
        return text_response(200, "hello\n")

mux: Mux = Mux()
mux.get("/hello", HelloHandler())
serve_routed_n("127.0.0.1", 8080, mux, 10)
```

## API

### Client

- `fetch(url: str, limits: Limits) -> FetchResult` — GET `url` (`http://` only); returns a `FetchResult`.
- `post(url: str, content_type: str, body: list[int], limits: Limits) -> FetchResult` — POST `body` to `url`.
- `do_request(url: str, req: Request, limits: Limits) -> FetchResult` — Send an arbitrary `Request`.
- `split_url(url: str) -> Target` — Parse an `http://` or `https://` URL into `Target`.

### `FetchResult`
- `ok: bool` — `True` on success.
- `error: str` — Error tag when `ok` is `False`.
- `response: Response` — The HTTP response.

### Server

- `Handler` — Base class. Override `serve(req: Request) -> Response`.
- `Mux(Handler)` — Route by method and path pattern.
  - `get(pattern: str, handler: Handler) -> bool`
  - `post(pattern: str, handler: Handler) -> bool`
  - `put(pattern: str, handler: Handler) -> bool`
  - `delete(pattern: str, handler: Handler) -> bool`
  - `handle(method: str, pattern: str, handler: Handler) -> bool`
- `serve_routed_once(host: str, port: int, mux: Mux) -> None` — Accept and serve one request.
- `serve_routed_n(host: str, port: int, mux: Mux, n: int) -> None` — Serve `n` requests.

### Messages

- `Request` — HTTP request. Fields: `method`, `path`, `version`, `headers`, `body`.
- `Response` — HTTP response. Fields: `status`, `headers`, `body`.
- `text_response(status: int, body: str) -> Response` — Build a plain-text response.
- `bytes_response(status: int, body: list[int]) -> Response` — Build a binary response.

### `Headers`
- `get(name: str) -> str`
- `set(name: str, value: str) -> None`
- `add(name: str, value: str) -> None`

### `Router`
Path-pattern router used by `Mux`. Literal paths beat parameters; parameters beat wildcards.

### JSON helpers

- `json_object(fields: list[JsonField]) -> str`
- `json_array(items: list[str]) -> str`
- `json_string(s: str) -> str`
- `json_int(n: int) -> str`
- `json_bool(b: bool) -> str`
- `json_null() -> str`

## Platform support

| Platform | Status |
|----------|--------|
| Windows x64 | ✅ |
| Linux x64 | ✅ |
| Android ARM64 | ✅ |

## License
MIT or Apache-2.0 — see LICENSE files.
