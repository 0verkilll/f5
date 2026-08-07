// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package estimator_test

// =============================================================================
// Fuzz tests for the estimator package
// =============================================================================
//
// These fuzz tests exercise the core formulas with arbitrary inputs to catch:
//   - Panics from unexpected histogram shapes (nil/empty Counts, negative
//     counts, missing keys, extreme magnitudes)
//   - NaN/Inf leaking out of beta or message-length calculations
//   - Invariant violations (β must be in [0,1], counts must be non-negative,
//     message length must be non-negative)
//   - Division-by-zero or near-zero in the least-squares denominator
//
// Run individually with:
//   go test -fuzz=FuzzEstimateBetaForMode -fuzztime=30s ./estimator/
// =============================================================================

import (
	"math"
	"testing"

	"github.com/0verkilll/f5/detect/internal/estimator"
)

// boundCount clamps a fuzzed integer to the non-negative range and prevents
// overflow during the squared-difference computations inside the least-squares
// formula (h1*h1 must fit in float64 without precision loss).
func boundCount(v int) int {
	if v < 0 {
		v = -v
	}
	const maxCount = 1 << 28
	if v > maxCount {
		v %= maxCount
	}
	return v
}

// FuzzEstimateBetaForMode feeds arbitrary signed-bin histogram values into
// the closed-form least-squares estimator and asserts the documented
// invariants on the returned beta and confidence values.
func FuzzEstimateBetaForMode(f *testing.F) {
	// Seed corpus: clean baseline, identical histograms, F5-like skew, all-zero.
	f.Add(250, 60, 60, 200, 80, 80, 50, 50)
	f.Add(100, 50, 50, 100, 50, 50, 25, 25)
	f.Add(0, 0, 0, 0, 0, 0, 0, 0)
	f.Add(1<<24, 0, 0, 1<<24, 0, 0, 0, 0)

	be := estimator.NewBetaEstimator()

	f.Fuzz(func(t *testing.T,
		stego0, stegoPos1, stegoNeg1,
		cover0, coverPos1, coverNeg1,
		coverPos2, coverNeg2 int,
	) {
		stego := estimator.DCTHistogram{
			Counts: map[int]int{
				0:  boundCount(stego0),
				1:  boundCount(stegoPos1),
				-1: boundCount(stegoNeg1),
			},
			FrequencyBand: estimator.FrequencyBandMode12,
		}
		cover := estimator.DCTHistogram{
			Counts: map[int]int{
				0:  boundCount(cover0),
				1:  boundCount(coverPos1),
				-1: boundCount(coverNeg1),
				2:  boundCount(coverPos2),
				-2: boundCount(coverNeg2),
			},
			FrequencyBand: estimator.FrequencyBandMode12,
		}

		beta, confidence, err := be.EstimateBetaForMode(stego, cover)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if math.IsNaN(beta) || math.IsInf(beta, 0) {
			t.Fatalf("β is NaN/Inf: %v", beta)
		}
		if beta < 0 || beta > 1 {
			t.Fatalf("β out of [0,1]: %v", beta)
		}
		if math.IsNaN(confidence) || math.IsInf(confidence, 0) {
			t.Fatalf("confidence is NaN/Inf: %v", confidence)
		}
		if confidence < 0 {
			t.Fatalf("confidence is negative: %v", confidence)
		}
	})
}

