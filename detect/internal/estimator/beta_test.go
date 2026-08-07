// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package estimator_test

import (
	"errors"
	"math"
	"testing"

	"github.com/0verkilll/f5/detect/internal/estimator"
)

// TestNewBetaEstimator_ReturnsNonNil verifies that the factory returns a non-nil instance.
func TestNewBetaEstimator_ReturnsNonNil(t *testing.T) {
	t.Parallel()

	be := estimator.NewBetaEstimator()
	if be == nil {
		t.Fatal("NewBetaEstimator() returned nil")
	}

	beThreshold := estimator.NewBetaEstimatorWithThreshold(0.05)
	if beThreshold == nil {
		t.Fatal("NewBetaEstimatorWithThreshold(0.05) returned nil")
	}
}

// TestEstimateBetaForMode_CleanImage verifies that synthetic clean histograms
// (where stego and cover are identical) produce beta near 0.
func TestEstimateBetaForMode_CleanImage(t *testing.T) {
	t.Parallel()

	be := estimator.NewBetaEstimator()

	hist := estimator.DCTHistogram{
		Counts: map[int]int{
			-5: 10, -4: 20, -3: 40, -2: 60, -1: 80,
			0: 200,
			1: 80, 2: 60, 3: 40, 4: 20, 5: 10,
		},
		Component:     0,
		FrequencyBand: 1,
	}

	beta, _, err := be.EstimateBetaForMode(hist, hist)
	if err != nil {
		t.Fatalf("EstimateBetaForMode returned error: %v", err)
	}

	if beta > 0.01 {
		t.Errorf("expected beta near 0 for clean image, got %f", beta)
	}
}

// TestEstimateBetaForMode_StegoImage verifies that synthetic stego histograms
// with modifications produce a positive beta.
func TestEstimateBetaForMode_StegoImage(t *testing.T) {
	t.Parallel()

	be := estimator.NewBetaEstimator()

	stegoHist := estimator.DCTHistogram{
		Counts: map[int]int{
			-2: 50, -1: 60, 0: 250, 1: 60, 2: 50,
		},
		Component:     0,
		FrequencyBand: 1,
	}

	coverHist := estimator.DCTHistogram{
		Counts: map[int]int{
			-2: 60, -1: 80, 0: 200, 1: 80, 2: 60,
		},
		Component:     0,
		FrequencyBand: 1,
	}

	beta, confidence, err := be.EstimateBetaForMode(stegoHist, coverHist)
	if err != nil {
		t.Fatalf("EstimateBetaForMode returned error: %v", err)
	}

	if beta <= 0 {
		t.Errorf("expected positive beta for stego image, got %f", beta)
	}

	if confidence <= 0 {
		t.Errorf("expected positive confidence, got %f", confidence)
	}
}

// TestEstimateBetaForMode_ZeroDenominator verifies that zero denominator
// returns beta=0 without error.
func TestEstimateBetaForMode_ZeroDenominator(t *testing.T) {
	t.Parallel()

	be := estimator.NewBetaEstimator()

	// If h(1)=0 and h(2)=h(1)=0, denominator=0
	stegoHist := estimator.DCTHistogram{
		Counts:        map[int]int{0: 100},
		FrequencyBand: 1,
	}
	coverHist := estimator.DCTHistogram{
		Counts:        map[int]int{0: 90},
		FrequencyBand: 1,
	}

	beta, confidence, err := be.EstimateBetaForMode(stegoHist, coverHist)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if beta != 0 {
		t.Errorf("expected beta=0 for zero denominator, got %f", beta)
	}
	if confidence != 0 {
		t.Errorf("expected confidence=0 for zero denominator, got %f", confidence)
	}
}

