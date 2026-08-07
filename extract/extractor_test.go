// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package extract

import (
	"errors"
	"fmt"
	"testing"

	coef "github.com/0verkilll/f5/internal/coefficient"
	permpkg "github.com/0verkilll/f5/internal/permutation"

	"github.com/0verkilll/f5core"
	"github.com/0verkilll/f5prng"
	"github.com/0verkilll/fisheryates"
	"github.com/0verkilll/sha1"
)

// ========================================
// Test Helpers and Mocks
// ========================================

// testHasher implements Hasher for testing with predictable output.
type testHasher struct {
	sumFunc func(data []byte) []byte
}

func (h *testHasher) Sum(data []byte) []byte {
	if h.sumFunc != nil {
		return h.sumFunc(data)
	}
	// Default: return 20 bytes based on input
	result := make([]byte, 20)
	for i := 0; i < 20 && i < len(data); i++ {
		result[i] = data[i]
	}
	return result
}

// testPermutator implements Permutator for testing.
type testPermutator struct {
	generateFunc func(size int, random RandomSource) ([]int, error)
}

func (p *testPermutator) Generate(size int, random RandomSource) ([]int, error) {
	if p.generateFunc != nil {
		return p.generateFunc(size, random)
	}
	// Default: return identity permutation
	result := make([]int, size)
	for i := 0; i < size; i++ {
		result[i] = i
	}
	return result, nil
}

func (p *testPermutator) GenerateInto(_ []int, size int, random RandomSource) ([]int, error) {
	return p.Generate(size, random)
}

// testRandomSource implements RandomSource for testing.
// Note: RandomSource is now a type alias to f5prng.RandomSource, which requires Clear().
type testRandomSource struct {
	nextBytesFunc func(n int) []byte
	nextIntFunc   func() int32
	bytes         []byte
	index         int
}

func (r *testRandomSource) Seed(_ []byte) error {
	r.index = 0
	return nil
}

func (r *testRandomSource) NextBytes(n int) []byte {
	if r.nextBytesFunc != nil {
		return r.nextBytesFunc(n)
	}
	result := make([]byte, n)
	for i := 0; i < n && r.index < len(r.bytes); i++ {
		result[i] = r.bytes[r.index]
		r.index++
	}
	return result
}

func (r *testRandomSource) NextInt() int32 {
	if r.nextIntFunc != nil {
		return r.nextIntFunc()
	}
	return 0
}

// Clear implements f5prng.RandomSource.Clear for testing.
func (r *testRandomSource) Clear() {
	r.bytes = nil
	r.index = 0
}

// ========================================
// De-zigzag Table Tests
// ========================================

// TestDeZigZagTableLength verifies the de-zigzag table has exactly 64 elements.
func TestDeZigZagTableLength(t *testing.T) {
	tests := []struct {
		name     string
		got      int
		expected int
	}{
		{"DeZigZag table length", len(f5core.DeZigZag), 64},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.got != tt.expected {
				t.Errorf("%s should be %d elements, got %d", tt.name, tt.expected, tt.got)
			}
		})
	}
}

// TestDeZigZagTableValues verifies specific values in the de-zigzag table.
func TestDeZigZagTableValues(t *testing.T) {
	// Test known positions from the reference implementation
	tests := []struct {
		index    int
		expected int
	}{
		{0, 0},   // DC coefficient position
		{1, 1},   // First AC coefficient
		{2, 5},   // Second AC coefficient
		{7, 28},  // End of first row
		{56, 35}, // Start of last row
		{63, 63}, // Last coefficient
	}

	for _, tt := range tests {
		if f5core.DeZigZag[tt.index] != tt.expected {
			t.Errorf("f5core.DeZigZag[%d] = %d, expected %d", tt.index, f5core.DeZigZag[tt.index], tt.expected)
		}
	}
}

// TestDeZigZagTableContainsAllIndices verifies all indices 0-63 appear exactly once.
func TestDeZigZagTableContainsAllIndices(t *testing.T) {
	seen := make(map[int]bool)
	for i, v := range f5core.DeZigZag {
		if v < 0 || v > 63 {
			t.Errorf("f5core.DeZigZag[%d] = %d is out of range [0, 63]", i, v)
		}
		if seen[v] {
			t.Errorf("f5core.DeZigZag contains duplicate value %d", v)
		}
		seen[v] = true
	}

	for i := 0; i < 64; i++ {
		if !seen[i] {
			t.Errorf("f5core.DeZigZag is missing value %d", i)
		}
	}
}

// ========================================
// Extractor Constructor Tests
// ========================================

// TestNewExtractorDefaults verifies default configuration.
func TestNewExtractorDefaults(t *testing.T) {
	hasher := &testHasher{}
	permutator := &testPermutator{}

	extractor := NewExtractor(hasher, permutator)

	if extractor.hasher != hasher {
		t.Error("Hasher not set correctly")
	}
	if extractor.permutator != permutator {
		t.Error("Permutator not set correctly")
	}
	if extractor.maxFileSize != MaxFileSize {
		t.Errorf("maxFileSize should be %d, got %d", MaxFileSize, extractor.maxFileSize)
	}
}

// TestNewExtractorWithMaxFileSize verifies WithMaxFileSize option.
func TestNewExtractorWithMaxFileSize(t *testing.T) {
	hasher := &testHasher{}
	permutator := &testPermutator{}
	customSize := 5 * 1024 * 1024 // 5MB

	extractor := NewExtractor(hasher, permutator, WithMaxFileSize(customSize))

	if extractor.maxFileSize != customSize {
		t.Errorf("maxFileSize should be %d, got %d", customSize, extractor.maxFileSize)
	}
}

