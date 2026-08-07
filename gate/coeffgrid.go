// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package gate

import (
	"errors"
	"fmt"
	"math"
)

// NCoeffs is the model's fixed input size: a 32x32 grid of 8x8 DCT blocks,
// 64 frequencies per block (32 * 32 * 64 = 65536). The training pipeline emits
// exactly this many int16 coefficients per sample, so inference must match. It
// corresponds to a luminance image of at least 256x256.
const NCoeffs = 65536

// coefficientsPerBlock is the JPEG 8x8 DCT block size: 64 frequencies. The
// model grid is whole blocks, so the usable coefficient count is rounded down
// to a multiple of this value.
const coefficientsPerBlock = 64

// ErrTooFewCoefficients is returned by extractGrid when the raw stream yields
// fewer than NCoeffs usable coefficients — the image is smaller than the
// 256x256-luma minimum the model requires.
var ErrTooFewCoefficients = errors.New("gate: too few usable coefficients")

// extractGrid reshapes a decoder's raw coefficient stream into the model's
// NCoeffs-element int16 input. It drops any trailing partial 8x8 block (the
// model grid is whole blocks), rejects a stream too short to fill the grid with
// ErrTooFewCoefficients, and saturates each kept value into [math.MinInt16,
// math.MaxInt16] so an out-of-range decoder value clamps rather than wrapping.
// This matches the training-time extraction exactly. It never panics and never
// reads out of bounds, for any raw slice including an empty one.
func extractGrid(raw []int) ([]int16, error) {
	usable := (len(raw) / coefficientsPerBlock) * coefficientsPerBlock
	if usable < NCoeffs {
		return nil, fmt.Errorf(
			"%w: %d usable < %d required (need a luma image of at least 256x256)",
			ErrTooFewCoefficients, usable, NCoeffs)
	}

	out := make([]int16, NCoeffs)
	// usable >= NCoeffs is checked above, so raw[:NCoeffs] is in bounds.
	for i, v := range raw[:NCoeffs] {
		out[i] = saturateInt16(v)
	}
	return out, nil
}

// saturateInt16 clamps v into the int16 range. A coefficient above
// math.MaxInt16 or below math.MinInt16 is pinned to the bound rather than
// truncated, which would wrap and corrupt the model input.
func saturateInt16(v int) int16 {
	switch {
	case v > math.MaxInt16:
		return math.MaxInt16
	case v < math.MinInt16:
		return math.MinInt16
	default:
		return int16(v)
	}
}
