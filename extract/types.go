// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package extract

import (
	"github.com/0verkilll/f5core"
)

// Re-export constants from f5core for backward compatibility and convenience.
// These constants define the limits and parameters for the F5 extraction algorithm.
const (
	// MaxFileSize is the maximum allowed size for extracted files.
	// This prevents memory exhaustion attacks from malformed headers.
	// See f5core.DefaultMaxFileSize for documentation.
	MaxFileSize = f5core.DefaultMaxFileSize

	// MaxCoefficientArraySize is the maximum allowed size for coefficient arrays.
	// This prevents memory exhaustion when processing untrusted input.
	MaxCoefficientArraySize = 100_000_000 // 100 million coefficients

	// MinKParameter is the minimum valid k value.
	// k=1 uses simple (1,1,1) codes: 1 coefficient per bit (no matrix encoding).
	// See f5core.MinKParameter for documentation.
	MinKParameter = f5core.MinKParameter

	// MaxKParameter is the maximum valid k value.
	// k=8 uses (1,255,8) codes: 255 coefficients to extract 8 bits.
	// See f5core.MaxKParameter for documentation.
	MaxKParameter = f5core.MaxKParameter

	// HeaderSize is the number of bits in the F5 message header.
	// The header contains the k parameter (8 bits) and file size (23 bits).
	// See f5core.HeaderSize for documentation.
	HeaderSize = f5core.HeaderSize

	// MaxMessageSize is the maximum message size in bytes that can be embedded/extracted.
	// This is limited by the 23-bit file size field in the F5 header (2^23 - 1 = 8,388,607 bytes).
	// See f5core.MaxMessageSize for documentation.
	MaxMessageSize = f5core.MaxMessageSize
)

// ExtractionResult contains the result of an F5 extraction operation.
// This structured result type provides access to both the extracted data
// and the extraction parameters used.
type ExtractionResult struct {
	// Data contains the extracted message bytes after XOR decoding
	// with the PRNG stream.
	Data []byte

	// K is the k parameter from the F5 header, indicating the matrix
	// encoding scheme used. Valid range is [1, 8].
	// With k bits per n=2^k-1 coefficients, higher k values provide
	// better embedding efficiency but require more coefficients.
	K int

	// FileSize is the original file size from the F5 header.
	// This indicates how many bytes were embedded (before any padding).
	FileSize int
}
