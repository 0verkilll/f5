// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package detect

import (
	"encoding/json"
	"testing"
)

// =============================================================================
// Merged from interfaces_test.go -- Interface Contract and Type Tests
// =============================================================================

// TestBetaEstimatorInterfaceContract verifies that the BetaEstimator interface
// contract is correctly defined and can be implemented by mock types.
func TestBetaEstimatorInterfaceContract(t *testing.T) {
	// Create a mock implementation to verify interface contract
	var estimator BetaEstimator = &typesMockBetaEstimator{}

	// Test EstimateBeta method signature
	stegoHists := []DCTHistogram{
		{Counts: map[int]int{0: 100, 1: 50, 2: 25}, Component: 0, FrequencyBand: 1},
	}
	coverHists := []DCTHistogram{
		{Counts: map[int]int{0: 90, 1: 55, 2: 30}, Component: 0, FrequencyBand: 1},
	}

	result, err := estimator.EstimateBeta(stegoHists, coverHists)
	if err != nil {
		t.Errorf("EstimateBeta returned error: %v", err)
	}
	if result == nil {
		t.Error("EstimateBeta returned nil result")
	}

	// Test EstimateBetaForMode method signature
	beta, confidence, err := estimator.EstimateBetaForMode(stegoHists[0], coverHists[0])
	if err != nil {
		t.Errorf("EstimateBetaForMode returned error: %v", err)
	}
	if beta < 0 || beta > 1 {
		t.Errorf("EstimateBetaForMode returned beta outside [0,1]: %f", beta)
	}
	if confidence < 0 {
		t.Errorf("EstimateBetaForMode returned negative confidence: %f", confidence)
	}
}

// TestHistogramEstimatorInterfaceContract verifies that the HistogramEstimator
// interface contract is correctly defined.
func TestHistogramEstimatorInterfaceContract(t *testing.T) {
	// Create a mock implementation to verify interface contract
	var estimator HistogramEstimator = &typesMockHistogramEstimator{}

	// Test EstimateCoverHistogram method signature (now returns 6 values)
	stegoImage := []byte{0xFF, 0xD8, 0xFF, 0xE0} // Minimal JPEG header
	stegoHists, coverHists, quality, coverTotalP, coverTotalAbsH1, err := estimator.EstimateCoverHistogram(stegoImage)

	if err != nil {
		t.Errorf("EstimateCoverHistogram returned error: %v", err)
	}
	if stegoHists == nil {
		t.Error("EstimateCoverHistogram returned nil stegoHists")
	}
	if coverHists == nil {
		t.Error("EstimateCoverHistogram returned nil coverHists")
	}
	if quality < 0 || quality > 100 {
		t.Errorf("EstimateCoverHistogram returned invalid quality: %d", quality)
	}
	if coverTotalP < 0 {
		t.Errorf("EstimateCoverHistogram returned negative coverTotalP: %d", coverTotalP)
	}
	if coverTotalAbsH1 < 0 {
		t.Errorf("EstimateCoverHistogram returned negative coverTotalAbsH1: %d", coverTotalAbsH1)
	}
}

// TestMessageLengthEstimatorInterfaceContract verifies that the MessageLengthEstimator
// interface contract is correctly defined.
func TestMessageLengthEstimatorInterfaceContract(t *testing.T) {
	// Create a mock implementation to verify interface contract
	var estimator MessageLengthEstimator = &typesMockMessageLengthEstimator{}

	// Test EstimateMessageLength method signature (now takes coverTotalP, coverTotalAbsH1)
	stegoHists := []DCTHistogram{
		{Counts: map[int]int{0: 100, 1: 50, 2: 25}, Component: 0, FrequencyBand: 1},
	}
	coverHists := []DCTHistogram{
		{Counts: map[int]int{0: 90, 1: 55, 2: 30}, Component: 0, FrequencyBand: 1},
	}

	estimate, err := estimator.EstimateMessageLength(0.15, stegoHists, coverHists, 1, 5000, 1500)
	if err != nil {
		t.Errorf("EstimateMessageLength returned error: %v", err)
	}
	if estimate == nil {
		t.Error("EstimateMessageLength returned nil estimate")
	}

	// Test CalculateMatrixEfficiency method signature
	efficiency, err := estimator.CalculateMatrixEfficiency(1)
	if err != nil {
		t.Errorf("CalculateMatrixEfficiency returned error: %v", err)
	}
	// W(1) = 1 * 2^1 / (2^1 - 1) = 2 / 1 = 2.0
	if efficiency != 2.0 {
		t.Errorf("CalculateMatrixEfficiency(1) returned %f, expected 2.0", efficiency)
	}
}

