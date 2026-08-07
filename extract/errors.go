// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package extract

import (
	"errors"
	"fmt"
)

// Sentinel errors for F5 extraction failures.
// These errors can be checked using errors.Is() and wrapped with additional
// context using wrapError() or fmt.Errorf() with %w verb.
//
// Example:
//
//	result, err := extractor.Extract(coeffs, password)
//	if errors.Is(err, extract.ErrNoCoefficients) {
//	    // Handle empty coefficient array
//	}
var (
	// ErrNoCoefficients is returned when the coefficient array is empty.
	// F5 extraction requires at least enough coefficients to extract the header.
	ErrNoCoefficients = errors.New("f5messageextract: coefficient array is empty")

	// ErrEmptyPassword is returned when the password string is empty.
	// The password is required for PRNG seeding to generate the coefficient permutation.
	ErrEmptyPassword = errors.New("f5messageextract: password cannot be empty")

	// ErrInsufficientCoefficients is returned when there are not enough
	// usable coefficients (non-zero, non-DC) to extract the header or message.
	// This typically indicates the image is too small or has too few non-zero coefficients.
	ErrInsufficientCoefficients = errors.New("f5messageextract: insufficient usable coefficients for extraction")

	// ErrInvalidKParameter is returned when the k parameter from the header
	// is outside the valid range [1, 8].
	// k=0 is invalid as it would mean no bits per group.
	// k>8 is impractical as it would require 255+ coefficients per group.
	ErrInvalidKParameter = errors.New("f5messageextract: k parameter outside valid range [1, 8]")

	// ErrInvalidFileSize is returned when the file size from the header is invalid.
	// This includes:
	//   - Zero file size (nothing to extract)
	//   - Negative file size (corrupted header)
	//   - File size exceeding MaxFileSize limit (potential attack or corruption)
	ErrInvalidFileSize = errors.New("f5messageextract: invalid file size in header")

	// ErrIncompleteExtraction is returned when extraction terminates before
	// all expected bytes have been extracted.
	// This typically indicates coefficient exhaustion or data corruption.
	ErrIncompleteExtraction = errors.New("f5messageextract: extraction incomplete, not all bytes extracted")

	// ErrSeedingFailed is returned when the PRNG cannot be initialized with
	// the derived key (password-hash combination). This is rare in practice —
	// SHA-1 seeding cannot fail for any input the Extract surface accepts —
	// but consumers should still propagate it rather than silently swallowing.
	ErrSeedingFailed = errors.New("f5messageextract: PRNG seeding failed")
)

// wrapError wraps a sentinel error with additional context.
// The returned error satisfies errors.Is() for the original sentinel error.
//
// Example:
//
//	err := wrapError(ErrInvalidFileSize, "size %d exceeds maximum %d", size, maxSize)
//	// errors.Is(err, ErrInvalidFileSize) returns true
func wrapError(sentinel error, format string, args ...any) error {
	if len(args) == 0 {
		return fmt.Errorf("%s: %w", format, sentinel)
	}
	msg := fmt.Sprintf(format, args...)
	return fmt.Errorf("%s: %w", msg, sentinel)
}
