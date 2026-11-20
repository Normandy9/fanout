#!/usr/bin/env bash
# Create an incompressible random test file (like a zip) in ./testdata.
# Usage: ./scripts/make-testdata.sh <size-in-GiB>
set -euo pipefail

GIB="${1:-}"
if ! [[ "$GIB" =~ ^[0-9]+$ ]] || [ "$GIB" -lt 1 ]; then
  echo "usage: $0 <size-in-GiB>" >&2
  exit 2
fi

mkdir -p testdata
OUT="testdata/random-${GIB}G.bin"
echo "Writing ${GIB} GiB to ${OUT} ..."
dd if=/dev/urandom of="$OUT" bs=1M count=$((GIB * 1024)) status=progress
sha256sum "$OUT" | tee "${OUT}.sha256"