// TestInterfaceNilSafety verifies that interface implementations handle nil inputs gracefully.
func TestInterfaceNilSafety(t *testing.T) {
	t.Run("DCTHistogram with nil Counts", func(t *testing.T) {
		hist := DCTHistogram{
			Counts: nil,
		}
		// Should not panic when accessing nil map
		count := hist.Counts[0]
		if count != 0 {
			t.Errorf("Expected 0 for nil map access, got %d", count)
		}
	})

	t.Run("BetaEstimationResult with nil PerModeBetas", func(t *testing.T) {
		result := BetaEstimationResult{
			Beta:         0.15,
			PerModeBetas: nil,
		}
		// Should not panic when accessing nil map
		betaVal := result.PerModeBetas["1,2"]
		if betaVal != 0 {
			t.Errorf("Expected 0 for nil map access, got %f", betaVal)
		}
		// Verify that struct was created with expected Beta
		if result.Beta != 0.15 {
			t.Errorf("Expected Beta 0.15, got %f", result.Beta)
		}
	})

	t.Run("CalibrationResult with nil QualityDistances", func(t *testing.T) {
		result := CalibrationResult{
			BestQuality:      75,
			QualityDistances: nil,
		}
		// Should not panic when accessing nil map
		dist := result.QualityDistances[75]
		if dist != 0 {
			t.Errorf("Expected 0 for nil map access, got %f", dist)
		}
		// Verify that struct was created with expected BestQuality
		if result.BestQuality != 75 {
			t.Errorf("Expected BestQuality 75, got %d", result.BestQuality)
		}
	})
}

