#!/usr/bin/env python3
# Copyright 2026 0verkilll
# SPDX-License-Identifier: MIT
"""Evaluate f5 detection on a labeled sample and tune the fusion scoring.

Joins the `f5 scan` feature CSV with the sampler's label CSV (by image path),
then reports per-beta-band AUC / TPR@1%FPR / clean-FPR for each raw signal and
for the fused score, matching steganalysis/f5val/final_report.py methodology so
numbers are directly comparable to the training-time evaluation.

It then coordinate-searches the linear fusion weights (neural, beta, struct,
gate) + decision threshold to MAXIMISE mean TPR over the detectable bands
(beta>=0.05) while holding the clean false-positive rate at the 1% operating
point. The fused score is recomputed from the raw per-signal columns, so the
sweep needs no re-inference.

Usage:
  evaluate.py --features eval10k.features.csv --labels eval10k.labels.csv \
              --report report.md
"""
import argparse
import csv

import numpy as np

BANDS = [(0.0, 0.005), (0.005, 0.02), (0.02, 0.05),
         (0.05, 0.1), (0.1, 0.2), (0.2, 9.0)]
DETECTABLE = 0.05          # bands with lo>=this count toward the tuning objective
TARGET_FPR = 0.01          # operating point: 1% clean false positives


def auc(pos, neg):
    """Mann-Whitney AUC (probability a random pos outranks a random neg)."""
    if len(pos) == 0 or len(neg) == 0:
        return float("nan")
    allv = np.concatenate([pos, neg])
    order = allv.argsort(kind="mergesort")
    ranks = np.empty(len(allv), dtype=np.float64)
    ranks[order] = np.arange(1, len(allv) + 1)
    # average ranks for ties
    _, inv, counts = np.unique(allv, return_inverse=True, return_counts=True)
    csum = np.cumsum(counts)
    start = csum - counts
    avg = (start + csum + 1) / 2.0
    ranks = avg[inv]
    rsum = ranks[:len(pos)].sum()
    return (rsum - len(pos) * (len(pos) + 1) / 2.0) / (len(pos) * len(neg))


def thr_at_fpr(clean, fpr):
    """Threshold T such that a STRICT score>T rule yields <=fpr clean positives.

    Using the (1-fpr) quantile (rounded up to an actual clean value) and a strict
    '>' comparison is tie-safe: a signal saturated at one value (e.g. struct=1.0
    for every image) collapses to T=that value, score>T matches nothing, and the
    signal correctly scores ~0% TPR instead of being gamed by the ties.
    """
    return float(np.quantile(clean, 1 - fpr, method="higher"))


def load(features, labels):
    lab = {}
    with open(labels, newline="") as f:
        for row in csv.DictReader(f):
            lab[row["path"]] = row
    rows = []
    with open(features, newline="") as f:
        for row in csv.DictReader(f):
            lr = lab.get(row["path"])
            if lr is None:
                continue
            rows.append((row, lr))
    return rows


def to_arrays(rows):
    def fnum(d, k):
        try:
            return float(d[k])
        except (KeyError, ValueError):
            return 0.0
    n = len(rows)
    out = {
        "label": np.zeros(n), "beta": np.zeros(n),
        "neural": np.zeros(n), "betac": np.zeros(n),
        "struct": np.zeros(n), "gate": np.zeros(n),
        "score": np.zeros(n), "verdict": [],
    }
    for i, (fr, lr) in enumerate(rows):
        out["label"][i] = int(lr["label"])
        out["beta"][i] = fnum(lr, "beta")
        out["neural"][i] = fnum(fr, "neural_p")
        out["betac"][i] = fnum(fr, "beta_conf")
        out["struct"][i] = fnum(fr, "struct_score")
        out["gate"][i] = fnum(fr, "gate_score")
        out["score"][i] = fnum(fr, "score")
        out["verdict"].append(fr["verdict"])
    out["verdict"] = np.array(out["verdict"])
    return out


