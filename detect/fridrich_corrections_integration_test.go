// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

//go:build integration

package detect

import (
	"math"
	"testing"
)

// =============================================================================
// Fridrich Formula Corrections Integration Tests (Task Group 6: R10)
// =============================================================================
//
// These tests fill coverage gaps identified during the Task Group 6 review.
// They verify cross-cutting interactions between the corrected formulas and
// provide end-to-end validation of the full pipeline.
//
// Tests:
//   1. End-to-end formula validation: beta estimation -> message length
//   2. Cross-file integration: foldedCount consistency across beta, calibration, message
//   3. Regression guard: positive-only histogram produces identical beta with folding
//   4. Edge case: histogram with only negative coefficients
//   5. L2 distance symmetry: same result regardless of negative storage format
//   6. Calibration integration: CalibrateWithMultipleQF produces non-degenerate results
//   7. Blur kernel precision: uniform pixel field remains uniform
//   8. Edge case: all-zero histograms through the full pipeline
// =============================================================================

// TestEndToEnd_BetaToMessageLength_HandCalculated verifies the full pipeline from
// beta estimation to message length with hand-calculated expected values.
//
// This test constructs synthetic histograms, runs the full pipeline
// (beta estimation -> message length estimation), and verifies the final
// message bits match hand-calculated values using all corrected formulas.
//
// Pipeline:
//  1. Construct stego and cover histograms for 3 modes that produce known betas
//  2. EstimateBeta averages per-mode betas (R6)
//  3. EstimateMessageLength uses beta*P*(1-P_S) formula (R2, R3, R9)
//  4. Verify final message bits against hand calculation
func TestEndToEnd_BetaToMessageLength_HandCalculated(t *testing.T) {
	t.Parallel()

	betaEstimator := NewBetaEstimator()
	messageEstimator := NewMessageLengthEstimator()

	// Construct 3 modes that each produce beta = 0.2:
	// Formula: beta = [h(1)*(H(0)-h(0)) + (H(1)-h(1))*(h(2)-h(1))] / [h(1)^2 + (h(2)-h(1))^2]
	//
	// Using: H(0)=100, H(1)=50, h(0)=90, h(1)=60, h(2)=40
	// num = 60*10 + (-10)*(-20) = 600+200 = 800
	// den = 3600 + 400 = 4000
	// beta = 0.2 for each mode
	// Average beta = 0.2

	stegoHistograms := []DCTHistogram{
		{Counts: map[int]int{0: 100, 1: 50}, FrequencyBand: FrequencyBandMode12},
		{Counts: map[int]int{0: 100, 1: 50}, FrequencyBand: FrequencyBandMode21},
		{Counts: map[int]int{0: 100, 1: 50}, FrequencyBand: FrequencyBandMode22},
	}
	coverHistograms := []DCTHistogram{
		{Counts: map[int]int{0: 90, 1: 60, 2: 40}, FrequencyBand: FrequencyBandMode12},
		{Counts: map[int]int{0: 90, 1: 60, 2: 40}, FrequencyBand: FrequencyBandMode21},
		{Counts: map[int]int{0: 90, 1: 60, 2: 40}, FrequencyBand: FrequencyBandMode22},
	}

	// Step 1: Estimate beta
	betaResult, err := betaEstimator.EstimateBeta(stegoHistograms, coverHistograms)
	if err != nil {
		t.Fatalf("EstimateBeta failed: %v", err)
	}

	expectedBeta := 0.2
	if math.Abs(betaResult.Beta-expectedBeta) > 0.001 {
		t.Fatalf("Beta: got %f, expected %f", betaResult.Beta, expectedBeta)
	}

	// Step 2: Estimate message length with beta=0.2, k=1
	//
	// Global cover counts (representing ALL AC modes):
	// For this test, we use the same values as the 3-mode counts would be,
	// since these histograms represent the full coefficient population.
	//   coverTotalP = 300 (total non-zero AC coefficients)
	//   coverTotalAbsH1 = 180 (total |value|=1 AC coefficients)
	//
	// Shrinkage P_S = h_abs(1) / P = 180 / 300 = 0.6
	//
	// M = W(1) * beta * P * (1 - P_S)
	//   = 2.0 * 0.2 * 300 * (1 - 0.6)
	//   = 2.0 * 0.2 * 300 * 0.4
	//   = 48 bits
	// modifiedCoeffs = int(0.2 * 300 * 0.4) = int(24.0) = 24
	// messageBits = int(2.0 * 24) = 48
	coverTotalP := 300
	coverTotalAbsH1 := 180

	msgResult, err := messageEstimator.EstimateMessageLength(betaResult.Beta, stegoHistograms, coverHistograms, 1, coverTotalP, coverTotalAbsH1)
	if err != nil {
		t.Fatalf("EstimateMessageLength failed: %v", err)
	}

	// Verify P
	expectedP := 300
	if msgResult.UsableCoefficients != expectedP {
		t.Errorf("UsableCoefficients: got %d, expected %d", msgResult.UsableCoefficients, expectedP)
	}

	// Verify shrinkage
	expectedShrinkage := 0.6
	if math.Abs(msgResult.ShrinkageProbability-expectedShrinkage) > 0.001 {
		t.Errorf("ShrinkageProbability: got %f, expected %f", msgResult.ShrinkageProbability, expectedShrinkage)
	}

	// Verify message bits
	expectedBits := 48
	if msgResult.MessageBits != expectedBits {
		t.Errorf("MessageBits: got %d, expected %d", msgResult.MessageBits, expectedBits)
	}
}

