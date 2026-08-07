#!/usr/bin/env bash
# Copyright 2026 0verkilll
# SPDX-License-Identifier: MIT
#
# Build an f5 gate bundle directory from a redesign_v5 model folder by exporting
# the .pt checkpoints to ONNX (the wire gate/ reads) and assembling them under
# the names gate.LoadBundle expects. Run via `f5 gate img.jpg -bundle <out>`.
#
# Usage:
#   scripts/build_bundle.sh <steganalysis_repo> <redesign_v5_dir> <out_dir> [tier1|tier2|full]
#
# Tiers (detection Stage-2 membership; the recompression gate is identical for all):
#   tier1 : m_student_m                                   (1 distilled model, fastest)
#   tier2 : 5 luma + 3 calibration + 1 histogram          (BEST_ENSEMBLE v6, AUC 0.9485)
#   full  : tier2 + 24 FP-robust members (v10)            (max FP control, ~33 models)
set -euo pipefail

STEG="${1:?steganalysis repo path}"
SRC="${2:?redesign_v5 model dir}"
OUT="${3:?output bundle dir}"
TIER="${4:-tier2}"
EX="$(dirname "$0")/export_redesign_v5.py"
EXC="$(dirname "$0")/export_cooc_mlp.py"
mkdir -p "$OUT"

cnn(){ python3 "$EX"  --steg "$STEG" --ckpt "$SRC/$1.pt" --out "$OUT/$2" >/dev/null 2>&1 && echo "  $1 -> $2"; }
mlp(){ python3 "$EXC" --steg "$STEG" --ckpt "$SRC/$1.pt" --out "$OUT/$2.onnx" --meta "$OUT/$2.meta.json" >/dev/null 2>&1 && echo "  $1 -> $2"; }

echo "== recompression gate (all tiers) =="
for x in a b c d e; do cnn "m_recompb_$x" "recompb_$x.onnx"; done
mlp "m_recompdet_sharp" "recompdet_sharp"
cp "$SRC/recompo_thresholds.json" "$OUT/"

echo "== Stage-2 detection ($TIER) =="
if [ "$TIER" = "tier1" ]; then
  cnn "m_student_m" "detector.onnx"
else
  i=0; for nm in m_lb_a m_lb_b m_lb_c m_sp_a m_b300big; do cnn "$nm" "detect_luma_$i.onnx"; i=$((i+1)); done
  j=0; for nm in m_bigcal m_bigcal2 m_cal2x_c; do cnn "$nm" "detect_cal_$j.onnx"; j=$((j+1)); done
  mlp "m_cooc_big" "detect_cooc"
  if [ "$TIER" = "full" ]; then
    echo "== + FP-robust members (v10) =="
    for nm in m_f5rr_a m_f5rr_b m_f5rr_c m_f5rr_d m_f5rr_e \
              m_f5hn_a m_f5hn_b m_f5hn_c m_f5hn_d m_f5hn_e \
              m_f5hn2_a m_f5hn2_b m_f5hn2_c m_f5hn2_d \
              m_rob2_0 m_rob2_1 m_rob2_2 m_rob2_3 m_rob2_e \
              m_rob3_0 m_rob3_1 m_rob3_2 m_rob3_3 m_rob3_e; do
      cnn "$nm" "detect_luma_$i.onnx"; i=$((i+1))
    done
  fi
fi
echo "bundle ready: $OUT"
