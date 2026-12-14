param(
    [Parameter(Mandatory = $true)]
    [string]$IperfHost,
    [string]$ScratchDir = ".",
    [int]$Seconds = 30,
    [int]$Streams = 4,
    [string]$UdpBandwidth = "100M",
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
$testPath = Join-Path $scratch ("fanout-fio-" + [guid]::NewGuid().ToString("N") + ".tmp")
$testFile = $testPath -replace "\\", "/" -replace ":", "\:"

Write-Output "== Network: TCP, $Streams parallel streams, ${Seconds}s, sender to receiver =="
iperf3 -c $IperfHost -P $Streams -t $Seconds

Write-Output "== Network: TCP reverse (receiver to sender) =="
iperf3 -c $IperfHost -P $Streams -t $Seconds -R

Write-Output "== Network: UDP, $UdpBandwidth =="
iperf3 -c $IperfHost -u -b $UdpBandwidth -t $Seconds

try {
    Write-Output "== Disk: sequential write, $Size =="
    fio --name=seqwrite --filename=$testFile --rw=write --bs=1M --size=$Size `
        --direct=1 --ioengine=windowsaio --iodepth=16 --group_reporting

    Write-Output "== Disk: sequential read, $Size =="
    fio --name=seqread --filename=$testFile --rw=read --bs=1M --size=$Size `
        --direct=1 --ioengine=windowsaio --iodepth=16 --group_reporting
}
finally {
    Remove-Item -LiteralPath $testPath -Force -ErrorAction SilentlyContinue
}
