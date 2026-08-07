#!/usr/bin/env python3
# Copyright 2026 0verkilll
# SPDX-License-Identifier: MIT
"""Deterministic, stratified sampler over the f5val MASTER.csv label set.

Produces a balanced eval sample for measuring detection accuracy / FPR:
  - 50% clean, 50% stego (by default)
  - stego spread evenly across beta bands so each band has enough samples to
    give a meaningful per-band TPR (the natural corpus is ~65% beta<0.01, which
    would otherwise swamp the detectable bands)

Outputs two files that join by local image path:
  <out>.paths.txt   newline-delimited LOCAL image paths  (feed to `f5 scan -list`)
  <out>.labels.csv  path,label,beta,quality,payload_bytes,class

Determinism + sharding: each row is assigned a stable md5 bucket from its path.
`--shard i/N` keeps only rows with bucket%N==i, so N machines sampling the same
MASTER.csv with shards 0..N-1 get DISJOINT, non-overlapping samples whose union
is one big stratified set. No coordination needed.

Usage:
  sample.py --master MASTER.csv --base /path/to/f5val --n 10000 --out sample
  sample.py ... --shard 0/6        # this machine's slice of a 6-box fleet
"""
import argparse
import csv
import hashlib
import heapq
import os
import sys

# Beta bands match steganalysis/f5val/final_report.py so results are comparable.
BANDS = [(0.0, 0.005), (0.005, 0.02), (0.02, 0.05),
         (0.05, 0.1), (0.1, 0.2), (0.2, 9.0)]


def band_of(beta):
    for i, (lo, hi) in enumerate(BANDS):
        if lo <= beta < hi:
            return i
    return len(BANDS) - 1


def bucket(path):
    # Stable 64-bit bucket from the (OS-normalised) relative path.
    h = hashlib.md5(path.encode("utf-8")).digest()
    return int.from_bytes(h[:8], "big")


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--master", required=True)
    ap.add_argument("--base", required=True,
                    help="dir that output_file is relative to (e.g. .../f5val)")
    ap.add_argument("--n", type=int, default=10000, help="total sample size")
    ap.add_argument("--clean-frac", type=float, default=0.5)
    ap.add_argument("--shard", default="0/1", help="i/N: keep rows with bucket%%N==i")
    ap.add_argument("--out", default="sample")
    ap.add_argument("--require-local", action="store_true", default=True,
                    help="skip rows whose image is not present locally")
    ap.add_argument("--exclude", default="",
                    help="path-list file whose images to exclude (for held-out sets)")
    args = ap.parse_args()

    excl = set()
    if args.exclude:
        with open(args.exclude) as f:
            excl = {ln.strip() for ln in f if ln.strip()}

    si, sn = (int(x) for x in args.shard.split("/"))
    n_clean = int(round(args.n * args.clean_frac))
    n_stego = args.n - n_clean
    per_band = [n_stego // len(BANDS)] * len(BANDS)
    for j in range(n_stego - sum(per_band)):
        per_band[j] += 1

    # Per-stratum bounded top-K by bucket (a min-heap of (bucket, row) keeps the
    # K largest buckets => a deterministic uniform-ish draw within the stratum).
    clean_heap = []          # stratum: clean
    stego_heaps = [[] for _ in BANDS]

    def offer(heap, cap, key, payload):
        if cap <= 0:
            return
        if len(heap) < cap:
            heapq.heappush(heap, (key, payload))
        elif key > heap[0][0]:
            heapq.heapreplace(heap, (key, payload))

    scanned = sharded = missing = 0
    with open(args.master, newline="") as f:
        r = csv.DictReader(f)
        for row in r:
            scanned += 1
            rel = row["output_file"].replace("\\", "/")
            b = bucket(rel)
            if b % sn != si:
                continue
            sharded += 1
            local = os.path.join(args.base, rel)
            if local in excl:
                continue
            label = int(row["label"])
            if label == 0:
                offer(clean_heap, n_clean, b, (local, row))
            else:
                try:
                    beta = float(row["beta"])
                except ValueError:
                    beta = 0.0
                bi = band_of(beta)
                offer(stego_heaps[bi], per_band[bi], b, (local, row))
            if scanned % 500000 == 0:
                print(f"  ...scanned {scanned:,} rows", file=sys.stderr)

    chosen = [p for _, p in clean_heap]
    for h in stego_heaps:
        chosen += [p for _, p in h]

    paths_out = args.out + ".paths.txt"
    labels_out = args.out + ".labels.csv"
    kept = 0
    with open(paths_out, "w") as pf, open(labels_out, "w", newline="") as lf:
        w = csv.writer(lf)
        w.writerow(["path", "label", "beta", "quality", "payload_bytes", "class"])
        for local, row in chosen:
            if args.require_local and not os.path.exists(local):
                missing += 1
                continue
            beta = row["beta"] if row["beta"] else "0"
            payload = row["payload_bytes"] if row["payload_bytes"] else "0"
            pf.write(local + "\n")
            w.writerow([local, row["label"], beta, row["jpeg_quality"], payload, row["class"]])
            kept += 1

    # Report the realised per-band counts.
    band_counts = [0] * len(BANDS)
    n_clean_kept = 0
    for local, row in chosen:
        if args.require_local and not os.path.exists(local):
            continue
        if int(row["label"]) == 0:
            n_clean_kept += 1
        else:
            try:
                band_counts[band_of(float(row["beta"]))] += 1
            except ValueError:
                band_counts[0] += 1
    print(f"shard {si}/{sn}: scanned {scanned:,}, in-shard {sharded:,}, "
          f"kept {kept:,} (missing {missing})", file=sys.stderr)
    print(f"  clean={n_clean_kept}", file=sys.stderr)
    for (lo, hi), c in zip(BANDS, band_counts):
        print(f"  stego beta[{lo},{hi}): {c}", file=sys.stderr)
    print(f"wrote {paths_out} and {labels_out}", file=sys.stderr)


if __name__ == "__main__":
    main()
