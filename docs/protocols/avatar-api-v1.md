# Avatar API v1

- **Status:** Proposed normative Milestone 3 contract
- **Related:** [user identity v1](user-identity-v1.md), [client/server API v1](client-server-api-v1.md), [community SQLite storage v1](../architecture/community-storage-sqlite-v1.md)

Avatars are optional public profile images stored by the home server. Accepted source formats are static PNG and JPEG only. SVG, GIF, animated formats, malformed images and unsupported formats are rejected. Client content-type and filename are untrusted and do not determine the decoder.

## Input and normalization

Raw source bytes are at most 1,048,576 bytes. Decode must enforce width and height at most 4096 and total pixels at most 16,000,000 before allocating the full decoded raster. Apply orientation, discard metadata, and re-encode as PNG when source is PNG and JPEG when source is JPEG (fixed encoder settings: PNG default lossless encoding; JPEG quality 85). Normalized bytes must also be at most 1 MiB. Normalized media type is `image/png` or `image/jpeg`. The server stores only normalized bytes. Output digest is SHA-256(normalized bytes); ETag is quoted lowercase hex digest.

Registration includes `avatar_digest` and exact source `avatar_bytes`, both null or both present. The signed identity v1 challenge binds SHA-256 of exact source bytes. Server verifies proof and digest, normalizes, then commits profile reference, avatar bytes and membership atomically. Existing account replacement uses `PUT /api/v1/me/avatar` with raw image bytes and `Content-Type: image/png` or `image/jpeg`; it does not alter identity proofs. Request body cap is 1 MiB. Success returns `{avatar_ref,media_type,width,height,etag}`. An invalid replacement leaves the old avatar unchanged.

Each accepted upload creates a fresh UUIDv4 `avatar_ref`; references are immutable and never reused. Replacement updates the profile reference atomically and removes the previous blob in the same transaction. Delete clears `avatar_ref` and removes the bytes; repeated delete succeeds. No avatar history is exposed.

## Retrieval

`GET /api/v1/avatars/{avatar_ref}` is public, returns normalized bytes, `Content-Type`, `Content-Length`, `ETag`, `X-Content-Type-Options: nosniff`, and `Cache-Control: public, max-age=31536000, immutable`. `If-None-Match` exact match returns 304. Unknown or removed ref returns 404. Serve as a separate image response; clients MUST render it as an image, never HTML or executable content. Avatar refs are unguessable only by UUID probability and are not an authorization mechanism.

## Safety and verification

Reject decompression bombs, excessive dimensions, truncated input, decoder panics and output over limit. Place a finite concurrent decode limit to bound memory. Strip metadata by decode/re-encode; never serve original uploaded bytes. Tests cover each format, spoofed MIME, digest mismatch, malformed/animated/SVG input, dimension and pixel boundaries, oversized normalized output, orientation/metadata removal, ETag/304, replacement atomicity and registration rollback. Conformance checks compare media type/dimensions and decoded pixel equivalence, not encoder byte output across library versions.