// TestEstimateBetaForMode_ClampToRange verifies that beta is clamped to [0, 1].
func TestEstimateBetaForMode_ClampToRange(t *testing.T) {
	t.Parallel()

	be := estimator.NewBetaEstimator()

	// Construct histograms that would produce negative raw beta
	stegoHist := estimator.DCTHistogram{
		Counts: map[int]int{
			-2: 60, -1: 80, 0: 200, 1: 80, 2: 60,
		},
		Component:     0,
		FrequencyBand: 1,
	}
	coverHist := estimator.DCTHistogram{
		Counts: map[int]int{
			-2: 50, -1: 60, 0: 250, 1: 60, 2: 50,
		},
		Component:     0,
		FrequencyBand: 1,
	}

	beta, _, err := be.EstimateBetaForMode(stegoHist, coverHist)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if beta < 0 || beta > 1 {
		t.Errorf("beta should be clamped to [0,1], got %f", beta)
	}
}

// =============================================================================
// Tests: EstimateBeta (multi-mode)
// =============================================================================

func TestEstimateBeta_EmptyHistograms(t *testing.T) {
	t.Parallel()

	be := estimator.NewBetaEstimator()

	tests := []struct {
		name  string
		stego []estimator.DCTHistogram
		cover []estimator.DCTHistogram
	}{
		{"empty_stego", nil, []estimator.DCTHistogram{{Counts: map[int]int{0: 1}}}},
		{"empty_cover", []estimator.DCTHistogram{{Counts: map[int]int{0: 1}}}, nil},
		{"both_empty", nil, nil},
		{"zero_len_stego", []estimator.DCTHistogram{}, []estimator.DCTHistogram{{Counts: map[int]int{0: 1}}}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := be.EstimateBeta(tc.stego, tc.cover)
			if err == nil {
				t.Fatal("expected error for empty histograms")
			}
			var estErr *estimator.Error
			if ok := isEstimatorError(err, &estErr); ok {
				if estErr.Code != estimator.ErrCodeEmptyHistograms {
					t.Errorf("expected code %q, got %q", estimator.ErrCodeEmptyHistograms, estErr.Code)
				}
			}
		})
	}
}

func TestEstimateBeta_MultiMode(t *testing.T) {
	t.Parallel()

	be := estimator.NewBetaEstimator()

	stegoHists := []estimator.DCTHistogram{
		{Counts: map[int]int{-2: 50, -1: 60, 0: 250, 1: 60, 2: 50}, FrequencyBand: estimator.FrequencyBandMode12},
		{Counts: map[int]int{-2: 48, -1: 58, 0: 245, 1: 58, 2: 48}, FrequencyBand: estimator.FrequencyBandMode21},
		{Counts: map[int]int{-2: 52, -1: 62, 0: 255, 1: 62, 2: 52}, FrequencyBand: estimator.FrequencyBandMode22},
	}

	coverHists := []estimator.DCTHistogram{
		{Counts: map[int]int{-2: 60, -1: 80, 0: 200, 1: 80, 2: 60}, FrequencyBand: estimator.FrequencyBandMode12},
		{Counts: map[int]int{-2: 58, -1: 78, 0: 195, 1: 78, 2: 58}, FrequencyBand: estimator.FrequencyBandMode21},
		{Counts: map[int]int{-2: 62, -1: 82, 0: 205, 1: 82, 2: 62}, FrequencyBand: estimator.FrequencyBandMode22},
	}

	result, err := be.EstimateBeta(stegoHists, coverHists)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if result == nil {
		t.Fatal("result should not be nil")
	}

	if result.Beta < 0 || result.Beta > 1 {
		t.Errorf("beta out of range: %f", result.Beta)
	}

	if len(result.PerModeBetas) == 0 {
		t.Error("PerModeBetas should not be empty")
	}

	// Should have "1,2", "2,1", "2,2" keys
	for _, mode := range []string{"1,2", "2,1", "2,2"} {
		if _, ok := result.PerModeBetas[mode]; !ok {
			t.Errorf("PerModeBetas missing key %q", mode)
		}
	}
}

