// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package estimator_test

import (
	"errors"
	"math"
	"testing"

	"github.com/0verkilll/f5/detect/internal/estimator"
)

// =============================================================================
// Tests: CalculateMatrixEfficiency
// =============================================================================

func TestCalculateMatrixEfficiency_AllK(t *testing.T) {
	t.Parallel()

	me := estimator.NewMessageLengthEstimator()

	tests := []struct {
		name     string
		k        int
		expected float64
	}{
		{"k=1", 1, 2.0},            // 1*2/1
		{"k=2", 2, 8.0 / 3.0},      // 2*4/3
		{"k=3", 3, 24.0 / 7.0},     // 3*8/7
		{"k=4", 4, 64.0 / 15.0},    // 4*16/15
		{"k=9", 9, 4608.0 / 511.0}, // 9*512/511
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			eff, err := me.CalculateMatrixEfficiency(tc.k)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if math.Abs(eff-tc.expected) > 1e-10 {
				t.Errorf("CalculateMatrixEfficiency(%d) = %f, expected %f", tc.k, eff, tc.expected)
			}
		})
	}
}

func TestCalculateMatrixEfficiency_OutOfRange(t *testing.T) {
	t.Parallel()

	me := estimator.NewMessageLengthEstimator()

	tests := []struct {
		name string
		k    int
	}{
		{"k=0", 0},
		{"k=-1", -1},
		{"k=10", 10},
		{"k=100", 100},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := me.CalculateMatrixEfficiency(tc.k)
			if err == nil {
				t.Fatalf("expected error for k=%d", tc.k)
			}
			var estErr *estimator.Error
			errors.As(err, &estErr)
			if estErr != nil && estErr.Code != estimator.ErrCodeMatrixKOutOfRange {
				t.Errorf("expected code %q, got %q", estimator.ErrCodeMatrixKOutOfRange, estErr.Code)
			}
		})
	}
}

// =============================================================================
// Tests: EstimateMessageLength
// =============================================================================

func TestEstimateMessageLength_Success(t *testing.T) {
	t.Parallel()

	me := estimator.NewMessageLengthEstimator()

	stegoHists := []estimator.DCTHistogram{
		{Counts: map[int]int{0: 100, 1: 50, -1: 50}, FrequencyBand: 1},
	}
	coverHists := []estimator.DCTHistogram{
		{Counts: map[int]int{0: 90, 1: 55, -1: 55}, FrequencyBand: 1},
	}

	result, err := me.EstimateMessageLength(0.15, stegoHists, coverHists, 1, 5000, 1500)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result == nil {
		t.Fatal("result should not be nil")
	}
	if result.MessageBits < 0 {
		t.Errorf("MessageBits should be non-negative, got %d", result.MessageBits)
	}
	if result.MessageBytes < 0 {
		t.Errorf("MessageBytes should be non-negative, got %d", result.MessageBytes)
	}
	if result.MessageBytes != result.MessageBits/8 {
		t.Errorf("MessageBytes (%d) should equal MessageBits/8 (%d)", result.MessageBytes, result.MessageBits/8)
	}
	if result.MatrixEmbeddingK != 1 {
		t.Errorf("MatrixEmbeddingK = %d, expected 1", result.MatrixEmbeddingK)
	}
	if result.MatrixEmbeddingEfficiency != 2.0 {
		t.Errorf("MatrixEmbeddingEfficiency = %f, expected 2.0", result.MatrixEmbeddingEfficiency)
	}
	if result.ModificationRate != 0.15 {
		t.Errorf("ModificationRate = %f, expected 0.15", result.ModificationRate)
	}
	if result.ShrinkageProbability < 0 || result.ShrinkageProbability > 1 {
		t.Errorf("ShrinkageProbability out of range [0,1]: %f", result.ShrinkageProbability)
	}
}

func TestEstimateMessageLength_EmptyHistograms(t *testing.T) {
	t.Parallel()

	me := estimator.NewMessageLengthEstimator()

	tests := []struct {
		name  string
		stego []estimator.DCTHistogram
		cover []estimator.DCTHistogram
	}{
		{"empty_stego", nil, []estimator.DCTHistogram{{Counts: map[int]int{0: 1}}}},
		{"empty_cover", []estimator.DCTHistogram{{Counts: map[int]int{0: 1}}}, nil},
		{"both_empty", nil, nil},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := me.EstimateMessageLength(0.15, tc.stego, tc.cover, 1, 5000, 1500)
			if err == nil {
				t.Fatal("expected error for empty histograms")
			}
		})
	}
}

