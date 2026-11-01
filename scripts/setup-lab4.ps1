param([switch]$NoRun)

$ErrorActionPreference = 'Stop'
$projectRoot = Split-Path -Parent $PSScriptRoot
Set-Location -LiteralPath $projectRoot
$stamp = Get-Date -Format 'yyyyMMdd-HHmmss'
$backupRoot = Join-Path $projectRoot ".lab4-backups/$stamp"
New-Item -ItemType Directory -Path $backupRoot -Force | Out-Null
$envPath = Join-Path $projectRoot '.env'
if (Test-Path -LiteralPath $envPath) {
    Copy-Item -LiteralPath $envPath -Destination (Join-Path $backupRoot '.env.before')
} else {
    Copy-Item -LiteralPath (Join-Path $projectRoot '.env.example') -Destination $envPath
}
$script:envText = [IO.File]::ReadAllText($envPath)
function Read-Setting([string]$Name) {
    $match = [regex]::Match($script:envText, '(?m)^' + [regex]::Escape($Name) + '=(.*)$')
    if ($match.Success) { return $match.Groups[1].Value.Trim().Trim('"').Trim("'") }
    return ''
}
function Random-Secret {
    $bytes = New-Object byte[] 48
    $rng = [Security.Cryptography.RandomNumberGenerator]::Create()
    try { $rng.GetBytes($bytes) } finally { $rng.Dispose() }
    return [Convert]::ToBase64String($bytes)
}
function Ensure-Setting([string]$Name, [string]$DefaultValue) {
    if ((Read-Setting $Name) -ne '') { return }
    $pattern = '(?m)^' + [regex]::Escape($Name) + '=.*$'
    $line = "$Name=$DefaultValue"
    if ([regex]::IsMatch($script:envText, $pattern)) {
        $script:envText = [regex]::Replace($script:envText, $pattern, [Text.RegularExpressions.MatchEvaluator]{param($match) $line})
    } else {
        $script:envText = $script:envText.TrimEnd() + "`r`n$line`r`n"
    }
}
Ensure-Setting 'JWT_SECRET' (Random-Secret)
Ensure-Setting 'REDIS_PASSWORD' (Random-Secret)
Ensure-Setting 'JWT_ISSUER' 'deposit-month'
Ensure-Setting 'JWT_ACCESS_TTL' '15m'
Ensure-Setting 'JWT_REFRESH_TTL' '168h'
Ensure-Setting 'REDIS_ADDR' 'localhost:6379'
Ensure-Setting 'REDIS_DB' '0'
if ([Text.Encoding]::UTF8.GetByteCount((Read-Setting 'JWT_SECRET')) -lt 32) { throw 'JWT_SECRET must contain at least 32 bytes' }
[IO.File]::WriteAllText($envPath, $script:envText, (New-Object Text.UTF8Encoding $false))

& (Join-Path $PSScriptRoot 'start-lab4.ps1') -NoRun
$dbUser = Read-Setting 'DB_USER'
$dbName = Read-Setting 'DB_NAME'
$ready = $false
for ($attempt = 0; $attempt -lt 30; $attempt++) {
    docker exec deposit_month_postgres pg_isready -U $dbUser -d $dbName *> $null
    if ($LASTEXITCODE -eq 0) { $ready = $true; break }
    Start-Sleep -Seconds 1
}
if (-not $ready) { throw 'PostgreSQL did not become ready' }


$containerDump = "/tmp/deposit-month-lab4-$stamp.dump"
docker exec deposit_month_postgres pg_dump -U $dbUser -d $dbName -Fc -f $containerDump
if ($LASTEXITCODE -ne 0) { throw 'Database backup failed; migration was not started' }
docker cp "deposit_month_postgres:$containerDump" (Join-Path $backupRoot 'database.dump')
if ($LASTEXITCODE -ne 0) { throw 'Cannot save database backup; migration was not started' }
docker exec deposit_month_postgres rm -f $containerDump

function Invoke-GoCheck([string[]]$GoArguments) {
    $ErrorActionPreference = 'Continue'
    for ($goAttempt = 0; $goAttempt -lt 3; $goAttempt++) {
        $messages = & go @GoArguments 2>&1
        $goExitCode = $LASTEXITCODE
        $messages | ForEach-Object { Write-Host $_ }
        if ($goExitCode -eq 0) { return }
        
        
        
        if (($messages -join "`n") -notmatch 'go: unlinkat .*go-build.*The directory is not empty' -or $goAttempt -eq 2) {
            throw "go $($GoArguments -join ' ') failed (exit $goExitCode)"
        }
        Write-Host 'Go temporary-directory cleanup was blocked by Windows; retrying.'
        Start-Sleep -Seconds 1
    }
}
Invoke-GoCheck -GoArguments @('mod', 'tidy')
$hasTables = docker exec deposit_month_postgres psql -U $dbUser -d $dbName -tAc "SELECT to_regclass('public.deposit_months') IS NOT NULL"
if ($LASTEXITCODE -ne 0) { throw 'Cannot inspect database schema' }
if (($hasTables -join '').Trim() -eq 't') {
    Invoke-GoCheck -GoArguments @('run', './cmd/auth-migrate')
} else {
    Invoke-GoCheck -GoArguments @('run', './cmd/migrate')
}
Invoke-GoCheck -GoArguments @('test', './...')
Invoke-GoCheck -GoArguments @('build', './...')
Write-Host "Lab 4 ready. Backup: $backupRoot"
Write-Host 'Swagger: http://localhost:8080/swagger/index.html'
if (-not $NoRun) { go run ./cmd/deposit_month }