// TestCrossFileIntegration_FoldedCountConsistency verifies that foldedCount is used
// consistently across beta_estimator.go, calibration.go, and message_estimator.go
// by testing with strongly asymmetric histograms that would produce different results
// if any path used signed counts instead of folded absolute values.
func TestCrossFileIntegration_FoldedCountConsistency(t *testing.T) {
	t.Parallel()

	// Asymmetric histogram where counts[-1]=5, counts[+1]=95 -> folded h(1)=100
	// If signed counts were used, h(1) would be 95 (only positive side).
	coverHist := DCTHistogram{
		Counts: map[int]int{
			-3: 20, -2: 30, -1: 5, 0: 200, 1: 95, 2: 70, 3: 80,
		},
		FrequencyBand: FrequencyBandMode12,
	}
	stegoHist := DCTHistogram{
		Counts: map[int]int{
			-3: 18, -2: 28, -1: 8, 0: 210, 1: 88, 2: 65, 3: 75,
		},
		FrequencyBand: FrequencyBandMode12,
	}

	// Verify foldedCount gives expected results
	if FoldedCount(coverHist, 1) != 100 {
		t.Fatalf("FoldedCount(cover, 1) = %d, expected 100", FoldedCount(coverHist, 1))
	}
	if FoldedCount(coverHist, 2) != 100 {
		t.Fatalf("FoldedCount(cover, 2) = %d, expected 100", FoldedCount(coverHist, 2))
	}

	// 1. Beta estimation should use folded values
	betaEstimator := NewBetaEstimator()
	beta, _, err := betaEstimator.EstimateBetaForMode(stegoHist, coverHist)
	if err != nil {
		t.Fatalf("EstimateBetaForMode failed: %v", err)
	}
	// With folded: H(0)=210, H(1)=96, h(0)=200, h(1)=100, h(2)=100
	// num = 100*(210-200) + (96-100)*(100-100) = 1000 + 0 = 1000
	// den = 100^2 + 0^2 = 10000
	// beta = 0.1
	if math.Abs(beta-0.1) > 0.001 {
		t.Errorf("Beta from folded histogram: got %f, expected 0.1", beta)
	}

	// 2. L2 distance should use folded values
	calibrator := calibNewTestCalibrator()
	distance, err := calibrator.CalculateL2Distance(stegoHist, coverHist, 0.1)
	if err != nil {
		t.Fatalf("CalculateL2Distance failed: %v", err)
	}
	// Should be a finite non-negative number computed from folded counts
	if distance < 0 || math.IsNaN(distance) || math.IsInf(distance, 0) {
		t.Errorf("L2 distance from folded histogram: got %f, expected non-negative finite", distance)
	}

	// 3. Message estimator should use global P from coverTotalP parameter
	msgEstimator := NewMessageLengthEstimator()

	// Global cover counts for this single-mode test:
	// Total non-zero: 20+30+5+95+70+80 = 300
	// Total |value|=1: 5+95 = 100
	coverTotalP := 300
	coverTotalAbsH1 := 100

	result, err := msgEstimator.EstimateMessageLength(
		beta,
		[]DCTHistogram{stegoHist},
		[]DCTHistogram{coverHist},
		1,
		coverTotalP,
		coverTotalAbsH1,
	)
	if err != nil {
		t.Fatalf("EstimateMessageLength failed: %v", err)
	}
	// P = global coverTotalP = 300
	expectedP := 300
	if result.UsableCoefficients != expectedP {
		t.Errorf("UsableCoefficients from asymmetric cover: got %d, expected %d (global coverTotalP)",
			result.UsableCoefficients, expectedP)
	}
}

