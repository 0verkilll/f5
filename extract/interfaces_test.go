// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package extract

import (
	"testing"
)

// ========================================
// Mock Implementations for Interface Tests
// ========================================

// mockHasher implements Hasher for testing interface contracts.
type mockHasher struct{}

func (m *mockHasher) Sum(_ []byte) []byte {
	return make([]byte, 20) // SHA-1 returns 20 bytes
}

// mockRandomSource implements RandomSource for testing interface contracts.
// Note: RandomSource is now a type alias to f5prng.RandomSource, which requires Clear().
type mockRandomSource struct{}

func (m *mockRandomSource) Seed(_ []byte) error { return nil }

func (m *mockRandomSource) NextBytes(n int) []byte {
	return make([]byte, n)
}

func (m *mockRandomSource) NextInt() int32 {
	return 0
}

// Clear implements f5prng.RandomSource.Clear for testing.
func (m *mockRandomSource) Clear() {
	// No-op for testing
}

// mockPermutator implements Permutator for testing interface contracts.
type mockPermutator struct{}

func (m *mockPermutator) Generate(size int, _ RandomSource) ([]int, error) {
	result := make([]int, size)
	for i := 0; i < size; i++ {
		result[i] = i
	}
	return result, nil
}

func (m *mockPermutator) GenerateInto(buf []int, size int, _ RandomSource) ([]int, error) {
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

// mockExtractor implements Extractor for testing interface contracts.
type mockExtractor struct{}

func (m *mockExtractor) Extract(_ []int16, _ string) (*ExtractionResult, error) {
	return &ExtractionResult{
		Data:     []byte("test"),
		K:        1,
		FileSize: 4,
	}, nil
}

// ========================================
// Interface Contract Tests
// ========================================

// TestHasherInterfaceContract verifies that Hasher interface methods are callable.
func TestHasherInterfaceContract(t *testing.T) {
	var h Hasher = &mockHasher{}

	// Test Sum method
	result := h.Sum([]byte("test"))
	if result == nil {
		t.Error("Sum should return non-nil result")
	}
	if len(result) != 20 {
		t.Errorf("Sum should return 20 bytes for SHA-1, got %d", len(result))
	}
}

// TestRandomSourceInterfaceContract verifies that RandomSource interface methods are callable.
func TestRandomSourceInterfaceContract(t *testing.T) {
	var rs RandomSource = &mockRandomSource{}

	// Test Seed method - should not panic
	rs.Seed([]byte("test seed")) //nolint:errcheck // SHA1PRNG seeding cannot fail for a fixed seed

	// Test NextBytes method
	bytes := rs.NextBytes(10)
	if len(bytes) != 10 {
		t.Errorf("NextBytes(10) should return 10 bytes, got %d", len(bytes))
	}

	// Test NextInt method
	_ = rs.NextInt() // Should not panic

	// Test Clear method - should not panic
	rs.Clear()
}

// TestPermutatorInterfaceContract verifies that Permutator interface methods are callable.
func TestPermutatorInterfaceContract(t *testing.T) {
	var p Permutator = &mockPermutator{}
	rs := &mockRandomSource{}

	// Test Generate method
	result, err := p.Generate(5, rs)
	if err != nil {
		t.Errorf("Generate should not return error: %v", err)
	}
	if len(result) != 5 {
		t.Errorf("Generate(5) should return 5 elements, got %d", len(result))
	}

	// Test GenerateInto method
	buf := make([]int, 10)
	result, err = p.GenerateInto(buf, 5, rs)
	if err != nil {
		t.Errorf("GenerateInto should not return error: %v", err)
	}
	if len(result) != 5 {
		t.Errorf("GenerateInto(5) should return 5 elements, got %d", len(result))
	}
}

// TestExtractorInterfaceContract verifies that Extractor interface methods are callable.
func TestExtractorInterfaceContract(t *testing.T) {
	var e Extractor = &mockExtractor{}

	// Test Extract method
	result, err := e.Extract([]int16{1, 2, 3}, "password")
	if err != nil {
		t.Errorf("Extract should not return error: %v", err)
	}
	if result == nil {
		t.Fatal("Extract should return non-nil result")
	}
	if result.K != 1 {
		t.Errorf("Extract should return K=1, got %d", result.K)
	}
	if result.FileSize != 4 {
		t.Errorf("Extract should return FileSize=4, got %d", result.FileSize)
	}
	if string(result.Data) != "test" {
		t.Errorf("Extract should return Data='test', got '%s'", string(result.Data))
	}
}

// TestF5ExtractorImplementsExtractor verifies interface compliance.
func TestF5ExtractorImplementsExtractorInterface(t *testing.T) {
	var _ Extractor = (*F5Extractor)(nil)
}
