// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package gate

import "testing"

// FuzzCooc asserts the co-occurrence feature builder never panics or reads out
// of bounds for an arbitrary coefficient grid and clip range.
func FuzzCooc(f *testing.F) {
	f.Add(int64(1), 3)
	f.Add(int64(9), 4)
	f.Fuzz(func(t *testing.T, seed int64, rawT int) {
		tclip := (rawT & 7) + 1 // 1..8
		coeffs := make([]int16, NCoeffs)
		for i := range coeffs {
			coeffs[i] = int16(int64(i) * seed)
		}
		got := cooc(coeffs, tclip)
		if want := coocModes * 2 * coocBins(tclip) * coocBins(tclip); len(got) != want {
			t.Fatalf("cooc len = %d, want %d", len(got), want)
		}
	})
}
