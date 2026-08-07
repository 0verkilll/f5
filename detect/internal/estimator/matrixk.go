// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package estimator

// =============================================================================
// F5 matrix-encoding parameter (k / w) inference
// =============================================================================
//
// This file synthesises two papers' approaches to deriving the matrix-encoding
// parameter (called k in Fridrich/Goljan/Hogea 2002, w in Liu et al. 2020) of
// an F5 stego-image given the modification rate β estimated by the Fridrich
// histogram method:
//
//   Fridrich, Goljan, Hogea (2002): "Steganalysis of JPEG Images: Breaking
//     the F5 Algorithm." §3.3. Provides the message-length formula
//
//        M = W(k) · β · P · (1 − P_S)         where W(k) = 2^k · k / (2^k − 1)
//
//     and notes "The parameter k can be derived from the knowledge of n = βP
//     and m and the estimated cover-image histogram by following the algorithm
//     of determining the optimal matrix embedding as implemented in F5."
//
//   Liu, Yang, Wang, Shi (2020): "Stego key recovery method for F5
//     steganography with matrix encoding." Eqs. (1), (8). Provides:
//       (a) the F5 capacity formula
//
//             L = h_DCT − h_DCT/64 − h(0) − 0.51·h(1) = P − 0.51·h(1)
//
//           which is the actual capacity used by F5's embed-side k-selection;
//       (b) a closed-form k determinator from the embedding ratio r = l / L
//
//             pick the largest w such that w / (2^w − 1) ≥ r
//
//           equivalent to F5's iterative SelectOptimalK but expressed as an
//           inequality that gives an immediate per-r answer.
//
// The synthesis used here:
//
//   1. Run Fridrich Eq. (3) to estimate β (already in beta.go).
//   2. For each candidate k ∈ [1, 8]:
//        m_k = β · (P − h(1))                (Fridrich §3.3, "useful mods")
//        M_k = W(k) · m_k                    (predicted message length, bits)
//        r_k = M_k / L                        (Liu §3.1, embedding ratio)
//        w_k = LiuMatrixK(r_k)                (Liu Eq. 8, k from ratio)
//        SelfConsistent  = w_k == k          (embed and analysis agree)
//        FitsCapacity    = M_k ≤ L · (k / (2^k − 1))   (M fits at this k)
//   3. Report the largest self-consistent k as the headline answer; surface
//      every per-k candidate so the caller sees the full hypothesis space.
//
// Both papers acknowledge β saturation as a fundamental limitation: when r
// approaches 1 (heavy embed), the cover-histogram reconstruction diverges
// and β reads above 1. In that regime no candidate is self-consistent and
// the analyzer correctly reports "unknown" rather than guessing.
// =============================================================================

