# Always-on public link (Railway)
1. Push this repo to GitHub (Dockerfile is at the root).
2. railway.com -> New Project -> Deploy from GitHub repo -> pick the repo/branch.
3. Variables: JWT_SECRET (32+ random chars), ADMIN_TOKEN (16+ chars). Do not set PORT.
4. Settings -> Volumes -> add a volume mounted at /data (keeps SQLite across restarts).
5. Settings -> Networking -> Generate Domain. That https://...up.railway.app URL is the link.
