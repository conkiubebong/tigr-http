# Module map

Public API and dependency map for **tigr-http**, checked against its package exports.

- Distribution/import identifiers: `tigr_http`

## Capabilities

Install with `daomai install tigr-http`. Imports: `tigr_http`. No external Tigr packages. Socket helpers use the built-in `net` module. Verified targets: Windows x64 and Linux x64. See the [consumer example](README.md#import).

| Task | Public API | Source owner |
| --- | --- | --- |
| Register and resolve HTTP routes using literal, parameter or wildcard paths | `Router.add`, `Router.mount`, `Router.resolve` | `tigr_http/router.tg` |
| Build requests and parse or serialize HTTP messages | `build_request`, `parse_request`, `parse_response`, `serialize_response` | `tigr_http/wire.tg` |
| Run one client exchange or a finite sequential server loop | `request_once`, `serve_once`, `serve_routed_n` | `tigr_http/transport.tg` |
| Compose bounded JSON response bodies | `json_string`, `json_array`, `json_object` | `tigr_http/json.tg` |

The wire codec handles bounded HTTP/1.x messages. Socket helpers require a native build. Callers manage clients and listeners, TLS, redirects and connection pooling.

## Source ownership

- `tigr_http/__init__.tg`
- `tigr_http/json.tg`
- `tigr_http/router.tg`
- `tigr_http/transport.tg`
- `tigr_http/wire.tg`

## Public API

- `tigr_http/__init__.tg` re-exports `JsonField`, `RouteMatch`, `Router`, `HttpRequest`, `HttpResponse` and the free functions below.
- `tigr_http/json.tg` — `json_array(values: list[str], max_bytes: int = 1048576)`
- `tigr_http/json.tg` — `json_bool(value: bool)`
- `tigr_http/json.tg` — `json_int(value: int)`
- `tigr_http/json.tg` — `json_null()`
- `tigr_http/json.tg` — `json_object(fields: list[JsonField], max_bytes: int = 1048576)`
- `tigr_http/json.tg` — `json_string(value: str, max_bytes: int = 1048576)`
- `tigr_http/router.tg` — `add(self, method: str, pattern: str, handler_id: int)`
- `tigr_http/router.tg` — `mount(self, prefix: str, child: Router)`
- `tigr_http/router.tg` — `resolve(self, method: str, path: str)`
- `tigr_http/transport.tg` — `receive_request(sock: int, max_bytes: int = 1048576)`
- `tigr_http/transport.tg` — `request_once(host: str, port: int, request: str, max_bytes: int = 1048576)`
- `tigr_http/transport.tg` — `send_response(sock: int, response: HttpResponse, max_bytes: int = 1048576)`
- `tigr_http/transport.tg` — `serve_once(listener: int, response: HttpResponse, max_bytes: int = 1048576)`
- `tigr_http/transport.tg` — `serve_routed_n(listener: int, router: Router, responses: dict[int, HttpResponse], max_requests: int, max_bytes: int = 1048576)`
- `tigr_http/transport.tg` — `serve_routed_once(listener: int, router: Router, responses: dict[int, HttpResponse], max_bytes: int = 1048576)`
- `tigr_http/wire.tg` — `build_request(method: str, target: str, host: str, headers: dict[str, str], body: str, max_bytes: int = 1048576)`
- `tigr_http/wire.tg` — `parse_request(raw: str, max_bytes: int = 1048576, max_headers: int = 100)`
- `tigr_http/wire.tg` — `parse_response(raw: str, max_bytes: int = 1048576, max_headers: int = 100)`
- `tigr_http/wire.tg` — `serialize_response(response: HttpResponse, max_bytes: int = 1048576)`

## Dependencies

- `tigr_http/__init__.tg` → `tigr_http.json`
- `tigr_http/__init__.tg` → `tigr_http.router`
- `tigr_http/__init__.tg` → `tigr_http.transport`
- `tigr_http/__init__.tg` → `tigr_http.wire`
- `tigr_http/transport.tg` → `net`
- `tigr_http/transport.tg` → `tigr_http.router`
- `tigr_http/transport.tg` → `tigr_http.wire`
