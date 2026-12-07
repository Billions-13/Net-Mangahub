# MangaHub WebSocket Chat Contract

- Endpoint: `GET /ws` on the HTTP listener, e.g. `ws://127.0.0.1:8080/ws`.
- Authentication: `Authorization: Bearer <JWT>` on the upgrade request; otherwise `401`.
- One JSON object per text frame. The username comes from the server database, never from the client.

## Client to server

```json
{"type":"join","room":"one-piece"}
{"type":"message","room":"one-piece","text":"Great chapter!"}
```

A connection is in at most one room; joining another room leaves the previous one.
Room names match `^[a-z0-9][a-z0-9_-]{0,63}$`.

## Server to client

```json
{"type":"joined","room":"one-piece"}
{"type":"message","room":"one-piece","username":"alice","text":"Great chapter!","sent_at":"2026-12-04T03:00:00Z"}
{"type":"system","room":"one-piece","text":"bob joined","sent_at":"2026-12-04T03:00:00Z"}
{"type":"error","error":"join the room before sending"}
```

Other errors: `invalid JSON`, `unsupported message type`, `invalid room name`, `message is empty`, `message is too long`.

## Rules and cleanup

- Messages are delivered only to members of the same room, including the sender.
- Text is limited to 500 characters; control characters are removed. Frames are limited to 4096 bytes.
- The server pings every 25 s and drops a connection silent for 60 s. Slow clients are disconnected.
- Chat history is not stored.
- The token is checked when connecting; an open connection is not closed when the token later expires.
