param(
    [Parameter(Mandatory = $true)]
    [string]$IperfHost,
    [string]$ScratchDir = ".",
    [int]$Seconds = 30,
    [int]$Streams = 4,
    [string]$Size = "4G"
)

$ErrorActionPreference = "Stop"

foreach ($tool in @("iperf3", "fio")) {
    if (-not (Get-Command $tool -ErrorAction SilentlyContinue)) {
        Write-Error "$tool not found on PATH. See docs/PHASE0-SETUP.md."
        exit 2
    }
}

$scratch = (Resolve-Path $ScratchDir).Path
$testFile = (Join-Path $scratch "fanout-fio.tmp") -replace "\\", "/" -replace ":", "\:"

Write-Output "== Network: TCP, $Streams parallel streams, ${Seconds}s, sender to receiver =="
iperf3 -c $IperfHost -P $Streams -t $Seconds

Write-Output "== Network: TCP reverse (receiver to sender) =="
iperf3 -c $IperfHost -P $Streams -t $Seconds -R

Write-Output "== Network: UDP, unlimited bandwidth =="
iperf3 -c $IperfHost -u -b 0 -t $Seconds

try {
    Write-Output "== Disk: sequential write, $Size =="
    fio --name=seqwrite --filename=$testFile --rw=write --bs=1M --size=$Size `
        --direct=1 --ioengine=windowsaio --iodepth=16 --group_reporting

    Write-Output "== Disk: sequential read, $Size =="
    fio --name=seqread --filename=$testFile --rw=read --bs=1M --size=$Size `
        --direct=1 --ioengine=windowsaio --iodepth=16 --group_reporting
}
finally {
    Remove-Item -Force -ErrorAction SilentlyContinue (Join-Path $scratch "fanout-fio.tmp")
}
