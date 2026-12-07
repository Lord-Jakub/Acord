# Acord Local Server Health API

- **Version:** 1
- **Status:** Accepted Milestone 1 operator API; implementation pending
- **Scope:** Local liveness and readiness checks for one server process

This document defines an HTTP interface independently of Go or a particular monitoring tool. It is an operator API, not a federation or user API. The listener MUST bind to loopback only in v1; non-loopback administration requires a separately specified and secured interface.

## 1. Listener

The default listener is `127.0.0.1:8081`. An operator MAY configure another loopback address and port. The listener MUST NOT bind to a non-loopback address in v1. The endpoints are unauthenticated because the listener is local-only; implementations MUST NOT include credentials, peer identities, error internals, or user data in their responses.

The API uses HTTP/1.1 over the local TCP connection. Requests have no body. Responses use `Content-Type: application/json; charset=utf-8` and MUST include `Cache-Control: no-store`.

## 2. Endpoints

### `GET /healthz`

Reports whether the process can handle local requests. It does not report dependency health or peer connectivity.

- `200 OK` with `{"status":"ok"}` while the process can handle requests and shutdown has not begun.
- `503 Service Unavailable` with `{"status":"shutting_down"}` after graceful shutdown begins.

### `GET /readyz`

Reports whether the server is ready to perform its configured local service.

Return `200 OK` with `{"status":"ready"}` only when all of the following hold:

- Configuration has loaded and validated.
- The Acord server identity has been loaded and its `server_id` verified.
- The libp2p host has started and the server is accepting configured network streams.
- Shutdown has not begun.

Otherwise return `503 Service Unavailable` with `{"status":"not_ready"}`. Readiness does not require an outbound peer connection; an isolated server is ready if its local service is initialized.

## 3. Method and path behavior

- Paths are exact and case-sensitive. Query strings do not change endpoint semantics.
- Only `GET` is supported. Other methods return `405 Method Not Allowed` with `Allow: GET` and an empty body.
- Unknown paths return `404 Not Found` with an empty body.
- Implementations MUST NOT redirect these endpoints.
- JSON object member order is insignificant. The `status` value and HTTP status code are normative.

## 4. Security and operations

The loopback-only binding is the security boundary in v1. Do not expose this listener through a public interface, reverse proxy, container port mapping or tunnel. A future remote administration API requires authentication, authorization, threat analysis and a new specification.

Monitoring systems should treat a failed TCP connection or invalid response as unhealthy. Readiness failure should remove the process from service; liveness failure may trigger restart according to operator policy.

## 5. Conformance

An implementation conforms when it returns the specified status/body combinations across startup, ready operation and graceful shutdown; rejects unsupported methods and paths as specified; binds only to loopback; and does not expose sensitive state in responses.

## 6. Version compatibility

The `/healthz` and `/readyz` routes and their v1 status/body meanings are stable. A breaking response or status-semantics change requires new `/v2/healthz` and `/v2/readyz` routes; it MUST NOT silently change the v1 routes. Additive response fields are not defined in v1 and require versioned routes so strict monitors do not receive undocumented changes.