func TestEstimateBeta_MismatchedLengths(t *testing.T) {
	t.Parallel()

	be := estimator.NewBetaEstimator()

	// More stego than cover histograms
	stegoHists := []estimator.DCTHistogram{
		{Counts: map[int]int{0: 100, 1: 50, -1: 50}, FrequencyBand: 1},
		{Counts: map[int]int{0: 90, 1: 45, -1: 45}, FrequencyBand: 8},
		{Counts: map[int]int{0: 80, 1: 40, -1: 40}, FrequencyBand: 9},
	}
	coverHists := []estimator.DCTHistogram{
		{Counts: map[int]int{0: 95, 1: 52, -1: 52}, FrequencyBand: 1},
	}

	result, err := be.EstimateBeta(stegoHists, coverHists)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result == nil {
		t.Fatal("result should not be nil")
	}
}

func TestEstimateBeta_AllNegativeBetas(t *testing.T) {
	t.Parallel()

	be := estimator.NewBetaEstimator()

	// Construct histograms that produce negative raw betas for all modes
	// (stego has fewer zeros, more non-zeros = inverted from typical F5)
	stegoHists := []estimator.DCTHistogram{
		{Counts: map[int]int{-2: 70, -1: 90, 0: 180, 1: 90, 2: 70}, FrequencyBand: 1},
	}
	coverHists := []estimator.DCTHistogram{
		{Counts: map[int]int{-2: 50, -1: 60, 0: 250, 1: 60, 2: 50}, FrequencyBand: 1},
	}

	result, err := be.EstimateBeta(stegoHists, coverHists)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result == nil {
		t.Fatal("result should not be nil")
	}
	// Beta should be clamped to 0
	if result.Beta != 0 {
		t.Errorf("expected beta=0 for all-negative betas, got %f", result.Beta)
	}
	if !result.IsClean {
		t.Error("image should be classified as clean when beta=0")
	}
}

func TestEstimateBeta_CustomThreshold(t *testing.T) {
	t.Parallel()

	// Use a high threshold so clean classification is easier
	be := estimator.NewBetaEstimatorWithThreshold(0.5)

	stegoHists := []estimator.DCTHistogram{
		{Counts: map[int]int{-2: 50, -1: 60, 0: 250, 1: 60, 2: 50}, FrequencyBand: 1},
	}
	coverHists := []estimator.DCTHistogram{
		{Counts: map[int]int{-2: 60, -1: 80, 0: 200, 1: 80, 2: 60}, FrequencyBand: 1},
	}

	result, err := be.EstimateBeta(stegoHists, coverHists)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result == nil {
		t.Fatal("result should not be nil")
	}
	// With a high threshold, even a moderate beta should be classified as clean
	if result.Beta < 0.5 && !result.IsClean {
		t.Error("should be clean with beta < 0.5 and threshold 0.5")
	}
}

func TestEstimateBeta_UnknownFrequencyBand(t *testing.T) {
	t.Parallel()

	be := estimator.NewBetaEstimator()

	// Use non-standard frequency bands to exercise modeKey fallback
	stegoHists := []estimator.DCTHistogram{
		{Counts: map[int]int{-2: 50, -1: 60, 0: 250, 1: 60, 2: 50}, FrequencyBand: 99},
	}
	coverHists := []estimator.DCTHistogram{
		{Counts: map[int]int{-2: 60, -1: 80, 0: 200, 1: 80, 2: 60}, FrequencyBand: 99},
	}

	result, err := be.EstimateBeta(stegoHists, coverHists)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result == nil {
		t.Fatal("result should not be nil")
	}
	// Should have a mode key like "mode0"
	if _, ok := result.PerModeBetas["mode0"]; !ok {
		t.Error("expected fallback mode key 'mode0' in PerModeBetas")
	}
}