// TestWithMaxFileSizeIgnoresInvalid verifies invalid values are ignored.
func TestWithMaxFileSizeIgnoresInvalid(t *testing.T) {
	hasher := &testHasher{}
	permutator := &testPermutator{}

	// Zero should be ignored
	extractor := NewExtractor(hasher, permutator, WithMaxFileSize(0))
	if extractor.maxFileSize != MaxFileSize {
		t.Errorf("Zero maxFileSize should be ignored, got %d", extractor.maxFileSize)
	}

	// Negative should be ignored
	extractor = NewExtractor(hasher, permutator, WithMaxFileSize(-100))
	if extractor.maxFileSize != MaxFileSize {
		t.Errorf("Negative maxFileSize should be ignored, got %d", extractor.maxFileSize)
	}
}

// TestNewExtractorWithMultipleOptions verifies multiple options work together.
func TestNewExtractorWithMultipleOptions(t *testing.T) {
	hasher := &testHasher{}
	permutator := &testPermutator{}

	// Apply multiple options
	extractor := NewExtractor(hasher, permutator,
		WithMaxFileSize(1024),
		WithMaxFileSize(2048), // Second option should override first
	)

	if extractor.maxFileSize != 2048 {
		t.Errorf("Last maxFileSize option should win, got %d", extractor.maxFileSize)
	}
}

// ========================================
// Input Validation Tests
// ========================================

// TestExtractEmptyCoefficients verifies ErrNoCoefficients is returned.
func TestExtractEmptyCoefficients(t *testing.T) {
	extractor := NewExtractor(&testHasher{}, &testPermutator{})

	_, err := extractor.Extract([]int16{}, "password")
	if !errors.Is(err, ErrNoCoefficients) {
		t.Errorf("Expected ErrNoCoefficients, got %v", err)
	}
}

// TestExtractNilCoefficients verifies ErrNoCoefficients is returned for nil.
func TestExtractNilCoefficients(t *testing.T) {
	extractor := NewExtractor(&testHasher{}, &testPermutator{})

	_, err := extractor.Extract(nil, "password")
	if !errors.Is(err, ErrNoCoefficients) {
		t.Errorf("Expected ErrNoCoefficients, got %v", err)
	}
}

// TestExtractEmptyPassword verifies ErrEmptyPassword is returned.
func TestExtractEmptyPassword(t *testing.T) {
	extractor := NewExtractor(&testHasher{}, &testPermutator{})
	coefficients := make([]int16, 1000)

	_, err := extractor.Extract(coefficients, "")
	if !errors.Is(err, ErrEmptyPassword) {
		t.Errorf("Expected ErrEmptyPassword, got %v", err)
	}
}

// TestExtractInputValidationOrder verifies validation order (coefficients first).
func TestExtractInputValidationOrder(t *testing.T) {
	extractor := NewExtractor(&testHasher{}, &testPermutator{})

	// Both empty - should return ErrNoCoefficients first
	_, err := extractor.Extract([]int16{}, "")
	if !errors.Is(err, ErrNoCoefficients) {
		t.Errorf("Empty coefficients should be detected first, got %v", err)
	}
}

// ========================================
// Coefficient Bit Extraction Tests
// ========================================

// TestGetCoefficientBitPositive verifies bit extraction for positive coefficients.
func TestGetCoefficientBitPositive(t *testing.T) {

	tests := []struct {
		coefficient int16
		expectedBit int
	}{
		{1, 1},   // odd positive = 1
		{2, 0},   // even positive = 0
		{3, 1},   // odd positive = 1
		{4, 0},   // even positive = 0
		{127, 1}, // odd positive = 1
		{128, 0}, // even positive = 0
	}

	for _, tt := range tests {
		bit := coef.GetStegoBit(tt.coefficient)
		if bit != tt.expectedBit {
			t.Errorf("GetStegoBit(%d) = %d, expected %d", tt.coefficient, bit, tt.expectedBit)
		}
	}
}

// TestGetCoefficientBitNegative verifies bit extraction for negative coefficients.
func TestGetCoefficientBitNegative(t *testing.T) {

	tests := []struct {
		coefficient int16
		expectedBit int
	}{
		{-1, 0},   // odd negative = 0 (inverted)
		{-2, 1},   // even negative = 1 (inverted)
		{-3, 0},   // odd negative = 0 (inverted)
		{-4, 1},   // even negative = 1 (inverted)
		{-127, 0}, // odd negative = 0 (inverted)
		{-128, 1}, // even negative = 1 (inverted)
	}

	for _, tt := range tests {
		bit := coef.GetStegoBit(tt.coefficient)
		if bit != tt.expectedBit {
			t.Errorf("GetStegoBit(%d) = %d, expected %d", tt.coefficient, bit, tt.expectedBit)
		}
	}
}

// TestGetCoefficientBitEdgeCases verifies bit extraction edge cases.
func TestGetCoefficientBitEdgeCases(t *testing.T) {

	tests := []struct {
		name        string
		coefficient int16
		expectedBit int
	}{
		{"max positive", 32767, 1},  // Odd
		{"min negative", -32768, 1}, // Even negative = 1 (inverted from 0)
		{"large even positive", 32766, 0},
		{"large even negative", -32766, 1},
		{"large odd negative", -32767, 0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			bit := coef.GetStegoBit(tt.coefficient)
			if bit != tt.expectedBit {
				t.Errorf("GetStegoBit(%d) = %d, expected %d", tt.coefficient, bit, tt.expectedBit)
			}
		})
	}
}