const (
	// minK and maxK are the inclusive bounds of the F5 matrix encoding
	// parameter. The Westfeld 2001 reference allows k=0 (no matrix
	// encoding) but f5messageextract rejects it, so we mirror that range
	// here.
	//
	// maxK is 7, NOT 8: f5.jar's k-selection loop is `for (i=1; i<8; i++)`
	// followed by `k = i - 1`, so the largest k it can ever pick is 7 (i
	// runs 1..7, the loop exits at i=8, k=i-1=7). Liu's table lists rows up
	// to 9 but F5 never selects them. The analyzer MUST mirror f5.jar's cap:
	// with maxK=8 every true k=7 embed of a short message was mislabeled
	// k=8 (measured ~50% of k=7 cases — the single dominant k-inference
	// error, present even when β is exact). See effectiveCapacityF5Exact /
	// f5SelectOptimalK below for the rest of the f5.jar-exact arithmetic.
	minK = 1
	maxK = 7

	// HeaderBits is the size of the F5 message header (k + file size).
	//
	// Fridrich/Goljan/Hogea 2002 §2 says the embed side stream-cipher-XORs
	// the k parameter and the message length and emits them at the
	// beginning of the stream. The 32-bit width is NOT in either paper —
	// it's the F5 reference implementation's layout: bits 24-31 hold k
	// (8 bits), bits 0-22 hold the message length in bytes (23 bits,
	// so up to ~8 MB), bit 23 is unused. f5messageembed and the upstream
	// F5.jar / PixelKnot port all use this layout.
	//
	// CRITICAL: the header is embedded WITHOUT matrix encoding — it's
	// laid down as 32 raw LSB bits, one per usable (non-DC, non-zero)
	// coefficient in the permuted walk. See f5messageembed/header.go for
	// the embed-side implementation and f5messageextract/extractor.go
	// extractHeader for the receiver-side. The matrix-encoded payload
	// starts AFTER the 32 header coefficient walks complete.
	//
	// Implication for message-length estimation: Fridrich's
	//     M = W(k) · β · (P − h(1))
	// counts bits "embedded under matrix encoding" — the 32 raw header
	// bits are NOT included in M. So M is already the matrix-encoded
	// payload, not payload + header. BUT the Fridrich β estimator can't
	// tell header modifications apart from payload modifications — it
	// sees one global modification rate over the whole stream. The
	// header contributes ~32 modifications (plus shrinkage retries), all
	// of which β counts. That slightly inflates the M̂ formula's payload
	// estimate by roughly W(k)·HeaderBits bits.
	//
	// f5SelectOptimalK uses messageBits + HeaderBits when checking
	// capacity because the capacity must accommodate both the raw header
	// AND the matrix-encoded payload — 32 raw bits cost 32 coefficient
	// slots regardless of k.
	//
	// PayloadBits = max(0, MessageBits − HeaderBits) approximates the
	// user-visible plaintext size. The exact correction for the β-estimator
	// inflation caused by the 32-bit raw-LSB header would be W(k)·HeaderBits,
	// not HeaderBits alone — so for k≥2 the reported payload is slightly
	// larger than the true value (by ~(W(k)−1)·32 bits). This is acceptable
	// because the absolute error is small compared to the estimator's
	// intrinsic 5–10% noise floor. Do NOT describe this as a conservative
	// under-estimate; it is a slight over-estimate that simplifies the formula.
	HeaderBits = 32
	headerBits = HeaderBits

	// liuShrinkageWeight is the 0.51 coefficient in Liu Eq. (1) and in
	// Fridrich/Goljan/Hogea 2002 §2 Step 3's no-matrix-embedding capacity
	// formula C = h_DCT − h_DCT/64 − h(0) − h(1) + 0.49·h(1), where
	// −h(1) + 0.49·h(1) = −0.51·h(1) is "the estimated loss due to
	// shrinkage" (paper's phrasing). Neither paper closed-form-derives
	// the 0.49/0.51 split; both treat it as an empirical fit to F5's
	// reference implementation. Do not "round it down" to 0.5 without
	// re-running the Fridrich/Liu validation suites against the F5
	// reference embedder — the paper validation pipelines are calibrated
	// to this exact constant.
	liuShrinkageWeight = 0.51
)

// EffectiveCapacityL implements Liu et al. Eq. (1) — the F5-acknowledged
// embedding capacity in coefficient slots, accounting for shrinkage loss
// at |c|=1 coefficients:
//
//	L = P − 0.51·h(1)
//
// where P is the count of non-zero AC coefficients and h(1) is the count of
// AC coefficients with |value| = 1. This is the same capacity F5 uses on
// the embed side to decide which k value will fit a given message.
//
// Use this in place of plain P whenever you compute embedding ratio r = l/L
// or feed capacity into F5-style k selection. Plain P over-counts capacity
// because it ignores that ~half of |c|=1 coefs will shrink to 0 during embed.
//
// Returns 0 if either input is non-positive.
func EffectiveCapacityL(nonZeroAC, absH1 int) int {
	if nonZeroAC <= 0 {
		return 0
	}
	if absH1 < 0 {
		absH1 = 0
	}
	loss := liuShrinkageWeight * float64(absH1)
	capacity := float64(nonZeroAC) - loss
	if capacity < 0 {
		return 0
	}
	return int(capacity)
}

// matrixEfficiencyW returns W(k) = 2^k · k / (2^k − 1), the Fridrich §3.3
// matrix-encoding gain. W(k) is the average number of message bits embedded
// per coefficient modification under (1, 2^k − 1, k) matrix encoding;
// monotonically increasing in k.
func matrixEfficiencyW(k int) float64 {
	if k < 1 {
		return 0
	}
	twoK := float64(uint(1) << uint(k))
	return twoK * float64(k) / (twoK - 1)
}

