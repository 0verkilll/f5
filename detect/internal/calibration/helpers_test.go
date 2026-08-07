// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package calibration

import (
	"testing"
)

// =============================================================================
// i18n Tests (internal package access for translate/translateWithArgs)
// =============================================================================

// mockCalibTranslator satisfies the calibration package's translator interface.
type mockCalibTranslator struct {
	translations map[string]string
}

func (m *mockCalibTranslator) Translate(key string) string {
	if val, ok := m.translations[key]; ok {
		return val
	}
	return key
}

func (m *mockCalibTranslator) HasKey(key string) bool {
	_, ok := m.translations[key]
	return ok
}

func TestSetTranslator_And_GetTranslator(t *testing.T) {
	t.Parallel()

	// Reset state
	SetTranslator(nil)

	if GetTranslator() != nil {
		t.Error("expected nil translator initially after reset")
	}

	mock := &mockCalibTranslator{
		translations: map[string]string{
			"steganalysis.calibration.error.beta_out_of_range": "Beta %f est hors limites",
		},
	}

	SetTranslator(mock)
	if GetTranslator() == nil {
		t.Error("expected non-nil translator after SetTranslator")
	}

	// Verify translate uses the translator
	result := translate("error.beta_out_of_range", "beta out of range")
	if result != "Beta %f est hors limites" {
		t.Errorf("expected translated string, got %q", result)
	}

	// Verify translate falls back to default for unknown keys
	result = translate("error.unknown_key", "default message")
	if result != "default message" {
		t.Errorf("expected default message for unknown key, got %q", result)
	}

	// Verify translateWithArgs uses the translator
	resultArgs := translateWithArgs("error.beta_out_of_range", "beta %f out of range", 0.5)
	if resultArgs != "Beta 0.500000 est hors limites" {
		t.Errorf("expected translated string from translateWithArgs, got %q", resultArgs)
	}

	// Verify translateWithArgs falls back for unknown key
	resultArgs = translateWithArgs("error.unknown_key", "value %d is bad", 42)
	if resultArgs != "value 42 is bad" {
		t.Errorf("expected formatted default, got %q", resultArgs)
	}

	// Reset
	SetTranslator(nil)
	if GetTranslator() != nil {
		t.Error("expected nil after reset")
	}

	// Without translator, translate returns default
	result = translate("error.beta_out_of_range", "beta out of range")
	if result != "beta out of range" {
		t.Errorf("expected default when no translator, got %q", result)
	}

	// Without translator, translateWithArgs returns formatted default
	resultArgs = translateWithArgs("error.test", "value is %d", 7)
	if resultArgs != "value is 7" {
		t.Errorf("expected formatted default when no translator, got %q", resultArgs)
	}
}

// =============================================================================
// Tests: Internal Helper Functions
// =============================================================================

func TestFoldedCount(t *testing.T) {
	t.Parallel()

	tests := []struct {
		counts   map[int]int
		name     string
		d        int
		expected int
	}{
		{map[int]int{0: 100, 1: 50, -1: 50}, "d=0", 0, 100},
		{map[int]int{0: 100, 1: 50, -1: 50}, "d=1", 1, 100},
		{map[int]int{0: 100, 1: 50, -1: 50}, "d=2_missing", 2, 0},
		{map[int]int{1: 30, -1: 25}, "d=1_asymmetric", 1, 55},
		{map[int]int{}, "empty_map", 0, 0},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			hist := DCTHistogram{Counts: tc.counts}
			got := foldedCount(hist, tc.d)
			if got != tc.expected {
				t.Errorf("foldedCount(%v, %d) = %d, expected %d", tc.counts, tc.d, got, tc.expected)
			}
		})
	}
}

func TestMaxAbsHistogramValue(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		hists    []DCTHistogram
		expected int
	}{
		{
			"single_hist",
			[]DCTHistogram{{Counts: map[int]int{-3: 1, 0: 10, 2: 5}}},
			3,
		},
		{
			"two_hists",
			[]DCTHistogram{
				{Counts: map[int]int{-2: 1, 0: 10, 2: 5}},
				{Counts: map[int]int{-5: 1, 0: 10, 3: 5}},
			},
			5,
		},
		{
			"empty",
			[]DCTHistogram{{Counts: map[int]int{}}},
			0,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := maxAbsHistogramValue(tc.hists...)
			if got != tc.expected {
				t.Errorf("maxAbsHistogramValue = %d, expected %d", got, tc.expected)
			}
		})
	}
}