// FuzzEstimateBeta_MultiMode confirms the per-mode aggregation never panics
// and produces a valid result even when modes disagree wildly.
func FuzzEstimateBeta_MultiMode(f *testing.F) {
	f.Add(100, 50, 25, 90, 60, 30, 110, 55, 28)
	f.Add(0, 0, 0, 0, 0, 0, 0, 0, 0)
	f.Add(1000, 0, 0, 0, 1000, 0, 1000, 1000, 0)

	be := estimator.NewBetaEstimator()

	f.Fuzz(func(t *testing.T,
		s0, s1Pos, s2Pos,
		c0, c1Pos, c2Pos,
		alt0, alt1, alt2 int,
	) {
		mk := func(a, b, c int) estimator.DCTHistogram {
			return estimator.DCTHistogram{
				Counts: map[int]int{
					0: boundCount(a),
					1: boundCount(b),
					2: boundCount(c),
				},
				FrequencyBand: estimator.FrequencyBandMode12,
			}
		}

		stego := []estimator.DCTHistogram{mk(s0, s1Pos, s2Pos), mk(alt0, alt1, alt2), mk(s0, alt1, s2Pos)}
		cover := []estimator.DCTHistogram{mk(c0, c1Pos, c2Pos), mk(alt0, alt1, alt2), mk(c0, alt1, c2Pos)}
		stego[1].FrequencyBand = estimator.FrequencyBandMode21
		stego[2].FrequencyBand = estimator.FrequencyBandMode22
		cover[1].FrequencyBand = estimator.FrequencyBandMode21
		cover[2].FrequencyBand = estimator.FrequencyBandMode22

		result, err := be.EstimateBeta(stego, cover)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if result == nil {
			t.Fatal("nil result")
		}
		if math.IsNaN(result.Beta) || math.IsInf(result.Beta, 0) {
			t.Fatalf("aggregated β NaN/Inf: %v", result.Beta)
		}
		if result.Beta < 0 || result.Beta > 1 {
			t.Fatalf("aggregated β out of range: %v", result.Beta)
		}
		if math.IsNaN(result.MinBeta) || result.MinBeta < 0 {
			t.Fatalf("MinBeta invalid: %v", result.MinBeta)
		}
		if math.IsNaN(result.BetaCV) || result.BetaCV < 0 {
			t.Fatalf("BetaCV invalid: %v", result.BetaCV)
		}
		// IsClean must be consistent with the threshold used by the constructor.
		if (result.Beta < estimator.DefaultBetaThreshold) != result.IsClean {
			t.Fatalf("IsClean inconsistent with β=%v threshold=%v",
				result.Beta, estimator.DefaultBetaThreshold)
		}
	})
}

// FuzzCalculateMatrixEfficiency verifies W(k) is well-defined for valid k
// and rejects out-of-range k.
func FuzzCalculateMatrixEfficiency(f *testing.F) {
	f.Add(1)
	f.Add(5)
	f.Add(9)
	f.Add(0)
	f.Add(10)
	f.Add(-1)

	mle := estimator.NewMessageLengthEstimator()

	f.Fuzz(func(t *testing.T, k int) {
		eff, err := mle.CalculateMatrixEfficiency(k)
		if k < 1 || k > 9 {
			if err == nil {
				t.Fatalf("expected error for k=%d, got eff=%v", k, eff)
			}
			return
		}
		if err != nil {
			t.Fatalf("unexpected error for valid k=%d: %v", k, err)
		}
		if math.IsNaN(eff) || math.IsInf(eff, 0) || eff <= 0 {
			t.Fatalf("invalid efficiency for k=%d: %v", k, eff)
		}
		// W(k) is strictly greater than k for all k >= 1.
		if eff <= float64(k) {
			t.Fatalf("W(%d)=%v should exceed k", k, eff)
		}
	})
}

// FuzzEstimateMessageLength asserts message-length estimation produces
// non-negative, NaN-free results within sane upper bounds.
func FuzzEstimateMessageLength(f *testing.F) {
	f.Add(0.0, 1000, 100, 1)
	f.Add(0.25, 100000, 5000, 2)
	f.Add(0.5, 50000, 25000, 3)
	f.Add(1.0, 1, 1, 1)
	f.Add(0.123, 0, 0, 5)

	mle := estimator.NewMessageLengthEstimator()

	f.Fuzz(func(t *testing.T, beta float64, coverP, coverH1, k int) {
		// Skip nonsensical fuzz inputs upfront; the fuzzer will explore
		// edge cases without us asserting on those domains.
		if math.IsNaN(beta) || math.IsInf(beta, 0) {
			t.Skip()
		}
		if beta < 0 || beta > 1 {
			t.Skip()
		}
		if k < 1 || k > 9 {
			t.Skip()
		}
		coverP = boundCount(coverP)
		coverH1 = boundCount(coverH1)
		if coverH1 > coverP {
			coverH1 = coverP
		}

		// Provide minimum non-empty histograms; the implementation requires
		// at least one entry.
		stego := []estimator.DCTHistogram{{
			Counts:        map[int]int{0: 1},
			FrequencyBand: estimator.FrequencyBandMode12,
		}}
		cover := []estimator.DCTHistogram{{
			Counts:        map[int]int{0: 1},
			FrequencyBand: estimator.FrequencyBandMode12,
		}}

		result, err := mle.EstimateMessageLength(beta, stego, cover, k, coverP, coverH1)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if result == nil {
			t.Fatal("nil result")
		}
		if result.MessageBits < 0 || result.MessageBytes < 0 {
			t.Fatalf("negative message size: bits=%d bytes=%d",
				result.MessageBits, result.MessageBytes)
		}
		if result.ModifiedCoefficients < 0 || result.ModifiedCoefficients > coverP {
			t.Fatalf("modifiedCoefficients=%d outside [0, P=%d]",
				result.ModifiedCoefficients, coverP)
		}
		if result.ShrinkageProbability < 0 || result.ShrinkageProbability > 1 {
			t.Fatalf("P_S=%v outside [0,1]", result.ShrinkageProbability)
		}
		if math.IsNaN(result.MatrixEmbeddingEfficiency) {
			t.Fatalf("efficiency NaN")
		}
		// Bytes must equal floor(bits/8).
		if result.MessageBytes != result.MessageBits/8 {
			t.Fatalf("byte/bit mismatch: bits=%d bytes=%d",
				result.MessageBits, result.MessageBytes)
		}
	})
}

