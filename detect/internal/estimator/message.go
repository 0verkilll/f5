// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package estimator

// =============================================================================
// Message Length Estimator Interface & Implementation
// =============================================================================
//
// This file implements message length estimation from beta and histograms.
// Once the modification rate (beta) is known, we can estimate the hidden
// message size based on:
//   - Matrix embedding efficiency (F5 uses (1, 2^k-1, k) codes)
//   - Shrinkage probability (coefficients becoming zero after modification)
//   - Total usable coefficients in the image
//
// Formula (Fridrich §3.3): M = W(k) · β · P · (1 − P_S), where:
//   - M = matrix-encoded payload bit count (the 32-bit F5 header is NOT in M;
//         it's embedded separately via raw LSB — see HeaderBits in matrixk.go)
//   - W(k) = matrix embedding efficiency = k · 2^k / (2^k − 1)
//   - β = modification rate
//   - P = total non-zero AC coefficients (cover-side count)
//   - P_S = shrinkage probability = h_abs(1) / P
//
// PayloadBits = max(0, MessageBits − HeaderBits) approximates the
// user-visible plaintext size. The β estimator can't tell header
// modifications apart from payload modifications, so the M formula
// slightly over-attributes the ~32 header modifications to payload,
// inflating M̂ by roughly W(k)·HeaderBits bits. We subtract HeaderBits
// (not W(k)·HeaderBits) for simplicity; the absolute error is small vs
// the estimator's intrinsic noise, but this makes PayloadBits a slight
// over-estimate for k≥2. See HeaderBits in matrixk.go for the full
// provenance.
//
// References:
//   - J. Fridrich, M. Goljan, D. Hogea, "Steganalysis of JPEG Images: Breaking
//     the F5 Algorithm," Information Hiding 2002, LNCS 2578, pp. 310-323,
//     Springer-Verlag, 2002. §3.3 (M formula) and §2 (header behaviour).
//   - A. Westfeld, "F5—A Steganographic Algorithm," Information Hiding 2001,
//     LNCS 2137, pp. 289-302, Springer-Verlag, 2001. §6.
// =============================================================================

// MessageLengthEstimator estimates the hidden message length from beta and histograms.
//
// Implementations must be safe for concurrent use.
type MessageLengthEstimator interface {
	// EstimateMessageLength calculates the estimated hidden message size.
	EstimateMessageLength(
		beta float64,
		stegoHistograms, coverHistograms []DCTHistogram,
		matrixK int,
		coverTotalP int,
		coverTotalAbsH1 int,
	) (*MessageLengthEstimate, error)

	// CalculateMatrixEfficiency returns the matrix embedding efficiency W(k).
	CalculateMatrixEfficiency(k int) (float64, error)
}

// messageLengthEstimatorImpl implements the MessageLengthEstimator interface.
type messageLengthEstimatorImpl struct{}

// NewMessageLengthEstimator creates a new message length estimator.
func NewMessageLengthEstimator() MessageLengthEstimator {
	return &messageLengthEstimatorImpl{}
}

// EstimateMessageLength calculates the hidden message length.
func (e *messageLengthEstimatorImpl) EstimateMessageLength(
	beta float64,
	stegoHistograms, coverHistograms []DCTHistogram,
	matrixK int,
	coverTotalP int,
	coverTotalAbsH1 int,
) (*MessageLengthEstimate, error) {
	// Validate inputs
	if len(stegoHistograms) == 0 || len(coverHistograms) == 0 {
		return nil, ErrEmptyHistograms()
	}

	if matrixK < 1 || matrixK > 9 {
		return nil, ErrMatrixKOutOfRange()
	}

	// Calculate matrix embedding efficiency
	efficiency, err := e.CalculateMatrixEfficiency(matrixK)
	if err != nil {
		return nil, err
	}

	// Estimate shrinkage probability using global counts from ALL AC modes
	shrinkage := e.estimateShrinkageProbability(coverTotalAbsH1, coverTotalP)

	// Use global P directly
	usableCoeffs := coverTotalP

	// m = beta * P * (1 - P_S) is the number of message-bearing changes.
	// M = W(k) * m is the message length in bits.
	// Compute the full product in float64 to avoid compounding truncation
	// errors from intermediate int conversions on small beta values.
	modifiedFloat := beta * float64(usableCoeffs) * (1.0 - shrinkage)
	messageFloat := efficiency * modifiedFloat

	modifiedCoeffs := int(modifiedFloat)
	messageBits := int(messageFloat)

	// Convert to bytes
	messageBytes := messageBits / 8

	// PayloadBits/Bytes approximates the user-visible plaintext bit length.
	// The F5 reference implementation embeds its 32-bit header (k + message
	// length) as RAW LSB bits, not matrix-encoded, so Fridrich's formula
	// M = W(k)·β·(P−h(1)) counts only matrix-encoded bits and does NOT
	// include the header. BUT the β estimator counts header modifications
	// as if they were payload modifications, inflating M̂ by ~W(k)·HeaderBits
	// bits. We subtract HeaderBits (not W(k)·HeaderBits) for simplicity:
	// the absolute error is small vs the estimator's intrinsic noise floor,
	// but note this makes PayloadBits a slight over-estimate for k≥2 (by
	// ~(W(k)−1)·32 bits). See the HeaderBits constant in matrixk.go for
	// the full provenance note. Clamp at zero in case M̂ < HeaderBits (no
	// real F5 stego embeds less than the header, but a noisy β/k combination
	// can drive the headline number that low).
	payloadBits := messageBits - HeaderBits
	if payloadBits < 0 {
		payloadBits = 0
	}
	payloadBytes := payloadBits / 8

	result := &MessageLengthEstimate{
		MessageBits:               messageBits,
		MessageBytes:              messageBytes,
		PayloadBits:               payloadBits,
		PayloadBytes:              payloadBytes,
		UsableCoefficients:        usableCoeffs,
		ModifiedCoefficients:      modifiedCoeffs,
		MatrixEmbeddingK:          matrixK,
		MatrixEmbeddingEfficiency: efficiency,
		ShrinkageProbability:      shrinkage,
		ModificationRate:          beta,
	}

	return result, nil
}

// CalculateMatrixEfficiency returns W(k) = k*2^k / (2^k - 1).
func (e *messageLengthEstimatorImpl) CalculateMatrixEfficiency(k int) (float64, error) {
	if k < 1 || k > 9 {
		return 0, ErrMatrixKOutOfRange()
	}

	twoToK := 1 << uint(k)
	numerator := float64(k * twoToK)
	denominator := float64(twoToK - 1)

	return numerator / denominator, nil
}

// estimateShrinkageProbability calculates P_S from global cover coefficient counts.
func (e *messageLengthEstimatorImpl) estimateShrinkageProbability(
	globalAbsH1 int, globalP int,
) float64 {
	if globalP == 0 {
		return 0
	}

	return clampShrinkage(float64(globalAbsH1) / float64(globalP))
}

// clampShrinkage constrains a shrinkage probability to [0.0, 1.0].
func clampShrinkage(shrinkage float64) float64 {
	if shrinkage < 0.0 {
		return 0.0
	}
	if shrinkage > 1.0 {
		return 1.0
	}
	return shrinkage
}