def band_table(name, scores, label, beta, lines, prob_thrs=(0.5,)):
    clean = scores[label == 0]
    if len(clean) == 0:
        return
    thr1 = thr_at_fpr(clean, TARGET_FPR)
    lines.append(f"\n### {name}  (clean n={len(clean)})")
    fp = "  ".join(f"FP@{t:.2f}={100*np.mean(clean >= t):.2f}%" for t in prob_thrs)
    lines.append(f"clean mean={clean.mean():.3f}  p99={np.quantile(clean,0.99):.3f}  "
                 f"thr@1%FPR={thr1:.3f}  {fp}")
    lines.append(f"| band | n | AUC | TPR@1%FPR |")
    lines.append(f"|---|---|---|---|")
    for lo, hi in BANDS:
        idx = (label == 1) & (beta >= lo) & (beta < hi)
        if idx.sum() == 0:
            continue
        pos = scores[idx]
        tpr = 100 * np.mean(pos > thr1)
        lines.append(f"| {lo:.3f}–{hi:.3f} | {idx.sum()} | {auc(pos, clean):.3f} | {tpr:.1f}% |")
    allpos = scores[label == 1]
    lines.append(f"overall AUC **{auc(allpos, clean):.4f}**")


def mean_detectable_tpr(scores, label, beta, thr):
    tprs = []
    for lo, hi in BANDS:
        if lo < DETECTABLE:
            continue
        idx = (label == 1) & (beta >= lo) & (beta < hi)
        if idx.sum() == 0:
            continue
        tprs.append(np.mean(scores[idx] > thr))
    return float(np.mean(tprs)) if tprs else 0.0


def simplex_n(step, n):
    """All non-negative weight n-tuples on the given grid summing to 1."""
    g = int(round(1 / step))

    def rec(k, rem):
        if k == 1:
            yield (rem,)
            return
        for i in range(rem + 1):
            for tail in rec(k - 1, rem - i):
                yield (i,) + tail

    if n == 1:
        return [(1.0,)]
    return [tuple(x / g for x in combo) for combo in rec(n, g)]


SIGNALS = ["neural", "betac", "struct", "gate"]
SIGNAL_LABEL = {"neural": "neural", "betac": "beta", "struct": "struct", "gate": "gate"}
MIN_AUC = 0.55             # a fusion input must beat this overall AUC to be kept