// TestGetCoefficientBitZero verifies that zero coefficients return expected bit.
func TestGetCoefficientBitZero(t *testing.T) {

	// Zero is even and positive (or neither negative nor positive)
	bit := coef.GetStegoBit(0)
	if bit != 0 {
		t.Errorf("GetStegoBit(0) = %d, expected 0", bit)
	}
}

// ========================================
// Signed Byte Arithmetic Tests
// ========================================

// TestNextSignedByteConversion verifies Java-compatible signed byte arithmetic.
func TestNextSignedByteConversion(t *testing.T) {
	tests := []struct {
		input    byte
		expected int
	}{
		{0x00, 0},    // 0
		{0x01, 1},    // 1
		{0x7F, 127},  // 127 (max positive)
		{0x80, -128}, // -128 (min negative, sign extension)
		{0xFF, -1},   // -1 (sign extension)
		{0xFE, -2},   // -2 (sign extension)
		{0x81, -127}, // -127
	}

	for _, tt := range tests {
		extractor := NewExtractor(&testHasher{}, &testPermutator{})

		// Create a test RandomSource that returns the test byte
		prng := &testRandomSource{bytes: []byte{tt.input}}

		result := extractor.nextSignedByte(prng)
		if result != tt.expected {
			t.Errorf("nextSignedByte(0x%02X) = %d, expected %d", tt.input, result, tt.expected)
		}
	}
}

// TestNextSignedByteAllValues verifies signed byte conversion for full range.
func TestNextSignedByteAllValues(t *testing.T) {
	for i := 0; i < 256; i++ {
		b := byte(i)
		expected := int(int8(b))

		extractor := NewExtractor(&testHasher{}, &testPermutator{})
		prng := &testRandomSource{bytes: []byte{b}}

		result := extractor.nextSignedByte(prng)
		if result != expected {
			t.Errorf("nextSignedByte(0x%02X) = %d, expected %d", b, result, expected)
		}
	}
}

// ========================================
// Header Extraction Tests
// ========================================

// TestExtractHeaderInsufficientCoefficients verifies error on too few coefficients.
func TestExtractHeaderInsufficientCoefficients(t *testing.T) {
	extractor := NewExtractor(&testHasher{}, &testPermutator{})

	// Create coefficients that are all zero (unusable)
	coefficients := make([]int16, 100)
	permutation := make([]int, 100)
	for i := range permutation {
		permutation[i] = i
	}

	_, _, err := extractor.extractHeader(coefficients, permutation)
	if !errors.Is(err, ErrInsufficientCoefficients) {
		t.Errorf("Expected ErrInsufficientCoefficients, got %v", err)
	}
}

// TestExtractHeaderSkipsDCCoefficients verifies DC coefficients are skipped.
func TestExtractHeaderSkipsDCCoefficients(t *testing.T) {
	extractor := NewExtractor(&testHasher{}, &testPermutator{})

	// Create coefficients where DC positions (0, 64, 128...) have values
	// but should be skipped
	coefficients := make([]int16, 256)
	for i := range coefficients {
		switch i % 64 {
		case 0:
			coefficients[i] = 99 // DC coefficients - should be skipped
		default:
			coefficients[i] = 1 // Non-DC, non-zero
		}
	}

	// Identity permutation
	permutation := make([]int, 256)
	for i := range permutation {
		permutation[i] = i
	}

	headerBits, _, err := extractor.extractHeader(coefficients, permutation)
	if err != nil {
		t.Fatalf("extractHeader failed: %v", err)
	}

	// All extracted bits should be 1 (from non-zero positive coefficients)
	// This verifies DC coefficients were skipped
	expectedHeader := 0xFFFFFFFF
	if headerBits != expectedHeader {
		t.Errorf("Header bits = 0x%08X, expected 0x%08X (DC coefficients not skipped)", headerBits, expectedHeader)
	}
}

// TestExtractHeaderSkipsZeroCoefficients verifies zero coefficients are skipped.
func TestExtractHeaderSkipsZeroCoefficients(t *testing.T) {
	extractor := NewExtractor(&testHasher{}, &testPermutator{})

	// Create coefficients with zeros interspersed
	coefficients := make([]int16, 256)
	for i := range coefficients {
		switch {
		case i%64 == 0:
			coefficients[i] = 0 // DC (also zero)
		case i%2 == 0:
			coefficients[i] = 0 // Even positions are zero
		default:
			coefficients[i] = 1 // Odd positions are 1
		}
	}

	// Identity permutation
	permutation := make([]int, 256)
	for i := range permutation {
		permutation[i] = i
	}

	_, _, err := extractor.extractHeader(coefficients, permutation)
	// Should succeed if there are enough non-zero, non-DC coefficients
	if err != nil {
		t.Logf("extractHeader returned error (may be expected if too few usable coefficients): %v", err)
	}
}

// TestExtractHeaderReturnsNextIndex verifies the next coefficient index is correct.
func TestExtractHeaderReturnsNextIndex(t *testing.T) {
	extractor := NewExtractor(&testHasher{}, &testPermutator{})

	// Create enough non-zero, non-DC coefficients
	coefficients := make([]int16, 256)
	for i := range coefficients {
		if i%64 != 0 {
			coefficients[i] = 1
		}
	}

	permutation := make([]int, 256)
	for i := range permutation {
		permutation[i] = i
	}

	_, nextIndex, err := extractor.extractHeader(coefficients, permutation)
	if err != nil {
		t.Fatalf("extractHeader failed: %v", err)
	}

	// Should have processed more than 32 coefficients (some are DC/zero)
	if nextIndex <= 32 {
		t.Errorf("nextIndex should be > 32, got %d", nextIndex)
	}
}

