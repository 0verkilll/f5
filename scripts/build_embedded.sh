#!/usr/bin/env bash
# Copyright 2026 0verkilll
# SPDX-License-Identifier: MIT
#
# Regenerate gate/embedded/models/ — the fp16 ONNX models compiled into the f5
# binary (Tier-1 detector + Tier-2 ensemble, sharing the recompression gate).
# Run from the f5 repo root after exporting from a redesign_v5 checkpoint folder.
#
# Usage:  scripts/build_embedded.sh <steganalysis_repo> <redesign_v5_dir>
set -euo pipefail
STEG="${1:?steganalysis repo path}"
SRC="${2:?redesign_v5 model dir}"
EX=scripts/export_redesign_v5.py
EXC=scripts/export_cooc_mlp.py
STAGE="$(mktemp -d)"
OUT=gate/embedded/models

echo "== export fp32 ONNX to staging =="
python3 "$EX"  --steg "$STEG" --ckpt "$SRC/m_student_m.pt" --out "$STAGE/detector.onnx"
# Stage-2 single-input detectors: 5 luma (Tier-2) + 24 FP-robust (v10), numbered
# detect_luma_0..28 so NewTier2Bundle uses 0..4 and NewV10Bundle uses 0..28.
luma=(m_lb_a m_lb_b m_lb_c m_sp_a m_b300big \
      m_f5rr_a m_f5rr_b m_f5rr_c m_f5rr_d m_f5rr_e \
      m_f5hn_a m_f5hn_b m_f5hn_c m_f5hn_d m_f5hn_e \
      m_f5hn2_a m_f5hn2_b m_f5hn2_c m_f5hn2_d \
      m_rob2_0 m_rob2_1 m_rob2_2 m_rob2_3 m_rob2_e \
      m_rob3_0 m_rob3_1 m_rob3_2 m_rob3_3 m_rob3_e)
i=0; for nm in "${luma[@]}"; do python3 "$EX" --steg "$STEG" --ckpt "$SRC/$nm.pt" --out "$STAGE/detect_luma_$i.onnx"; i=$((i+1)); done
i=0; for nm in m_bigcal m_bigcal2 m_cal2x_c; do python3 "$EX" --steg "$STEG" --ckpt "$SRC/$nm.pt" --out "$STAGE/detect_cal_$i.onnx"; i=$((i+1)); done
python3 "$EXC" --steg "$STEG" --ckpt "$SRC/m_cooc_big.pt" --out "$STAGE/detect_cooc.onnx" --meta "$STAGE/detect_cooc.meta.json"
for x in a b c d e; do python3 "$EX" --steg "$STEG" --ckpt "$SRC/m_recompb_$x.pt" --out "$STAGE/recompb_$x.onnx"; done
python3 "$EXC" --steg "$STEG" --ckpt "$SRC/m_recompdet_sharp.pt" --out "$STAGE/recompdet_sharp.onnx" --meta "$STAGE/recompdet_sharp.meta.json"
cp "$SRC/recompo_thresholds.json" "$STAGE/"

echo "== fp16-compress into $OUT =="
rm -rf "$OUT"
python3 scripts/quantize_fp16.py "$STAGE" "$OUT"
rm -rf "$STAGE"
echo "embedded models: $(du -sh "$OUT" | cut -f1)"
