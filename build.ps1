$ErrorActionPreference = "Stop"

Write-Host "==> [1/3] Building React SPA (web -> internal/api/dist)..." -ForegroundColor Cyan
Push-Location web
try {
    npm run build
} finally {
    Pop-Location
}

Write-Host "==> [2/3] Cross-compiling Go binary (linux/arm64, CGO_ENABLED=0)..." -ForegroundColor Cyan
New-Item -ItemType Directory -Force -Path bin | Out-Null
$env:GOOS = "linux"
$env:GOARCH = "arm64"
$env:CGO_ENABLED = "0"
go build -ldflags="-s -w" -o bin/sambadeck-arm64 ./cmd/sambadeck

Write-Host "==> [3/3] Packaging bin/sambadeck-linux-arm64.tar.gz..." -ForegroundColor Cyan
$pkg = "bin/_pkg"
if (Test-Path $pkg) { Remove-Item -Recurse -Force $pkg }
New-Item -ItemType Directory -Force -Path $pkg | Out-Null

Copy-Item "bin/sambadeck-arm64" "$pkg/sambadeck"
foreach ($f in @("install.sh", "sambadeck-ctl.sh", "sudoers-sambadeck", "sambadeck.service", "rsyslog-sambadeck.conf")) {
    $txt = (Get-Content -Raw "scripts/$f") -replace "`r`n", "`n"
    [System.IO.File]::WriteAllText((Resolve-Path $pkg).Path + "/$f", $txt, (New-Object System.Text.UTF8Encoding $false))
}

tar -czf bin/sambadeck-linux-arm64.tar.gz -C $pkg .
Remove-Item -Recurse -Force $pkg

Write-Host "Done! Package ready at: bin/sambadeck-linux-arm64.tar.gz" -ForegroundColor Green
