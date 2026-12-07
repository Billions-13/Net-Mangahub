# Member 2 Test Checklist

Mark "Observed (team)" only after running the case on your own machine.

## Automated

```powershell
go test -count=1 ./...
go test -race -count=1 ./...   # needs CGO and a C compiler such as MinGW-w64
```

| Package | Covers |
|---|---|
| `internal/tcp/client` | split and coalesced frames, reconnect, rejected token |
| `internal/udp` | two subscribed + one unsubscribed, bad token, vanished receiver expires, malformed datagram |
| `internal/websocket` | two rooms, three clients, disconnect cleanup, invalid actions |
| `internal/admin` | 401, 403, 400, 404, 409, 503, success notifies once |
| `internal/tui` | REST error mapping, version merge, WebSocket URL |

## Manual end-to-end

| # | Steps | Expected | Observed (team) |
|---|---|---|---|
| 1 | Register and log in as alice in two TUIs, bob in a third | All show TCP connected, UDP subscribed | |
| 2 | alice adds One Piece, opens Library in both; save chapter 25 in one | Other updates without a key press; bob unchanged | |
| 3 | Save chapter 99999 | HTTP 400 message, value unchanged | |
| 4 | alice joins `general`, bob joins `other-room`, alice sends | bob receives nothing | |
| 5 | Close one TUI that is in a room | Others see "left" and can still chat | |
| 6 | One TUI presses `u` on Alerts; run release.ps1 | Only subscribed TUIs show the alert | |
| 7 | Kill a subscribed TUI window; release again | Backend keeps running | |
| 8 | Stop Catalog; search | "catalog service unavailable (HTTP 503)" without freezing | |
| 9 | Restart Catalog; search | Results return | |
| 10 | Restart Backend | TCP reconnects; chat reports the loss; library data persists | |
