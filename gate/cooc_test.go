// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package gate

import (
	"math"
	"testing"
)

func TestCoocDimsAndNormalization(t *testing.T) {
	const tclip = 3
	coeffs := make([]int16, NCoeffs)
	for i := range coeffs {
		coeffs[i] = int16(i%7) - 3
	}
	f := cooc(coeffs, tclip)
	wantLen := coocModes * 2 * coocBins(tclip) * coocBins(tclip)
	if len(f) != wantLen {
		t.Fatalf("cooc len = %d, want %d", len(f), wantLen)
	}
	// Each per-mode H or V histogram is L1-normalized by its 992 pair count, so
	// every B2-block sums to 1 (every pair lands in some bin).
	b2 := coocBins(tclip) * coocBins(tclip)
	for blk := 0; blk < len(f)/b2; blk++ {
		var sum float64
		for i := 0; i < b2; i++ {
			sum += float64(f[blk*b2+i])
		}
		if math.Abs(sum-1.0) > 1e-4 {
			t.Fatalf("histogram block %d sums to %.6f, want 1.0", blk, sum)
		}
	}
}

func TestCoocBins(t *testing.T) {
	if coocBins(3) != 7 || coocBins(4) != 9 {
		t.Fatalf("coocBins wrong: T3=%d T4=%d", coocBins(3), coocBins(4))
	}
}
