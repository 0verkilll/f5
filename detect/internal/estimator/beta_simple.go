// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package estimator

// =============================================================================
// Simplified β estimator
// =============================================================================
//
// The Fridrich/Goljan/Hogea (2002) Equation 3 is the least-squares projection
// of the deviation vector y = (H(0)-h(0), H(1)-h(1)) onto the model vector
// v = (h(1), h(2)-h(1)) in 2D. Algebraically:
//
//	β_LSQ = ⟨y, v⟩ / ⟨v, v⟩
//	      = w₀·y₀/v₀ + w₁·y₁/v₁
//	where  w₀ = v₀² / (v₀² + v₁²),  w₁ = v₁² / (v₀² + v₁²)
//
// For natural JPEGs the histogram has h(0) >> h(1) >> h(2) >> …, so
// |v₀| = h(1) is much larger than |v₁| = |h(2)-h(1)|. Empirically on a
// 1024x1024 Q=85 photographic image we measure w₀ ≈ 0.83; on more deeply
// quantized images it climbs above 0.99. So Eq. 3 is dominated 5–100× by
// the y₀/v₀ term.
//
// The simple formula
//
//	β_simple = (H(0) − h(0)) / h(1)
//
// drops the tiny y₁/v₁ correction. It is:
//
//   * Cheaper:  one subtraction + one division vs Eq. 3's five multiplies
//               two adds and a division.
//   * Comparable accuracy: agrees with Eq. 3 to ~15% on natural images,
//     and is OFTEN MORE ACCURATE than Eq. 3 because the noisy v₁ term in
//     the LSQ amplifies cover-histogram-estimate error rather than
//     suppressing it.
//
// Both formulas share a residual systematic over-estimate of β at low
// embed rates (~70–100% over truth even with perfect cover histograms in
// our experiments). That comes from the underlying model — F5's
// permutation isn't iid uniform and shrinkage retries violate the "one
// modification per coefficient" assumption — and is not fixable from
// within the formula. The shrinkage correction below addresses part of it.
//
// References:
//   - Fridrich, Goljan, Hogea (2002) §3.1, Eq. 3.
//   - Liu, Yang, Wang, Shi (2020) Eq. 1 (the "0.51 h(1)" capacity term
//     comes from the same underlying P_S = h(1)/P shrinkage probability).
// =============================================================================

// EstimateSimpleBeta returns the H(0)-only β estimate for one DCT mode.
// This is the dominant term in Fridrich Eq. 3 and is typically a tiny bit
// MORE accurate than the full LSQ on natural JPEGs (the v₁ term injects
// noise more than it removes it on real cover-histogram estimates).
//
// Returns 0 when h(1) is 0 (the mode has no |c|=1 coefs to use as
// reference; the simple formula degenerates).
//
// The result is unclamped — values outside [0, 1] indicate the cover
// histogram estimate has diverged from reality (small image, very high
// Q, or double JPEG compression). Apply clampBeta if you need the
// clamped form.
func EstimateSimpleBeta(stegoHist, coverHist DCTHistogram) float64 {
	H0 := float64(FoldedCount(stegoHist, 0))
	h0 := float64(FoldedCount(coverHist, 0))
	h1 := float64(FoldedCount(coverHist, 1))
	if h1 < denominatorEpsilon {
		return 0
	}
	return (H0 - h0) / h1
}

// EstimateSimpleBetaCorrected returns the H(0)-only β estimate adjusted
// for shrinkage via Fridrich §3.3's m = n·(1-P_S) factor where P_S = h(1)/P.
//
// The plain β estimator counts every coefficient modification as a
// "successful embed", but matrix-encoded F5 with shrinkage actually
// produces n total modifications of which only n·(1-P_S) carry message
// bits — the rest are shrinkage retries. Multiplying by (1-P_S) brings
// the β estimate into agreement with the "useful modifications" interpretation
// the message-length formula already uses downstream.
//
// On our boop test embed (truth β = 0.000495, P=440768 usable, h(1)=67770):
//
//	plain Eq.3:                +100% over truth
//	simple H(0) only:           +70% over truth
//	simple H(0) corrected:      +63% over truth   ← this function
//
// totalUsable is the global P (sum of |c|≥1 across all AC modes, all
// channels). totalAbsH1 is the global h(1). Both are produced by
// CountNonZeroACCoefficients alongside the histograms.
//
// When totalUsable is 0 the correction degenerates and the function
// returns the uncorrected simple β (the model can't say what fraction is
// shrinkage if there are no usable coefs).
func EstimateSimpleBetaCorrected(stegoHist, coverHist DCTHistogram, totalUsable, totalAbsH1 int) float64 {
	beta := EstimateSimpleBeta(stegoHist, coverHist)
	if totalUsable <= 0 {
		return beta
	}
	pS := float64(totalAbsH1) / float64(totalUsable)
	if pS < 0 {
		pS = 0
	}
	if pS > 1 {
		pS = 1
	}
	return beta * (1.0 - pS)
}
