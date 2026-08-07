#!/usr/bin/env python3
# Copyright 2026 0verkilll
# SPDX-License-Identifier: MIT
"""Join a web-crawl's provenance with f5 scan results into a master CSV + report.

Produces:
  - master.csv: site,url,path,verdict,neural_p,beta_conf,struct,gate,frame_type
  - a summary: totals, false-positive rate (all crawled images are presumed clean),
    per-site breakdown, and for every F5_DETECTED an extraction attempt with common
    passwords (a real F5 carrier would yield a valid header; garbage = consistent
    with clean / unknown password).

Usage:
  webcrawl_report.py --prov provenance.csv --scan results.csv --f5 ./f5 --out master.csv
"""
import argparse
import csv
import subprocess
import sys
from collections import Counter, defaultdict

COMMON_PW = ["", "password", "123456", "f5", "secret", "stego", "admin", "test", "23", "letmein"]


def frame_type(f5, path):
    out = subprocess.run([f5, "detect", path], capture_output=True, text=True).stdout
    if "SOF2 progressive" in out:
        return "progressive"
    if "SOF0 baseline" in out:
        return "baseline"
    return "?"


def try_extract(f5, path):
    for pw in COMMON_PW:
        if not pw:
            continue
        r = subprocess.run([f5, "extract", path, "-p", pw], capture_output=True, text=True)
        if r.returncode == 0:
            return f"EXTRACTED with pw={pw!r}: {r.stdout[:60]!r}"
    return "no common password extracted (garbage header — consistent with clean/unknown-pw)"


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--prov", required=True)
    ap.add_argument("--scan", required=True)
    ap.add_argument("--f5", required=True)
    ap.add_argument("--out", default="master.csv")
    args = ap.parse_args()

    prov = {r["path"]: (r["site"], r["url"]) for r in csv.DictReader(open(args.prov))}
    rows = [r for r in csv.DictReader(open(args.scan)) if r["path"] in prov]

    flagged = [r for r in rows if r["verdict"] == "F5_DETECTED"]
    ftype = {r["path"]: frame_type(args.f5, r["path"]) for r in flagged}

    with open(args.out, "w", newline="") as f:
        w = csv.writer(f)
        w.writerow(["site", "url", "path", "verdict", "neural_p", "beta_conf", "struct", "gate", "frame_type"])
        for r in rows:
            site, url = prov[r["path"]]
            w.writerow([site, url, r["path"], r["verdict"], r["neural_p"], r["beta_conf"],
                        r["struct_score"], r["gate_score"], ftype.get(r["path"], "")])

    # summary
    vc = Counter(r["verdict"] for r in rows)
    scored = vc.get("CLEAN", 0) + vc.get("F5_DETECTED", 0)
    print(f"\n=== WEB CRAWL SCAN — {len(rows)} JPEGs from {len(set(s for s, _ in prov.values()))} sites ===")
    for k, v in vc.most_common():
        print(f"  {k}: {v}")
    print(f"\nFalse-positive rate = {vc.get('F5_DETECTED',0)}/{scored} scored = "
          f"{100*vc.get('F5_DETECTED',0)/max(scored,1):.2f}%  (all crawled images presumed clean)")
    print(f"  (ARTIFACT={vc.get('ARTIFACT',0)} gate-routed, SKIP={vc.get('SKIP',0)} too-small/undecodable)")

    # per-site FP
    bysite = defaultdict(lambda: [0, 0])
    for r in rows:
        s = prov[r["path"]][0]
        if r["verdict"] in ("CLEAN", "F5_DETECTED"):
            bysite[s][1] += 1
            if r["verdict"] == "F5_DETECTED":
                bysite[s][0] += 1
    hot = sorted(([s, f, n] for s, (f, n) in bysite.items() if f > 0), key=lambda x: -x[1])
    if hot:
        print("\nsites with flags:")
        for s, f, n in hot:
            print(f"  {s:34} {f}/{n} F5_DETECTED")

    if flagged:
        print(f"\n=== {len(flagged)} F5_DETECTED — extraction attempts ===")
        for r in sorted(flagged, key=lambda x: -float(x["neural_p"])):
            site, url = prov[r["path"]]
            res = try_extract(args.f5, r["path"])
            print(f"  [{site}] neural={r['neural_p']} beta={r['beta_conf']} struct={r['struct_score']} "
                  f"frame={ftype.get(r['path'],'?')}\n    {url[:90]}\n    {res}")
    print(f"\nmaster.csv -> {args.out}", file=sys.stderr)


if __name__ == "__main__":
    main()
