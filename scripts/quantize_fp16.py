#!/usr/bin/env python3
# Copyright 2026 0verkilll
# SPDX-License-Identifier: MIT
"""Halve a bundle's ONNX size by storing weights in fp16 (negligible inference
impact — fp16's 10-bit mantissa is ample when the output is a thresholded
probability). The pure-Go onnx engine reads FLOAT16 initializers directly, so no
runtime change is needed; the graph I/O stays float32.

Usage:  python quantize_fp16.py <in_bundle_dir> <out_bundle_dir>
"""
import os
import sys

import numpy as np
import onnx
from onnx import TensorProto, numpy_helper


def to_fp16(model: onnx.ModelProto) -> int:
    n = 0
    for init in model.graph.initializer:
        if init.data_type == TensorProto.FLOAT:
            arr = numpy_helper.to_array(init).astype(np.float16)
            init.CopyFrom(numpy_helper.from_array(arr, init.name))
            n += 1
    return n


def main() -> int:
    if len(sys.argv) != 3:
        raise SystemExit("usage: quantize_fp16.py <in_dir> <out_dir>")
    src, dst = sys.argv[1], sys.argv[2]
    os.makedirs(dst, exist_ok=True)
    for name in sorted(os.listdir(src)):
        sp = os.path.join(src, name)
        dp = os.path.join(dst, name)
        if name.endswith(".onnx"):
            m = onnx.load(sp)
            k = to_fp16(m)
            onnx.save(m, dp)
            print(f"  {name}: {k} initializers -> fp16  "
                  f"({os.path.getsize(sp)//1024}KB -> {os.path.getsize(dp)//1024}KB)",
                  file=sys.stderr)
        elif name.endswith(".json"):
            with open(sp, "rb") as f, open(dp, "wb") as g:
                g.write(f.read())
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
