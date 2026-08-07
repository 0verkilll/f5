#!/usr/bin/env python3
# Copyright 2026 0verkilll
# SPDX-License-Identifier: MIT
"""Export a co-occurrence histogram MLP (m_recompdet_sharp / m_cooc_big) to ONNX.

The MLP input is the normalized cooc feature vector (computed Go-side, see
gate/cooc.go): X = ((concat[cooc(stego,T)-cooc(cover,T), cooc(cover,T)]) - mu)/sd.
This script exports the bare MLP (feature -> 2 logits) and writes a sidecar JSON
with mu, sd, T and variant so the Go side can build + normalize the feature and
read the threshold. Softmax is applied Go-side.

Usage:
  python export_cooc_mlp.py --steg <repo> --ckpt <repo>/models/redesign_v5/m_recompdet_sharp.pt \
      --out recompdet_sharp.onnx --meta recompdet_sharp.meta.json
"""
import argparse
import json
import sys
from pathlib import Path


def main() -> int:
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--steg", type=Path, required=True)
    p.add_argument("--ckpt", type=Path, required=True)
    p.add_argument("--out", type=Path, required=True)
    p.add_argument("--meta", type=Path, required=True)
    p.add_argument("--opset", type=int, default=17)
    args = p.parse_args()

    import numpy as np
    import torch

    sys.path.insert(0, str(args.steg / "train_redesign"))
    from cooc_model import MLP

    d = torch.load(args.ckpt, map_location="cpu", weights_only=False)
    mu = np.asarray(d["mu"], dtype=np.float32).reshape(-1)
    sd = np.asarray(d["sd"], dtype=np.float32).reshape(-1)
    din = mu.shape[0]
    m = MLP(din)
    m.load_state_dict(d["state"])
    m.eval()

    dummy = torch.zeros(1, din, dtype=torch.float32)
    args.out.parent.mkdir(parents=True, exist_ok=True)
    with torch.no_grad():
        torch.onnx.export(
            m, (dummy,), str(args.out),
            input_names=["feat"], output_names=["logits"],
            opset_version=args.opset, do_constant_folding=True, dynamo=False,
            dynamic_axes={"feat": {0: "batch"}, "logits": {0: "batch"}},
        )
    args.meta.write_text(json.dumps({
        "T": int(d["T"]), "variant": d.get("variant", "diff+cal"),
        "din": int(din), "mu": mu.tolist(), "sd": sd.tolist(),
    }))
    print(f"wrote {args.out} + {args.meta} (din={din}, T={d['T']}, variant={d.get('variant')})", file=sys.stderr)
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
