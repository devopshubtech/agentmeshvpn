# Starts the whole local AgentMesh stack for remote (mobile-data) use:
#   server + dashboard + Docker exit node.
#
# Public access uses your own domain, which you manage yourself: point it at
# this computer's port 13443 (DNS + router port forward, or your own reverse
# proxy / tunnel) and set it in infrastructure\docker\.env:
#   AM_PUBLIC_GATEWAY_URL=https://vpn.example.com
# Without it phones can connect on this network only.
#
#   powershell -ExecutionPolicy Bypass -File scripts\start-agentmesh.ps1
#
# Optional settings in infrastructure\docker\.env:
#   AM_RENDEZVOUS_GITHUB_TOKEN  GitHub token (gist scope) for the rendezvous gist,
#                               which lets typed 6-digit codes find this server;
#                               needed when run by the watchdog task, where Git
#                               Credential Manager cannot show its sign-in window
#
# "Continue", not "Stop": docker writes progress to stderr, and when the output is
# redirected (the watchdog task logs to a file) Windows PowerShell 5.1 turns that
# into a terminating error. Failures are checked via $LASTEXITCODE instead.
$ErrorActionPreference = "Continue"
$root = Split-Path -Parent $PSScriptRoot
$compose = @("-f", (Join-Path $root "infrastructure\docker\docker-compose.yml"), "--profile", "exit")
$envFile = Join-Path $root "infrastructure\docker\.env"

function Get-EnvValue($name) {
    $line = Get-Content $envFile | Where-Object { $_ -like "$name=*" } | Select-Object -First 1
    if ($line) { return $line.Substring($name.Length + 1) } else { return "" }
}
function Set-EnvValue($name, $value) {
    $lines = @(Get-Content $envFile)
    if ($lines | Where-Object { $_ -like "$name=*" }) {
        $lines = $lines -replace "^$([regex]::Escape($name))=.*", "$name=$value"
    } else { $lines += "$name=$value" }
    $lines | Set-Content -Encoding ascii $envFile
}

# 1. Docker engine
docker info *> $null
if ($LASTEXITCODE -ne 0) {
    Write-Host "Starting Docker Desktop..."
    Start-Process "$env:ProgramFiles\Docker\Docker\Docker Desktop.exe"
    for ($i = 0; $i -lt 120; $i++) { Start-Sleep 2; docker info *> $null; if ($LASTEXITCODE -eq 0) { break } }
    if ($LASTEXITCODE -ne 0) { throw "Docker did not start" }
}

# 2. Services
Write-Host "Starting AgentMesh services..."
docker compose @compose up -d --wait postgres nats control-api agent-gateway worker dashboard 2>&1 | Out-Null
if ($LASTEXITCODE -ne 0) { throw "AgentMesh services did not start; check: docker compose ps" }
# --remove-orphans also stops the Cloudflare tunnel container of older versions.
docker compose @compose up -d --remove-orphans exit-agent 2>&1 | Out-Null

# 3. Public URL: your own domain from .env (nothing is started for it here).
$url = (Get-EnvValue "AM_PUBLIC_GATEWAY_URL").Trim("'", '"').TrimEnd("/")
$hasDomain = $url -like "https://*" -and $url -notmatch "trycloudflare\.com|//localhost[:/]|//localhost$|//127\.0\.0\.1|//(10|192\.168|172\.(1[6-9]|2\d|3[01]))\."
if (-not $hasDomain) {
    Write-Warning "No public domain set: phones can connect on this network only. Point your domain at this computer's port 13443 and set AM_PUBLIC_GATEWAY_URL=https://your.domain in $envFile."
} else {
    try { Invoke-WebRequest -ErrorAction Stop -UseBasicParsing "$url/agentmesh-ca.pem" -TimeoutSec 10 | Out-Null }
    catch { Write-Warning "$url does not answer yet; check that your domain points at this computer's port 13443." }
}

