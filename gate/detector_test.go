// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package gate

import (
	"errors"
	"math"
	"testing"
)

func TestNewDetectorMissingFile(t *testing.T) {
	if _, err := NewDetector("/no/such/model.onnx"); !errors.Is(err, ErrWeightFileMissing) {
		t.Fatalf("want ErrWeightFileMissing, got %v", err)
	}
}

func TestNewDetectorFromBytesEmpty(t *testing.T) {
	if _, err := NewDetectorFromBytes(nil); !errors.Is(err, ErrWeightFileMissing) {
		t.Fatalf("want ErrWeightFileMissing, got %v", err)
	}
}

func TestWithThresholdClamps(t *testing.T) {
	for _, tc := range []struct{ in, want float32 }{
		{-1, 0}, {0.5, 0.5}, {2, 1},
	} {
		d := &Detector{threshold: DefaultThreshold}
		WithThreshold(tc.in)(d)
		if d.threshold != tc.want {
			t.Errorf("WithThreshold(%v) => %v, want %v", tc.in, d.threshold, tc.want)
		}
	}
}

func TestSoftmaxStego(t *testing.T) {
	if got := softmaxStego(0, 0); math.Abs(float64(got)-0.5) > 1e-6 {
		t.Errorf("softmaxStego(0,0) = %v, want 0.5", got)
	}
	if softmaxStego(0, 10) <= 0.99 {
		t.Error("large positive margin should be ~1")
	}
	if softmaxStego(10, 0) >= 0.01 {
		t.Error("large negative margin should be ~0")
	}
}

func TestBetaFromRaw(t *testing.T) {
	if got := betaFromRaw(0); got != 0 { // raw zero maps to beta zero
		t.Errorf("betaFromRaw(0) = %v, want 0", got)
	}
	if got := betaFromRaw(100); got != 1 { // large raw clamps high
		t.Errorf("betaFromRaw(100) = %v, want clamp 1", got)
	}
	if got := betaFromRaw(-100); got != 0 { // negative raw clamps low
		t.Errorf("betaFromRaw(-100) = %v, want clamp 0", got)
	}
}

func TestExpectedF5InChannels(t *testing.T) {
	// onehot only at T=4 => 64*9 = 576.
	if got := expectedF5InChannels(4, streamOnehot); got != 576 {
		t.Errorf("onehot-only = %d, want 576", got)
	}
	// onehot+is1+hist+sca = 576+128+256+128 = 1088.
	all := streamOnehot | streamIs1 | streamHist | streamSca
	if got := expectedF5InChannels(4, all); got != 1088 {
		t.Errorf("all streams = %d, want 1088", got)
	}
}

func TestBuildInputTensorFlat(t *testing.T) {
	d := &Detector{} // onehotT == 0 => legacy flat wire
	coeffs := make([]int16, NCoeffs)
	tns, err := d.buildInputTensor(coeffs)
	if err != nil {
		t.Fatalf("flat: %v", err)
	}
	if got := tns.Shape(); len(got) != 2 || got[0] != 1 || got[1] != NCoeffs {
		t.Fatalf("flat shape = %v, want [1 %d]", got, NCoeffs)
	}
}

func TestBuildInputTensorOnehot(t *testing.T) {
	d := &Detector{onehotT: 4, onehotChannels: 64 * 9}
	coeffs := make([]int16, NCoeffs)
	coeffs[0] = 100 // clips to +T
	coeffs[1] = -100
	tns, err := d.buildInputTensor(coeffs)
	if err != nil {
		t.Fatalf("onehot: %v", err)
	}
	want := []int{1, 64 * 9, 32, 32}
	got := tns.Shape()
	if len(got) != 4 || got[0] != want[0] || got[1] != want[1] || got[2] != want[2] || got[3] != want[3] {
		t.Fatalf("onehot shape = %v, want %v", got, want)
	}
}