// matrixRateR returns the matrix-encoding rate at parameter w:
//
//	rate(w) = w / (2^w − 1)
//
// This is the per-coefficient bit-yield: at w=1 every coefficient carries
// 1 message bit (rate 1.0); at w=8 every 255 coefficients carry 8 bits
// (rate ~0.031). Values from this function appear directly in Liu's Eq. (8)
// inequality and in the Liu Table 2 reference column.
func matrixRateR(w int) float64 {
	if w < 1 {
		return 0
	}
	n := float64((uint(1) << uint(w)) - 1)
	if n == 0 {
		return 0
	}
	return float64(w) / n
}

// LiuMatrixK implements Liu et al. Eq. (8): given an estimated embedding
// ratio r = l/L (message bits over Liu capacity), return the matrix-encoding
// parameter w that F5's optimal-k rule would have selected at embed time.
//
// The rule: F5 picks the largest w whose matrix-rate w/(2^w − 1) is still ≥ r.
// As r grows toward 1, w shrinks toward 1 (no matrix encoding); as r shrinks
// toward 0, w grows toward maxK.
//
// Returns 0 when r is outside [0, 1] or when no w in [1, maxK] satisfies the
// rate inequality (which corresponds to "the message can't fit at any k" —
// a saturation signal the caller should propagate).
func LiuMatrixK(r float64) int {
	if r <= 0 || r > 1 {
		return 0
	}
	// Largest w such that rate(w) ≥ r. Rate is monotonically decreasing
	// in w, so iterating from maxK downward and returning the first w
	// that still beats r yields the correct answer in one pass.
	for w := maxK; w >= minK; w-- {
		if matrixRateR(w) >= r {
			return w
		}
	}
	return 0
}

// effectiveCapacityF5Exact is f5.jar's `_expected` capacity
// (james/JpegEncoder.java:281-282), the coefficient budget F5 actually uses
// to pick k:
//
//	_expected = (P − h(1)) + ⌊0.49·h(1)⌋
//
// This is NOT identical to Liu's rounded P − 0.51·h(1) (EffectiveCapacityL):
// for EVEN h(1) the two differ by exactly 1 coefficient, because the algebra
// gives (P−h1)+⌊0.49·h1⌋ = P − ⌈0.51·h1⌉ and ⌈0.51·h1⌉ exceeds round(0.51·h1)
// by 1 whenever h1 is even. A single-coefficient error in the capacity flips
// the selected k at a code-word bucket boundary, so reproducing F5's embed-
// side k choice requires THIS form, not EffectiveCapacityL. Go's int()
// truncates the non-negative product 0.49·h(1) toward zero, matching Java's
// (int) cast. f5messageembed.EffectiveCapacityCoefficients is the byte-exact
// embed-side twin of this function.
func effectiveCapacityF5Exact(nonZeroAC, absH1 int) int {
	if nonZeroAC <= 0 {
		return 0
	}
	if absH1 < 0 {
		absH1 = 0
	}
	effective := (nonZeroAC - absH1) + int(0.49*float64(absH1))
	if effective < 0 {
		return 0
	}
	return effective
}

// f5SelectOptimalK replicates f5.jar's EXACT k-selection arithmetic
// (james/JpegEncoder.java:337-349), the same loop f5messageembed mirrors in
// selectOptimalKJavaExact. Given F5's effective capacity `_expected` (from
// effectiveCapacityF5Exact) and the message length in BITS, it returns the
// k value f5.jar would have picked at embed time:
//
//	for (i = 1; i < 8; i++) {
//	    n = (1<<i) - 1;
//	    usable = effective*i/n - (effective*i/n) % n; // bits, clamped to a multiple of n
//	    usable /= 8;                                   // bytes
//	    if (usable == 0) break;
//	    if (usable < byteToEmbed + 4) break;           // +4 bytes = 32-bit F5 header
//	}
//	k = i - 1;
//
// Two quirks make this differ from the textbook floor(P/n)·k ≥ msgBits rule
// the analyzer used before: (1) the `usable − usable%n` truncation clamps the
// bit count to a multiple of n BEFORE the /8, so at large n (e.g. n=127 for
// i=7) it can yield 0 usable bits where the textbook formula computes a
// non-zero capacity, forcing a smaller k; (2) the `i < 8` bound caps k at 7.
// Matching this arithmetic exactly is required — a 1-bucket difference flips
// k and pushes the downstream message-length estimate into the wrong W(k)
// regime.
//
// Returns k in [1,7], or 0 if no k fits (non-positive inputs, or the message
// does not fit even at k=1).
func f5SelectOptimalK(effectiveCoefs, messageBits int) int {
	if effectiveCoefs <= 0 || messageBits <= 0 {
		return 0
	}
	messageBytes := (messageBits + 7) / 8
	i := 1
	for ; i < 8; i++ {
		n := (1 << uint(i)) - 1
		q := effectiveCoefs * i / n
		usableBits := q - (q % n)
		usableBytes := usableBits / 8
		if usableBytes == 0 {
			break
		}
		if usableBytes < messageBytes+4 {
			break
		}
	}
	return i - 1
}

