#!/usr/bin/env bash
# Phase 0 helper: measure raw network and disk limits.
# Usage: ./scripts/baseline.sh <iperf3-server-host> [scratch-dir]
set -euo pipefail

HOST="${1:-}"
DIR="${2:-.}"
UDP_BANDWIDTH="${UDP_BANDWIDTH:-100M}"
if [ -z "$HOST" ]; then
  echo "usage: UDP_BANDWIDTH=100M $0 <iperf3-server-host> [scratch-dir]" >&2
  exit 2
fi
mkdir -p "$DIR"
SCRATCH="$(mktemp -d "${DIR%/}/fanout-fio.XXXXXX")"
trap 'rm -rf -- "$SCRATCH"' EXIT

echo "== Network: TCP, 4 parallel streams, 30s =="
iperf3 -c "$HOST" -P 4 -t 30
echo "== Network: TCP reverse, 4 parallel streams, 30s =="
iperf3 -c "$HOST" -P 4 -t 30 -R
echo "== Network: UDP, ${UDP_BANDWIDTH}, 30s =="
iperf3 -c "$HOST" -u -b "$UDP_BANDWIDTH" -t 30

echo "== Disk: sequential write, 4 GiB =="
fio --name=seqwrite --filename="$SCRATCH/seqwrite.bin" --rw=write --bs=1M --size=4G \
    --direct=1 --group_reporting

echo "== Disk: sequential read, 4 GiB =="
fio --name=seqread --filename="$SCRATCH/seqwrite.bin" --rw=read --bs=1M --size=4G \
    --direct=1 --group_reporting
