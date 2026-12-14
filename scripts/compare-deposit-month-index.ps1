param([string]$ApiUrl = 'http://127.0.0.1:18088/api')

$ErrorActionPreference = 'Stop'
$queryUrl = "$ApiUrl/deposit-months?min_days_count=29&max_days_count=29&page=2&limit=10"
$createIndex = Get-Content -LiteralPath (Join-Path $PSScriptRoot 'deposit-month-index.sql') -Raw
$explain = Get-Content -LiteralPath (Join-Path $PSScriptRoot 'deposit-month-page-plan.sql') -Raw

function Invoke-IndexDatabase([string]$Sql) {
    $Sql | docker exec -i deposit_month_postgres psql -X -U deposit_user -d deposit_month_indexes_db -v ON_ERROR_STOP=1
    if ($LASTEXITCODE -ne 0) { throw "psql exited with $LASTEXITCODE" }
}

function Measure-Page([string]$ExpectedPage) {
    $samples = @(for ($n = 0; $n -lt 9; $n++) {
        $timer = [Diagnostics.Stopwatch]::StartNew()
        $result = Invoke-RestMethod -Uri $queryUrl -TimeoutSec 10
        $timer.Stop()
        if ($result.page -ne 2 -or $result.data.Count -ne 10 -or
            ($result.data | Where-Object days_count -NE 29) -or
            ("$($result.total):$($result.data.id -join ',')" -ne $ExpectedPage)) {
            throw 'The benchmark response does not match the reference page.'
        }
        if ($n -ge 2) { [Math]::Round($timer.Elapsed.TotalMilliseconds, 2) }
    })
    "HTTP samples (ms): $($samples -join ', ')"
    "HTTP median (ms): $(($samples | Sort-Object)[3])"
}

$initial = Invoke-RestMethod -Uri $queryUrl -TimeoutSec 10
$expected = "$($initial.total):$($initial.data.id -join ',')"
"Request: $queryUrl"
"Reference total and IDs: $expected"
try {
    Invoke-IndexDatabase $createIndex | Out-Null
    'WITH INDEX'
    Invoke-IndexDatabase $explain
    Measure-Page $expected

    Invoke-IndexDatabase 'DROP INDEX idx_deposit_months_published_days_month_id;' | Out-Null
    'WITHOUT INDEX'
    Invoke-IndexDatabase $explain
    Measure-Page $expected
} finally {
    Invoke-IndexDatabase $createIndex | Out-Null
}
