# Demo trigger: publish a new chapter.
# Usage: .\scripts\release.ps1 -MangaId one-piece -TotalChapters 1200
param(
    [Parameter(Mandatory)][string]$MangaId,
    [Parameter(Mandatory)][int]$TotalChapters,
    [string]$Api = 'http://127.0.0.1:8080'
)
$line = Get-Content .env | Where-Object { $_ -match '^ADMIN_TOKEN=' } | Select-Object -First 1
if (-not $line) { throw 'ADMIN_TOKEN is missing from .env' }
$token = $line.Substring('ADMIN_TOKEN='.Length).Trim()
Invoke-RestMethod -Method Post -Uri "$Api/api/admin/manga/$MangaId/release" `
    -Headers @{ 'X-Admin-Token' = $token } -ContentType 'application/json' `
    -Body (@{ total_chapters = $TotalChapters } | ConvertTo-Json) | ConvertTo-Json -Depth 4
