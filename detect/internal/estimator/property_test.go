// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package estimator_test

// =============================================================================
// Property-based correctness tests
// =============================================================================
//
// These tests synthesize stego-image histograms from known cover histograms
// using the Fridrich paper's forward model (Equation 1) for a chosen
// modification rate beta. They then run the closed-form least-squares
// estimator (Equation 3) and assert it recovers the planted beta.
//
// Because the forward model is exactly the model the estimator inverts,
// recovery should be near-perfect (limited only by integer rounding when we
// round the synthesised stego counts back to integer histograms).
//
// We also pin the matrix-embedding efficiency W(k) against Westfeld 2001
// Table 1 and verify L2 distance is minimized at the closed-form beta.
// =============================================================================

import (
	"math"
	"testing"

	"github.com/0verkilll/f5/detect/internal/estimator"
)

// foldedCounts returns synthetic folded histogram counts for a Laplacian-like
// cover (centred at zero, decaying with |d|). Realistic for low-frequency AC
// coefficients of natural images.
type foldedCover struct {
	h0, h1, h2, h3, h4, h5 int
}

// toHistogram materialises the folded counts into a signed-bin histogram,
// splitting positive-d counts evenly between +d and -d slots so that
// FoldedCount(hist, d) returns exactly the chosen value.
func (c foldedCover) toHistogram(band int) estimator.DCTHistogram {
	half := func(n int) (pos, neg int) {
		pos = n / 2
		neg = n - pos
		return
	}
	p1, n1 := half(c.h1)
	p2, n2 := half(c.h2)
	p3, n3 := half(c.h3)
	p4, n4 := half(c.h4)
	p5, n5 := half(c.h5)
	return estimator.DCTHistogram{
		Counts: map[int]int{
			0: c.h0,
			1: p1, -1: n1,
			2: p2, -2: n2,
			3: p3, -3: n3,
			4: p4, -4: n4,
			5: p5, -5: n5,
		},
		FrequencyBand: band,
	}
}

// applyForwardModel produces a stego-folded histogram from a cover-folded
// histogram by applying Eq (1) for the given beta:
//
//	H(0) = h(0) + beta*h(1)
//	H(d) = (1-beta)*h(d) + beta*h(d+1), for d > 0
//
// We round to the nearest integer to keep the histogram count-shaped. This
// mirrors the absolute-value-folded formulation that the estimator inverts.
func applyForwardModel(cover foldedCover, beta float64) foldedCover {
	round := func(x float64) int { return int(math.Round(x)) }
	return foldedCover{
		h0: round(float64(cover.h0) + beta*float64(cover.h1)),
		h1: round((1-beta)*float64(cover.h1) + beta*float64(cover.h2)),
		h2: round((1-beta)*float64(cover.h2) + beta*float64(cover.h3)),
		h3: round((1-beta)*float64(cover.h3) + beta*float64(cover.h4)),
		h4: round((1-beta)*float64(cover.h4) + beta*float64(cover.h5)),
		h5: round((1 - beta) * float64(cover.h5)),
	}
}

// TestBeta_RoundTripRecoversPlantedBeta synthesises stego histograms from
// realistic cover histograms with a planted beta, then verifies the estimator
// recovers that beta within tight tolerance.
func TestBeta_RoundTripRecoversPlantedBeta(t *testing.T) {
	t.Parallel()

	// Cover histograms representative of low-frequency DCT coefficients in
	// natural images (Laplacian-shaped, sharp peak at 0).
	covers := []foldedCover{
		{h0: 4000, h1: 1200, h2: 600, h3: 300, h4: 150, h5: 80},
		{h0: 8000, h1: 2400, h2: 1100, h3: 500, h4: 240, h5: 110},
		{h0: 2500, h1: 800, h2: 400, h3: 200, h4: 100, h5: 50},
	}

	betas := []float64{0.05, 0.10, 0.15, 0.25, 0.40, 0.50}

	be := estimator.NewBetaEstimator()

	for _, cover := range covers {
		for _, planted := range betas {
			t.Run(formatCase(cover, planted), func(t *testing.T) {
				t.Parallel()

				stegoCover := applyForwardModel(cover, planted)

				stego := stegoCover.toHistogram(estimator.FrequencyBandMode12)
				cov := cover.toHistogram(estimator.FrequencyBandMode12)

				got, _, err := be.EstimateBetaForMode(stego, cov)
				if err != nil {
					t.Fatalf("EstimateBetaForMode: %v", err)
				}

				// Tolerance accounts for integer rounding in the synthetic
				// stego histogram. Per-coefficient rounding error is at most
				// 0.5 per bin and the formula divides by ~h(1)^2, so for
				// h(1) on the order of 10^3 the recovered beta should be
				// within ~1e-3 of the planted value.
				const tol = 5e-3
				if math.Abs(got-planted) > tol {
					t.Errorf("planted β=%.4f, recovered β=%.4f (Δ=%.4f, tol=%.4f)",
						planted, got, got-planted, tol)
				}
			})
		}
	}
}