func TestFindHistogramRange(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		hists  []DCTHistogram
		minVal int
		maxVal int
	}{
		{
			"single_hist",
			[]DCTHistogram{{Counts: map[int]int{-3: 1, 0: 10, 4: 5}}},
			-3, 4,
		},
		{
			"two_hists",
			[]DCTHistogram{
				{Counts: map[int]int{-2: 1, 0: 10}},
				{Counts: map[int]int{0: 10, 5: 5}},
			},
			-2, 5,
		},
		{
			"empty",
			[]DCTHistogram{{Counts: map[int]int{}}},
			0, 0,
		},
		{
			"single_value",
			[]DCTHistogram{{Counts: map[int]int{3: 1}}},
			3, 3,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			minV, maxV := findHistogramRange(tc.hists...)
			if minV != tc.minVal {
				t.Errorf("minVal = %d, expected %d", minV, tc.minVal)
			}
			if maxV != tc.maxVal {
				t.Errorf("maxVal = %d, expected %d", maxV, tc.maxVal)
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
		{"below_zero", -0.5, 0.0},
		{"above_one", 1.5, 1.0},
		{"zero", 0.0, 0.0},
		{"one", 1.0, 1.0},
		{"middle", 0.5, 0.5},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := clampConfidence(tc.input)
			if got != tc.expected {
				t.Errorf("clampConfidence(%f) = %f, expected %f", tc.input, got, tc.expected)
			}
		})
	}
}

func TestCalculateCalibrationConfidence(t *testing.T) {
	t.Parallel()

	tests := []struct {
		distances map[int]float64
		name      string
		bestQ     int
		expected  float64
	}{
		{
			map[int]float64{},
			"empty_distances",
			75,
			defaultCalibrationConfidence,
		},
		{
			map[int]float64{75: 10.0},
			"single_distance",
			75,
			defaultCalibrationConfidence,
		},
		{
			map[int]float64{70: 100.0, 75: 1.0},
			"two_distances_clear_separation",
			75,
			// secondBest=100, best=1 -> ratioToSecond=100, ratioToAvg=100
			// (100 + 100) / 10 = 20 -> clamped to 1.0
			1.0,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := calculateCalibrationConfidence(tc.distances, tc.bestQ)
			if got < 0 || got > 1 {
				t.Errorf("confidence out of range [0,1]: %f", got)
			}
			if got != tc.expected {
				t.Errorf("calculateCalibrationConfidence = %f, expected %f", got, tc.expected)
			}
		})
	}
}

func TestDetectDoubleCompression(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		bestQ    int
		stegoQ   int
		expected bool
	}{
		{"same_quality", 75, 75, false},
		{"small_diff", 76, 75, false},
		{"threshold_diff", 80, 75, true},
		{"large_diff", 90, 75, true},
		{"negative_diff", 70, 75, true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := detectDoubleCompression(tc.bestQ, tc.stegoQ)
			if got != tc.expected {
				t.Errorf("detectDoubleCompression(%d, %d) = %v, expected %v",
					tc.bestQ, tc.stegoQ, got, tc.expected)
			}
		})
	}
}

func TestBuildModeHistogram(t *testing.T) {
	t.Parallel()

	coeffs := []DCTCoefficient{
		{Row: 1, Col: 2, Component: 0, Value: 1},
		{Row: 1, Col: 2, Component: 0, Value: -1},
		{Row: 1, Col: 2, Component: 0, Value: 0},
		{Row: 1, Col: 2, Component: 1, Value: 5},  // wrong component
		{Row: 2, Col: 1, Component: 0, Value: 2},  // wrong mode
		{Row: 1, Col: 2, Component: 0, Value: -6}, // outside range
	}

	hist := buildModeHistogram(coeffs, 1, 2)

	if hist.FrequencyBand != 10 {
		t.Errorf("expected FrequencyBand=10, got %d", hist.FrequencyBand)
	}
	if hist.Counts[1] != 1 {
		t.Errorf("expected Counts[1]=1, got %d", hist.Counts[1])
	}
	if hist.Counts[-1] != 1 {
		t.Errorf("expected Counts[-1]=1, got %d", hist.Counts[-1])
	}
	if hist.Counts[0] != 1 {
		t.Errorf("expected Counts[0]=1, got %d", hist.Counts[0])
	}
	if hist.Counts[-6] != 0 {
		t.Errorf("expected Counts[-6]=0 (out of range), got %d", hist.Counts[-6])
	}
}

func TestBuildHistograms(t *testing.T) {
	t.Parallel()

	coeffs := []DCTCoefficient{
		{Row: 1, Col: 2, Component: 0, Value: 1},
		{Row: 2, Col: 1, Component: 0, Value: 2},
		{Row: 2, Col: 2, Component: 0, Value: 3},
	}

	hists := buildHistograms(coeffs, 100, 100)

	if len(hists) != NumLowFrequencyModes {
		t.Fatalf("expected %d histograms, got %d", NumLowFrequencyModes, len(hists))
	}
}
