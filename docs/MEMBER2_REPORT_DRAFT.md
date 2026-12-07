# Member 2 Report Material (draft: rewrite in your own words)

## Why UDP for chapter alerts

- Feature: tell online readers that a manga has a new chapter.
- Flow: admin request -> Gin -> gRPC UpdateChapters -> on success, one datagram to each subscriber.
- Why: short independent messages, no per-client connection; an occasional loss is acceptable
  because the catalog remains the source of truth.
- Failure handling: subscriptions expire after 90 s and are renewed every 30 s; a dead receiver
  does not block or crash the server.

## Why WebSocket for chat

- Feature: room discussion in the terminal.
- Flow: authenticated GET /ws upgrade -> join -> message -> hub broadcasts to the same room only.
- Why: full duplex over the existing HTTP listener; the server can push without polling.
- Failure handling: ping/pong deadlines, bounded send queue per client, cleanup on disconnect.

## TUI design

Widgets are changed only on the tview event loop. Network goroutines return results through
QueueUpdateDraw. Results from a logged-out session are discarded.

## End-to-end sequences

1. Progress sync: TUI A PUT progress -> SQLite commit -> TCP push -> TUI B updates its row and reloads the library.
2. Chapter alert: release.ps1 -> admin route -> gRPC -> Catalog SQLite -> UDP -> Notifications screen.

## Team to complete

- Defect (symptom -> cause -> fix -> retest): use a problem you reproduced yourselves, with your own output.
- Expected vs actual table: fill from docs/MEMBER2_TESTS.md after running on your machine.
- Three meaningful AI interactions, at least one verified and revised or rejected. Record what really happened.
  Note that the Member 2 code was drafted with AI assistance.
- Individual contributions and reflection.
