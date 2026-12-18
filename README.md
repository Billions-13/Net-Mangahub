# MangaHub — Manga Tracking System

Final project for **IT096IIU — Net-Centric Programming (Team T08)**.
MangaHub tracks personal reading progress, synchronizes sessions, delivers chapter alerts and supports room discussions. The Go TUI is the required client. The web interface is an optional extension.

## 1. Prerequisites

- Go **1.27.1 or newer**, as specified in `go.mod` (verify with `go version`).
- Git (to clone the repository), a terminal and preferably VS Code.
- Commands below use Windows PowerShell. SQLite is embedded; no external database server, Redis or Docker is needed for a local run.
- Protobuf stubs are committed, so `protoc` is needed only if regenerating them.

## 2. First-time setup

From the repository root (the folder containing `go.mod`):

```powershell
go mod download
if (!(Test-Path .env)) { Copy-Item .env.example .env }
```

For a new `.env`, replace the `JWT_SECRET` and `ADMIN_TOKEN` placeholders with private random values of at least 32 and 16 characters, respectively. For example, run the following **once during initial setup**:

```powershell
$jwt = [guid]::NewGuid().ToString('N') + [guid]::NewGuid().ToString('N')
$admin = [guid]::NewGuid().ToString('N')
(Get-Content .env) -replace '^JWT_SECRET=.*$', "JWT_SECRET=$jwt" | Set-Content .env
(Get-Content .env) -replace '^ADMIN_TOKEN=.*$', "ADMIN_TOKEN=$admin" | Set-Content .env
```

Keep `.env` and generated databases private. Do not commit them. Changing the JWT secret invalidates previously issued tokens.

## 3. Start the three required Go programs

Open **separate terminals** in the repository root, in this order:

| Terminal | Command | Process |
|---|---|---|
| 1 | `go run ./cmd/catalog` | Catalog gRPC service |
| 2 | `go run ./cmd/backend` | Gin HTTP, TCP, UDP and WebSocket backend |
| 3 | `go run ./cmd/tui` | tview terminal client |

Open additional terminals with `go run ./cmd/tui` for multi-client tests. Leave the services running during the demo. Use Ctrl+C to stop a process.

The catalog seeds 35 manga metadata records on its first startup. Runtime data persists in SQLite and is not reseeded on every restart.

### Default ports and storage

| Protocol / service | Address | Feature |
|---|---|---|
| HTTP | `localhost:8080` | Login, manga search, personal library and progress |
| TCP | `localhost:9090` | Same-user progress synchronization |
| UDP | `localhost:9091` | New-chapter notifications |
| WebSocket | `ws://localhost:8080/ws` | Room discussion |
| gRPC | `localhost:9092` | Backend-to-Catalog calls |
| Optional web gateway | `localhost:3000` | Browser interface |

The backend stores users and libraries in `data/backend.db`. The Catalog owns `data/catalog.db`. Default settings can be changed in `.env`.

## 4. Demo accounts and TUI controls

There are no built-in accounts. Use **Register** to create two local test accounts (e.g. `demo1` and `demo2`) with your own passwords of at least 8 characters. For TCP synchronization, log into two TUI sessions with the same account; use a separate account to verify isolation.

- `F2` / `Alt+2`: browse and search manga.
- `F3` / `Alt+3`: personal library; select a title and press Enter to update progress.
- `F4` / `Alt+4`: join room and send chat messages.
- `F5` / `Alt+5`: alerts; `s` subscribes and `u` unsubscribes.
- `Tab`: change fields; `Enter`: select or submit; `Esc`: go back; `F10`: log out.

To publish a demo chapter, run the following in another PowerShell terminal (the title must exist and the new total must exceed its current chapter count):

```powershell
.\scripts\release.ps1 -MangaId one-piece -TotalChapters 1201
```

If script execution is disabled, use `Unblock-File .\scripts\release.ps1` and, if necessary for this terminal only, `Set-ExecutionPolicy -Scope Process RemoteSigned`. The release script uses the private `ADMIN_TOKEN` in `.env`.

## 5. Testing and live demonstration

Run the automated tests from the repository root:

```powershell
go test -count=1 ./...
```

Start the three required programs and two same-user TUI sessions before the live demo. Prepare a third session for a different account. Follow [the final demo checklist](docs/FINAL_DEMO.md) to verify HTTP/gRPC operations, TCP synchronization and user isolation, UDP alerts, WebSocket room isolation, Catalog failure/recovery, data persistence after restart, and invalid input rejection.

## 6. Optional web interface

With Catalog and Backend running, start `go run ./cmd/web` in another terminal and open <http://127.0.0.1:3000>.

Railway deployment: <https://net-mangahub-production.up.railway.app>.
The browser interface is supplementary and does not replace the mandatory local Go TUI demo.

## 7. Known limitations

- UDP notifications are best-effort and can be missed during disconnection.
- TCP clients reload their library after reconnecting; adding a manga requires a library reload in other sessions.
- WebSocket chat history is not persisted. Rejoin the room after a connection loss.
- Chapter totals are demo metadata, not live manga publication data; no manga pages are hosted.
- Local protocol connections do not use TLS. Use a trusted local network and keep secrets private.

Repository: <https://github.com/Billions-13/Net-Mangahub>
