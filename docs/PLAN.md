# fanout: Project Plan

This plan tracks the work needed to build fanout from the current single-sender,
single-receiver prototype into a measured LAN distribution tool. It follows the
project brief in the root PDF. Phases are ordered: establish the baseline, finish
and validate the core transfer, then optimize and add multi-receiver features.
Multicast stays optional and should be dropped first if time is short.

## Current status

Snapshot of the repository reviewed on 2026-12-15:

- **Phase 0 - In progress.** Random 20 GiB and 30 GiB test files and SHA-256
  values are recorded. One sender disk result is recorded. Receiver inventory,
  network results, comparison runs, and the bottleneck conclusion are missing.
  The baseline scripts now use isolated scratch files and measure TCP both ways
  plus bounded-rate UDP; they still need to be run on the real devices.
- **Phase 1 - In progress.** Manifest and BLAKE3 chunk hashing, resumable chunk
  storage, a framed TCP+TLS protocol, fingerprint-pinned sender identity,
  `send`/`recv`/`status`, and unit tests exist. Large-file interruption and
  throughput exit criteria have not been measured.
- **Phases 2-6 - Not started.** A request window and basic receive progress are
  present, but the phase goals below have not been demonstrated.

The repository's tests, vet, and build passed in the reviewed checkout. That
does not count as a large-file or LAN benchmark.

## Working rules

1. Record environment and baseline numbers before tuning the transfer engine.
2. Keep integrity checks on every chunk and on the completed file.
3. Do not claim a phase is complete until its exit gate is recorded in
   `docs/BENCHMARKS.md` or the relevant test report.
4. Prefer the smallest implementation that meets the current phase. Add QUIC,
   P2P, multicast, configuration, or a dashboard only at their planned gates.
5. Keep transport and storage replaceable where the plan calls for it; avoid
   interfaces or dependencies that have no current use.

## Phase 0: Baseline and environment

**Goal:** Identify the network and disk limits, and establish what existing
tools achieve before optimizing fanout.

### Remaining work

- [ ] Complete the device inventory in `docs/BENCHMARKS.md`: sender and each
  receiver's OS, disk, free space, NIC speed, wired/Wi-Fi connection, and switch
  model/IGMP snooping status.
- [ ] Run `iperf3` TCP in both directions and UDP at a safe target rate between
  the sender and every receiver. Record results and test conditions.
- [ ] Measure sequential disk read and write on every device. Use a test size
  large enough to avoid relying on OS cache; label any cache-affected result.
- [x] Make both platform helpers use isolated scratch files, and measure
  forward/reverse TCP plus bounded-rate UDP as well as disk throughput.
- [ ] Run the helpers on Linux and Windows and confirm the tools report
  comparable, repeatable measurements.
- [ ] Run at least three trials for each applicable baseline: sequential
  rsync/scp, BitTorrent with a local tracker, and UFTP only if the network
  supports multicast. Measure one receiver and all available receivers.
- [ ] Record completion time, average MB/s, CPU, receiver count, and resume
  behavior. Record unsupported tools and the reason instead of inventing a
  comparison.
- [ ] State whether the workload is network-bound or disk-bound, using the
  measured slowest link and disk numbers.

**Already recorded:** test-data hashes and one sender disk write/read result.
The read result is marked as likely cache-inflated and needs a larger rerun.

**Exit gate:** the inventory and baseline tables are populated, the measurements
are repeatable, and the bottleneck conclusion is supported by those numbers.

## Phase 1: Correct, resumable one-to-one transfer

**Goal:** Reliably send one large file from one sender to one receiver over an
interruption-prone LAN connection.

### Present in the repository

- [x] Fixed-size manifest chunks, BLAKE3 chunk hashes, and a root hash.
- [x] Parallel chunk hashing with a bounded default worker count.
- [x] Preallocated receiver part file, offset writes, persisted progress bitmap,
  resume, chunk verification, and final verification.
- [x] `Store` interface for the current file-backed receiver store.
- [x] Framed TCP messages and `send`, `recv`, and `status` commands.
- [x] TLS with sender certificate fingerprint verification; the CLI requires
  the receiver to supply the sender's fingerprint.
- [x] Bound manifest/frame sizes, reject overflowing or over-limit chunk counts,
  cap hash workers and request windows, and refuse an existing destination.
- [x] Verify source chunks as they are served so a file changed after hashing
  cannot silently produce a successful transfer.
- [x] Unit tests for protocol validation, resume, interruption, and corruption.

### Remaining work

- [ ] Exercise actual 20 GiB and 30 GiB transfers. Interrupt at approximately
  10%, 50%, and 90%, resume each, corrupt an on-disk chunk, and disconnect the
  network during transfer.
- [ ] Verify the final file against the source hash after each successful run;
  record resume time and failures.
- [ ] Measure a single-receiver transfer against the Phase 0 network and disk
  ceilings. Record CPU, throughput, and test conditions.

**Exit gate:** a 30 GiB file completes with the correct hash after each planned
interruption/restart case, and sustained transfer reaches at least 90% of the
measured `iperf3` TCP throughput when disk speed is not the limiting factor.

## Phase 2: Throughput tuning

**Start after:** Phase 0 has identified the bottleneck and Phase 1 passes its
reliability gate.

**Goal:** Approach the slower of the link and disk limits without weakening
verification or crash recovery.

### Work

- [ ] Benchmark the existing request window first; sweep chunk sizes of 8, 16,
  32, and 64 MiB and several window sizes on the actual LAN.
- [ ] Measure whether one TCP connection is the limit. Add configurable
  parallel streams only if results show a benefit.