// TestDCTHistogramAndCoefficientSerialization verifies that DCTHistogram and
// DCTCoefficient structs can be serialized to/from JSON for interoperability.
func TestDCTHistogramAndCoefficientSerialization(t *testing.T) {
	t.Run("DCTHistogram JSON round-trip", func(t *testing.T) {
		original := DCTHistogram{
			Counts:        map[int]int{-5: 10, -1: 100, 0: 500, 1: 95, 5: 8},
			Component:     0,
			FrequencyBand: 1,
		}

		data, err := json.Marshal(original)
		if err != nil {
			t.Fatalf("Failed to marshal DCTHistogram: %v", err)
		}

		var restored DCTHistogram
		err = json.Unmarshal(data, &restored)
		if err != nil {
			t.Fatalf("Failed to unmarshal DCTHistogram: %v", err)
		}

		if restored.Component != original.Component {
			t.Errorf("Component mismatch: got %d, want %d", restored.Component, original.Component)
		}
		if restored.FrequencyBand != original.FrequencyBand {
			t.Errorf("FrequencyBand mismatch: got %d, want %d", restored.FrequencyBand, original.FrequencyBand)
		}
		if len(restored.Counts) != len(original.Counts) {
			t.Errorf("Counts length mismatch: got %d, want %d", len(restored.Counts), len(original.Counts))
		}
		for k, v := range original.Counts {
			if restored.Counts[k] != v {
				t.Errorf("Counts[%d] mismatch: got %d, want %d", k, restored.Counts[k], v)
			}
		}
	})

	t.Run("DCTCoefficient JSON round-trip", func(t *testing.T) {
		original := DCTCoefficient{
			Value:     -42,
			Row:       1,
			Col:       2,
			Component: 0,
		}

		data, err := json.Marshal(original)
		if err != nil {
			t.Fatalf("Failed to marshal DCTCoefficient: %v", err)
		}

		var restored DCTCoefficient
		err = json.Unmarshal(data, &restored)
		if err != nil {
			t.Fatalf("Failed to unmarshal DCTCoefficient: %v", err)
		}

		if restored.Value != original.Value {
			t.Errorf("Value mismatch: got %d, want %d", restored.Value, original.Value)
		}
		if restored.Row != original.Row {
			t.Errorf("Row mismatch: got %d, want %d", restored.Row, original.Row)
		}
		if restored.Col != original.Col {
			t.Errorf("Col mismatch: got %d, want %d", restored.Col, original.Col)
		}
		if restored.Component != original.Component {
			t.Errorf("Component mismatch: got %d, want %d", restored.Component, original.Component)
		}
	})

	t.Run("BetaEstimationResult JSON round-trip", func(t *testing.T) {
		original := BetaEstimationResult{
			Beta:         0.15,
			PerModeBetas: map[string]float64{"1,2": 0.14, "2,1": 0.16, "2,2": 0.15},
			Confidence:   0.85,
			IsClean:      false,
		}

		data, err := json.Marshal(original)
		if err != nil {
			t.Fatalf("Failed to marshal BetaEstimationResult: %v", err)
		}

		var restored BetaEstimationResult
		err = json.Unmarshal(data, &restored)
		if err != nil {
			t.Fatalf("Failed to unmarshal BetaEstimationResult: %v", err)
		}

		if restored.Beta != original.Beta {
			t.Errorf("Beta mismatch: got %f, want %f", restored.Beta, original.Beta)
		}
		if restored.IsClean != original.IsClean {
			t.Errorf("IsClean mismatch: got %v, want %v", restored.IsClean, original.IsClean)
		}
	})

	t.Run("MessageLengthEstimate JSON round-trip", func(t *testing.T) {
		original := MessageLengthEstimate{
			MessageBits:               8192,
			MessageBytes:              1024,
			UsableCoefficients:        50000,
			ModifiedCoefficients:      7500,
			MatrixEmbeddingK:          1,
			MatrixEmbeddingEfficiency: 2.0,
			ShrinkageProbability:      0.1,
			ModificationRate:          0.15,
		}

		data, err := json.Marshal(original)
		if err != nil {
			t.Fatalf("Failed to marshal MessageLengthEstimate: %v", err)
		}

		var restored MessageLengthEstimate
		err = json.Unmarshal(data, &restored)
		if err != nil {
			t.Fatalf("Failed to unmarshal MessageLengthEstimate: %v", err)
		}

		if restored.MessageBits != original.MessageBits {
			t.Errorf("MessageBits mismatch: got %d, want %d", restored.MessageBits, original.MessageBits)
		}
		if restored.MessageBytes != original.MessageBytes {
			t.Errorf("MessageBytes mismatch: got %d, want %d", restored.MessageBytes, original.MessageBytes)
		}
	})
}

// =============================================================================
// Benchmarks (moved from benchmark_test.go)
// =============================================================================

// BenchmarkClampBeta measures the performance of beta clamping.
func BenchmarkClampBeta(b *testing.B) {
	values := []float64{-0.5, 0.0, 0.5, 1.0, 1.5}

	b.ResetTimer()
	b.ReportAllocs()

	for i := 0; i < b.N; i++ {
		for _, v := range values {
			_ = ClampBeta(v)
		}
	}
}

// BenchmarkClampFloat64 measures the performance of float64 clamping.
func BenchmarkClampFloat64(b *testing.B) {
	values := []float64{-100.0, 0.0, 50.0, 100.0, 200.0}

	b.ResetTimer()
	b.ReportAllocs()

	for i := 0; i < b.N; i++ {
		for _, v := range values {
			_ = ClampFloat64(v, 0.0, 100.0)
		}
	}
}

