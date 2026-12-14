# Benchmarks

Record every run so claims in the README are backed by numbers.

## Environment

| Item | Value |
|---|---|
| Sender | (CPU, RAM, disk, NIC) |
| Receivers | (count, type, disk, wired/Wi-Fi) |
| Switch | (model, IGMP snooping yes/no) |
| `iperf3` TCP | ___ MB/s |
| `fio` seq write / read (slowest device) | ___ / ___ MB/s |

Run `scripts/baseline.sh <host>` (Linux/macOS) or
`scripts/baseline.ps1 -IperfHost <host>` (Windows) to fill the last two rows.
Test data: `scripts/make-testdata.sh 30` or `scripts/make-testdata.ps1 -SizeGiB 30`.
Setup steps: [PHASE0-SETUP.md](PHASE0-SETUP.md).

## Device inventory

| Device | Role | OS | Disk type | Free space | NIC speed | Wired/Wi-Fi | iperf3 TCP MB/s | fio write / read MB/s |
|---|---|---|---|---|---|---|---|---|
| | sender | | | | | | | |
| | receiver 1 | | | | | | | |

## Phase 0 baselines (30 GB file)

| Tool | Receivers | Time | Avg MB/s | CPU % | Resumes? | Notes |
|---|---|---|---|---|---|---|
| rsync (sequential) | 1 | | | | | |
| rsync (sequential) | N | | | | | |
| BitTorrent (local tracker) | N | | | | | |
| UFTP multicast | N | | | | | |

## fanout results

| Version | Receivers | Chunk size | Streams | Time | Avg MB/s | Resume after kill @50% / @90% |
|---|---|---|---|---|---|---|
| | | | | | | |

## Method

1. Drop caches between runs and note the disk used.
2. Run each configuration at least 3 times; report median and range.
3. Verify the received file hash against the sender's `.sha256`.
4. Test resume by killing the receiver at 50% and 90%, then restarting.