def tune(a, lines):
    label, beta = a["label"], a["beta"]
    clean_mask = label == 0
    clean = lambda v: v[clean_mask]
    pos = lambda v: v[label == 1]

    # Informativeness pre-filter: a constant signal (std~0) adds only an offset
    # the threshold absorbs — its weight is unidentifiable — and an AUC<0.55
    # signal carries no usable separation (or is anti-correlated). Both are
    # forced to weight 0 so the tuned weights stay interpretable.
    kept, dropped = [], []
    for s in SIGNALS:
        v = a[s]
        std = float(v.std())
        au = auc(pos(v), clean(v))
        if std < 1e-6 or not (au >= MIN_AUC):
            dropped.append((s, std, au))
        else:
            kept.append(s)
    lines.append("\n## Tuned fusion (max mean TPR over β≥0.05 at 1% clean FPR)")
    for s, std, au in dropped:
        why = "constant (no variance)" if std < 1e-6 else f"AUC {au:.3f} < {MIN_AUC}"
        lines.append(f"- dropped **{SIGNAL_LABEL[s]}** — {why}")

    sig = np.vstack([a[s] for s in kept])
    nk = len(kept)
    best = None
    for w in simplex_n(0.05, nk):
        scores = np.array(w) @ sig
        thr = thr_at_fpr(scores[clean_mask], TARGET_FPR)
        obj = mean_detectable_tpr(scores, label, beta, thr)
        if best is None or obj > best[0]:
            best = (obj, w, thr)
    obj, wv, thr = best
    wmap = {s: 0.0 for s in SIGNALS}
    for s, wval in zip(kept, wv):
        wmap[s] = wval
    w = [wmap[s] for s in SIGNALS]
    lines.append(f"weights: neural={w[0]:.2f} beta={w[1]:.2f} struct={w[2]:.2f} "
                 f"gate={w[3]:.2f}   threshold={thr:.3f}")
    lines.append(f"objective (mean detectable TPR @1%FPR) = **{100*obj:.1f}%**")
    scores = np.array(w) @ np.vstack([a[s] for s in SIGNALS])

    # Operating-point table: thresholds for several clean-FPR budgets so the
    # deployment cutoff can be chosen against a tolerance for false positives.
    clean = scores[clean_mask]
    lines.append("\n**Operating points (tuned weights):**")
    lines.append("| target clean FPR | threshold | mean TPR β≥0.05 | achieved FPR |")
    lines.append("|---|---|---|---|")
    for fpr in (0.005, 0.01, 0.02, 0.05):
        t = thr_at_fpr(clean, fpr)
        mt = mean_detectable_tpr(scores, label, beta, t)
        ach = 100 * np.mean(clean > t)
        lines.append(f"| {100*fpr:.1f}% | {t:.3f} | {100*mt:.1f}% | {ach:.2f}% |")

    band_table("TUNED fused score", scores, label, beta, lines, prob_thrs=(thr,))
    return w, thr


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--features", required=True)
    ap.add_argument("--labels", required=True)
    ap.add_argument("--report", default="report.md")
    args = ap.parse_args()

    rows = load(args.features, args.labels)
    a = to_arrays(rows)
    n = len(a["label"])
    verdict, label, beta = a["verdict"], a["label"], a["beta"]

    # Three populations:
    #   SKIP     — undecodable / <264px: cannot be analysed, dropped from metrics.
    #   ARTIFACT — gate routed out as a lossy re-save before scoring; counts as
    #              "not flagged F5" end-to-end, but its raw signals are not fully
    #              recorded so it is excluded from the fusion-weight tuning.
    #   SCORED   — F5_DETECTED | CLEAN: the fusion score applies here.
    skip = verdict == "SKIP"
    artifact = verdict == "ARTIFACT"
    scored = (verdict == "F5_DETECTED") | (verdict == "CLEAN")
    analysed = ~skip                      # ARTIFACT + SCORED

    L = []
    L.append(f"# f5 detection evaluation — {n} images "
             f"({int((label == 0).sum())} clean / {int((label == 1).sum())} stego)")
    L.append(f"SKIP={int(skip.sum())}  ARTIFACT(gated)={int(artifact.sum())}  "
             f"SCORED={int(scored.sum())}")

    # --- End-to-end pipeline verdict (current baked weights, gate active) ---
    # ARTIFACT/SKIP count as not-F5; FPR/recall measured over analysable images.
    predF5 = verdict == "F5_DETECTED"
    cmask = (label == 0) & analysed
    L.append("\n## Current pipeline END-TO-END (verdict; weights 0.60/0.25/0.15 thr 0.50, gate active)")
    L.append(f"clean false-positive rate = **{100*np.mean(predF5[cmask]):.2f}%**  "
             f"(clean n={int(cmask.sum())})")
    L.append("| band | n | recall (F5_DETECTED) | gated-out |")
    L.append("|---|---|---|---|")
    for lo, hi in BANDS:
        idx = (label == 1) & analysed & (beta >= lo) & (beta < hi)
        if idx.sum() == 0:
            continue
        rec = 100 * np.mean(predF5[idx])
        gat = 100 * np.mean(artifact[idx])
        L.append(f"| {lo:.3f}–{hi:.3f} | {int(idx.sum())} | {rec:.1f}% | {gat:.1f}% |")

    # --- Gate impact: how many true stego does the ARTIFACT route cost us? ---
    L.append("\n## Gate (ARTIFACT) routing impact")
    L.append(f"clean gated = {100*np.mean(artifact[(label==0)&analysed]):.2f}%  ·  "
             f"stego gated = {100*np.mean(artifact[(label==1)&analysed]):.2f}%")

    # --- Per-signal + tuning on the SCORED population only ---
    sub = {k: v[scored] for k, v in a.items()}
    slabel, sbeta = sub["label"], sub["beta"]
    L.append(f"\n## Current fused score on SCORED images (n={int(scored.sum())})")
    band_table("CURRENT fused score", sub["score"], slabel, sbeta, L, prob_thrs=(0.5,))

    L.append("\n## Individual signals (scored images)")
    band_table("neural ensemble p_stego", sub["neural"], slabel, sbeta, L)
    band_table("beta confidence", sub["betac"], slabel, sbeta, L)
    band_table("structural score", sub["struct"], slabel, sbeta, L)
    band_table("gate score", sub["gate"], slabel, sbeta, L)

    # Tune.
    w, thr = tune(sub, L)

    report = "\n".join(L) + "\n"
    with open(args.report, "w") as f:
        f.write(report)
    print(report)
    print(f"\n[recommended] scoreWNeural={w[0]:.2f} scoreWBeta={w[1]:.2f} "
          f"scoreWStruct={w[2]:.2f} scoreWGate={w[3]:.2f} scoreThreshold={thr:.3f}")


if __name__ == "__main__":
    main()