// BenchmarkFrequencyBandToMode measures the performance of mode lookup.
func BenchmarkFrequencyBandToMode(b *testing.B) {
	bands := []int{FrequencyBandMode12, FrequencyBandMode21, FrequencyBandMode22, 0, 99}

	b.ResetTimer()
	b.ReportAllocs()

	for i := 0; i < b.N; i++ {
		for _, band := range bands {
			_ = FrequencyBandToMode(band)
		}
	}
}

// BenchmarkAllModes measures the performance of getting all modes.
func BenchmarkAllModes(b *testing.B) {
	b.ResetTimer()
	b.ReportAllocs()

	for i := 0; i < b.N; i++ {
		_ = AllModes()
	}
}

// =============================================================================
// Mock Implementations for Interface Contract Testing
// =============================================================================

// typesMockBetaEstimator is a mock implementation for testing interface contracts.
// Prefixed with "types" to avoid collision with mocks in steganalysis_test.go.
type typesMockBetaEstimator struct{}

func (m *typesMockBetaEstimator) EstimateBeta(_, _ []DCTHistogram) (*BetaEstimationResult, error) {
	return &BetaEstimationResult{
		Beta:         0.15,
		PerModeBetas: map[string]float64{"1,2": 0.15},
		Confidence:   0.8,
		IsClean:      false,
	}, nil
}

func (m *typesMockBetaEstimator) EstimateBetaForMode(_, _ DCTHistogram) (beta, confidence float64, err error) {
	return 0.15, 100.0, nil
}

// typesMockHistogramEstimator is a mock implementation for testing interface contracts.
type typesMockHistogramEstimator struct{}

//nolint:gocritic // test helper mirrors the production interface's flat tuple of independent values
func (m *typesMockHistogramEstimator) EstimateCoverHistogram(_ []byte) (
	stegoHistograms []DCTHistogram,
	coverHistograms []DCTHistogram,
	quality int,
	coverTotalP int,
	coverTotalAbsH1 int,
	err error,
) {
	stegoHist := DCTHistogram{Counts: map[int]int{0: 100}, Component: 0, FrequencyBand: 1}
	coverHist := DCTHistogram{Counts: map[int]int{0: 90}, Component: 0, FrequencyBand: 1}
	return []DCTHistogram{stegoHist}, []DCTHistogram{coverHist}, 75, 5000, 1500, nil
}

// typesMockMessageLengthEstimator is a mock implementation for testing interface contracts.
type typesMockMessageLengthEstimator struct{}

func (m *typesMockMessageLengthEstimator) EstimateMessageLength(
	beta float64,
	_, _ []DCTHistogram,
	matrixK int,
	coverTotalP int,
	coverTotalAbsH1 int,
) (*MessageLengthEstimate, error) {
	return &MessageLengthEstimate{
		MessageBits:               1024,
		MessageBytes:              128,
		UsableCoefficients:        coverTotalP,
		ModifiedCoefficients:      750,
		MatrixEmbeddingK:          matrixK,
		MatrixEmbeddingEfficiency: 2.0,
		ShrinkageProbability:      float64(coverTotalAbsH1) / float64(coverTotalP),
		ModificationRate:          beta,
	}, nil
}

func (m *typesMockMessageLengthEstimator) CalculateMatrixEfficiency(k int) (float64, error) {
	// Matrix embedding efficiency W of k equals k times two-to-the-k divided by
	// two-to-the-k minus one.
	twoToK := 1 << uint(k)
	return float64(k*twoToK) / float64(twoToK-1), nil
}

// =============================================================================
// Tests: Exported Helpers (AllModes, FrequencyBandToMode, Clamp*, SqrtFloat64, FoldedCount)
// =============================================================================

func TestAllModes(t *testing.T) {
	t.Parallel()

	modes := AllModes()
	if len(modes) != 3 {
		t.Fatalf("expected 3 modes, got %d", len(modes))
	}

	expected := []DCTMode{Mode12, Mode21, Mode22}
	for i, m := range modes {
		if m != expected[i] {
			t.Errorf("AllModes()[%d] = %q, expected %q", i, m, expected[i])
		}
	}
}