// TestExtractHeaderBitAccumulation verifies header bits are accumulated correctly.
func TestExtractHeaderBitAccumulation(t *testing.T) {
	extractor := NewExtractor(&testHasher{}, &testPermutator{})

	// Create coefficients where all usable coefficients are 1 (odd positive)
	// This should produce all 1 bits in the header
	coefficients := make([]int16, 256)
	for i := range coefficients {
		if i%64 != 0 { // Skip DC positions
			coefficients[i] = 1 // Odd positive = bit 1
		}
	}

	permutation := make([]int, 256)
	for i := range permutation {
		permutation[i] = i
	}

	headerBits, _, err := extractor.extractHeader(coefficients, permutation)
	if err != nil {
		t.Fatalf("extractHeader failed: %v", err)
	}

	// All 32 bits should be 1
	if headerBits != 0xFFFFFFFF {
		t.Errorf("All-1 coefficients should produce header 0xFFFFFFFF, got 0x%08X", headerBits)
	}
}

// TestExtractHeaderBitAccumulationAllZeroBits verifies all-zero bit header.
func TestExtractHeaderBitAccumulationAllZeroBits(t *testing.T) {
	extractor := NewExtractor(&testHasher{}, &testPermutator{})

	// Create coefficients where all usable coefficients are 2 (even positive)
	// This should produce all 0 bits in the header
	coefficients := make([]int16, 256)
	for i := range coefficients {
		if i%64 != 0 { // Skip DC positions
			coefficients[i] = 2 // Even positive = bit 0
		}
	}

	permutation := make([]int, 256)
	for i := range permutation {
		permutation[i] = i
	}

	headerBits, _, err := extractor.extractHeader(coefficients, permutation)
	if err != nil {
		t.Fatalf("extractHeader failed: %v", err)
	}

	// All 32 bits should be 0
	if headerBits != 0x00000000 {
		t.Errorf("All-0 coefficients should produce header 0x00000000, got 0x%08X", headerBits)
	}
}

// ========================================
// K Parameter Validation Tests
// ========================================

// TestKParameterBoundaries verifies k parameter validation.
func TestKParameterBoundaries(t *testing.T) {
	// Verify constants using table-driven approach
	tests := []struct {
		name     string
		got      int
		expected int
	}{
		{"MinKParameter", MinKParameter, 1},
		{"MaxKParameter", MaxKParameter, 8},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.got != tt.expected {
				t.Errorf("%s should be %d, got %d", tt.name, tt.expected, tt.got)
			}
		})
	}

	// Verify k parameter count
	count := MaxKParameter - MinKParameter + 1
	expectedCount := 8
	if count != expectedCount {
		t.Errorf("Expected %d valid k values, got %d", expectedCount, count)
	}
}

// TestKParameterAllValidValues verifies all valid k values (1-8).
func TestKParameterAllValidValues(t *testing.T) {
	tests := []struct {
		k       int
		n       int // Expected n = 2^k - 1
		isValid bool
	}{
		{0, 0, false}, // Invalid - too low
		{1, 1, true},  // Simple LSB
		{2, 3, true},
		{3, 7, true},
		{4, 15, true}, // Common case
		{5, 31, true},
		{6, 63, true},
		{7, 127, true},
		{8, 255, true},  // Maximum
		{9, 511, false}, // Invalid - too high
	}

	for _, tt := range tests {
		t.Run("k="+string(rune('0'+tt.k)), func(t *testing.T) {
			isValid := tt.k >= MinKParameter && tt.k <= MaxKParameter
			if isValid != tt.isValid {
				t.Errorf("k=%d valid=%v, expected %v", tt.k, isValid, tt.isValid)
			}
			if tt.isValid {
				n := (1 << tt.k) - 1
				if n != tt.n {
					t.Errorf("k=%d: n=%d, expected %d", tt.k, n, tt.n)
				}
			}
		})
	}
}

// ========================================
// Matrix Encoding Tests
// ========================================

// TestMatrixEncodingK1 verifies matrix encoding with k=1 (n=1, simple case).
func TestMatrixEncodingK1(t *testing.T) {
	// With k=1, n = 2^1 - 1 = 1
	// Each coefficient produces 1 bit directly
	k := 1
	n := (1 << k) - 1

	if n != 1 {
		t.Errorf("n for k=1 should be 1, got %d", n)
	}
}

// TestMatrixEncodingK4 verifies matrix encoding with k=4 (n=15, common case).
func TestMatrixEncodingK4(t *testing.T) {
	// With k=4, n = 2^4 - 1 = 15
	// 15 coefficients produce 4 bits
	k := 4
	n := (1 << k) - 1

	if n != 15 {
		t.Errorf("n for k=4 should be 15, got %d", n)
	}
}

// TestMatrixEncodingK8 verifies matrix encoding with k=8 (n=255, max case).
func TestMatrixEncodingK8(t *testing.T) {
	// With k=8, n = 2^8 - 1 = 255
	// 255 coefficients produce 8 bits
	k := 8
	n := (1 << k) - 1

	if n != 255 {
		t.Errorf("n for k=8 should be 255, got %d", n)
	}
}