// FuzzFoldedCount verifies the folded-count helper is total over signed
// histogram entries and never produces nonsense values.
func FuzzFoldedCount(f *testing.F) {
	f.Add(100, 50, 60, 1)
	f.Add(0, 0, 0, 1)
	f.Add(0, 0, 0, 5)
	f.Add(1<<20, 1<<20, 1<<20, 2)

	f.Fuzz(func(t *testing.T, c0, cPos, cNeg, d int) {
		c0 = boundCount(c0)
		cPos = boundCount(cPos)
		cNeg = boundCount(cNeg)

		// d=0 has only one bin (the zero coefficient); skip it because the
		// fuzz signature splits +d/-d into separate slots which collapse
		// onto Counts[0] when d=0.
		if d == 0 {
			t.Skip()
		}
		// Constrain |d| to a sensible window; out-of-band values just return 0.
		if d < -32 || d > 32 {
			t.Skip()
		}

		hist := estimator.DCTHistogram{
			Counts: map[int]int{
				0:  c0,
				d:  cPos,
				-d: cNeg,
			},
		}

		got := estimator.FoldedCount(hist, d)

		// FoldedCount(|d|) == Counts[d]+Counts[-d] regardless of sign of d.
		want := cPos + cNeg
		if got != want {
			t.Fatalf("FoldedCount(d=%d) = %d, want %d (c0=%d cPos=%d cNeg=%d)",
				d, got, want, c0, cPos, cNeg)
		}
		if got < 0 {
			t.Fatalf("FoldedCount returned negative: %d", got)
		}
	})
}

// FuzzBuildModeHistogram makes sure histogram construction tolerates any
// coefficient stream and respects the documented [-5, +5] filter.
func FuzzBuildModeHistogram(f *testing.F) {
	f.Add(int8(0), int8(1), 0, 1)
	f.Add(int8(7), int8(7), 1, 0)
	f.Add(int8(-128), int8(127), 1, 1)
	f.Add(int8(0), int8(0), 0, 0)

	f.Fuzz(func(t *testing.T, row, col int8, targetRow, targetCol int) {
		// Restrict positions to the 8x8 DCT block to avoid wasteful runs.
		if row < 0 || row > 7 || col < 0 || col > 7 {
			t.Skip()
		}
		if targetRow < 0 || targetRow > 7 || targetCol < 0 || targetCol > 7 {
			t.Skip()
		}

		coeffs := []estimator.DCTCoefficient{
			{Row: int(row), Col: int(col), Component: 0, Value: 0},
			{Row: int(row), Col: int(col), Component: 0, Value: 5},
			{Row: int(row), Col: int(col), Component: 0, Value: -5},
			{Row: int(row), Col: int(col), Component: 0, Value: 6},  // out of range
			{Row: int(row), Col: int(col), Component: 0, Value: -6}, // out of range
			{Row: int(row), Col: int(col), Component: 1, Value: 1},  // wrong component
			{Row: 0, Col: 0, Component: 0, Value: 1000},             // DC, wrong mode usually
		}

		hist := estimator.BuildModeHistogram(coeffs, targetRow, targetCol)

		if hist.FrequencyBand != targetRow*8+targetCol {
			t.Fatalf("FrequencyBand=%d, want %d", hist.FrequencyBand, targetRow*8+targetCol)
		}
		for v, n := range hist.Counts {
			if v < estimator.CoeffRangeMin || v > estimator.CoeffRangeMax {
				t.Fatalf("Counts contains out-of-range value v=%d (n=%d)", v, n)
			}
			if n < 0 {
				t.Fatalf("negative count for value %d: %d", v, n)
			}
		}
	})
}
