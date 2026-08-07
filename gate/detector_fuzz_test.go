// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package gate

import "testing"

// FuzzBuildInputTensorOnehot asserts the one-hot wire encoder never panics or
// writes out of bounds for an arbitrary coefficient grid (clip + bin indexing
// is the security-sensitive step).
func FuzzBuildInputTensorOnehot(f *testing.F) {
	f.Add(int64(1), int16(0))
	f.Add(int64(42), int16(7))
	f.Fuzz(func(t *testing.T, seed int64, fill int16) {
		d := &Detector{onehotT: 4, onehotChannels: 64 * 9}
		coeffs := make([]int16, NCoeffs)
		// Deterministic spread derived from the fuzz inputs (no RNG needed).
		for i := range coeffs {
			coeffs[i] = int16(int64(i)*seed) + fill
		}
		tns, err := d.buildInputTensor(coeffs)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if tns.Size() != 64*9*1024 {
			t.Fatalf("tensor size = %d, want %d", tns.Size(), 64*9*1024)
		}
	})
}
