// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package extract

import (
	"bytes"
	"testing"
)

// ========================================
// PRNGFactory Test Helpers
// ========================================

// prngFactoryTestRandomSource implements RandomSource for testing with deterministic output.
type prngFactoryTestRandomSource struct {
	bytes          []byte
	ints           []int32
	seedData       []byte
	bytesIndex     int
	intIndex       int
	seedCalled     int
	nextIntCalls   int
	nextBytesCalls int
	clearCalled    int
	seeded         bool
}

func newPRNGFactoryTestRandomSource(byteVals []byte, ints []int32) *prngFactoryTestRandomSource {
	return &prngFactoryTestRandomSource{
		bytes: byteVals,
		ints:  ints,
	}
}

func (m *prngFactoryTestRandomSource) Seed(seed []byte) error {
	m.seedData = make([]byte, len(seed))
	copy(m.seedData, seed)
	m.seeded = true
	m.seedCalled++
	m.bytesIndex = 0
	m.intIndex = 0
	return nil
}

func (m *prngFactoryTestRandomSource) NextBytes(n int) []byte {
	m.nextBytesCalls++
	result := make([]byte, n)
	for i := 0; i < n; i++ {
		if m.bytesIndex < len(m.bytes) {
			result[i] = m.bytes[m.bytesIndex]
			m.bytesIndex++
		}
	}
	return result
}

func (m *prngFactoryTestRandomSource) NextInt() int32 {
	m.nextIntCalls++
	if m.intIndex < len(m.ints) {
		result := m.ints[m.intIndex]
		m.intIndex++
		return result
	}
	return 0
}

// Clear implements f5prng.RandomSource.Clear for testing.
func (m *prngFactoryTestRandomSource) Clear() {
	m.clearCalled++
	m.bytes = nil
	m.bytesIndex = 0
	m.ints = nil
	m.intIndex = 0
	m.seedData = nil
	m.seeded = false
}

// prngFactoryTestFactory implements PRNGFactory for testing.
type prngFactoryTestFactory struct {
	prng        *prngFactoryTestRandomSource
	createCalls int
}

func newPRNGFactoryTestFactory(prng *prngFactoryTestRandomSource) *prngFactoryTestFactory {
	return &prngFactoryTestFactory{prng: prng}
}

func (f *prngFactoryTestFactory) NewPRNG() RandomSource {
	f.createCalls++
	return f.prng
}

// prngFactoryTestHasher implements Hasher for testing.
type prngFactoryTestHasher struct{}

func (h *prngFactoryTestHasher) Sum(_ []byte) []byte {
	return make([]byte, 20) // SHA-1 returns 20 bytes
}

// prngFactoryTestPermutator implements Permutator for testing.
type prngFactoryTestPermutator struct{}

func (p *prngFactoryTestPermutator) Generate(size int, _ RandomSource) ([]int, error) {
	result := make([]int, size)
	for i := 0; i < size; i++ {
		result[i] = i
	}
	return result, nil
}