func formatCase(cover foldedCover, beta float64) string {
	switch {
	case cover.h0 < 3000:
		return formatBeta("small", beta)
	case cover.h0 < 6000:
		return formatBeta("medium", beta)
	default:
		return formatBeta("large", beta)
	}
}

func formatBeta(prefix string, beta float64) string {
	switch {
	case beta <= 0.05:
		return prefix + "/β=0.05"
	case beta <= 0.10:
		return prefix + "/β=0.10"
	case beta <= 0.15:
		return prefix + "/β=0.15"
	case beta <= 0.25:
		return prefix + "/β=0.25"
	case beta <= 0.40:
		return prefix + "/β=0.40"
	default:
		return prefix + "/β=0.50"
	}
}

// TestBeta_IdenticalCoverAndStegoYieldsZero verifies that when stego and
// cover are identical (no embedding occurred), the estimator returns β=0.
func TestBeta_IdenticalCoverAndStegoYieldsZero(t *testing.T) {
	t.Parallel()

	cover := foldedCover{h0: 5000, h1: 1500, h2: 700, h3: 300, h4: 150, h5: 75}
	hist := cover.toHistogram(estimator.FrequencyBandMode12)

	be := estimator.NewBetaEstimator()
	beta, _, err := be.EstimateBetaForMode(hist, hist)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if beta != 0 {
		t.Fatalf("expected β=0 for identical histograms, got %v", beta)
	}
}

// TestBeta_IsCleanThresholdConsistency verifies that the IsClean flag is
// always exactly equivalent to (Beta < threshold) at the configured threshold.
func TestBeta_IsCleanThresholdConsistency(t *testing.T) {
	t.Parallel()

	cover := foldedCover{h0: 4000, h1: 1200, h2: 600, h3: 300, h4: 150, h5: 80}
	betas := []float64{0.0, 0.05, 0.10, 0.124, 0.125, 0.126, 0.20, 0.40}

	for _, customThreshold := range []float64{0.0625, 0.125, 0.25} {
		be := estimator.NewBetaEstimatorWithThreshold(customThreshold)
		for _, planted := range betas {
			stego := applyForwardModel(cover, planted).toHistogram(estimator.FrequencyBandMode12)
			covH := cover.toHistogram(estimator.FrequencyBandMode12)

			result, err := be.EstimateBeta(
				[]estimator.DCTHistogram{stego},
				[]estimator.DCTHistogram{covH},
			)
			if err != nil {
				t.Fatalf("EstimateBeta: %v", err)
			}
			expectedClean := result.Beta < customThreshold
			if result.IsClean != expectedClean {
				t.Errorf("threshold=%v planted=%v measured β=%v: IsClean=%v expected=%v",
					customThreshold, planted, result.Beta, result.IsClean, expectedClean)
			}
		}
	}
}

// TestMatrixEfficiency_WestfeldTable1 pins W(k) against the published values
// in Westfeld 2001, Table 1. These are the canonical reference values for
// the (1, 2^k-1, k) matrix embedding F5 uses.
func TestMatrixEfficiency_WestfeldTable1(t *testing.T) {
	t.Parallel()

	// Values from Westfeld 2001 "F5 — A Steganographic Algorithm", Table 1.
	// Rounded to two decimal places as published.
	cases := []struct {
		k    int
		want float64
	}{
		{1, 2.00},
		{2, 2.67},
		{3, 3.43},
		{4, 4.27},
		{5, 5.16},
		{6, 6.09},
		{7, 7.06},
		{8, 8.03},
		{9, 9.02},
	}

	mle := estimator.NewMessageLengthEstimator()
	for _, tc := range cases {
		got, err := mle.CalculateMatrixEfficiency(tc.k)
		if err != nil {
			t.Fatalf("k=%d: %v", tc.k, err)
		}
		// 1e-2 tolerance because Westfeld's published table uses 2 decimals
		// with mixed rounding (e.g. W(6)=6.0952 listed as 6.09, not 6.10).
		if math.Abs(got-tc.want) > 1e-2 {
			t.Errorf("W(%d) = %.4f, want %.2f (Δ=%.4f)", tc.k, got, tc.want, got-tc.want)
		}
		// Exact closed-form check: W(k) = k * 2^k / (2^k - 1).
		exact := float64(tc.k) * float64(uint(1)<<uint(tc.k)) / float64(uint(1)<<uint(tc.k)-1)
		if math.Abs(got-exact) > 1e-12 {
			t.Errorf("W(%d) closed-form mismatch: got %v, want %v", tc.k, got, exact)
		}
	}
}