- [ ] Reduce per-chunk disk synchronization cost only with a crash-safe ordering:
  data must be durable before its completion bit is durably recorded. Compare
  per-chunk and grouped sync policies using interruption tests.
- [ ] Profile CPU, allocations, hashing, network, and disk before adding buffer
  pools or other optimizations. Keep `pprof` support if it helps explain a
  measured bottleneck.
- [ ] Improve receive progress to report useful rate and ETA without materially
  affecting transfer throughput.
- [ ] Compare QUIC with TCP only after the baseline and tuning harness are
  repeatable; keep the measured winner behind the transport boundary.
- [ ] Record configuration, medians/ranges, CPU, and disk/network conditions in
  `docs/BENCHMARKS.md`.

**Exit gate:** best measured transfer time is within about 5% of the slower
measured link or disk limit on the target setup, with integrity and resume tests
still passing.

## Phase 3: Multi-receiver P2P swarm

**Start after:** one-to-one transfer is reliable and its throughput has been
measured. Use Phase 0 BitTorrent results as the comparison baseline.

**Goal:** distribute to multiple receivers without making the sender's uplink
the sole source for every byte.

### Work

- [ ] Define a session ID and join-token flow; make tokens safe to display,
  pass, and revoke.
- [ ] Add LAN discovery (mDNS) and a manual peer-address option.
- [ ] Exchange peer availability bitmaps, with bounded periodic or incremental
  updates.
- [ ] Implement piece selection: choose rare chunks first and randomize the
  initial choice to reduce duplicate requests.
- [ ] Have the sender seed scarce chunks, then let peers serve verified chunks.
- [ ] Bound per-peer requests/uploads; detect repeated corrupt data and avoid
  unreliable peers.
- [ ] Reassign in-flight work when a peer disconnects. Test late joins and
  sender departure only after every chunk is available elsewhere.
- [ ] Authenticate peers and protect session traffic. Use the chosen TLS or
  Noise design consistently with the join-token model.
- [ ] Test with 1, 2, 4, and the available maximum receiver count; compare total
  completion time against one receiver and Phase 0 baselines.

**Exit gate:** with N receivers, completion time is no more than about 1.3 times
the one-receiver time on the target network, and peers can join, leave, and
recover mid-transfer without corrupting the result.

## Phase 4: Optional multicast fast path

**Start only if:** Phase 0 confirms multicast works on the target wired network
and P2P results show a meaningful remaining need. Skip this phase otherwise.

### Work

- [ ] Study UFTP's protocol and recovery design before designing a new one.
- [ ] Prototype paced multicast chunk rounds with Reed-Solomon FEC.
- [ ] Add receiver NACK bitmaps and targeted retransmission; let P2P fill any
  remaining gaps and support late joiners.
- [ ] Test realistic packet loss and receiver speed differences.

**Exit gate:** all receivers on the supported segment complete in roughly the
time for one receiver, with measured loss recovery and verified output.

## Phase 5: Hardening and usability

**Start after:** the chosen transfer mode is stable enough to harden.

### Work

- [ ] Add clear structured logs and a verbose mode; never log join secrets.
- [ ] Check free disk space before receiving; define cleanup behavior for failed
  and abandoned partial transfers.
- [ ] Enforce message-size, connection, and request limits; handle slow or
  stalled peers without unbounded resource use.
- [ ] Review path/name handling and overwrite behavior on Windows, macOS, and
  Linux.
- [ ] Produce static or self-contained binaries for supported OS/architectures.
- [ ] Add optional ZIP integrity checking/extraction only if the real workflow
  needs it.
- [ ] Add Wi-Fi-aware controls or a dashboard only if measurements or user
  workflow justify them.
- [ ] Complete a security review covering TLS identity, token handling,
  unauthenticated access, and hostile message sizes.

**Exit gate:** documented defaults, bounded resource use, clear failure
recovery, and tested release binaries for the supported platforms.

## Phase 6: Real-world validation and write-up

**Start after:** the release candidate passes Phase 5.

### Work

- [ ] Run the actual multi-file 20-30 GiB workload at least ten times across
  different times of day.
- [ ] Test reboot, cable removal, disk full, and Wi-Fi changes; keep a dated bug
  and failure log.
- [ ] Compare completion time, resume time, CPU, success rate, and resource use
  against Phase 0 baselines.
- [ ] Publish charts and measured limits in the README; distinguish measured
  capabilities from planned features.

**Exit gate:** reproducible results and documented limitations that let another
user decide whether fanout fits their LAN.

## Next milestones

1. Finish Phase 0 network/device measurements and make the benchmark helpers
   comparable by running them on the real devices.
2. Complete the Phase 0 one-receiver and multi-receiver baseline runs.
3. Run the Phase 1 large-file interruption matrix and record the throughput
   result. Use that evidence to decide the first Phase 2 optimization.

## Library choices

Add dependencies when their phase begins and measurements/design require them.

| Need | Candidate |
|---|---|
| Hashing | `github.com/zeebo/blake3` (already used) |
| QUIC | `github.com/quic-go/quic-go` (evaluate in Phase 2) |
| Discovery | `github.com/hashicorp/mdns` or `libp2p/zeroconf` (Phase 3) |
| Erasure coding | `github.com/klauspost/reedsolomon` (Phase 4) |
| Authentication | `crypto/tls` is used with a sender fingerprint pin; evaluate mutual auth for Phase 3 |
| Persistent state | Sidecar bitmap is current; consider SQLite/Bolt only if requirements outgrow it |
| TUI | Bubble Tea only if a measured workflow need justifies it |
