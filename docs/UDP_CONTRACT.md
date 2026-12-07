# MangaHub UDP Notification Contract

- Address: `UDP_ADDR` on the backend (default `:9091`). One datagram = one JSON object, at most 4096 bytes.
- Delivery is best-effort: datagrams may be lost, duplicated or reordered. Nothing is queued or retransmitted.

## Client to server

```json
{"type":"subscribe","token":"<JWT from POST /api/auth/login>"}
{"type":"unsubscribe","token":"<JWT>"}
```

The server remembers the datagram's source address, so a client must keep using one socket.

## Server to client

```json
{"type":"subscribed"}
{"type":"unsubscribed"}
{"type":"new_chapter","manga_id":"one-piece","title":"One Piece","total_chapters":1200,"released_at":"2026-12-04T03:00:00Z"}
{"type":"error","error":"invalid or expired token"}
```

Other errors: `invalid JSON`, `unsupported message type`, `datagram too large`, `subscriber limit reached`.

## Lifetime

A subscription expires after 90 seconds (or at token expiry, if earlier). The client renews by sending
`subscribe` every 30 seconds. A receiver that vanished is therefore removed automatically. At most 256 subscribers.

## Alerts

Every subscriber receives every release (subscription is not per manga).

## Release trigger

`POST /api/admin/manga/:id/release`, header `X-Admin-Token: <ADMIN_TOKEN>`, body `{"total_chapters":1200}`.
The backend calls gRPC `UpdateChapters`; UDP alerts are sent only after it succeeds.

`200` body: `{"manga":{"id":"...","title":"...","total_chapters":1200},"notified":2}`.
`notified` counts datagrams sent, not datagrams received.

| Status | Meaning |
|---|---|
| 400 | Invalid body |
| 401 / 403 | Missing / wrong admin token |
| 404 | Unknown manga |
| 409 | `total_chapters` is not greater than the current value |
| 503 | Catalog unavailable, or `ADMIN_TOKEN` not configured |

## Limitations

No encryption: the token travels in clear text, so use this on a local machine or trusted network only.