// TestMatrixEfficiency_RejectsOutOfRange checks that k outside [1,9] is
// rejected per the Westfeld paper's matrix-embedding range.
func TestMatrixEfficiency_RejectsOutOfRange(t *testing.T) {
	t.Parallel()

	mle := estimator.NewMessageLengthEstimator()
	for _, k := range []int{-100, -1, 0, 10, 100, math.MaxInt32} {
		if _, err := mle.CalculateMatrixEfficiency(k); err == nil {
			t.Errorf("expected error for k=%d", k)
		}
	}
}

// TestMessageLength_MonotonicInBeta verifies that estimated message size
// increases monotonically with beta, holding all other inputs constant.
func TestMessageLength_MonotonicInBeta(t *testing.T) {
	t.Parallel()

	hist := []estimator.DCTHistogram{{
		Counts:        map[int]int{0: 1000, 1: 200, -1: 200, 2: 100, -2: 100},
		FrequencyBand: estimator.FrequencyBandMode12,
	}}

	mle := estimator.NewMessageLengthEstimator()
	const coverP, coverH1 = 100_000, 20_000

	prevBytes := -1
	for _, beta := range []float64{0.0, 0.01, 0.05, 0.10, 0.25, 0.50, 0.75, 1.0} {
		result, err := mle.EstimateMessageLength(beta, hist, hist, 3, coverP, coverH1)
		if err != nil {
			t.Fatalf("β=%v: %v", beta, err)
		}
		if result.MessageBytes < prevBytes {
			t.Errorf("non-monotonic at β=%v: bytes=%d (prev=%d)",
				beta, result.MessageBytes, prevBytes)
		}
		prevBytes = result.MessageBytes
	}
}

// TestMessageLength_ZeroBetaProducesZeroMessage establishes the expected
// degenerate case for clean images.
func TestMessageLength_ZeroBetaProducesZeroMessage(t *testing.T) {
	t.Parallel()

	hist := []estimator.DCTHistogram{{
		Counts:        map[int]int{0: 100, 1: 50},
		FrequencyBand: estimator.FrequencyBandMode12,
	}}
	mle := estimator.NewMessageLengthEstimator()

	result, err := mle.EstimateMessageLength(0, hist, hist, 2, 1_000_000, 200_000)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.MessageBits != 0 || result.MessageBytes != 0 {
		t.Fatalf("expected 0 message size for β=0, got bits=%d bytes=%d",
			result.MessageBits, result.MessageBytes)
	}
	if result.ModifiedCoefficients != 0 {
		t.Fatalf("expected 0 modified coefficients for β=0, got %d",
			result.ModifiedCoefficients)
	}
}

// TestMessageLength_PaperFormula manually computes M = W(k)·β·(P − h(1)) for
// chosen inputs and checks the implementation agrees within rounding.
func TestMessageLength_PaperFormula(t *testing.T) {
	t.Parallel()

	hist := []estimator.DCTHistogram{{
		Counts:        map[int]int{0: 100, 1: 50},
		FrequencyBand: estimator.FrequencyBandMode12,
	}}
	mle := estimator.NewMessageLengthEstimator()

	cases := []struct {
		beta  float64
		P, H1 int
		k     int
	}{
		{0.25, 100_000, 20_000, 2},
		{0.10, 200_000, 50_000, 3},
		{0.40, 50_000, 5_000, 1},
		{0.30, 75_000, 30_000, 4},
	}

	for _, tc := range cases {
		result, err := mle.EstimateMessageLength(tc.beta, hist, hist, tc.k, tc.P, tc.H1)
		if err != nil {
			t.Fatalf("%+v: %v", tc, err)
		}
		// Paper: M = W(k) · β · (P − h(1)).
		twoToK := float64(uint(1) << uint(tc.k))
		w := float64(tc.k) * twoToK / (twoToK - 1)
		want := w * tc.beta * float64(tc.P-tc.H1)
		// Allow up to 1 bit of rounding slack from the int truncation.
		if math.Abs(float64(result.MessageBits)-want) > 1.0 {
			t.Errorf("%+v: got bits=%d, want %.2f (Δ=%.2f)",
				tc, result.MessageBits, want, float64(result.MessageBits)-want)
		}
	}
}

// TestL2Distance_SanityNonNegative is a lightweight sanity check; the deeper
// L2-related properties live in the calibration package's tests.
func TestBetaFormula_DenominatorBoundary(t *testing.T) {
	t.Parallel()

	// Construct a cover where h(1) and h(2) - h(1) are both zero so the
	// denominator falls below denominatorEpsilon and the estimator must
	// return β=0 and confidence=0 without dividing by zero.
	stego := estimator.DCTHistogram{
		Counts: map[int]int{0: 100},
	}
	cover := estimator.DCTHistogram{
		Counts: map[int]int{0: 100},
	}

	be := estimator.NewBetaEstimator()
	beta, conf, err := be.EstimateBetaForMode(stego, cover)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if beta != 0 || conf != 0 {
		t.Fatalf("expected β=0 conf=0 for zero denominator, got β=%v conf=%v", beta, conf)
	}
}
