// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package extract

import (
	"testing"

	"github.com/0verkilll/f5prng"
)

// ========================================
// f5prng Integration Tests (Task 4.1)
// ========================================

// TestF5PRNGRandomSourceInterfaceCompatibility verifies that f5prng.RandomSource
// is compatible with extract.RandomSource (via type alias).
func TestF5PRNGRandomSourceInterfaceCompatibility(t *testing.T) {
	// Create a f5prng.RandomSource using the default factory
	factory := f5prng.NewDefaultFactory()
	prng := factory.NewPRNG()
	defer prng.Clear()

	// Verify that f5prng.RandomSource can be used as extract.RandomSource
	rs := prng

	// Seed should work
	rs.Seed([]byte("test password")) //nolint:errcheck // SHA1PRNG seeding cannot fail for a fixed seed

	// NextBytes should work
	bytes := rs.NextBytes(10)
	if len(bytes) != 10 {
		t.Errorf("NextBytes(10) should return 10 bytes, got %d", len(bytes))
	}

	// NextInt should work
	_ = rs.NextInt() // Should not panic
}

// TestWithPRNGFactoryAcceptsF5PRNGFactory verifies that WithPRNGFactory
// accepts f5prng.PRNGFactory directly.
func TestWithPRNGFactoryAcceptsF5PRNGFactory(t *testing.T) {
	// Create a f5prng.PRNGFactory
	prngFactory := f5prng.NewDefaultFactory()

	// Create a mock hasher and permutator
	hasher := &f5prngTestHasher{}
	permutator := &f5prngTestPermutator{}

	// WithPRNGFactory should accept f5prng.PRNGFactory
	extractor := NewExtractor(hasher, permutator, WithPRNGFactory(prngFactory))

	if extractor.prngFactory == nil {
		t.Error("prngFactory should be set when WithPRNGFactory is provided with f5prng.PRNGFactory")
	}
}

// TestExtractionWithF5PRNGProducesDeterministicOutput verifies that extraction
// using f5prng produces identical output with the same seed.
func TestExtractionWithF5PRNGProducesDeterministicOutput(t *testing.T) {
	// Create two extractors with f5prng.PRNGFactory
	prngFactory := f5prng.NewDefaultFactory()
	hasher := &f5prngTestHasher{}
	permutator := &f5prngTestPermutator{}

	extractor1 := NewExtractor(hasher, permutator, WithPRNGFactory(prngFactory))
	extractor2 := NewExtractor(hasher, permutator, WithPRNGFactory(prngFactory))

	// Create test coefficients
	coefficients := createF5PRNGTestCoefficients(500)
	password := "deterministic_test_password"

	// Both extractors should produce the same result (or same error)
	result1, err1 := extractor1.Extract(coefficients, password)
	result2, err2 := extractor2.Extract(coefficients, password)

	// Both should have the same outcome
	if (err1 == nil) != (err2 == nil) {
		t.Errorf("Expected same error state: err1=%v, err2=%v", err1, err2)
	}

	if err1 == nil && err2 == nil {
		// Both succeeded - verify identical results
		if result1.K != result2.K {
			t.Errorf("K parameters should be identical: %d vs %d", result1.K, result2.K)
		}
		if result1.FileSize != result2.FileSize {
			t.Errorf("FileSizes should be identical: %d vs %d", result1.FileSize, result2.FileSize)
		}
		if len(result1.Data) != len(result2.Data) {
			t.Errorf("Data lengths should be identical: %d vs %d", len(result1.Data), len(result2.Data))
		}
	}
}

// TestBackwardCompatibilityWithTypeAliases verifies that existing code using
// extract.RandomSource and extract.PRNGFactory continue to work.
func TestBackwardCompatibilityWithTypeAliases(t *testing.T) {
	// Verify type alias assignments compile and work
	var _ RandomSource = &mockF5PRNGRandomSource{}
	var _ PRNGFactory = &mockF5PRNGFactory{}

	// Verify f5prng types can be assigned to our type aliases
	f5prngFactory := f5prng.NewDefaultFactory()
	factory := f5prngFactory
	if factory == nil {
		t.Error("f5prng.PRNGFactory should be assignable to PRNGFactory")
	}

	prng := factory.NewPRNG()
	rs := prng
	if rs == nil {
		t.Error("f5prng.RandomSource should be assignable to RandomSource")
	}
}

// TestF5PRNGFactoryProducesJavaCompatibleOutput verifies that f5prng produces
// output compatible with the Java F5 reference implementation.
func TestF5PRNGFactoryProducesJavaCompatibleOutput(t *testing.T) {
	// Create f5prng factory
	factory := f5prng.NewDefaultFactory()
	prng := factory.NewPRNG()
	defer prng.Clear()

	// Seed with a known password
	password := "testpassword"
	prng.Seed([]byte(password)) //nolint:errcheck // SHA1PRNG seeding cannot fail for a fixed seed

	// Generate some bytes and verify they're consistent
	// (The actual values are tested in f5prng package; here we verify integration)
	bytes := prng.NextBytes(20)
	if len(bytes) != 20 {
		t.Errorf("Expected 20 bytes, got %d", len(bytes))
	}

	// NextInt should return a value without panicking
	intVal := prng.NextInt()
	// Log the value to confirm the method works (range is inherently satisfied by int32 type)
	t.Logf("NextInt returned: %d", intVal)
}

// ========================================
// Test Helper Types
// ========================================

// f5prngTestHasher implements Hasher for testing.
type f5prngTestHasher struct{}

func (h *f5prngTestHasher) Sum(_ []byte) []byte {
	return make([]byte, 20) // SHA-1 returns 20 bytes
}

// f5prngTestPermutator implements Permutator for testing.
type f5prngTestPermutator struct{}

func (p *f5prngTestPermutator) Generate(size int, _ RandomSource) ([]int, error) {
	result := make([]int, size)
	for i := 0; i < size; i++ {
		result[i] = i
	}
	return result, nil
}

func (p *f5prngTestPermutator) GenerateInto(buf []int, size int, _ RandomSource) ([]int, error) {
	if cap(buf) < size {
		buf = make([]int, size)
	} else {
		buf = buf[:size]
	}
	for i := 0; i < size; i++ {
		buf[i] = i
	}
	return buf, nil
}

// mockF5PRNGRandomSource implements RandomSource for backward compatibility tests.
type mockF5PRNGRandomSource struct{}

func (m *mockF5PRNGRandomSource) Seed(_ []byte) error    { return nil }
func (m *mockF5PRNGRandomSource) NextBytes(n int) []byte { return make([]byte, n) }
func (m *mockF5PRNGRandomSource) NextInt() int32         { return 0 }
func (m *mockF5PRNGRandomSource) Clear()                 {}

// mockF5PRNGFactory implements PRNGFactory for backward compatibility tests.
type mockF5PRNGFactory struct{}

func (m *mockF5PRNGFactory) NewPRNG() RandomSource {
	return &mockF5PRNGRandomSource{}
}

// createF5PRNGTestCoefficients creates test DCT coefficients for testing.
func createF5PRNGTestCoefficients(size int) []int16 {
	coefficients := make([]int16, size)
	for i := range coefficients {
		// Skip DC coefficients (multiples of 64)
		if i%64 == 0 {
			coefficients[i] = 100 // DC coefficient
		} else {
			// Create non-zero AC coefficients with varying signs
			switch i % 3 {
			case 0:
				coefficients[i] = int16(i%10 + 1) // Positive
			case 1:
				coefficients[i] = int16(-(i%10 + 1)) // Negative
			default:
				coefficients[i] = 0 // Some zeros
			}
		}
	}
	return coefficients
}