func TestFrequencyBandToMode(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		expected DCTMode
		band     int
	}{
		{"mode12", Mode12, FrequencyBandMode12},
		{"mode21", Mode21, FrequencyBandMode21},
		{"mode22", Mode22, FrequencyBandMode22},
		{"unknown", "", 99},
		{"zero", "", 0},
		{"negative", "", -1},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := FrequencyBandToMode(tc.band)
			if got != tc.expected {
				t.Errorf("FrequencyBandToMode(%d) = %q, expected %q", tc.band, got, tc.expected)
			}
		})
	}
}

func TestClampBeta(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		input    float64
		expected float64
	}{
		{"negative", -0.5, 0.0},
		{"above_one", 1.5, 1.0},
		{"zero", 0.0, 0.0},
		{"one", 1.0, 1.0},
		{"middle", 0.5, 0.5},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := ClampBeta(tc.input)
			if got != tc.expected {
				t.Errorf("ClampBeta(%f) = %f, expected %f", tc.input, got, tc.expected)
			}
		})
	}
}

func TestClampShrinkage(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		input    float64
		expected float64
	}{
		{"negative", -0.5, 0.0},
		{"above_one", 1.5, 1.0},
		{"zero", 0.0, 0.0},
		{"one", 1.0, 1.0},
		{"middle", 0.5, 0.5},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := ClampShrinkage(tc.input)
			if got != tc.expected {
				t.Errorf("ClampShrinkage(%f) = %f, expected %f", tc.input, got, tc.expected)
			}
		})
	}
}

func TestClampConfidence(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		input    float64
		expected float64
	}{
		{"negative", -0.5, 0.0},
		{"above_one", 1.5, 1.0},
		{"zero", 0.0, 0.0},
		{"one", 1.0, 1.0},
		{"middle", 0.5, 0.5},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := ClampConfidence(tc.input)
			if got != tc.expected {
				t.Errorf("ClampConfidence(%f) = %f, expected %f", tc.input, got, tc.expected)
			}
		})
	}
}

func TestClampFloat64_EdgeCases(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		v        float64
		min      float64
		max      float64
		expected float64
	}{
		{"below_min", -100.0, 0.0, 1.0, 0.0},
		{"above_max", 100.0, 0.0, 1.0, 1.0},
		{"at_min", 0.0, 0.0, 1.0, 0.0},
		{"at_max", 1.0, 0.0, 1.0, 1.0},
		{"in_range", 0.5, 0.0, 1.0, 0.5},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := ClampFloat64(tc.v, tc.min, tc.max)
			if got != tc.expected {
				t.Errorf("ClampFloat64(%f, %f, %f) = %f, expected %f",
					tc.v, tc.min, tc.max, got, tc.expected)
			}
		})
	}
}

func TestSqrtFloat64(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		input    float64
		expected float64
	}{
		{"zero", 0.0, 0.0},
		{"positive", 4.0, 2.0},
		{"negative", -1.0, 0.0},
		{"one", 1.0, 1.0},
		{"large", 100.0, 10.0},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := SqrtFloat64(tc.input)
			if got != tc.expected {
				t.Errorf("SqrtFloat64(%f) = %f, expected %f", tc.input, got, tc.expected)
			}
		})
	}
}

func TestFoldedCount(t *testing.T) {
	t.Parallel()

	hist := DCTHistogram{
		Counts: map[int]int{0: 100, 1: 30, -1: 25, 2: 10, -2: 8},
	}

	tests := []struct {
		name     string
		d        int
		expected int
	}{
		{"d=0", 0, 100},
		{"d=1", 1, 55},
		{"d=2", 2, 18},
		{"d=3_missing", 3, 0},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := FoldedCount(hist, tc.d)
			if got != tc.expected {
				t.Errorf("FoldedCount(hist, %d) = %d, expected %d", tc.d, got, tc.expected)
			}
		})
	}
}
