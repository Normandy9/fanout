#!/usr/bin/env bash
# Phase 0 helper: measure raw network and disk limits.
# Usage: ./scripts/baseline.sh <iperf3-server-host> [scratch-dir]
set -euo pipefail

HOST="${1:-}"
DIR="${2:-.}"
if [ -z "$HOST" ]; then
  echo "usage: $0 <iperf3-server-host> [scratch-dir]" >&2
  exit 2
fi

echo "== Network: TCP, 4 parallel streams, 30s =="
iperf3 -c "$HOST" -P 4 -t 30

echo "== Disk: sequential write, 4 GiB =="
fio --name=seqwrite --directory="$DIR" --rw=write --bs=1M --size=4G \
    --direct=1 --group_reporting

echo "== Disk: sequential read, 4 GiB =="
fio --name=seqread --directory="$DIR" --rw=read --bs=1M --size=4G \
    --direct=1 --group_reporting
