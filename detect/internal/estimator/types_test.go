// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package estimator_test

import (
	"testing"

	"github.com/0verkilll/f5/detect/internal/estimator"
)

// TestFoldedCount_ZeroDistance verifies that FoldedCount returns counts[0] for d=0.
func TestFoldedCount_ZeroDistance(t *testing.T) {
	t.Parallel()

	hist := estimator.DCTHistogram{
		Counts: map[int]int{0: 100, 1: 30, -1: 25, 2: 10, -2: 8},
	}

	got := estimator.FoldedCount(hist, 0)
	if got != 100 {
		t.Errorf("FoldedCount(hist, 0) = %d, expected 100", got)
	}
}

// TestFoldedCount_PositiveDistance verifies that FoldedCount sums counts[d]+counts[-d].
func TestFoldedCount_PositiveDistance(t *testing.T) {
	t.Parallel()

	hist := estimator.DCTHistogram{
		Counts: map[int]int{0: 100, 1: 30, -1: 25, 2: 10, -2: 8},
	}

	testCases := []struct {
		name     string
		d        int
		expected int
	}{
		{"d=1", 1, 55},
		{"d=2", 2, 18},
		{"d=3", 3, 0},
		{"d=5", 5, 0},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got := estimator.FoldedCount(hist, tc.d)
			if got != tc.expected {
				t.Errorf("FoldedCount(hist, %d) = %d, expected %d", tc.d, got, tc.expected)
			}
		})
	}
}

// TestFoldedCount_NilCounts verifies that FoldedCount handles nil Counts map.
func TestFoldedCount_NilCounts(t *testing.T) {
	t.Parallel()

	hist := estimator.DCTHistogram{Counts: nil}

	got := estimator.FoldedCount(hist, 0)
	if got != 0 {
		t.Errorf("FoldedCount(nil, 0) = %d, expected 0", got)
	}

	got = estimator.FoldedCount(hist, 1)
	if got != 0 {
		t.Errorf("FoldedCount(nil, 1) = %d, expected 0", got)
	}
}

// TestErrEmptyHistograms verifies the error constructor returns correct code and message.
func TestErrEmptyHistograms(t *testing.T) {
	t.Parallel()

	err := estimator.ErrEmptyHistograms()
	if err == nil {
		t.Fatal("ErrEmptyHistograms() returned nil")
	}

	if err.Code != estimator.ErrCodeEmptyHistograms {
		t.Errorf("expected code %q, got %q", estimator.ErrCodeEmptyHistograms, err.Code)
	}

	if err.Error() == "" {
		t.Error("expected non-empty error message")
	}
}

// TestErrMatrixKOutOfRange verifies the error constructor returns correct code and message.
func TestErrMatrixKOutOfRange(t *testing.T) {
	t.Parallel()

	err := estimator.ErrMatrixKOutOfRange()
	if err == nil {
		t.Fatal("ErrMatrixKOutOfRange() returned nil")
	}

	if err.Code != estimator.ErrCodeMatrixKOutOfRange {
		t.Errorf("expected code %q, got %q", estimator.ErrCodeMatrixKOutOfRange, err.Code)
	}

	if err.Error() == "" {
		t.Error("expected non-empty error message")
	}
}

// TestEstimatorError_Error verifies the Error type's Error() method.
func TestEstimatorError_Error(t *testing.T) {
	t.Parallel()

	err := &estimator.Error{Code: "test_code", Message: "test message"}
	if err.Error() != "test message" {
		t.Errorf("Error() = %q, expected %q", err.Error(), "test message")
	}

	err2 := &estimator.Error{Code: "test_code", Message: ""}
	if err2.Error() != "" {
		t.Errorf("Error() = %q, expected empty string", err2.Error())
	}
}

// TestConstants verifies exported constants have expected values.
func TestConstants(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		got      int
		expected int
	}{
		{"FrequencyBandMode12", estimator.FrequencyBandMode12, 1},
		{"FrequencyBandMode21", estimator.FrequencyBandMode21, 8},
		{"FrequencyBandMode22", estimator.FrequencyBandMode22, 9},
		{"NumLowFrequencyModes", estimator.NumLowFrequencyModes, 3},
		{"CoeffRangeMin", estimator.CoeffRangeMin, -5},
		{"CoeffRangeMax", estimator.CoeffRangeMax, 5},
		{"DefaultCropPixels", estimator.DefaultCropPixels, 4},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if tc.got != tc.expected {
				t.Errorf("%s = %d, expected %d", tc.name, tc.got, tc.expected)
			}
		})
	}
}