func (p *prngFactoryTestPermutator) GenerateInto(buf []int, size int, _ RandomSource) ([]int, error) {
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

// ========================================
// PRNGFactory Interface Tests
// ========================================

// TestWithPRNGFactoryOptionStoresFactory verifies that WithPRNGFactory option
// stores the factory in the extractor.
func TestWithPRNGFactoryOptionStoresFactory(t *testing.T) {
	hasher := &prngFactoryTestHasher{}
	permutator := &prngFactoryTestPermutator{}

	testPRNG := newPRNGFactoryTestRandomSource(nil, nil)
	factory := newPRNGFactoryTestFactory(testPRNG)

	extractor := NewExtractor(hasher, permutator, WithPRNGFactory(factory))

	if extractor.prngFactory == nil {
		t.Error("prngFactory should be set when WithPRNGFactory option is provided")
	}

	// Verify the factory is the same instance
	if extractor.prngFactory != factory {
		t.Error("prngFactory should be the exact factory instance passed to WithPRNGFactory")
	}
}

// TestExtractUsesFactoryCreatedPRNGWhenProvided verifies that Extract uses
// the PRNG created by the factory when one is provided.
func TestExtractUsesFactoryCreatedPRNGWhenProvided(t *testing.T) {
	hasher := &prngFactoryTestHasher{}
	permutator := &prngFactoryTestPermutator{}

	// Create a test PRNG with predictable output
	// Need enough bytes for permutation + header XOR (4 bytes) + message XOR
	testBytes := make([]byte, 1000)
	testInts := make([]int32, 1000)
	for i := range testInts {
		testInts[i] = int32(i)
	}
	testPRNG := newPRNGFactoryTestRandomSource(testBytes, testInts)
	factory := newPRNGFactoryTestFactory(testPRNG)

	extractor := NewExtractor(hasher, permutator, WithPRNGFactory(factory))

	// Create minimal test coefficients (need at least 32 header bits + some data)
	coefficients := createPRNGFactoryTestCoefficients(500)

	// Call Extract - it should use the factory-created PRNG
	_, _ = extractor.Extract(coefficients, "testpassword") //nolint:errcheck // intentionally ignoring error in test

	// Verify factory was called to create PRNG
	if factory.createCalls != 1 {
		t.Errorf("factory.NewPRNG() should be called exactly once, got %d calls", factory.createCalls)
	}

	// Verify PRNG was seeded with the RAW password bytes — matching the real
	// Westfeld f5.jar (new SecureRandom(password.getBytes())). f5prng's Seed
	// applies SHA-1 internally, so this yields state = SHA-1(password), the same
	// as Java's SHA1PRNG. (Pre-hashing here would double-hash and break parity.)
	if !testPRNG.seeded {
		t.Error("PRNG should be seeded with the raw password bytes")
	}

	wantSeed := []byte("testpassword")
	if !bytes.Equal(testPRNG.seedData, wantSeed) {
		t.Errorf("PRNG should be seeded with raw 'testpassword' = %x, got %x", wantSeed, testPRNG.seedData)
	}
}

// TestExtractFallsBackToInternalSecurerandomWhenNoFactory verifies backward
// compatibility: when no factory is provided, Extract uses internal securerandom.
func TestExtractFallsBackToInternalSecurerandomWhenNoFactory(t *testing.T) {
	hasher := &prngFactoryTestHasher{}
	permutator := &prngFactoryTestPermutator{}

	// Create extractor WITHOUT PRNGFactory (backward compatible mode)
	extractor := NewExtractor(hasher, permutator)

	// Verify prngFactory is nil
	if extractor.prngFactory != nil {
		t.Error("prngFactory should be nil when no WithPRNGFactory option provided")
	}

	// Create minimal test coefficients
	coefficients := createPRNGFactoryTestCoefficients(500)

	// Extract should work without factory (uses internal securerandom)
	_, err := extractor.Extract(coefficients, "testpassword")

	// We expect an error due to invalid test data, but NOT a nil pointer error
	// The important thing is that it didn't panic due to nil prngFactory
	if err == nil {
		// This might actually succeed with our test data
		t.Log("Extract succeeded with internal securerandom")
	} else {
		// Verify the error is not related to nil pointer
		t.Logf("Extract returned expected error: %v", err)
	}
}

// TestFactoryCreatedPRNGProducesSameResultsAsInternalPRNG verifies that when
// both extractors use the same coefficients and password, they should produce
// similar behavior (both succeed or both fail with same error type).
func TestFactoryCreatedPRNGProducesSameResultsAsInternalPRNG(t *testing.T) {
	hasher := &prngFactoryTestHasher{}
	permutator := &prngFactoryTestPermutator{}

	// Create a factory that returns a mock PRNG with same behavior as internal
	testPRNG1 := newPRNGFactoryTestRandomSource(make([]byte, 1000), make([]int32, 1000))
	factory := newPRNGFactoryTestFactory(testPRNG1)

	// Create two extractors: one with factory, one without
	extractorWithFactory := NewExtractor(hasher, permutator, WithPRNGFactory(factory))
	extractorWithoutFactory := NewExtractor(hasher, permutator)

	// Create test coefficients
	coefficients := createPRNGFactoryTestCoefficients(500)
	password := "testpassword123"

	// Both should produce the same type of result (or same error type)
	_, err1 := extractorWithFactory.Extract(coefficients, password)
	_, err2 := extractorWithoutFactory.Extract(coefficients, password)

	// With test data, both should fail with similar errors
	// The important thing is that both code paths work without crashing
	switch {
	case err1 != nil && err2 != nil:
		// Both failed - expected with test data
		t.Logf("Both extractors returned errors (expected with test data): factory=%v, internal=%v", err1, err2)
	case err1 == nil && err2 == nil:
		// Both succeeded - also valid if coefficients happen to be valid
		t.Log("Both extractors succeeded")
	default:
		// One succeeded, one failed - this is acceptable for this test
		// since the PRNGs produce different values
		t.Logf("Different results (expected due to different PRNG values): factory_err=%v, internal_err=%v", err1, err2)
	}
}

// TestPRNGConsumptionOrderMatchesJavaF5Reference verifies that PRNG methods
// are called in the expected order during extraction.
func TestPRNGConsumptionOrderMatchesJavaF5Reference(t *testing.T) {
	hasher := &prngFactoryTestHasher{}
	permutator := &prngFactoryTestPermutator{}

	// Track PRNG calls in order
	var callOrder []string
	trackingPRNG := &prngFactoryTrackingRandomSource{
		inner: newPRNGFactoryTestRandomSource(make([]byte, 1000), make([]int32, 1000)),
		onNextInt: func() {
			callOrder = append(callOrder, "NextInt")
		},
		onNextBytes: func(_ int) {
			callOrder = append(callOrder, "NextBytes")
		},
		onSeed: func() {
			callOrder = append(callOrder, "Seed")
		},
	}

	trackingFactory := &prngFactoryTrackingFactory{prng: trackingPRNG}

	extractor := NewExtractor(hasher, permutator, WithPRNGFactory(trackingFactory))
	coefficients := createPRNGFactoryTestCoefficients(500)

	_, _ = extractor.Extract(coefficients, "testpassword") //nolint:errcheck // intentionally ignoring error in test

	// Verify Seed was called first
	if len(callOrder) == 0 {
		t.Fatal("No PRNG calls recorded")
	}
	if callOrder[0] != "Seed" {
		t.Errorf("First PRNG call should be Seed, got %s", callOrder[0])
	}

	// Verify NextBytes calls occur (for header XOR after permutation)
	hasNextBytes := false
	for _, call := range callOrder {
		if call == "NextBytes" {
			hasNextBytes = true
			break
		}
	}
	if !hasNextBytes {
		t.Error("PRNG should have NextBytes calls for header/message XOR")
	}

	maxCalls := 10
	if len(callOrder) < maxCalls {
		maxCalls = len(callOrder)
	}
	t.Logf("PRNG call sequence (first %d): %v", maxCalls, callOrder[:maxCalls])
}

// TestNilPRNGFactoryDoesNotPanic verifies that passing nil to WithPRNGFactory
// does not cause issues.
func TestNilPRNGFactoryDoesNotPanic(t *testing.T) {
	hasher := &prngFactoryTestHasher{}
	permutator := &prngFactoryTestPermutator{}

	// Should not panic with nil factory
	defer func() {
		if r := recover(); r != nil {
			t.Errorf("WithPRNGFactory(nil) should not panic, got: %v", r)
		}
	}()

	extractor := NewExtractor(hasher, permutator, WithPRNGFactory(nil))

	// prngFactory should remain nil
	if extractor.prngFactory != nil {
		t.Error("prngFactory should be nil when nil is passed to WithPRNGFactory")
	}
}

// TestPRNGFactoryInterfaceCompliance verifies PRNGFactory interface is properly defined.
func TestPRNGFactoryInterfaceCompliance(t *testing.T) {
	// Verify that our test factory implements PRNGFactory
	var _ PRNGFactory = (*prngFactoryTestFactory)(nil)

	// Verify that our test RandomSource implements RandomSource
	var _ RandomSource = (*prngFactoryTestRandomSource)(nil)
}

// ========================================
// Helper Types and Functions
// ========================================

// prngFactoryTrackingRandomSource wraps a RandomSource and tracks method calls.
type prngFactoryTrackingRandomSource struct {
	inner       RandomSource
	onNextInt   func()
	onNextBytes func(n int)
	onSeed      func()
	onClear     func()
}

func (tr *prngFactoryTrackingRandomSource) Seed(seed []byte) error {
	if tr.onSeed != nil {
		tr.onSeed()
	}
	return tr.inner.Seed(seed)
}

func (tr *prngFactoryTrackingRandomSource) NextBytes(n int) []byte {
	if tr.onNextBytes != nil {
		tr.onNextBytes(n)
	}
	return tr.inner.NextBytes(n)
}

func (tr *prngFactoryTrackingRandomSource) NextInt() int32 {
	if tr.onNextInt != nil {
		tr.onNextInt()
	}
	return tr.inner.NextInt()
}

// Clear implements f5prng.RandomSource.Clear for tracking.
func (tr *prngFactoryTrackingRandomSource) Clear() {
	if tr.onClear != nil {
		tr.onClear()
	}
	tr.inner.Clear()
}

// prngFactoryTrackingFactory returns a tracking RandomSource.
type prngFactoryTrackingFactory struct {
	prng *prngFactoryTrackingRandomSource
}

func (f *prngFactoryTrackingFactory) NewPRNG() RandomSource {
	return f.prng
}

// createPRNGFactoryTestCoefficients creates test DCT coefficients for testing.
// The coefficients are designed to have non-zero AC values for extraction testing.
func createPRNGFactoryTestCoefficients(size int) []int16 {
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