// TestRegression_PositiveOnlyHistogram_FoldingProducesIdentical verifies that
// folding applied to a positive-only histogram (where there are no negative keys)
// produces the same result as the original behavior. This guards against
// regression in TestBetaEstimator_EstimateBetaForMode_LeastSquaresFormula.
func TestRegression_PositiveOnlyHistogram_FoldingProducesIdentical(t *testing.T) {
	t.Parallel()

	estimator := NewBetaEstimator()

	// These are the exact values from TestBetaEstimator_EstimateBetaForMode_LeastSquaresFormula
	stegoHist := DCTHistogram{
		Counts:        map[int]int{0: 100, 1: 50, 2: 30},
		Component:     0,
		FrequencyBand: 1,
	}
	coverHist := DCTHistogram{
		Counts:        map[int]int{0: 90, 1: 60, 2: 40},
		Component:     0,
		FrequencyBand: 1,
	}

	beta, _, err := estimator.EstimateBetaForMode(stegoHist, coverHist)
	if err != nil {
		t.Fatalf("EstimateBetaForMode failed: %v", err)
	}

	// Original expected value: 0.2 (same whether folded or not for positive-only)
	expectedBeta := 0.2
	if math.Abs(beta-expectedBeta) > 0.001 {
		t.Errorf("Beta from positive-only histogram: got %f, expected %f (regression check)",
			beta, expectedBeta)
	}

	// Verify foldedCount on positive-only histogram matches direct count
	if FoldedCount(coverHist, 1) != 60 {
		t.Errorf("FoldedCount(cover, 1) = %d, expected 60 for positive-only histogram",
			FoldedCount(coverHist, 1))
	}
	if FoldedCount(coverHist, 0) != 90 {
		t.Errorf("FoldedCount(cover, 0) = %d, expected 90 for positive-only histogram",
			FoldedCount(coverHist, 0))
	}
}

// TestEdgeCase_NegativeOnlyCoefficients_ValidBetaAndMessage verifies that a
// histogram containing only negative coefficients (e.g., counts[-1]=50, counts[-2]=30)
// still produces a valid beta estimate and message length through folding.
func TestEdgeCase_NegativeOnlyCoefficients_ValidBetaAndMessage(t *testing.T) {
	t.Parallel()

	// Histogram with ONLY negative coefficient keys
	stegoHist := DCTHistogram{
		Counts:        map[int]int{0: 100, -1: 50, -2: 30},
		FrequencyBand: FrequencyBandMode12,
	}
	coverHist := DCTHistogram{
		Counts:        map[int]int{0: 90, -1: 60, -2: 40},
		FrequencyBand: FrequencyBandMode12,
	}

	// Folded counts should be:
	// H(0)=100, H(1)=50 (just counts[-1], since counts[+1] missing = 0)
	// h(0)=90, h(1)=60, h(2)=40

	// This should produce the same beta=0.2 as the positive-only case
	estimator := NewBetaEstimator()
	beta, _, err := estimator.EstimateBetaForMode(stegoHist, coverHist)
	if err != nil {
		t.Fatalf("EstimateBetaForMode failed: %v", err)
	}

	expectedBeta := 0.2
	if math.Abs(beta-expectedBeta) > 0.001 {
		t.Errorf("Beta from negative-only histogram: got %f, expected %f", beta, expectedBeta)
	}

	// Verify message length also works
	msgEstimator := NewMessageLengthEstimator()

	// Global cover counts for this single-mode negative-only histogram:
	// Non-zero: counts[-1]=60 + counts[-2]=40 = 100
	// |value|=1: counts[-1]=60
	coverTotalP := 100
	coverTotalAbsH1 := 60

	result, err := msgEstimator.EstimateMessageLength(
		beta,
		[]DCTHistogram{stegoHist},
		[]DCTHistogram{coverHist},
		1,
		coverTotalP,
		coverTotalAbsH1,
	)
	if err != nil {
		t.Fatalf("EstimateMessageLength failed: %v", err)
	}

	// P = global coverTotalP = 100
	if result.UsableCoefficients != 100 {
		t.Errorf("UsableCoefficients from negative-only cover: got %d, expected 100",
			result.UsableCoefficients)
	}

	// MessageBits should be positive with beta=0.2
	if result.MessageBits <= 0 {
		t.Errorf("MessageBits should be positive for beta=0.2, got %d", result.MessageBits)
	}
}

