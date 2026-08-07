#!/usr/bin/env python3
# Copyright 2026 0verkilll
# SPDX-License-Identifier: MIT
"""Generate a labeled cross-encoder / progressive F5 training corpus.

For each clean cover JPEG it produces, from the SAME coefficients (so the only
variable is the encoder structure / payload):
  - CLEAN negatives  re-encoded through each encoder profile (label 0). The
    PROGRESSIVE clean negatives (mozjpeg) are the key new data: they teach the
    model that a low-struct progressive frame is NOT automatically F5, which lets
    the §6 gate stop hard-vetoing progressive.
  - F5 positives      embedded + re-encoded through each profile at several
    payload sizes (label 1), spanning low→high embedding rate.

Outputs JPEGs under <out>/{clean,stego}/<encoder>/ and a manifest.csv:
  path,label,encoder,frame_type,payload_bytes,bytes_embedded,cover

Combine this with the existing f5val MASTER.csv (the f5.jar/baseline distribution)
for a full encoder-balanced training set. See docs/F5_RETRAIN_HANDOFF.md.

Usage:
  gen_trainset.py --covers DIR --f5 ./f5 --out /data/xtrain \
      --encoders libjpeg,mozjpeg --payloads 128,1024,6144 --n 2000 --workers 8
"""
import argparse
import csv
import os
import secrets
import subprocess
import sys
from concurrent.futures import ThreadPoolExecutor

# encoder -> frame type (mirrors cmd/f5/encoders.go); progressive profiles emit SOF2.
FRAME_TYPE = {
    "libjpeg": "baseline", "baseline": "baseline", "baseline-restart": "baseline",
    "mozjpeg": "progressive", "progressive": "progressive",
}


def list_covers(d, n):
    out = []
    for root, _, files in os.walk(d):
        for f in files:
            if f.lower().endswith((".jpg", ".jpeg")):
                out.append(os.path.join(root, f))
            if len(out) >= n:
                return out
    return out


def run(f5, args):
    r = subprocess.run([f5, *args], stdout=subprocess.DEVNULL, stderr=subprocess.PIPE)
    return r.returncode == 0


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--covers", required=True, help="dir of clean cover JPEGs")
    ap.add_argument("--f5", required=True, help="path to the f5 binary")
    ap.add_argument("--out", required=True)
    ap.add_argument("--encoders", default="libjpeg,mozjpeg")
    ap.add_argument("--payloads", default="128,1024,6144", help="comma byte sizes")
    ap.add_argument("--n", type=int, default=2000, help="number of covers")
    ap.add_argument("--workers", type=int, default=8)
    args = ap.parse_args()

    encoders = [e for e in args.encoders.split(",") if e]
    payloads = [int(p) for p in args.payloads.split(",") if p]
    covers = list_covers(args.covers, args.n)
    print(f"{len(covers)} covers × {len(encoders)} encoders "
          f"× (1 clean + {len(payloads)} payloads)", file=sys.stderr)
    for enc in encoders:
        os.makedirs(os.path.join(args.out, "clean", enc), exist_ok=True)
        os.makedirs(os.path.join(args.out, "stego", enc), exist_ok=True)

    rows = []

    def work(item):
        idx, cover = item
        local = []
        cid = f"{idx:06d}"
        for enc in encoders:
            ft = FRAME_TYPE.get(enc, "baseline")
            # clean negative: re-encode through the profile, no embed
            cp = os.path.join(args.out, "clean", enc, f"{cid}.jpg")
            if run(args.f5, ["reencode", cover, "-encoder", enc, "-o", cp]):
                local.append((cp, 0, enc, ft, 0, 0, cover))
            # stego positives at each payload
            for pb in payloads:
                pw = secrets.token_hex(4)
                msgfile = cp + f".{pb}.msg"
                with open(msgfile, "wb") as mf:
                    mf.write(secrets.token_bytes(pb))
                sp = os.path.join(args.out, "stego", enc, f"{cid}_{pb}.jpg")
                ok = run(args.f5, ["embed-x", cover, "-p", pw, "-in", msgfile,
                                   "-encoder", enc, "-o", sp])
                os.remove(msgfile)
                if ok:
                    local.append((sp, 1, enc, ft, pb, pb, cover))
        return local

    with ThreadPoolExecutor(max_workers=args.workers) as ex:
        for batch in ex.map(work, enumerate(covers)):
            rows.extend(batch)

    man = os.path.join(args.out, "manifest.csv")
    with open(man, "w", newline="") as f:
        w = csv.writer(f)
        w.writerow(["path", "label", "encoder", "frame_type", "payload_bytes", "bytes_embedded", "cover"])
        w.writerows(rows)
    npos = sum(1 for r in rows if r[1] == 1)
    print(f"wrote {len(rows)} samples ({npos} stego / {len(rows)-npos} clean) -> {man}",
          file=sys.stderr)
    from collections import Counter
    print("by encoder/frame:", dict(Counter((r[2], r[3], "stego" if r[1] else "clean") for r in rows)),
          file=sys.stderr)


if __name__ == "__main__":
    main()