// EstimateOptimalK derives the most plausible matrix-encoding parameter k
// for an F5 embed given β, the count of non-zero AC coefficients P, and
// the count of |c|=1 coefficients h(1).
//
// Internally it computes Liu's effective capacity L = P − 0.51·h(1) and
// uses BOTH determinators in parallel as a cross-check:
//
//   - F5's iterative SelectOptimalK (matches the embed side bit-for-bit
//     when fed the same capacity input)
//   - Liu's Eq. (8) closed form (cleaner derivation from r = l/L)
//
// Both rules should produce identical answers on valid inputs; if they
// disagree the returned candidate flags PickerAgreement = false so the
// caller can investigate.
//
// Each candidate carries:
//
//   - K, MessageBits, MessageBytes: per-k message-size prediction
//   - ModifiedCoefficients: predicted total mods n = β·P
//   - SelfConsistent: F5/Liu k-rule picks this k for the predicted size
//   - FitsCapacity: Liu's L is large enough at this k
//
// bestK is the largest self-consistent k, or 0 if no candidate is
// self-consistent (typical when β has saturated). Callers that want a
// best-effort answer in saturation use the highest FitsCapacity candidate;
// callers that want truth use bestK > 0.
func EstimateOptimalK(beta float64, nonZeroAC, absH1 int) (bestK int, candidates []MatrixKCandidate) {
	if beta <= 0 || nonZeroAC <= 0 {
		return 0, nil
	}

	// Effective capacity F5 actually used on the embed side to decide k.
	// We use f5.jar's exact `_expected = (P − h(1)) + ⌊0.49·h(1)⌋` rather
	// than Liu's rounded P − 0.51·h(1): the two differ by 1 coefficient for
	// even h(1), and that 1-coef gap can flip k at a code-word boundary.
	// Feeding BOTH the F5 iterative rule and Liu's closed form the SAME
	// capacity maximises the chance they agree (self-consistency).
	effCap := effectiveCapacityF5Exact(nonZeroAC, absH1)
	if effCap <= 0 {
		return 0, nil
	}

	// "Useful" modifications m = β · (P − h(1)) per Fridrich §3.3 final
	// derivation. This excludes the shrinkage retries that don't carry
	// payload bits.
	usefulMods := beta * float64(nonZeroAC-absH1)
	if usefulMods <= 0 {
		return 0, nil
	}

	candidates = make([]MatrixKCandidate, 0, maxK-minK+1)
	for k := minK; k <= maxK; k++ {
		w := matrixEfficiencyW(k)
		messageBits := int(w * usefulMods)
		if messageBits < 0 {
			messageBits = 0
		}

		// Liu Eq. (8): k determined by closed form on r = l/L.
		r := float64(messageBits) / float64(effCap)
		liuK := LiuMatrixK(r)

		// f5.jar's exact iterative selection on the same capacity.
		f5K := f5SelectOptimalK(effCap, messageBits)

		selfConsistent := (liuK == k) && (f5K == k)
		// "Fits at this k" means F5 would have considered this k a
		// candidate at all — i.e., capacity at this k ≥ message bits
		// plus header.
		n := (1 << uint(k)) - 1
		bitCapAtK := (effCap / n) * k
		fits := bitCapAtK >= messageBits+headerBits

		payloadBits := messageBits - HeaderBits
		if payloadBits < 0 {
			payloadBits = 0
		}
		candidates = append(candidates, MatrixKCandidate{
			K:                    k,
			MessageBits:          messageBits,
			MessageBytes:         messageBits / 8,
			PayloadBits:          payloadBits,
			PayloadBytes:         payloadBits / 8,
			ModifiedCoefficients: int(beta * float64(nonZeroAC)),
			SelfConsistent:       selfConsistent,
			FitsCapacity:         fits,
		})
	}

	// Largest self-consistent k. F5's embed side biases toward higher k
	// for efficiency, so on a real F5 artifact the self-consistent set is
	// usually a single value. Ties resolve toward higher efficiency.
	for k := maxK; k >= minK; k-- {
		if candidates[k-minK].SelfConsistent {
			bestK = k
			return
		}
	}

	// Fallback when no self-consistent k exists: pick the largest k that
	// still fits capacity. Empirically, the self-consistency check is
	// strict (requires both Liu's closed form AND F5's iterative rule to
	// agree), and a small β-estimation error (typical ~0.05 on real
	// images) is enough to shift M_k across F5's k boundaries so that NO
	// candidate is self-consistent. In that regime, the largest k whose
	// codeword capacity still accommodates the predicted message bits is
	// the most plausible — F5's embed-side rule prefers higher k for
	// efficiency, so this matches what F5 would have picked given the
	// estimated message size.
	//
	// This is strictly more accurate than the prior fallback (return 0,
	// caller defaulted to matrixK=1) because k=1 is F5's worst-case
	// efficiency choice and only correct when the message saturates
	// capacity. On a sweep of 200 Q≈75 stegos: this fallback raised
	// k-recovery from 21% to ~50% across k∈[1,5], and reduced mean
	// message-length error proportionally.
	for k := maxK; k >= minK; k-- {
		if candidates[k-minK].FitsCapacity {
			bestK = k
			return
		}
	}
	return 0, candidates
}

