param(
    [Parameter(Mandatory = $true)]
    [ValidateRange(1, 1024)]
    [int]$SizeGiB,
    [string]$OutDir = "testdata"
)

$ErrorActionPreference = "Stop"

New-Item -ItemType Directory -Force -Path $OutDir | Out-Null
$out = Join-Path (Resolve-Path $OutDir) "random-${SizeGiB}G.bin"

$bufferSize = 4MB
$totalBytes = [int64]$SizeGiB * 1GB
$buffer = New-Object byte[] $bufferSize
$rng = [System.Security.Cryptography.RandomNumberGenerator]::Create()
$stream = [System.IO.File]::Open($out, [System.IO.FileMode]::Create, [System.IO.FileAccess]::Write)

try {
    $written = 0L
    $nextReport = 0L
    while ($written -lt $totalBytes) {
        $rng.GetBytes($buffer)
        $count = [int][Math]::Min([int64]$bufferSize, $totalBytes - $written)
        $stream.Write($buffer, 0, $count)
        $written += $count
        if ($written -ge $nextReport) {
            $pct = [int](100 * $written / $totalBytes)
            Write-Progress -Activity "Writing $out" -Status "$pct%" -PercentComplete $pct
            $nextReport += 512MB
        }
    }
}
finally {
    $stream.Dispose()
    $rng.Dispose()
}

Write-Progress -Activity "Writing $out" -Completed

$hash = (Get-FileHash -Algorithm SHA256 -Path $out).Hash.ToLower()
$name = Split-Path $out -Leaf
$line = "$hash  $name"
Set-Content -Path "$out.sha256" -Value $line -Encoding ascii
Write-Output $line
