# Phase 0 setup

Goal: know the network and disk limits of your hardware, and what existing
tools achieve, before writing any transfer code. Results go in
[BENCHMARKS.md](BENCHMARKS.md). Exit question: is the bottleneck the network
or the disk?

## 1. Tools

| Tool | Purpose | Windows install |
|---|---|---|
| `iperf3` | Raw TCP/UDP throughput between two machines | `winget install ar51an.iPerf3` or download from iperf.fr |
| `fio` | Sequential disk read/write limits | `winget install fio` or `choco install fio` |
| `rsync` | Sequential copy baseline | WSL (`sudo apt install rsync`) or `choco install rsync` |
| BitTorrent client and tracker | Swarm baseline | qBittorrent plus a local tracker such as `opentracker` or `bittorrent-tracker` (npm) |
| `uftp` | Multicast baseline | Build from https://uftp-multicast.sourceforge.net/ (needs IGMP snooping tolerant switch) |

On Linux and macOS use the package manager (`apt`, `brew`) and the bash
scripts in `scripts/`. On Windows use the PowerShell scripts.

Verify:

```powershell
iperf3 --version
fio --version
go version
```

## 2. Inventory

Fill in the Environment table in `BENCHMARKS.md`:

- number of receivers and whether each is wired or Wi-Fi;
- switch model and whether IGMP snooping is enabled;
- sender and receiver disk types (NVMe, SATA SSD, HDD) and free space;
- NIC speed on each machine (`Get-NetAdapter | Select Name, LinkSpeed`).

## 3. Raw network limit

On each receiver, start the server:

```powershell
iperf3 -s
```

On the sender, per receiver:

```powershell
.\scripts\baseline.ps1 -IperfHost <receiver-ip> -ScratchDir D:\scratch
```

This runs TCP forward, TCP reverse and UDP tests, then fio sequential write
and read on the scratch directory. Run `baseline.ps1` on every device so the
slowest disk is known. Windows firewall must allow TCP and UDP 5201.

## 4. Test data

```powershell
.\scripts\make-testdata.ps1 -SizeGiB 20
.\scripts\make-testdata.ps1 -SizeGiB 30
```

Files are random, so incompressible like a zip. Each gets a `.sha256` file for
verifying received copies. `testdata/` is git-ignored.

## 5. Baselines

Run each configuration at least 3 times with 1 receiver and with all
receivers. Record tool, receivers, time, MB/s, CPU % and resume behavior.

- rsync: `rsync -ah --partial --progress file user@host:/dest/`, once per receiver in sequence.
- BitTorrent: create a torrent of the 30 GB file, seed from the sender, point all receivers at the local tracker.
- UFTP: only if the switch passes multicast; otherwise record "not available" and the reason.

## 6. Exit

A completed baseline table in `BENCHMARKS.md` and one sentence naming the
bottleneck (network or disk) with the numbers that show it.