// TestL2Distance_Symmetry_NegativeStorageFormat verifies that CalculateL2Distance
// produces the same result regardless of whether negative coefficients are stored as
// counts[-d] or added to counts[+d]. This confirms the folding is correctly applied.
func TestL2Distance_Symmetry_NegativeStorageFormat(t *testing.T) {
	t.Parallel()

	calibrator := calibNewTestCalibrator()
	beta := 0.25

	// Version A: Negative coefficients stored in negative keys
	stegoA := DCTHistogram{
		Counts:        map[int]int{-3: 5, -2: 10, -1: 20, 0: 50, 1: 25, 2: 15, 3: 8},
		FrequencyBand: FrequencyBandMode12,
	}
	coverA := DCTHistogram{
		Counts:        map[int]int{-3: 7, -2: 12, -1: 22, 0: 45, 1: 28, 2: 18, 3: 10},
		FrequencyBand: FrequencyBandMode12,
	}

	// Version B: Same data but with all negatives folded into positive keys
	stegoB := DCTHistogram{
		Counts:        map[int]int{0: 50, 1: 45, 2: 25, 3: 13}, // 20+25=45, 10+15=25, 5+8=13
		FrequencyBand: FrequencyBandMode12,
	}
	coverB := DCTHistogram{
		Counts:        map[int]int{0: 45, 1: 50, 2: 30, 3: 17}, // 22+28=50, 12+18=30, 7+10=17
		FrequencyBand: FrequencyBandMode12,
	}

	distA, err := calibrator.CalculateL2Distance(stegoA, coverA, beta)
	if err != nil {
		t.Fatalf("CalculateL2Distance (version A) failed: %v", err)
	}

	distB, err := calibrator.CalculateL2Distance(stegoB, coverB, beta)
	if err != nil {
		t.Fatalf("CalculateL2Distance (version B) failed: %v", err)
	}

	tolerance := 0.001
	if math.Abs(distA-distB) > tolerance {
		t.Errorf("L2 distance should be identical for signed vs pre-folded histograms: "+
			"signed=%f, pre-folded=%f", distA, distB)
	}
}

// TestCalibrationIntegration_NonDegenerateResults verifies that CalibrateWithMultipleQF
// produces non-degenerate results after the R4 frequency band filter fix.
// Before the fix, ALL modes were rejected (FrequencyBand > 2 rejects 10, 17, 18),
// producing zero distance for every quality factor and degenerate calibration.
func TestCalibrationIntegration_NonDegenerateResults(t *testing.T) {
	t.Parallel()

	mockCodec := &calibMockJPEGCodec{
		decodeWidth:   100,
		decodeHeight:  100,
		qualityFactor: 75,
	}
	mockProcessor := &calibMockImageProcessor{
		croppedWidth:  92,
		croppedHeight: 92,
	}
	mockExtractor := &calibMockCoefficientExtractor{}

	calibrator := NewHistogramCalibrator(mockCodec, mockProcessor, mockExtractor)

	stegoImage := []byte("fake stego jpeg data for calibration test")

	// Create stego histograms with meaningful data for all 3 modes
	stegoHistograms := []DCTHistogram{
		{
			Counts:        map[int]int{-2: 15, -1: 40, 0: 120, 1: 45, 2: 20},
			FrequencyBand: FrequencyBandMode12,
			Component:     0,
		},
		{
			Counts:        map[int]int{-2: 12, -1: 35, 0: 110, 1: 40, 2: 18},
			FrequencyBand: FrequencyBandMode21,
			Component:     0,
		},
		{
			Counts:        map[int]int{-2: 18, -1: 45, 0: 130, 1: 50, 2: 22},
			FrequencyBand: FrequencyBandMode22,
			Component:     0,
		},
	}

	qualityFactors := []int{50, 60, 70, 80, 90}

	result, err := calibrator.CalibrateWithMultipleQF(stegoImage, 75, stegoHistograms, qualityFactors)
	if err != nil {
		t.Fatalf("CalibrateWithMultipleQF failed: %v", err)
	}

	// Verify result is not nil
	if result == nil {
		t.Fatal("CalibrateWithMultipleQF returned nil result")
	}

	// Verify we got distances for each tested quality factor
	if len(result.QualityDistances) == 0 {
		t.Error("QualityDistances should not be empty; the frequency band filter may still be rejecting all modes")
	}

	// Verify at least some quality factors have non-zero distances
	// (Before R4 fix, ALL distances were zero)
	hasNonZero := false
	for _, dist := range result.QualityDistances {
		if dist > 0 {
			hasNonZero = true
			break
		}
	}
	if !hasNonZero {
		t.Error("all quality factor distances are zero; calibration is degenerate " +
			"(frequency band filter may still be rejecting modes)")
	}

	// Verify distinct distances for different quality factors
	// (With proper pipeline, different Q values should give different distances)
	if len(result.QualityDistances) > 1 {
		distinctValues := make(map[float64]bool)
		for _, dist := range result.QualityDistances {
			distinctValues[dist] = true
		}
		if len(distinctValues) < 2 {
			t.Error("all quality factors produced identical distances; " +
				"testQuality parameter may not be affecting the pipeline")
		}
	}

	// Verify CalibratedBeta is in valid range
	if result.CalibratedBeta < 0 || result.CalibratedBeta > 1 {
		t.Errorf("CalibratedBeta out of range [0,1]: %f", result.CalibratedBeta)
	}

	// Verify Confidence is in valid range
	if result.Confidence < 0 || result.Confidence > 1 {
		t.Errorf("Confidence out of range [0,1]: %f", result.Confidence)
	}
}