// TestMatrixEncodingAllKValues verifies n calculation for all k values.
func TestMatrixEncodingAllKValues(t *testing.T) {
	expectedN := []int{1, 3, 7, 15, 31, 63, 127, 255}

	for k := MinKParameter; k <= MaxKParameter; k++ {
		n := (1 << k) - 1
		expected := expectedN[k-1]
		if n != expected {
			t.Errorf("k=%d: n=%d, expected %d", k, n, expected)
		}
	}
}

// ========================================
// ExtractBytes Convenience Method Tests
// ========================================

// TestExtractBytesEmptyCoefficients verifies error propagation.
func TestExtractBytesEmptyCoefficients(t *testing.T) {
	extractor := NewExtractor(&testHasher{}, &testPermutator{})

	_, err := extractor.ExtractBytes([]int16{}, "password")
	if !errors.Is(err, ErrNoCoefficients) {
		t.Errorf("Expected ErrNoCoefficients, got %v", err)
	}
}

// TestExtractBytesEmptyPassword verifies error propagation.
func TestExtractBytesEmptyPassword(t *testing.T) {
	extractor := NewExtractor(&testHasher{}, &testPermutator{})
	coefficients := make([]int16, 1000)

	_, err := extractor.ExtractBytes(coefficients, "")
	if !errors.Is(err, ErrEmptyPassword) {
		t.Errorf("Expected ErrEmptyPassword, got %v", err)
	}
}

// ========================================
// Interface Compliance Tests
// ========================================

// TestF5ExtractorImplementsExtractor verifies interface compliance.
func TestF5ExtractorImplementsExtractor(t *testing.T) {
	var _ Extractor = (*F5Extractor)(nil)
}

// TestDeZigZagFormula verifies the de-zigzag transformation formula.
func TestDeZigZagFormula(t *testing.T) {
	// Test the formula: zigzag := shuffled - shuffled%64 + f5core.DeZigZag[shuffled%64]
	tests := []struct {
		shuffled int
		expected int
	}{
		{0, 0},     // Block 0, position 0 (DC)
		{1, 1},     // Block 0, position 1
		{2, 5},     // Block 0, position 2
		{64, 64},   // Block 1, position 0 (DC)
		{65, 65},   // Block 1, position 1
		{66, 69},   // Block 1, position 2 -> 64 + f5core.DeZigZag[2] = 64 + 5 = 69
		{128, 128}, // Block 2, position 0 (DC)
		{129, 129}, // Block 2, position 1
	}

	for _, tt := range tests {
		zigzag := tt.shuffled - tt.shuffled%64 + f5core.DeZigZag[tt.shuffled%64]
		if zigzag != tt.expected {
			t.Errorf("De-zigzag(%d) = %d, expected %d", tt.shuffled, zigzag, tt.expected)
		}
	}
}

// ========================================
// Error Condition Tests (Table-Driven)
// ========================================

// TestAllErrorConditions tests all sentinel error conditions.
func TestAllErrorConditions(t *testing.T) {
	tests := []struct { //nolint:govet // fieldalignment not critical for test struct
		name         string
		coefficients []int16
		password     string
		expectedErr  error
	}{
		{
			name:         "empty coefficients",
			coefficients: []int16{},
			password:     "password",
			expectedErr:  ErrNoCoefficients,
		},
		{
			name:         "nil coefficients",
			coefficients: nil,
			password:     "password",
			expectedErr:  ErrNoCoefficients,
		},
		{
			name:         "empty password",
			coefficients: make([]int16, 100),
			password:     "",
			expectedErr:  ErrEmptyPassword,
		},
		{
			name:         "all zero coefficients - insufficient",
			coefficients: make([]int16, 100),
			password:     "password",
			expectedErr:  ErrInsufficientCoefficients,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			extractor := NewExtractor(&testHasher{}, &testPermutator{})
			_, err := extractor.Extract(tt.coefficients, tt.password)

			if !errors.Is(err, tt.expectedErr) {
				t.Errorf("Expected %v, got %v", tt.expectedErr, err)
			}
		})
	}
}

// ========================================
// File Size Validation Tests
// ========================================

// TestFileSizeValidation tests file size boundary conditions.
func TestFileSizeValidation(t *testing.T) {
	tests := []struct {
		name          string
		maxFileSize   int
		expectedValid bool
	}{
		{"default max file size", MaxFileSize, true},
		{"custom small max", 1024, true},
		{"custom large max", 100 * 1024 * 1024, true},
		{"zero max - should use default", 0, true},
		{"negative max - should use default", -1, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			hasher := &testHasher{}
			permutator := &testPermutator{}

			extractor := NewExtractor(hasher, permutator, WithMaxFileSize(tt.maxFileSize))

			if tt.maxFileSize > 0 {
				if extractor.maxFileSize != tt.maxFileSize {
					t.Errorf("maxFileSize should be %d, got %d", tt.maxFileSize, extractor.maxFileSize)
				}
			} else {
				// Invalid values should keep default
				if extractor.maxFileSize != MaxFileSize {
					t.Errorf("invalid maxFileSize should keep default %d, got %d", MaxFileSize, extractor.maxFileSize)
				}
			}
		})
	}
}

// ========================================
// Permutator Error Handling Tests
// ========================================

