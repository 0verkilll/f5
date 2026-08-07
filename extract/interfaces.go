// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package extract

import (
	"github.com/0verkilll/f5prng"
)

// RandomSource is a clean alias to f5prng.RandomSource. New code may use
// f5prng.RandomSource directly; the alias is retained because the Permutator
// and PRNG abstractions in this package are expressed in terms of it.
type RandomSource = f5prng.RandomSource

// PRNGFactory is a clean alias to f5prng.PRNGFactory. New code may use
// f5prng.PRNGFactory directly. When supplied to NewExtractor via WithPRNGFactory,
// the factory creates the PRNG instances used during extraction.
type PRNGFactory = f5prng.PRNGFactory

// Hasher defines the interface for cryptographic hash computation.
// This abstraction enables different hash implementations while maintaining
// the Interface Segregation Principle by providing only the essential method.
//
// The interface is designed to support SHA-1 hashing for PRNG seeding
// in the F5 steganographic algorithm.
type Hasher interface {
	// Sum computes the cryptographic hash of the input data.
	// For F5 extraction, this should be SHA-1 (returning 20 bytes).
	//
	// Parameters:
	//   data - The input bytes to hash
	//
	// Returns:
	//   The hash digest as a byte slice
	Sum(data []byte) []byte
}

// Permutator defines the interface for generating permutations of integers.
// This abstraction follows the Single Responsibility Principle by focusing
// solely on permutation generation, and the Dependency Inversion Principle
// by depending on the f5prng.RandomSource abstraction rather than concrete
// implementations.
//
// The interface supports both allocating and zero-allocation variants to
// enable performance optimization in hot paths.
type Permutator interface {
	// Generate creates and returns a permutation of integers from 0 to size-1.
	// The permutation is determined by the provided RandomSource, which must
	// be properly seeded before calling this method.
	//
	// The returned slice contains each integer from 0 to size-1 exactly once,
	// arranged in a pseudo-random order determined by the RandomSource.
	// The same RandomSource state must always produce the same permutation.
	//
	// Parameters:
	//   size   - The number of elements in the permutation (must be >= 0)
	//   random - The RandomSource used to generate the permutation order
	//
	// Returns:
	//   A slice of size integers containing a permutation of [0, size-1]
	//   An error if size is negative or exceeds maximum limits
	//
	// Example:
	//   Generate(5, seededRandom) might return [2, 4, 0, 3, 1], nil
	Generate(size int, random f5prng.RandomSource) ([]int, error)

	// GenerateInto generates a permutation into the provided buffer.
	// This is a zero-allocation variant that reuses an existing buffer.
	// The buffer will be resized if needed to fit 'size' elements.
	//
	// Parameters:
	//   buf    - Reusable buffer (will be resized if needed)
	//   size   - The number of elements in the permutation (must be >= 0)
	//   random - The RandomSource used to generate the permutation order
	//
	// Returns:
	//   The buffer containing the permutation (may be reallocated if too small)
	//   An error if size is negative or exceeds maximum limits
	GenerateInto(buf []int, size int, random f5prng.RandomSource) ([]int, error)
}

// Extractor defines the interface for F5 steganographic extraction.
// This exportable interface enables mock injection in user tests and follows
// the Dependency Inversion Principle by providing an abstraction for extraction.
//
// The interface is designed for use in forensic analysis and security research
// applications where hidden messages need to be extracted from JPEG images.
type Extractor interface {
	// Extract extracts a hidden message from JPEG DCT coefficients.
	// The extraction uses the provided password to seed the PRNG for
	// generating the coefficient permutation.
	//
	// The method follows the F5 algorithm:
	//   1. Seed PRNG with password bytes
	//   2. Generate Fisher-Yates permutation of coefficient indices
	//   3. Extract 32 header bits from permuted coefficients
	//   4. Parse k parameter and file size from header
	//   5. Extract message using matrix encoding
	//
	// Parameters:
	//   coefficients - JPEG DCT coefficients as int16 array
	//   password     - Password used to seed the PRNG
	//
	// Returns:
	//   *ExtractionResult containing the extracted data, k parameter, and file size
	//   error if extraction fails (empty coefficients, invalid header, etc.)
	//
	// Errors:
	//   - ErrNoCoefficients: coefficients slice is empty
	//   - ErrEmptyPassword: password string is empty
	//   - ErrInsufficientCoefficients: not enough coefficients for extraction
	//   - ErrInvalidKParameter: k parameter outside valid range (1-8)
	//   - ErrInvalidFileSize: file size is invalid (zero, negative, or too large)
	//   - ErrIncompleteExtraction: extraction did not complete successfully
	Extract(coefficients []int16, password string) (*ExtractionResult, error)
}
