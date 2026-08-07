#!/usr/bin/env python3
# Copyright 2026 0verkilll
# SPDX-License-Identifier: MIT
"""Export redesign_v5 F5DCTNet checkpoints to ONNX for the pure-Go gate engine.

These models use input_mode "onehot+is1+sca+logmag" — the v44 exporter rejects
the `logmag` stream, so this script extends the same approach: the streams are
pre-encoded Go-side (gate/streams.go), and the ONNX takes the assembled
(1, C, 32, 32) tensor named f5in_T<T>_m<MASK>_c<C> and emits logits_detect +
beta_raw. Stream bit layout matches gate/detector.go:
  onehot=1 is1=2 hist=4 sca=8 logmag=16

Usage:
  python export_redesign_v5.py --steg <steganalysis_repo> \
      --ckpt <repo>/models/redesign_v5/m_student_m.pt --out m_student_m.onnx
"""
import argparse
import sys
from pathlib import Path


def stream_mask_and_channels(input_mode: str, onehot_T: int) -> tuple[int, int]:
    # Stream bit layout matches gate/detector.go:
    #   onehot=1 is1=2 hist=4 sca=8 logmag=16 cal=32
    # `cal` doubles every active stream (a second copy from the cover estimate),
    # per model.py _build_input_streams; `dc` is not yet supported.
    if not input_mode.startswith("onehot"):
        raise SystemExit(f"unsupported input_mode {input_mode!r} (need onehot-family)")
    parts = input_mode.split("+")
    if "dc" in parts:
        raise SystemExit(f"input_mode {input_mode!r} needs dc — not handled here")
    nbins = 2 * onehot_T + 1
    mask, ch = 1, 64 * nbins  # onehot always present
    if "is1" in parts:
        mask |= 2
        ch += 128
    if "hist" in parts:
        mask |= 4
        ch += 256
    if "sca" in parts:
        mask |= 8
        ch += 128
    if "logmag" in parts:
        mask |= 16
        ch += 64
    if "cal" in parts:
        mask |= 32
        ch *= 2  # stego streams + cover-estimate streams
    return mask, ch


def main() -> int:
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--steg", type=Path, required=True, help="steganalysis repo root")
    p.add_argument("--ckpt", type=Path, required=True)
    p.add_argument("--out", type=Path, required=True)
    p.add_argument("--opset", type=int, default=17)
    args = p.parse_args()

    import torch
    import torch.nn as nn

    sys.path.insert(0, str(args.steg / "cnn" / "python"))
    from ensemble_detect import load_member  # arch reconstruction + load

    model = load_member(args.ckpt, torch.device("cpu")).eval()
    input_mode = model.input_mode
    onehot_T = int(getattr(model.onehot, "T", 4))
    mask, channels = stream_mask_and_channels(input_mode, onehot_T)
    input_name = f"f5in_T{onehot_T}_m{mask}_c{channels}"
    print(f"{args.ckpt.name}: input_mode={input_mode!r} -> {input_name}", file=sys.stderr)

    class DetectBetaWrapper(nn.Module):
        """Run the detection + β path on a pre-encoded stream tensor."""

        def __init__(self, m: nn.Module) -> None:
            super().__init__()
            self.m = m

        def forward(self, pre: torch.Tensor):
            m = self.m
            x = m.freq_attn(pre) if hasattr(m, "freq_attn") else pre
            proj = m.onehot_proj(x)
            pooled, _spatial = m.backbone(proj)
            pooled_d = m.pooled_dropout(pooled) if hasattr(m, "pooled_dropout") else pooled
            logits_detect = m.head_detect(pooled_d)
            beta_raw = m.head_beta(pooled_d).reshape(-1, 1)
            return logits_detect, beta_raw

    wrapper = DetectBetaWrapper(model).eval()
    dummy = torch.zeros(1, channels, 32, 32, dtype=torch.float32)
    args.out.parent.mkdir(parents=True, exist_ok=True)
    with torch.no_grad():
        torch.onnx.export(
            wrapper, (dummy,), str(args.out),
            input_names=[input_name], output_names=["logits_detect", "beta_raw"],
            opset_version=args.opset, do_constant_folding=True, dynamo=False,
            dynamic_axes={input_name: {0: "batch"}, "logits_detect": {0: "batch"}, "beta_raw": {0: "batch"}},
        )
    print(f"wrote {args.out}", file=sys.stderr)
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
