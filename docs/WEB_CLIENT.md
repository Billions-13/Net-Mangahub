# MangaHub Web Client (presentation notes)

The web client is an optional extra front end for Net-Centric Programming. The graded interface remains Go tview (`cmd/tui`). The web client cannot replace the TUI in the live demonstration.

## Run

```powershell
go run ./cmd/catalog     # terminal 1
go run ./cmd/backend     # terminal 2
go run ./cmd/web         # terminal 3, then open http://127.0.0.1:3000
```

Options: `go run ./cmd/web -listen 127.0.0.1:3000 -api http://127.0.0.1:8080 -tcp 127.0.0.1:9090 -udp 127.0.0.1:9091`.

## Architecture

```
Browser (HTML + CSS + vanilla JS, no build step, no CDN)
   |  fetch /api/*        -> reverse proxy ----------------------> Backend HTTP (REST)
   |  WebSocket /ws       -> adds the Bearer header ------------> Backend WebSocket hub (chat)
   |  EventSource /events -> one TCP + one UDP client per tab --> Backend TCP (progress) / UDP (alerts)
   v
Web gateway (cmd/web, Go)
```

Why a gateway is needed:

| Browser limit | Gateway answer |
|---|---|
| Cannot open TCP or UDP sockets | Go clients (reused from the TUI) turn events into Server-Sent Events |
| `new WebSocket()` cannot set an `Authorization` header | Token goes in the query string; the gateway sends the header to the backend |
| Page and API on different origins need CORS | The gateway serves both, so everything is same-origin |

The backend was not modified.

## Features to demonstrate

| Feature | Technology | How to show it |
|---|---|---|
| Register, login | `fetch` + JWT in `sessionStorage` | Two browsers, two accounts |
| Browse, search, details | REST, `<dialog>` | Search "one piece" |
| Library with progress | REST with optimistic `version` | Edit chapter, try 99999 |
| Live progress sync | TCP -> SSE | Same account in two windows; save in one, the other updates |
| Chapter alerts | UDP -> SSE | Presenter tools on the Alerts page |
| Discussion rooms | WebSocket | Two rooms, one message |
| Connection status | Status pills in the header | Stop the backend and watch them change |

## Security points worth mentioning

- All server text is inserted with `textContent`; a chat message containing `<b>` is shown literally.
- Content-Security-Policy allows only same-origin scripts and styles, no inline code.
- `Referrer-Policy: no-referrer`, because the token is in the query string of `/ws` and `/events`.
  The gateway never logs URLs.
- The gateway rejects WebSocket connections from another origin.
- The admin token is typed into the presenter form, sent once, and cleared. It is never stored in the page.
- The token lives in `sessionStorage` (one tab), not `localStorage`.

## Limitations (say these before you are asked)

- Local direct TCP/UDP/gRPC connections do not use TLS. Public Railway web access should use HTTPS; keep the internal listeners private and mount a persistent volume at /data if data must survive redeployment.
- UDP is best-effort; alerts are not stored while a tab is closed.
- A token in a URL is weaker than a header; a production system would use a short-lived ticket or cookie.
- All 35 seeded manga have locally embedded original SVG concept illustrations, not official publisher covers. Unknown titles have a local fallback. No chapter pages or scans are hosted.
- Chat history is not stored.

## Likely questions

- *Why not call the backend from the browser directly?* Browsers cannot use TCP/UDP, and the WebSocket cannot send the auth header.
- *Why Server-Sent Events and not another WebSocket?* The flow is one-way (server to browser) and `EventSource` reconnects by itself.
- *Why no framework?* The pages are small; vanilla JS keeps the demo dependency-free and offline.

## Web redesign verification

Login and registration use separate forms. Registration validates username, password byte length and confirmation, then returns to sign-in. Browse supports server-side search and client-side genre/status filtering, using the same API and existing gateway. All artwork is embedded at build time; no external image CDN or catalog schema migration is required. The artwork is conceptual, not a claim of official publisher artwork.

Before release, run `go test -count=1 ./...` and verify registration, login, search, filters, details, library, progress sync, alerts and chat in the browser. Verify the required protocols separately in the TUI. Do not mark manual checks as observed until actually run.
