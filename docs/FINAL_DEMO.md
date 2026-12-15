# Final presentation checklist — December 2026

Latest instructor announcement: submission by 23:59 on Saturday 19 December 2026; presentations Wednesday 23 December 2026, 08:00–10:30, room LA1.606. Each team has 10 minutes: approximately 1 minute slides, 6 minutes live demo, 3 minutes questions. Both students attend and answer.

## Required demonstration

Start the three Go programs and at least two TUI sessions before the turn. Prepare a third session with a different account for isolation checks. Railway web is supplementary, not a substitute for the TUI.

1. HTTP/gRPC: log in, search, add manga, update library.
2. TCP: two sessions with the same user synchronize without refresh; another account does not receive private progress.
3. UDP: two subscribed sessions receive a new chapter alert; one unsubscribed session does not. Trigger the protected release route with a private admin token.
4. WebSocket: two clients exchange room messages; a third room is isolated; disconnect cleanup.
5. gRPC failure: stop the independently running catalog, search and observe the bounded error, restart it.
6. Restart backend and confirm saved data remains. Submit an out-of-range chapter and observe rejection.

## Four slides

1. Team number, names and IDs, GitHub link.
2. Diagram of the three programs, two databases and the real feature for each of HTTP, TCP, UDP, WebSocket, gRPC.
3. At most five AI-usage rows: AI tool | part or file | what the AI did | what you checked or changed | member. Show at start of questions.
4. One or two lines per member: learning and real bug found/fixed. Show at start of questions.

Submit T<team number>-slides.pdf, REPORT.pdf and GitHub link according to the latest Blackboard instructions. Prepare the original source archive as specified in v3.0 if still requested. Report is English, 4–5 main pages; include the full AI-use table (every actual use) then three meaningful examples including a verified revision/rejection. Record the AI-assisted web redesign and actual verification, not fictitious evidence.
