param([switch]$NoRun)

$ErrorActionPreference = 'Stop'
$projectRoot = Split-Path -Parent $PSScriptRoot
Set-Location -LiteralPath $projectRoot

function Invoke-Docker([string[]]$Arguments) {
    $messages = & docker @Arguments 2>&1
    if ($LASTEXITCODE -ne 0) { throw ($messages -join "`n") }
    return ($messages | ForEach-Object { $_.ToString() })
}

function Read-ContainerJSON([string]$Name, [string]$Template) {
    $json = Invoke-Docker -Arguments @('inspect', '--format', $Template, $Name)
    return (($json -join "`n") | ConvertFrom-Json)
}

function Wait-LocalPort([int]$Port) {
    for ($attempt = 0; $attempt -lt 20; $attempt++) {
        $client = [Net.Sockets.TcpClient]::new()
        try {
            $pending = $client.BeginConnect('127.0.0.1', $Port, $null, $null)
            if ($pending.AsyncWaitHandle.WaitOne(500)) {
                $client.EndConnect($pending)
                return
            }
        } catch {
        } finally {
            $client.Dispose()
        }
        Start-Sleep -Seconds 1
    }
    throw "Port 127.0.0.1:$Port is unavailable; see docs/DOCKER_TROUBLESHOOTING.md"
}

function Ensure-Service([string]$Name, [string]$Service, [int]$Port) {
    $existing = Invoke-Docker -Arguments @('ps', '-a', '--filter', "name=^/$Name`$", '--format', '{{.Names}}')
    if (($existing -join '').Trim() -ne $Name) {
        Invoke-Docker -Arguments @('compose', 'up', '-d', $Service) | Out-Host
    }
    $running = Invoke-Docker -Arguments @('inspect', '--format', '{{.State.Running}}', $Name)
    if (($running -join '').Trim() -ne 'true') {
        Invoke-Docker -Arguments @('start', $Name) | Out-Host
    }
    $restart = $false
    $networks = Read-ContainerJSON $Name '{{json .NetworkSettings.Networks}}'
    if (@($networks.PSObject.Properties).Count -eq 0) {
        $mode = ((Invoke-Docker -Arguments @('inspect', '--format', '{{.HostConfig.NetworkMode}}', $Name)) -join '').Trim()
        if ($mode -in @('', 'default', 'bridge', 'host', 'none') -or $mode.StartsWith('container:')) {
            throw "Cannot automatically restore network mode '$mode' for $Name"
        }
        Invoke-Docker -Arguments @('network', 'inspect', '--format', '{{.Name}}', $mode) | Out-Null
        Invoke-Docker -Arguments @('network', 'connect', '--alias', $Service, $mode, $Name) | Out-Host
        $restart = $true
    }
    $portName = "$Port/tcp"
    $published = Read-ContainerJSON $Name '{{json .NetworkSettings.Ports}}'
    $mapping = $published.PSObject.Properties[$portName]
    if ($null -eq $mapping -or @($mapping.Value | Where-Object { $_.HostPort -eq "$Port" }).Count -eq 0) {
        $configured = Read-ContainerJSON $Name '{{json .HostConfig.PortBindings}}'
        $binding = $configured.PSObject.Properties[$portName]
        if ($null -eq $binding -or @($binding.Value | Where-Object { $_.HostPort -eq "$Port" }).Count -eq 0) {
            throw "Port $Port is not configured for $Name. Container data was preserved; see docs/DOCKER_TROUBLESHOOTING.md"
        }
        $restart = $true
    }
    if ($restart) { Invoke-Docker -Arguments @('restart', $Name) | Out-Host }
    Wait-LocalPort $Port
    Write-Host "$Name ready on 127.0.0.1:$Port"
}

Ensure-Service 'deposit_month_postgres' 'postgres' 5432
Ensure-Service 'minio_storage' 'minio' 9000
Ensure-Service 'deposit_month_redis' 'redis' 6379
$ready = $false
for ($attempt = 0; $attempt -lt 20; $attempt++) {
    try {
        Invoke-Docker -Arguments @('exec', 'deposit_month_postgres', 'pg_isready', '-h', '127.0.0.1', '-p', '5432') | Out-Host
        $health = Invoke-WebRequest 'http://127.0.0.1:9000/minio/health/ready' -UseBasicParsing -TimeoutSec 2
        if ($health.StatusCode -eq 200) { $ready = $true; break }
    } catch {
    }
    Start-Sleep -Seconds 1
}
if (-not $ready) { throw 'PostgreSQL or MinIO did not become ready' }
$servicePort = if ($env:SERVICE_PORT) { $env:SERVICE_PORT } else { '8080' }
Write-Host "Services ready. Swagger: http://127.0.0.1:${servicePort}/swagger/index.html"
if (-not $NoRun) {
    go run ./cmd/deposit_month
    if ($LASTEXITCODE -ne 0) { throw 'Go server exited with an error; see docs/DOCKER_TROUBLESHOOTING.md' }
}