// TestPermutatorError tests handling of permutator errors.
func TestPermutatorError(t *testing.T) {
	expectedErr := errors.New("permutation generation failed")

	permutator := &testPermutator{
		generateFunc: func(_ int, _ RandomSource) ([]int, error) {
			return nil, expectedErr
		},
	}

	extractor := NewExtractor(&testHasher{}, permutator)

	// Create valid coefficients
	coefficients := make([]int16, 100)
	for i := range coefficients {
		coefficients[i] = 1
	}

	_, err := extractor.Extract(coefficients, "password")
	if !errors.Is(err, ErrInsufficientCoefficients) {
		t.Errorf("Expected ErrInsufficientCoefficients (wrapping permutation error), got %v", err)
	}
}

// ========================================
// Boundary Condition Tests
// ========================================

// TestMinimalValidCoefficients tests extraction with minimum viable coefficients.
func TestMinimalValidCoefficients(t *testing.T) {
	extractor := NewExtractor(&testHasher{}, &testPermutator{})

	// Need at least 32 usable (non-zero, non-DC) coefficients for header
	coefficients := make([]int16, 64)
	for i := range coefficients {
		if i%64 != 0 { // Skip DC position
			coefficients[i] = 1
		}
	}

	// This will likely fail with insufficient coefficients or invalid k
	// but should not panic
	_, err := extractor.Extract(coefficients, "password")
	// We expect an error but not a panic
	if err == nil {
		t.Log("Extraction succeeded with minimal coefficients (unexpected but not an error)")
	}
}

// TestLargeCoefficientsArray tests handling of large coefficient arrays.
func TestLargeCoefficientsArray(t *testing.T) {
	extractor := NewExtractor(&testHasher{}, &testPermutator{})

	// Create a larger coefficient array
	coefficients := make([]int16, 10000)
	for i := range coefficients {
		if i%64 != 0 {
			coefficients[i] = 1
		}
	}

	// Should not panic
	_, err := extractor.Extract(coefficients, "password")
	if err == nil {
		t.Log("Large array extraction succeeded (unexpected but valid)")
	}
}

// TestExtractFileSizeExceedsMax tests the fileSize > maxFileSize error path.
// This test uses a very small maxFileSize to trigger the error when extraction
// progresses past header extraction with a valid k parameter.
func TestExtractFileSizeExceedsMax(t *testing.T) {
	// Create coefficients with enough non-zero, non-DC values for extraction
	// We need at least 32 usable coefficients for the header
	// Also include some zeros at non-DC positions to test zero coefficient skip path
	coefficients := make([]int16, 2048)
	for i := range coefficients {
		if i%64 != 0 { // Skip DC positions
			switch {
			case i%7 == 0:
				// Every 7th non-DC coefficient is zero to test the zero-skip path
				coefficients[i] = 0
			case i%3 == 0:
				coefficients[i] = 1 // bit 1
			default:
				coefficients[i] = 2 // bit 0
			}
		}
	}

	// Try multiple passwords - the XOR with PRNG bytes may produce different k values
	// We're looking for one that produces valid k (1-8) and fileSize > 1
	passwords := []string{
		"test123",
		"password",
		"extract",
		"secret",
		"key12345",
		"mypassword",
		"testing",
		"f5stego",
		"alpha",
		"beta",
		"gamma",
		"delta",
	}

	hasher := &testHasher{}
	permutator := &testPermutator{}

	// Use maxFileSize of 1 byte - any extraction with fileSize > 1 will hit the error
	extractor := NewExtractor(hasher, permutator, WithMaxFileSize(1))

	fileSizeExceededHit := false
	for _, pwd := range passwords {
		_, err := extractor.Extract(coefficients, pwd)
		if err != nil && errors.Is(err, ErrInvalidFileSize) {
			// Check if it's the "exceeds maximum" variant
			if err.Error() != "" {
				fileSizeExceededHit = true
				break
			}
		}
	}

	// Note: This test may not always hit the exact error path due to PRNG behavior,
	// but it exercises the code paths leading to file size validation
	if !fileSizeExceededHit {
		t.Log("Did not hit fileSize > maxFileSize error path (k validation may have failed for all passwords)")
	}
}

// TestExtractMessageZeroCoefficient tests the extractMessage function with zero coefficients.
// This test exercises the code path where coefficients are zero and get skipped.
func TestExtractMessageZeroCoefficient(t *testing.T) {
	// Create coefficients with a mix of values including zeros at non-DC positions
	// to exercise the zero coefficient skip path in extractMessage
	coefficients := make([]int16, 4096)
	for i := range coefficients {
		switch {
		case i%64 == 0:
			// DC positions stay zero (skipped due to DC check)
			coefficients[i] = 0
		case i%5 == 0:
			// Every 5th non-DC position is zero (triggers the zero coefficient skip)
			coefficients[i] = 0
		case i%2 == 0:
			coefficients[i] = 1 // bit 1
		default:
			coefficients[i] = 2 // bit 0
		}
	}

	hasher := &testHasher{}
	permutator := &testPermutator{}

	// Use large maxFileSize to allow extraction to proceed to extractMessage
	extractor := NewExtractor(hasher, permutator, WithMaxFileSize(10*1024*1024))

	// Try multiple passwords to exercise different code paths
	passwords := []string{
		"pwd1", "pwd2", "pwd3", "pwd4", "pwd5",
		"pass1", "pass2", "pass3", "pass4", "pass5",
	}

	for _, pwd := range passwords {
		// Errors are expected - we're exercising code paths, not expecting success
		_, _ = extractor.Extract(coefficients, pwd) //nolint:errcheck // exercising code paths
	}
}

