#!/usr/bin/env python3
# Copyright 2026 0verkilll
# SPDX-License-Identifier: MIT
"""Cross-encoder F5 detection validation.

Takes genuine high-β f5.jar stego images (which detect via the high-struct path),
re-encodes each through non-f5.jar encoder profiles WITHOUT changing coefficients
(`f5 reencode`), then scans every version. Because the coefficients — and thus the
F5 signal — are identical, any drop in detection is purely the gate/§6 effect of
losing the f5.jar fingerprint. Reports detection retention per encoder profile.

Usage:
  xencoder_corpus.py --master MASTER.csv --base f5val --f5 ./f5 --n 60 \
      --min-beta 0.2 --profiles libjpeg,baseline,baseline-restart --out /tmp/xenc
"""
import argparse
import csv
import os
import shutil
import subprocess
import sys


def sample_stego(master, base, n, min_beta):
    out = []
    with open(master) as f:
        for r in csv.DictReader(f):
            if r["label"] != "1":
                continue
            try:
                b = float(r["beta"])
            except ValueError:
                continue
            if b < min_beta:
                continue
            p = os.path.join(base, r["output_file"].replace("\\", "/"))
            if os.path.exists(p):
                out.append(p)
            if len(out) >= n:
                break
    return out


def scan_dir(f5, d, csvpath):
    subprocess.run([f5, "scan", d, "-tier", "2", "-quiet", "-o", csvpath],
                   check=True, stderr=subprocess.DEVNULL)
    rows = list(csv.DictReader(open(csvpath)))
    det = sum(1 for r in rows if r["verdict"] == "F5_DETECTED")
    scored = sum(1 for r in rows if r["verdict"] in ("CLEAN", "F5_DETECTED"))
    arti = sum(1 for r in rows if r["verdict"] == "ARTIFACT")
    return det, scored, arti, len(rows)


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--master", required=True)
    ap.add_argument("--base", required=True)
    ap.add_argument("--f5", required=True, help="path to the f5 binary")
    ap.add_argument("--n", type=int, default=60)
    ap.add_argument("--min-beta", type=float, default=0.2)
    ap.add_argument("--profiles", default="libjpeg,baseline,baseline-restart")
    ap.add_argument("--out", default="/tmp/xenc")
    args = ap.parse_args()

    stego = sample_stego(args.master, args.base, args.n, args.min_beta)
    print(f"sampled {len(stego)} high-β (≥{args.min_beta}) f5.jar stego covers", file=sys.stderr)
    profiles = [p for p in args.profiles.split(",") if p]

    # original (f5.jar) baseline
    orig = os.path.join(args.out, "original")
    os.makedirs(orig, exist_ok=True)
    for i, s in enumerate(stego):
        shutil.copy(s, os.path.join(orig, f"{i:04d}.jpg"))

    # per-profile re-encodes (coefficient-preserving)
    for prof in profiles:
        d = os.path.join(args.out, prof)
        os.makedirs(d, exist_ok=True)
        ok = 0
        for i, s in enumerate(stego):
            r = subprocess.run([args.f5, "reencode", s, "-encoder", prof,
                                "-o", os.path.join(d, f"{i:04d}.jpg")],
                               stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
            if r.returncode == 0:
                ok += 1
        print(f"  re-encoded {ok}/{len(stego)} via {prof}", file=sys.stderr)

    # scan + report
    print(f"\n{'set':22}{'F5/scored':>12}{'detect%':>9}{'ARTIFACT':>10}")
    od, os_, oa, on = scan_dir(args.f5, orig, os.path.join(args.out, "original.csv"))
    print(f"{'original (f5.jar)':22}{f'{od}/{os_}':>12}{100*od/max(os_,1):>8.0f}%{oa:>10}")
    for prof in profiles:
        d = os.path.join(args.out, prof)
        det, scored, arti, _ = scan_dir(args.f5, d, os.path.join(args.out, prof + ".csv"))
        ret = 100 * det / max(od, 1)  # retention vs the f5.jar baseline
        print(f"{prof:22}{f'{det}/{scored}':>12}{100*det/max(scored,1):>8.0f}%{arti:>10}   "
              f"(§6 retention {ret:.0f}% of f5.jar)")


if __name__ == "__main__":
    main()
