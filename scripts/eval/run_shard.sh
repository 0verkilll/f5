#!/usr/bin/env bash
# Copyright 2026 0verkilll
# SPDX-License-Identifier: MIT
#
# One-shot fleet eval: sample this machine's shard of the corpus, scan it with
# the full v10 pipeline, and write per-band accuracy / FPR / tuning report.
#
# Each box runs the SAME command with a different --shard index; the buckets are
# disjoint so the union is one big stratified eval with no overlap and no
# coordination. The corpus + MASTER.csv must be present locally on each box
# (the 276 GB f5val/out tree — replicate or mount it first).
#
# Usage:
#   run_shard.sh <base_dir> <shard_i> <shard_n> [N] [name]
# e.g. on DGX #2 of a 6-box fleet, 50k images:
#   run_shard.sh /data/f5val 1 6 50000 dgx2
set -euo pipefail

BASE="${1:?usage: run_shard.sh <base_dir> <i> <n> [N] [name]}"
I="${2:?shard index}"
N="${3:?shard count}"
SIZE="${4:-10000}"
NAME="${5:-$(hostname -s)}"
HERE="$(cd "$(dirname "$0")" && pwd)"
F5="${F5:-f5}"                       # path to the f5 binary (PATH or override)
OUT="eval_${NAME}"

echo "[$NAME] sampling shard $I/$N of $SIZE from $BASE/MASTER.csv"
python3 "$HERE/sample.py" --master "$BASE/MASTER.csv" --base "$BASE" \
  --n "$SIZE" --shard "$I/$N" --out "$OUT"

echo "[$NAME] scanning $(wc -l < "$OUT.paths.txt") images (v10 + beta)"
"$F5" scan -list "$OUT.paths.txt" -tier v10 -beta -o "$OUT.features.csv"

echo "[$NAME] evaluating"
python3 "$HERE/evaluate.py" --features "$OUT.features.csv" \
  --labels "$OUT.labels.csv" --report "$OUT.report.md"

echo "[$NAME] done -> $OUT.report.md  (collect $OUT.features.csv + $OUT.labels.csv"
echo "        from every box and concat for a fleet-wide evaluate.py run)"
