// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package gate

import "testing"

// FuzzBuildF5StreamTensor asserts the multi-stream encoder never panics or
// writes out of bounds for an arbitrary coefficient grid across stream masks.
func FuzzBuildF5StreamTensor(f *testing.F) {
	f.Add(int64(1), 15)
	f.Add(int64(7), 1)
	f.Fuzz(func(t *testing.T, seed int64, rawMask int) {
		mask := (rawMask & 0xF) | streamOnehot // onehot bit is mandatory
		d := &Detector{onehotT: 4, streamMask: mask, onehotChannels: expectedF5InChannels(4, mask)}
		coeffs := make([]int16, NCoeffs)
		for i := range coeffs {
			coeffs[i] = int16(int64(i) * seed)
		}
		tns, err := d.buildF5StreamTensor(coeffs)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if tns.Size() != d.onehotChannels*f5Blocks {
			t.Fatalf("size = %d, want %d", tns.Size(), d.onehotChannels*f5Blocks)
		}
	})
}
