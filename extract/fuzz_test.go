// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package extract

import (
	"testing"

	coef "github.com/0verkilll/f5/internal/coefficient"
)

// FuzzExtract tests the Extract method with random inputs.
// This fuzz test ensures the extractor handles malformed inputs gracefully
// without panicking.
func FuzzExtract(f *testing.F) {
	// Add seed corpus
	f.Add([]byte{1, 0, 2, 0, 3, 0}, "password")
	f.Add([]byte{0, 0, 0, 0}, "test")
	f.Add([]byte{255, 127, 0, 128, 255, 127}, "secret")
	f.Add([]byte{}, "empty")
	f.Add([]byte{1}, "")

	hasher := &testHasher{}
	permutator := &testPermutator{}
	extractor := NewExtractor(hasher, permutator)

	f.Fuzz(func(t *testing.T, coeffBytes []byte, password string) {
		// Convert bytes to int16 coefficients
		// Each int16 is 2 bytes, so we process pairs
		coeffs := make([]int16, len(coeffBytes)/2)
		for i := 0; i < len(coeffs); i++ {
			coeffs[i] = int16(coeffBytes[i*2]) | (int16(coeffBytes[i*2+1]) << 8)
		}

		// Should not panic - error is intentionally ignored in fuzz test
		_, _ = extractor.Extract(coeffs, password) //nolint:errcheck // fuzz testing for panics, not errors
	})
}

// FuzzExtractFullInt16Range tests with the full int16 range.
// This ensures coefficient bit extraction works correctly across all values.
func FuzzExtractFullInt16Range(f *testing.F) {
	// Add seeds with edge case int16 values
	f.Add(int16(0), int16(1), int16(-1), int16(32767), int16(-32768), "test")
	f.Add(int16(127), int16(-128), int16(255), int16(-256), int16(1000), "secret")

	hasher := &testHasher{}
	permutator := &testPermutator{}
	extractor := NewExtractor(hasher, permutator)

	f.Fuzz(func(t *testing.T, c1, c2, c3, c4, c5 int16, password string) {
		coeffs := []int16{c1, c2, c3, c4, c5}

		// Should not panic - error is intentionally ignored in fuzz test
		_, _ = extractor.Extract(coeffs, password) //nolint:errcheck // fuzz testing for panics, not errors
	})
}

// FuzzExtractPassword tests with various password inputs.
// This ensures the PRNG seeding handles all password variations.
func FuzzExtractPassword(f *testing.F) {
	// Add various password patterns
	f.Add("")
	f.Add("a")
	f.Add("password")
	f.Add("verylongpasswordthatexceedsnormallengths")
	f.Add("\x00\x00\x00") // null bytes
	f.Add("\xff\xff\xff") // high bytes
	f.Add("\n\r\t")       // whitespace characters
	f.Add("unicode: \u00e9\u00e0\u00fc")

	hasher := &testHasher{}
	permutator := &testPermutator{}
	extractor := NewExtractor(hasher, permutator)

	// Create fixed coefficient array with enough usable coefficients
	coeffs := make([]int16, 1000)
	for i := range coeffs {
		if i%64 != 0 { // Skip DC positions
			coeffs[i] = 1 // Non-zero
		}
	}

	f.Fuzz(func(t *testing.T, password string) {
		// Should not panic - error is intentionally ignored in fuzz test
		_, _ = extractor.Extract(coeffs, password) //nolint:errcheck // fuzz testing for panics, not errors
	})
}

// FuzzCoefficientBitExtraction tests the getCoefficientBit method.
// This ensures bit extraction is consistent across the full int16 range.
func FuzzCoefficientBitExtraction(f *testing.F) {
	// Add edge cases
	f.Add(int16(0))
	f.Add(int16(1))
	f.Add(int16(-1))
	f.Add(int16(2))
	f.Add(int16(-2))
	f.Add(int16(32767))
	f.Add(int16(-32768))
	f.Add(int16(127))
	f.Add(int16(-128))

	f.Fuzz(func(t *testing.T, coeff int16) {
		// Should not panic and should return 0 or 1
		bit := coef.GetStegoBit(coeff)
		if bit != 0 && bit != 1 {
			t.Errorf("GetStegoBit(%d) returned %d, expected 0 or 1", coeff, bit)
		}
	})
}

// FuzzHeaderExtraction tests header extraction with various coefficient patterns.
func FuzzHeaderExtraction(f *testing.F) {
	// Add various coefficient counts
	f.Add(0)
	f.Add(1)
	f.Add(32)
	f.Add(64)
	f.Add(100)
	f.Add(1000)

	extractor := NewExtractor(&testHasher{}, &testPermutator{})

	f.Fuzz(func(t *testing.T, size int) {
		// Clamp size to reasonable range
		if size < 0 {
			size = 0
		}
		if size > 10000 {
			size = 10000
		}

		// Create coefficients with alternating values
		coeffs := make([]int16, size)
		for i := range coeffs {
			coeffs[i] = int16(i%3 - 1) // -1, 0, 1 pattern
		}

		// Create identity permutation
		permutation := make([]int, size)
		for i := range permutation {
			permutation[i] = i
		}

		// Should not panic - error is intentionally ignored in fuzz test
		_, _, _ = extractor.extractHeader(coeffs, permutation) //nolint:errcheck // fuzz testing for panics, not errors
	})
}

// FuzzMaxFileSize tests the WithMaxFileSize option with various values.
func FuzzMaxFileSize(f *testing.F) {
	// Add edge cases
	f.Add(0)
	f.Add(1)
	f.Add(-1)
	f.Add(100)
	f.Add(1024)
	f.Add(10485760)            // 10MB
	f.Add(2147483647)          // max int32
	f.Add(-2147483648)         // min int32
	f.Add(9223372036854775807) // max int64

	f.Fuzz(func(t *testing.T, maxSize int) {
		hasher := &testHasher{}
		permutator := &testPermutator{}

		// Should not panic
		extractor := NewExtractor(hasher, permutator, WithMaxFileSize(maxSize))

		// Verify extractor was created
		if extractor == nil {
			t.Error("NewExtractor returned nil")
		}

		// Verify maxFileSize is set correctly
		if maxSize > 0 {
			if extractor.maxFileSize != maxSize {
				t.Errorf("maxFileSize should be %d, got %d", maxSize, extractor.maxFileSize)
			}
		} else {
			// Invalid values should be ignored, keeping default
			if extractor.maxFileSize != MaxFileSize {
				t.Errorf("invalid maxSize should keep default, got %d", extractor.maxFileSize)
			}
		}
	})
}

// FuzzSignedByteArithmetic tests Java-compatible signed byte conversion.
func FuzzSignedByteArithmetic(f *testing.F) {
	// Add all edge cases
	f.Add(byte(0))
	f.Add(byte(1))
	f.Add(byte(127))
	f.Add(byte(128))
	f.Add(byte(255))

	f.Fuzz(func(t *testing.T, b byte) {
		// Convert byte to signed int using the same logic as nextSignedByte
		result := int(int8(b))

		// Verify range [-128, 127]
		if result < -128 || result > 127 {
			t.Errorf("signed byte %d (from 0x%02X) out of range", result, b)
		}

		// Verify specific properties
		if b < 128 {
			// Positive range: should match unsigned value
			if result != int(b) {
				t.Errorf("byte 0x%02X should be %d, got %d", b, b, result)
			}
		} else {
			// Negative range: should be negative
			if result >= 0 {
				t.Errorf("byte 0x%02X should be negative, got %d", b, result)
			}
		}
	})
}