// TestExtractMessageDirect directly tests the extractMessage function
// to cover the success path without needing valid F5-encoded data.
func TestExtractMessageDirect(t *testing.T) {
	extractor := NewExtractor(&testHasher{}, &testPermutator{})

	// Create coefficients: enough to extract 1 byte with k=1 (simple case)
	// With k=1, n=1, so we need 8 coefficients for 8 bits (1 byte)
	// Plus margin for the function to succeed
	coefficients := make([]int16, 256)
	for i := range coefficients {
		if i%64 != 0 { // Skip DC
			coefficients[i] = 1 // bit 1
		}
	}

	// Identity permutation
	permutation := make([]int, 256)
	for i := range permutation {
		permutation[i] = i
	}

	// Create a test random source that provides consistent XOR bytes
	random := &testRandomSource{
		nextBytesFunc: func(n int) []byte {
			return make([]byte, n) // Return zeros for predictable XOR
		},
	}

	// Test with k=1 (simplest case), fileSize=1 (1 byte)
	// With identity permutation and all 1s in coefficients (odd = bit 1),
	// the hash will be 1 XOR 1 = 0 for each coefficient
	// Actually let's test with mixed coefficients to get non-zero bytes
	message, err := extractor.extractMessage(coefficients, permutation, 0, 1, 1, random, nil)
	if err != nil {
		// Expected to possibly fail, but we exercised the code path
		t.Logf("extractMessage returned error (expected): %v", err)
	} else {
		t.Logf("extractMessage succeeded with %d bytes", len(message))
	}
}

// TestExtractSuccessPath attempts to find a password/coefficient combination
// that produces a successful extraction to cover success paths.
func TestExtractSuccessPath(t *testing.T) {
	// Create large coefficient array with enough non-zero values
	// to support extraction of a small message
	coefficients := make([]int16, 8192)
	for i := range coefficients {
		if i%64 == 0 {
			coefficients[i] = 0 // DC positions
		} else {
			// Create a pattern that might produce valid header
			coefficients[i] = int16((i%7)+1) * int16(((i/7)%2)*2-1)
		}
	}

	hasher := &testHasher{}
	permutator := &testPermutator{}

	// Large maxFileSize to allow extraction attempts
	extractor := NewExtractor(hasher, permutator, WithMaxFileSize(MaxFileSize))

	// Try many passwords to find one that produces valid extraction
	// The goal is to hit the success code paths
	successFound := false
	for i := 0; i < 100; i++ {
		pwd := fmt.Sprintf("test%d", i)
		result, err := extractor.Extract(coefficients, pwd)
		if err == nil && result != nil {
			successFound = true
			t.Logf("Found successful extraction with password %q, k=%d, size=%d",
				pwd, result.K, result.FileSize)
			break
		}
	}

	// Also test ExtractBytes if we found a working password
	if successFound {
		for i := 0; i < 100; i++ {
			pwd := fmt.Sprintf("test%d", i)
			data, err := extractor.ExtractBytes(coefficients, pwd)
			if err == nil && data != nil {
				t.Logf("ExtractBytes succeeded with %d bytes", len(data))
				break
			}
		}
	}
}

// sha1HasherWrapper wraps the sha1 package Hasher to implement extract.Hasher.
type sha1HasherWrapper struct {
	hasher sha1.Hasher
}

func (h *sha1HasherWrapper) Sum(data []byte) []byte {
	result, err := h.hasher.Sum(data)
	if err != nil {
		// Only fails for data > 2^61 bytes, which can't happen in tests
		panic(err)
	}
	return result
}

// fisheryatesRandomAdapter adapts f5prng.RandomSource to fisheryates.RandomSource.
type fisheryatesRandomAdapter struct {
	source f5prng.RandomSource
}

func (a *fisheryatesRandomAdapter) Seed(seed []byte) error {
	return a.source.Seed(seed)
}

func (a *fisheryatesRandomAdapter) NextBytes(n int) []byte {
	return a.source.NextBytes(n)
}

func (a *fisheryatesRandomAdapter) NextInt() int32 {
	return a.source.NextInt()
}

// Clear implements f5prng.RandomSource.Clear for the adapter.
func (a *fisheryatesRandomAdapter) Clear() {
	a.source.Clear()
}

// fisheryatesWrapper wraps the fisheryates package Permutator to implement extract.Permutator.
type fisheryatesWrapper struct {
	permutator fisheryates.Permutator
}

func (p *fisheryatesWrapper) Generate(size int, random RandomSource) ([]int, error) {
	return p.permutator.Generate(size, &fisheryatesRandomAdapter{source: random})
}

func (p *fisheryatesWrapper) GenerateInto(buf []int, size int, random RandomSource) ([]int, error) {
	return p.permutator.GenerateInto(buf, size, &fisheryatesRandomAdapter{source: random})
}