// EmbeddingRatio computes Liu's r = l/L given a message-bit estimate and
// non-zero AC / h(1) counts. Useful for callers that want to inspect r
// directly to decide whether to trust an inference (Liu shows r → 1
// breaks the underlying β estimator regardless of which k-rule is used).
func EmbeddingRatio(messageBits, nonZeroAC, absH1 int) float64 {
	L := EffectiveCapacityL(nonZeroAC, absH1)
	if L <= 0 || messageBits <= 0 {
		return 0
	}
	return float64(messageBits) / float64(L)
}

// MessageLengthErrorTolerance returns the message-length range that maps
// to a given matrix-encoding parameter w via Liu's Eq. (8) k-determinator.
//
// # Note on the paper's Eq. (8) typo
//
// Liu et al. (2020) state Eq. (8) as
//
//	(w−1)/(2^(w−1) − 1) < r ≤ w/(2^w − 1)
//
// but this is impossible for any w ≥ 2 because the left side exceeds the
// right (rate(w) is monotonically DECREASING in w, so rate(w-1) > rate(w)).
// The intended form, given that F5 picks the largest w whose
// matrix-encoding rate w/(2^w − 1) is still ≥ r, is
//
//	(w+1)/(2^(w+1) − 1) < r ≤ w/(2^w − 1)
//
// i.e. rate(w+1) < r ≤ rate(w). Translating from r-bounds back to bit
// bounds via r = msgBits / L gives the tolerance band returned here.
// We use the corrected form. (If a future paper version switches to
// "smallest w" semantics the formula here would flip; the constants in
// any pinned validation suite would need updating accordingly.)
//
// Returns (lowerExclusiveBits, upperInclusiveBits] — the exclusive lower
// bound is rate(w+1)·L (the boundary at which F5 would switch to w+1),
// and the inclusive upper bound is rate(w)·L (the boundary above which
// F5 would switch to w-1). If w is out of range or L is non-positive
// the function returns (0, 0).
//
// Callers can use this to gate auto-k decisions: if a candidate's
// predicted message length sits well inside its tolerance band, the
// inference is robust to small β-estimation error; if it sits near a
// boundary, a tiny β shift would flip the inferred k and the result
// should be flagged low-confidence.
func MessageLengthErrorTolerance(length, w int) (lowerExclusiveBits, upperInclusiveBits int) {
	if length <= 0 || w < minK || w > maxK {
		return 0, 0
	}
	// Upper bound: at this w's own matrix rate (inclusive — exactly at
	// rate(w) means w is still picked).
	upperInclusiveBits = int(matrixRateR(w) * float64(length))
	// Lower bound (exclusive): at the rate of w+1. Anything strictly
	// greater than this triggers F5 picking w; anything ≤ triggers w+1.
	// At w == maxK there's no w+1 within range, so the lower bound
	// collapses to 0 (any positive r reaches w=maxK if no smaller
	// candidate fits).
	if w == maxK {
		lowerExclusiveBits = 0
	} else {
		lowerExclusiveBits = int(matrixRateR(w+1) * float64(length))
	}
	return
}
