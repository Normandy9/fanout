# fanout

**Resilient, verified distribution of very large files (20-30 GB+) to many devices on a LAN.**

[![CI](https://github.com/Normandy9/fanout/actions/workflows/ci.yml/badge.svg)](https://github.com/Normandy9/fanout/actions/workflows/ci.yml)
![Go](https://img.shields.io/badge/go-1.22%2B-00ADD8)
![Status](https://img.shields.io/badge/status-early%20development-orange)
[![License: MIT](https://img.shields.io/badge/license-MIT-green.svg)](LICENSE)

> **Status: early development.** The repository currently contains the project
> plan, CLI skeleton and manifest/chunk math. The transfer engine is built
> phase by phase (see [Roadmap](#roadmap)). Nothing here is production-ready yet.

## The problem

Moving multi-gigabyte archives to several machines usually means one of three
bad options:

- copy the file once per receiver, so the sender's uplink is divided by *N*;
- restart from zero whenever the connection drops or a machine reboots;
- walk around with an external drive.

## What fanout does

fanout splits a file into verified chunks and lets receivers **share chunks with
each other**, so distributing to *N* devices takes close to the time of sending
to one.

- **Resumable:** progress is persisted per chunk; a crash, reboot or unplugged
  cable resumes exactly where it stopped.
- **Verified:** every chunk is hashed (BLAKE3) and checked on arrival, plus a
  whole-file check at the end. A corrupt 30 GB zip is the worst failure mode,
  so verification is never skipped.
- **Fan-out friendly:** peer-to-peer swarming with rarest-first piece selection
  removes the single-sender bottleneck.
- **Zero-config on a LAN:** peers find each other via mDNS; a manual
  `--peer` address is always available.
- **Optional multicast fast path:** one transmission reaches every receiver on
  a wired, IGMP-capable network (planned, last phase).

### What fanout cannot do

No software makes a transfer independent of network speed. The ceiling is
set by your slowest link or disk. fanout's goal is to **reach that ceiling
reliably** and to **avoid multiplying the work by the number of receivers**.
Tunnels (WireGuard, SSH) solve connectivity, not speed, and are out of scope
for the LAN use case.

## Quick start (target UX)

> Commands below describe the intended interface; they are implemented
> progressively. Run `fanout help` to see what exists today.

```bash
# On the sender
fanout send ./dataset-part1.zip

# On each receiver
fanout recv <sender-addr> ./incoming

# Check a transfer
fanout status
```

## Build from source

Requires Go 1.22 or newer.

```bash
git clone https://github.com/Normandy9/fanout.git
cd fanout
make build        # produces ./bin/fanout
make test
```

## Architecture

```
cmd/fanout            CLI entry point
internal/manifest     Manifest format, chunk math, hashing
internal/chunker      Parallel chunking and hashing
internal/store        Preallocated file writer + persisted progress bitmap
internal/transport    Transport interface (TCP+TLS first, QUIC later)
internal/swarm        Peer discovery, piece selection, upload policy
docs/                 Plan, benchmark methodology and results
scripts/              Test-data and benchmark helpers
```

Design rules:

1. Every component sits behind an interface (`Transport`, `Store`,
   `PeerSelector`) so experiments are cheap.
2. Benchmark before optimizing; baseline numbers live in
   [`docs/BENCHMARKS.md`](docs/BENCHMARKS.md).
3. Never trade verification for speed.

## Roadmap

| Phase | Goal | Status |
|---|---|---|
| 0 | Baselines: `iperf3`, `fio`, rsync, BitTorrent, UFTP | Not started |
| 1 | Core engine: manifest, chunking, verified resumable 1-to-1 transfer | In progress |
| 2 | Throughput tuning: parallel streams, pipelining, QUIC comparison | Planned |
| 3 | Multi-receiver P2P swarm with rarest-first selection | Planned |
| 4 | Optional multicast + forward error correction | Planned |
| 5 | Hardening: config, logging, security review, TUI | Planned |
| 6 | Real-world testing and published results | Planned |

The full step-by-step plan is in [`docs/PLAN.md`](docs/PLAN.md).

## Benchmarking

```bash
./scripts/make-testdata.sh 30        # creates ./testdata/random-30G.bin
```

Record results in [`docs/BENCHMARKS.md`](docs/BENCHMARKS.md): time to complete
for 1, 2, 4 and N receivers, resume time after a kill at 50% and 90%, CPU and
disk usage, and throughput versus chunk size.

## Related projects

- [UFTP](https://uftp-multicast.sourceforge.net/): multicast file transfer with FEC
- [iroh](https://github.com/n0-computer/iroh): QUIC-based verified blob transfer
- [Syncthing](https://syncthing.net/), [Resilio Sync](https://www.resilio.com/): P2P sync
- rsync, rclone, aria2: resumable single-target transfer

## Contributing

Issues and pull requests are welcome. Use
[Conventional Commits](https://www.conventionalcommits.org/) for commit
messages (`feat:`, `fix:`, `docs:`, `test:`, `perf:`, `chore:`, `ci:`).
Run `make test` and `make vet` before opening a PR.

## License

[MIT](LICENSE)