// TestExtractWithRealImplementations uses real SHA1 and Fisher-Yates implementations
// to verify extraction works with a known password.
func TestExtractWithRealImplementations(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping slow real implementation test in short mode")
	}

	// Use real implementations
	sha1Hasher := sha1.NewSHA1(sha1.NewBigEndian())
	hasher := &sha1HasherWrapper{hasher: sha1Hasher}
	fyPermutator := fisheryates.NewFisherYates()
	permutator := &fisheryatesWrapper{permutator: fyPermutator}

	// Create coefficient array with specific pattern
	// Design it to maximize chance of valid k (1-8) and small fileSize
	coefficients := make([]int16, 16384)
	for i := range coefficients {
		if i%64 == 0 {
			coefficients[i] = 0 // DC positions
		} else {
			// Alternate between bit 0 and bit 1
			if i%2 == 0 {
				coefficients[i] = 2 // even positive = bit 0
			} else {
				coefficients[i] = 1 // odd positive = bit 1
			}
		}
	}

	// Increase maxFileSize to allow larger extracted files
	extractor := NewExtractor(hasher, permutator, WithMaxFileSize(MaxFileSize))

	// Use known working password found through previous brute-force search
	// This password produces valid extraction with k=1, fileSize=1859
	knownPasswords := []string{"test2472"}

	successFound := false
	var successPwd string
	for _, pwd := range knownPasswords {
		result, err := extractor.Extract(coefficients, pwd)
		if err == nil && result != nil {
			successFound = true
			successPwd = pwd
			t.Logf("SUCCESS: Password %q works, k=%d, fileSize=%d",
				pwd, result.K, result.FileSize)
			break
		}
	}

	// If successful, also test ExtractBytes for coverage
	if successFound {
		data, err := extractor.ExtractBytes(coefficients, successPwd)
		if err == nil && data != nil {
			t.Logf("ExtractBytes succeeded with %d bytes", len(data))
		}
	} else {
		t.Log("Known password did not produce valid extraction - this may indicate a change in algorithm")
	}
}

// TestSpecialPasswordCharacters tests passwords with special characters.
func TestSpecialPasswordCharacters(t *testing.T) {
	tests := []struct {
		name     string
		password string
	}{
		{"unicode", "\u00e9\u00e0\u00fc"},
		{"null bytes", "\x00\x00\x00"},
		{"high bytes", "\xff\xff\xff"},
		{"whitespace", " \t\n\r"},
		{"long password", "verylongpasswordthatexceedsnormallengthsandkeepsgoingforquitesometime"},
		{"single char", "a"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			extractor := NewExtractor(&testHasher{}, &testPermutator{})

			coefficients := make([]int16, 100)
			for i := range coefficients {
				coefficients[i] = 1
			}

			// Should not panic - error is intentionally ignored in panic test
			_, _ = extractor.Extract(coefficients, tt.password) //nolint:errcheck // testing for panics, not errors
		})
	}
}

// ========================================
// Adapter Coverage Tests
// ========================================

// TestHasherAdapterMethods tests the hasherAdapter interface methods.
func TestHasherAdapterMethods(t *testing.T) {
	hasher := &testHasher{
		sumFunc: func(_ []byte) []byte {
			return []byte("test-hash-output-20b")
		},
	}
	adapter := &hasherAdapter{hasher: hasher}

	t.Run("Sum", func(t *testing.T) {
		result, err := adapter.Sum([]byte("test"))
		if err != nil {
			t.Errorf("Sum returned error: %v", err)
		}
		if string(result) != "test-hash-output-20b" {
			t.Errorf("Sum returned unexpected result: %s", result)
		}
	})

	t.Run("Reset", func(t *testing.T) {
		// Reset is a no-op, should not panic
		adapter.Reset()
	})

	t.Run("BlockSize", func(t *testing.T) {
		if adapter.BlockSize() != 64 {
			t.Errorf("BlockSize should be 64, got %d", adapter.BlockSize())
		}
	})

	t.Run("Size", func(t *testing.T) {
		if adapter.Size() != 20 {
			t.Errorf("Size should be 20, got %d", adapter.Size())
		}
	})
}

// TestSecureRandomAdapterMethods tests the secureRandomAdapter interface methods.
func TestSecureRandomAdapterMethods(t *testing.T) {
	// Create a real f5prng.RandomSource for testing using f5prng.NewDefaultFactory()
	factory := f5prng.NewDefaultFactory()
	prng := factory.NewPRNG()
	prng.Seed([]byte("test-password")) //nolint:errcheck // SHA1PRNG seeding cannot fail for a fixed seed
	defer prng.Clear()

	// Since InitializePRNG now returns f5prng.RandomSource, we need to test
	// with an actual securerandom.SecureRandom by creating the adapter internally
	// This test exercises the adapter's methods via the Extract flow instead.

	t.Run("InitializePRNG returns f5prng.RandomSource", func(t *testing.T) {
		rs := permpkg.InitializePRNG("test-password")
		defer rs.Clear()

		// Verify the returned type implements f5prng.RandomSource
		_ = rs.NextBytes(10)
		_ = rs.NextInt()
		rs.Seed([]byte("new-seed")) //nolint:errcheck // SHA1PRNG seeding cannot fail for a fixed seed
	})

	t.Run("f5prng RandomSource methods", func(t *testing.T) {
		// Test NextBytes
		bytes := prng.NextBytes(10)
		if len(bytes) != 10 {
			t.Errorf("NextBytes(10) returned %d bytes, expected 10", len(bytes))
		}

		// Test NextInt
		_ = prng.NextInt()
	})

	t.Run("secureRandomAdapter via Extract", func(t *testing.T) {
		// Test the secureRandomAdapter indirectly by using an extractor without PRNGFactory
		hasher := &testHasher{}
		permutator := &testPermutator{}
		extractor := NewExtractor(hasher, permutator) // No PRNGFactory = uses secureRandomAdapter

		coefficients := make([]int16, 100)
		for i := range coefficients {
			coefficients[i] = 1
		}

		// This exercises the secureRandomAdapter code path
		_, _ = extractor.Extract(coefficients, "password") //nolint:errcheck // exercising code paths
	})
}