func TestEstimateMessageLength_InvalidMatrixK(t *testing.T) {
	t.Parallel()

	me := estimator.NewMessageLengthEstimator()

	hists := []estimator.DCTHistogram{
		{Counts: map[int]int{0: 100}, FrequencyBand: 1},
	}

	tests := []struct {
		name string
		k    int
	}{
		{"k=0", 0},
		{"k=-1", -1},
		{"k=10", 10},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := me.EstimateMessageLength(0.15, hists, hists, tc.k, 5000, 1500)
			if err == nil {
				t.Fatal("expected error for invalid matrixK")
			}
		})
	}
}

func TestEstimateMessageLength_ZeroBeta(t *testing.T) {
	t.Parallel()

	me := estimator.NewMessageLengthEstimator()

	hists := []estimator.DCTHistogram{
		{Counts: map[int]int{0: 100, 1: 50, -1: 50}, FrequencyBand: 1},
	}

	result, err := me.EstimateMessageLength(0.0, hists, hists, 1, 5000, 1500)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result == nil {
		t.Fatal("result should not be nil")
	}
	if result.MessageBits != 0 {
		t.Errorf("expected MessageBits=0 for beta=0, got %d", result.MessageBits)
	}
}

func TestEstimateMessageLength_ZeroP(t *testing.T) {
	t.Parallel()

	me := estimator.NewMessageLengthEstimator()

	hists := []estimator.DCTHistogram{
		{Counts: map[int]int{0: 100}, FrequencyBand: 1},
	}

	// coverTotalP=0 means no usable coefficients
	result, err := me.EstimateMessageLength(0.15, hists, hists, 1, 0, 0)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result == nil {
		t.Fatal("result should not be nil")
	}
	if result.MessageBits != 0 {
		t.Errorf("expected MessageBits=0 for zero P, got %d", result.MessageBits)
	}
}

func TestEstimateMessageLength_HighShrinkage(t *testing.T) {
	t.Parallel()

	me := estimator.NewMessageLengthEstimator()

	hists := []estimator.DCTHistogram{
		{Counts: map[int]int{0: 100, 1: 50, -1: 50}, FrequencyBand: 1},
	}

	// coverTotalAbsH1 = coverTotalP means shrinkage = 1.0
	result, err := me.EstimateMessageLength(0.15, hists, hists, 1, 5000, 5000)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result == nil {
		t.Fatal("result should not be nil")
	}
	// With shrinkage=1.0, modified_coeffs = beta * P * (1 - 1.0) = 0
	if result.MessageBits != 0 {
		t.Errorf("expected MessageBits=0 for full shrinkage, got %d", result.MessageBits)
	}
}

func TestEstimateMessageLength_VariousK(t *testing.T) {
	t.Parallel()

	me := estimator.NewMessageLengthEstimator()

	hists := []estimator.DCTHistogram{
		{Counts: map[int]int{0: 100, 1: 50, -1: 50}, FrequencyBand: 1},
	}

	for k := 1; k <= 9; k++ {
		result, err := me.EstimateMessageLength(0.15, hists, hists, k, 10000, 3000)
		if err != nil {
			t.Fatalf("unexpected error for k=%d: %v", k, err)
		}
		if result == nil {
			t.Fatalf("result should not be nil for k=%d", k)
		}
		if result.MatrixEmbeddingK != k {
			t.Errorf("k=%d: MatrixEmbeddingK = %d", k, result.MatrixEmbeddingK)
		}
	}
}

// =============================================================================
// Benchmarks
// =============================================================================

func BenchmarkCalculateMatrixEfficiency(b *testing.B) {
	me := estimator.NewMessageLengthEstimator()

	b.ResetTimer()
	b.ReportAllocs()

	for i := 0; i < b.N; i++ {
		for k := 1; k <= 4; k++ {
			_, err := me.CalculateMatrixEfficiency(k)
			if err != nil {
				b.Fatalf("CalculateMatrixEfficiency failed: %v", err)
			}
		}
	}
}