# 4. Rendezvous gist (private) with the public address, for typed 6-digit codes
$gistId = Get-EnvValue "AM_RENDEZVOUS_GIST_ID"
$token = Get-EnvValue "AM_RENDEZVOUS_GITHUB_TOKEN"
if (-not $token) { try {
    # PowerShell 5 pipes to native programs with CRLF/BOM, which git rejects; feed a file via cmd instead.
    $credIn = Join-Path $env:TEMP "agentmesh-cred-query.txt"
    # With several GitHub accounts saved, Git Credential Manager wants to show an
    # account picker (impossible here), so ask for the gist owner's account by name.
    $ghUser = Get-EnvValue "AM_RENDEZVOUS_GITHUB_USER"
    if (-not $ghUser -and $gistId) {
        try { $ghUser = (Invoke-RestMethod -ErrorAction Stop "https://api.github.com/gists/$gistId").owner.login } catch { }
        if ($ghUser) { Set-EnvValue "AM_RENDEZVOUS_GITHUB_USER" $ghUser }
    }
    $query = "protocol=https`nhost=github.com`n"
    if ($ghUser) { $query += "username=$ghUser`n" }
    [IO.File]::WriteAllText($credIn, "$query`n")
    $out = cmd /c "set GIT_TERMINAL_PROMPT=0&& git credential fill < `"$credIn`" 2>nul"
    Remove-Item $credIn -ErrorAction SilentlyContinue
    $token = (($out | Where-Object { $_ -like "password=*" }) -replace "^password=", "") | Select-Object -First 1
} catch { $token = "" } }
if ($token -and $hasDomain) {
    $h = @{ Authorization = "Bearer $token"; Accept = "application/vnd.github+json" }
    $content = @{ url = $url; updated = (Get-Date).ToUniversalTime().ToString("o") } | ConvertTo-Json -Compress
    $body = @{ description = "AgentMesh current server address (updated by start-agentmesh.ps1)"; public = $false
               files = @{ "agentmesh-endpoint.json" = @{ content = $content } } } | ConvertTo-Json -Depth 5
    try {
        if (-not $gistId) {
            # Reuse this GitHub account's existing AgentMesh gist (e.g. set up on another
            # computer): the phone app has that address built in for pairing codes.
            $mine = Invoke-RestMethod -ErrorAction Stop -Headers $h "https://api.github.com/gists?per_page=100"
            $old = $mine | Where-Object { $_.files.PSObject.Properties.Name -contains "agentmesh-endpoint.json" } | Select-Object -First 1
            if ($old) { $gistId = $old.id; Set-EnvValue "AM_RENDEZVOUS_GIST_ID" $gistId }
        }
        if ($gistId) {
            $g = Invoke-RestMethod -ErrorAction Stop -Method Patch -Headers $h -ContentType "application/json" -Body $body "https://api.github.com/gists/$gistId"
        } else {
            $g = Invoke-RestMethod -ErrorAction Stop -Method Post -Headers $h -ContentType "application/json" -Body $body "https://api.github.com/gists"
            Set-EnvValue "AM_RENDEZVOUS_GIST_ID" $g.id
        }
        # The API URL always returns the latest content (the raw URL is cached ~5 min).
        Set-EnvValue "AM_RENDEZVOUS_URL" "https://api.github.com/gists/$($g.id)"
    } catch { Write-Warning "Could not update the rendezvous gist: $($_.Exception.Message)" }
} elseif ($hasDomain) { Write-Warning "No GitHub credential found; typed 6-digit codes will not find this server (QR codes still work)." }

# 6. This computer's own agent (shows it online in the dashboard). Runs from
#    the dev state dir when it was enrolled that way and no service is installed.
$agentExe = Join-Path $root "bin\agentmesh-agent.exe"
$agentState = Join-Path $root ".agent-dev\windows"
if (-not (Get-Service AgentMesh -ErrorAction SilentlyContinue) -and (Test-Path $agentExe) -and
    (Test-Path (Join-Path $agentState "agent.json")) -and -not (Get-Process agentmesh-agent -ErrorAction SilentlyContinue)) {
    Start-Process -FilePath $agentExe -ArgumentList "run --state-dir `"$agentState`"" -WindowStyle Hidden `
        -RedirectStandardError (Join-Path $root ".agent-dev\windows-agent.log") `
        -RedirectStandardOutput (Join-Path $root ".agent-dev\windows-agent.out")
    Write-Host "Started this computer's agent ($env:COMPUTERNAME)."
}

Write-Host ""
Write-Host "AgentMesh is running." -ForegroundColor Green
Write-Host "  Public address : $(if ($hasDomain) { $url } else { 'not set (this network only)' })" -ForegroundColor Cyan
Write-Host "  Dashboard      : http://localhost:13000  ->  'Connect a phone' shows the QR code"
Write-Host "  Rendezvous     : $(Get-EnvValue 'AM_RENDEZVOUS_URL')"
