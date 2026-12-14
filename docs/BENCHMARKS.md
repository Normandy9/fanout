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
| agrim laptop (Ryzen 7 7435HS, 16 GB RAM) | sender | Windows 11 Home | not recorded | 190 GB (C:) | 1.2 Gbps | Wi-Fi | not run | 1512 / 6216 (read likely cache-inflated, 4 GiB test) |
| | receiver 1 | | | | | | | |

## Test data

| File | Size (bytes) | SHA-256 |
|---|---|---|
| random-20G.bin | 21474836480 | ccbdee89ac307815e72cd8d137a86ccddc4d1763f11073326e5c4df315b343fb |
| random-30G.bin | 32212254720 | 3f355045cd2d75fa56a9a68d33a0c68ab86c5202e57e05d4fa5d6712a3300dc5 |

Generated with `scripts/make-testdata.ps1` on the sender (2026-12-14).

## Disk results

| Date | Device | Tool | Test | Result |
|---|---|---|---|---|
| 2026-12-14 | sender C: | fio 3.43 | 1 MiB sequential write, 4 GiB, direct, windowsaio, iodepth 16 | 1512 MB/s |
| 2026-12-14 | sender C: | fio 3.43 | 1 MiB sequential read, 4 GiB, direct, windowsaio, iodepth 16 | 6216 MB/s (finished in 0.7 s; likely cache-inflated, rerun with 16 GiB) |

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
