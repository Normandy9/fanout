# fanout: Implementation Plan

Staged so each phase produces something usable and measurable. About 10-12
weeks part-time. Multicast is last because it is the riskiest part; P2P
already delivers most of the fan-out benefit.

## Phase 0: Baseline and environment (week 1)

Goal: know your hardware limits and what existing tools achieve.

1. Inventory: receiver count, wired or Wi-Fi, switch model, IGMP snooping, disk types.
2. Raw limits: `iperf3` (TCP and UDP) between sender and each receiver; `fio` sequential read/write on every device.
3. Test data: 20 GB and 30 GB random files (incompressible, like zips).
4. Baselines with 1 receiver and all receivers: rsync/scp, BitTorrent (local tracker), UFTP if the switch allows.
5. Record tool, receivers, time, MB/s, CPU%, resume behavior in `docs/BENCHMARKS.md`.

Exit: a baseline table and a clear answer to "network or disk?".

## Phase 1: Core engine, one sender to one receiver (weeks 2-3)

Goal: correct, resumable, verified transfer.

1. Layout: `cmd/fanout`, `internal/{chunker,manifest,transport,store,swarm}`.
2. Manifest: name, size, chunk size (default 32 MiB), chunk count, BLAKE3 per chunk, root hash, manifest ID.
3. Chunker: large buffered reads, parallel hashing via a worker pool.
4. Receiver storage: preallocate file, `WriteAt` by offset, progress bitmap persisted after each verified chunk.
5. Wire protocol: `HELLO`, `MANIFEST`, `HAVE(bitmap)`, `REQUEST`, `CHUNK`, `DONE`; TCP+TLS first behind a `Transport` interface.
6. Verify each chunk on receive; discard and re-request on mismatch; whole-file check at the end.
7. Resume: load bitmap, optionally re-verify the last N chunks, request only missing chunks.
8. CLI: `send`, `recv`, `status`.

Tests: kill receiver at 10/50/90%, corrupt a chunk on disk, pull the cable.
Exit: 30 GB survives interruptions, hash matches, at least 90% of iperf3 throughput.

## Phase 2: Throughput tuning (week 4)

1. N concurrent chunk requests per peer (start 4-8).
2. Pipelining so the link never idles.
3. Dedicated write pool; fsync every N chunks, not per chunk.
4. Buffer reuse with `sync.Pool`.
5. QUIC behind the Transport interface; keep whichever measures better.
6. Sweep chunk size (8/16/32/64 MiB) and stream count.
7. `pprof` and live progress display.

Exit: within about 5% of min(link speed, disk speed).

## Phase 3: Multi-receiver P2P swarm (weeks 5-7)

1. mDNS discovery plus manual `--peer`.
2. Session model: manifest ID and join token.
3. Gossip of `HAVE` bitmaps.
4. Rarest-first piece selection with a random first pick.
5. Sender seeds each chunk to a few peers, then peers redistribute.
6. Upload limits per peer; penalize peers sending corrupt chunks.
7. Mutual authentication and per-session keys (Noise or TLS).
8. Reassign in-flight requests when a peer drops; sender may leave after seeding every chunk once.

Exit: completion time with N receivers is at most about 1.3x the single-receiver time; join/leave mid-transfer works.

## Phase 4: Optional multicast fast path (weeks 8-9)

Only if Phase 0 showed multicast works on the network.

1. Study UFTP's design first.
2. UDP multicast rounds with Reed-Solomon FEC.
3. Paced send rate below the slowest receiver.
4. NACK bitmaps over unicast; retransmit only missing chunks or let the swarm fill gaps.
5. Hybrid with the Phase 3 swarm for leftovers and late joiners.

Exit: all receivers on one wired segment finish in about the single-receiver time, with correct loss handling.

## Phase 5: Hardening and usability (weeks 10-11)

YAML config, static binaries per OS, structured logs (`slog`), per-receiver integrity report, optional zip verification and extraction, disk-space precheck, partial-file cleanup, Wi-Fi-aware stream limits, optional TUI, security review (token handling, no unauthenticated peers, message size caps).

## Phase 6: Real-world testing and write-up (week 12 onward)

At least 10 full runs of the real workload at different times of day; fault tests (reboot, unplug, disk full, Wi-Fi toggle); compare against Phase 0; keep a bug log; publish charts in the README.

## Suggested libraries

| Need | Library |
|---|---|
| Hashing | `github.com/zeebo/blake3` |
| QUIC | `github.com/quic-go/quic-go` |
| Discovery | `github.com/hashicorp/mdns` or `github.com/libp2p/zeroconf` |
| Erasure coding | `github.com/klauspost/reedsolomon` |
| Handshake | `github.com/flynn/noise` or `crypto/tls` |
| Persistent state | `modernc.org/sqlite` or `go.etcd.io/bbolt` |
| TUI | `github.com/charmbracelet/bubbletea` |

## Rules

- Benchmark before optimizing.
- Keep components behind interfaces.
- Never skip verification to gain speed.
- Cut Phase 4 first if time runs short.
