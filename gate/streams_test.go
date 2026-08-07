// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package gate

import "testing"

// streamDetector builds a Detector configured for the full multi-stream wire
// (onehot+is1+hist+sca at T=4), as the v44 export declares.
func streamDetector() *Detector {
	mask := streamOnehot | streamIs1 | streamHist | streamSca
	return &Detector{onehotT: 4, streamMask: mask, onehotChannels: expectedF5InChannels(4, mask)}
}

func TestBuildF5StreamTensorShape(t *testing.T) {
	d := streamDetector()
	coeffs := make([]int16, NCoeffs)
	for i := range coeffs {
		coeffs[i] = int16(i%5) - 2 // values in [-2, 2] exercise is1/hist/sca
	}
	tns, err := d.buildF5StreamTensor(coeffs)
	if err != nil {
		t.Fatalf("stream build: %v", err)
	}
	want := []int{1, 1088, 32, 32}
	got := tns.Shape()
	if len(got) != 4 || got[1] != want[1] || got[2] != 32 || got[3] != 32 {
		t.Fatalf("stream shape = %v, want %v", got, want)
	}
}

func TestBuildF5StreamTensorWrongLen(t *testing.T) {
	d := streamDetector()
	if _, err := d.buildF5StreamTensor(make([]int16, 10)); err == nil {
		t.Fatal("want error for short coeff grid, got nil")
	}
}

func TestPoolHist4Uniform(t *testing.T) {
	// An all-ones indicator plane must pool to all-ones (count_include_pad=False
	// means the divisor matches the in-bounds count).
	grid := make([]float32, f5Side*f5Side)
	for i := range grid {
		grid[i] = 1
	}
	pooled := make([]float32, f5Side*f5Side)
	poolHist4(grid, pooled)
	for i, v := range pooled {
		if v != 1 {
			t.Fatalf("pooled[%d] = %v, want 1", i, v)
		}
	}
}