// TestBlurKernel_UniformPixelField verifies that applying the plus-shaped blur
// to a uniform pixel field (all pixels have the same value) produces an identical
// output. Blurring a uniform field should not change any pixel values.
func TestBlurKernel_UniformPixelField(t *testing.T) {
	t.Parallel()

	proc := NewImageProcessor()

	// Create a 5x5 uniform image with value 128 (single channel)
	width, height, channels := 5, 5, 1
	pixels := make([]byte, width*height*channels)
	for i := range pixels {
		pixels[i] = 128
	}

	// Apply blur with various epsilon values
	epsilons := []float64{0.01, 0.1, 0.25}
	for _, eps := range epsilons {
		blurred, err := proc.ApplyBlur(pixels, width, height, channels, eps)
		if err != nil {
			t.Fatalf("ApplyBlur(epsilon=%f) failed: %v", eps, err)
		}

		// Every pixel should remain 128 (uniform field is unchanged by any linear blur)
		for i, val := range blurred {
			if val != 128 {
				t.Errorf("pixel[%d] with epsilon=%f: expected 128, got %d (uniform field should be unchanged)",
					i, eps, val)
				break // Do not flood output
			}
		}
	}

	// Also test with 3-channel uniform data
	width3, height3, channels3 := 5, 5, 3
	pixels3 := make([]byte, width3*height3*channels3)
	for i := range pixels3 {
		pixels3[i] = 200
	}

	blurred3, err := proc.ApplyBlur(pixels3, width3, height3, channels3, 0.01)
	if err != nil {
		t.Fatalf("ApplyBlur(3-channel) failed: %v", err)
	}

	for i, val := range blurred3 {
		if val != 200 {
			t.Errorf("3-channel pixel[%d]: expected 200, got %d (uniform field should be unchanged)",
				i, val)
			break
		}
	}
}

// TestEdgeCase_AllZeroHistograms_FullPipeline verifies that all-zero histograms
// (where all coefficients are zero, meaning no usable non-zero coefficients)
// produce beta=0 and message length=0 without errors.
func TestEdgeCase_AllZeroHistograms_FullPipeline(t *testing.T) {
	t.Parallel()

	betaEstimator := NewBetaEstimator()
	messageEstimator := NewMessageLengthEstimator()

	// Histograms with only zero-coefficient counts
	zeroHist := []DCTHistogram{
		{Counts: map[int]int{0: 1000}, FrequencyBand: FrequencyBandMode12},
		{Counts: map[int]int{0: 1000}, FrequencyBand: FrequencyBandMode21},
		{Counts: map[int]int{0: 1000}, FrequencyBand: FrequencyBandMode22},
	}

	// Beta estimation: h(1)=0, h(2)=0 -> denominator=0 -> beta=0 for each mode
	betaResult, err := betaEstimator.EstimateBeta(zeroHist, zeroHist)
	if err != nil {
		t.Fatalf("EstimateBeta with all-zero histograms failed: %v", err)
	}

	if betaResult.Beta != 0 {
		t.Errorf("Beta for all-zero histograms: got %f, expected 0", betaResult.Beta)
	}

	// Message length estimation: P=0 (no non-zero coefficients) -> message=0
	// Global counts: coverTotalP=0 (all zeros), coverTotalAbsH1=0
	msgResult, err := messageEstimator.EstimateMessageLength(0.0, zeroHist, zeroHist, 1, 0, 0)
	if err != nil {
		t.Fatalf("EstimateMessageLength with all-zero histograms failed: %v", err)
	}

	if msgResult.UsableCoefficients != 0 {
		t.Errorf("UsableCoefficients for all-zero: got %d, expected 0", msgResult.UsableCoefficients)
	}

	if msgResult.MessageBits != 0 {
		t.Errorf("MessageBits for all-zero: got %d, expected 0", msgResult.MessageBits)
	}
}