func TestEstimateBeta_VarianceStatistics(t *testing.T) {
	t.Parallel()

	be := estimator.NewBetaEstimator()

	// Use 3 modes with varying beta values to exercise variance computation
	stegoHists := []estimator.DCTHistogram{
		{Counts: map[int]int{-2: 50, -1: 60, 0: 250, 1: 60, 2: 50}, FrequencyBand: 1},
		{Counts: map[int]int{-2: 45, -1: 55, 0: 260, 1: 55, 2: 45}, FrequencyBand: 8},
		{Counts: map[int]int{-2: 55, -1: 65, 0: 240, 1: 65, 2: 55}, FrequencyBand: 9},
	}
	coverHists := []estimator.DCTHistogram{
		{Counts: map[int]int{-2: 60, -1: 80, 0: 200, 1: 80, 2: 60}, FrequencyBand: 1},
		{Counts: map[int]int{-2: 55, -1: 75, 0: 210, 1: 75, 2: 55}, FrequencyBand: 8},
		{Counts: map[int]int{-2: 65, -1: 85, 0: 190, 1: 85, 2: 65}, FrequencyBand: 9},
	}

	result, err := be.EstimateBeta(stegoHists, coverHists)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result == nil {
		t.Fatal("result should not be nil")
	}

	// MinBeta should be <= Beta
	if result.MinBeta > result.Beta && result.Beta > 0 {
		t.Errorf("MinBeta (%f) should be <= Beta (%f)", result.MinBeta, result.Beta)
	}

	// BetaCV should be >= 0
	if result.BetaCV < 0 {
		t.Errorf("BetaCV should be non-negative, got %f", result.BetaCV)
	}

	// BetaCV should be finite
	if math.IsNaN(result.BetaCV) || math.IsInf(result.BetaCV, 0) {
		t.Errorf("BetaCV should be finite, got %f", result.BetaCV)
	}
}

func TestEstimateBeta_ModeKeyFallbackHighIndex(t *testing.T) {
	t.Parallel()

	be := estimator.NewBetaEstimator()

	// Use 11 histograms to exercise index >= 10 fallback in modeKey
	stegoHists := make([]estimator.DCTHistogram, 11)
	coverHists := make([]estimator.DCTHistogram, 11)
	for i := 0; i < 11; i++ {
		stegoHists[i] = estimator.DCTHistogram{
			Counts:        map[int]int{-1: 50, 0: 200, 1: 60},
			FrequencyBand: 99, // unknown band, forces modeKey fallback
		}
		coverHists[i] = estimator.DCTHistogram{
			Counts:        map[int]int{-1: 60, 0: 180, 1: 70},
			FrequencyBand: 99,
		}
	}

	result, err := be.EstimateBeta(stegoHists, coverHists)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result == nil {
		t.Fatal("result should not be nil")
	}
	// The 11th mode (index 10) should get "mode" as key
	if _, ok := result.PerModeBetas["mode"]; !ok {
		t.Error("expected fallback key 'mode' for index >= 10")
	}
}

// =============================================================================
// Benchmarks
// =============================================================================

func BenchmarkEstimateBetaForMode(b *testing.B) {
	be := estimator.NewBetaEstimator()

	stegoHist := estimator.DCTHistogram{
		Counts:        map[int]int{-2: 10, -1: 20, 0: 100, 1: 25, 2: 15},
		Component:     0,
		FrequencyBand: estimator.FrequencyBandMode12,
	}
	coverHist := estimator.DCTHistogram{
		Counts:        map[int]int{-2: 12, -1: 22, 0: 95, 1: 30, 2: 18},
		Component:     0,
		FrequencyBand: estimator.FrequencyBandMode12,
	}

	b.ResetTimer()
	b.ReportAllocs()

	for i := 0; i < b.N; i++ {
		_, _, err := be.EstimateBetaForMode(stegoHist, coverHist)
		if err != nil {
			b.Fatalf("EstimateBetaForMode failed: %v", err)
		}
	}
}

// isEstimatorError is a test helper for asserting *estimator.Error type.
func isEstimatorError(err error, target **estimator.Error) bool {
	var e *estimator.Error
	if errors.As(err, &e) {
		*target = e
		return true
	}
	return false
}
